package interp

import (
	"sort"

	"github.com/xiaobaowan1988/fake-go/ast"
	"github.com/xiaobaowan1988/fake-go/token"
	"github.com/xiaobaowan1988/fake-go/types"
)

// Goroutines are real Go goroutines, but only one runs at a time: the
// running goroutine holds the "baton" and hands it over (switchAway) only
// when it blocks or exits. There is no preemption, so the interpreter's own
// state needs no locking, execution is deterministic, and deadlock detection
// is exact: if nobody is runnable and nobody sleeps, every goroutine is
// blocked. time.Sleep uses a virtual clock that jumps to the next wake-up
// time when everything is idle.

// G is a goroutine.
type G struct {
	id    int
	wake  chan struct{}
	depth int
}

type sleeper struct {
	g     *G
	until int64
	seq   int
}

type sched struct {
	cur      *G
	main     *G
	runq     []*G
	sleepers []sleeper
	now      int64 // virtual nanoseconds
	nextID   int
	seq      int
	abort    any // a panic/exit/fatal that must terminate the program
	waiters  map[any][]*G
}

func (in *Interp) initSched() {
	in.main = &G{id: 1, wake: make(chan struct{}, 1)}
	in.cur = in.main
	in.nextID = 1
	in.waiters = map[any][]*G{}
}

func (in *Interp) ready(g *G) { in.runq = append(in.runq, g) }

// switchAway hands the baton to the next runnable goroutine, advancing the
// virtual clock if all are asleep, or aborts the program on deadlock.
func (in *Interp) switchAway() {
	for {
		if len(in.runq) > 0 {
			n := in.runq[0]
			in.runq = in.runq[1:]
			in.cur = n
			n.wake <- struct{}{}
			return
		}
		if len(in.sleepers) > 0 {
			sort.SliceStable(in.sleepers, func(i, j int) bool {
				a, b := in.sleepers[i], in.sleepers[j]
				if a.until != b.until {
					return a.until < b.until
				}
				return a.seq < b.seq
			})
			s := in.sleepers[0]
			in.sleepers = in.sleepers[1:]
			if s.until > in.now {
				in.now = s.until
			}
			in.runq = append(in.runq, s.g)
			continue
		}
		in.abort = &fatal{"all goroutines are asleep - deadlock!"}
		in.dying = true
		select {
		case in.main.wake <- struct{}{}:
		default:
		}
		return
	}
}

// park blocks the current goroutine until another one makes it ready.
func (in *Interp) park() {
	g := in.cur
	g.depth = in.depth
	in.switchAway()
	<-g.wake
	in.cur = g
	in.depth = g.depth
	if in.abort != nil {
		in.dying = true
		panic(in.abort)
	}
}

func (in *Interp) yield() {
	in.ready(in.cur)
	in.park()
}

// waitOn blocks the current goroutine on a wait list; wakeAll releases it.
func (in *Interp) waitOn(key any) {
	in.waiters[key] = append(in.waiters[key], in.cur)
	in.park()
}

func (in *Interp) wakeAll(key any) {
	for _, g := range in.waiters[key] {
		in.ready(g)
	}
	delete(in.waiters, key)
}

func (in *Interp) sleep(ns int64) {
	if ns <= 0 {
		in.yield()
		return
	}
	in.seq++
	in.sleepers = append(in.sleepers, sleeper{in.cur, in.now + ns, in.seq})
	in.park()
}

// spawn starts a goroutine running thunk.
func (in *Interp) spawn(thunk func()) {
	in.nextID++
	g := &G{id: in.nextID, wake: make(chan struct{}, 1)}
	in.ready(g)
	go func() {
		<-g.wake
		in.cur = g
		in.depth = 0
		in.deferParent = nil
		if in.abort != nil {
			return
		}
		func() {
			defer func() {
				if r := recover(); r != nil && in.abort == nil {
					in.abort = r
				}
			}()
			thunk()
		}()
		if in.abort != nil {
			select {
			case in.main.wake <- struct{}{}:
			default:
			}
			return
		}
		in.switchAway()
	}()
}

// ---------------------------------------------------------------------------
// Channels

type waiter struct {
	g   *G
	sel *selState
	idx int
	val Value // value to send
}

type selState struct {
	fired  bool
	idx    int
	val    Value
	ok     bool
	closed bool // woken because the channel was closed under a sender
}

// Chan is a channel.
type Chan struct {
	elem   types.Type
	cap    int
	buf    []Value
	closed bool
	recvq  []*waiter
	sendq  []*waiter
}

type selCase struct {
	ch   *Chan
	send bool
	val  Value
}

// dequeue returns the first waiter whose select has not fired yet.
func dequeue(q *[]*waiter) *waiter {
	for len(*q) > 0 {
		w := (*q)[0]
		*q = (*q)[1:]
		if !w.sel.fired {
			w.sel.fired = true
			w.sel.idx = w.idx
			return w
		}
	}
	return nil
}

func hasLive(q []*waiter) bool {
	for _, w := range q {
		if !w.sel.fired {
			return true
		}
	}
	return false
}

func (in *Interp) panicMsg(msg string) {
	panic(&Panic{Val: &Iface{T: in.rtErrT, V: &StructVal{Fields: []Value{msg}}}})
}

// selectOp performs a select over cases. It returns the index of the case
// that fired (-1 for default) and, for receives, the value and ok flag.
func (in *Interp) selectOp(cases []selCase, hasDefault bool) (int, Value, bool) {
	for i, c := range cases {
		ch := c.ch
		if ch == nil {
			continue
		}
		if c.send {
			if ch.closed {
				in.panicMsg("send on closed channel")
			}
			if w := dequeue(&ch.recvq); w != nil {
				w.sel.val, w.sel.ok = c.val, true
				in.ready(w.g)
				return i, nil, false
			}
			if len(ch.buf) < ch.cap {
				ch.buf = append(ch.buf, c.val)
				return i, nil, false
			}
			continue
		}
		if len(ch.buf) > 0 {
			v := ch.buf[0]
			ch.buf = ch.buf[1:]
			if w := dequeue(&ch.sendq); w != nil {
				ch.buf = append(ch.buf, w.val)
				in.ready(w.g)
			}
			return i, v, true
		}
		if w := dequeue(&ch.sendq); w != nil {
			in.ready(w.g)
			return i, w.val, true
		}
		if ch.closed {
			return i, zeroValue(ch.elem), false
		}
	}
	if hasDefault {
		return -1, nil, false
	}
	sel := &selState{}
	for i, c := range cases {
		if c.ch == nil {
			continue
		}
		w := &waiter{g: in.cur, sel: sel, idx: i, val: c.val}
		if c.send {
			c.ch.sendq = append(c.ch.sendq, w)
		} else {
			c.ch.recvq = append(c.ch.recvq, w)
		}
	}
	in.park()
	if sel.closed {
		in.panicMsg("send on closed channel")
	}
	return sel.idx, sel.val, sel.ok
}

func (in *Interp) chanSend(ch *Chan, v Value) {
	in.selectOp([]selCase{{ch, true, v}}, false)
}

func (in *Interp) chanRecv(ch *Chan) (Value, bool) {
	_, v, ok := in.selectOp([]selCase{{ch, false, nil}}, false)
	return v, ok
}

func (in *Interp) chanClose(ch *Chan) {
	if ch == nil {
		in.panicMsg("close of nil channel")
	}
	if ch.closed {
		in.panicMsg("close of closed channel")
	}
	ch.closed = true
	for w := dequeue(&ch.recvq); w != nil; w = dequeue(&ch.recvq) {
		w.sel.val, w.sel.ok = zeroValue(ch.elem), false
		in.ready(w.g)
	}
	for w := dequeue(&ch.sendq); w != nil; w = dequeue(&ch.sendq) {
		w.sel.closed = true
		in.ready(w.g)
	}
}

func asChan(v Value) *Chan {
	c, _ := v.(*Chan)
	return c
}

// execSelect runs a select statement.
func (in *Interp) execSelect(s *ast.SelectStmt, env *Env, label string) ctl {
	var cases []selCase
	var clauses []*ast.CommClause
	var def *ast.CommClause
	for _, st := range s.Body.List {
		cc := st.(*ast.CommClause)
		if cc.Comm == nil {
			def = cc
			continue
		}
		switch c := cc.Comm.(type) {
		case *ast.SendStmt:
			ch := asChan(in.eval(c.Chan, env))
			et := under(in.typeOf(c.Chan)).(*types.Chan).Elem()
			cases = append(cases, selCase{ch, true, in.evalAs(c.Value, et, env)})
		default:
			un := recvExpr(cc.Comm)
			cases = append(cases, selCase{asChan(in.eval(un.X, env)), false, nil})
		}
		clauses = append(clauses, cc)
	}
	idx, val, ok := in.selectOp(cases, def != nil)
	cc := def
	if idx >= 0 {
		cc = clauses[idx]
	}
	cenv := newEnv(env)
	if idx >= 0 {
		if as, isAssign := cc.Comm.(*ast.AssignStmt); isAssign {
			un := recvExpr(as)
			et := under(in.typeOf(un.X)).(*types.Chan).Elem()
			vals := []Value{val, ok}
			srcT := []types.Type{et, types.Typ[types.Bool]}
			for i, l := range as.Lhs {
				if id, isID := l.(*ast.Ident); isID && id.Name == "_" {
					continue
				}
				if as.Tok == token.DEFINE {
					cenv.define(in.info.Defs[l.(*ast.Ident)].(*types.Var), vals[i])
				} else {
					lc := in.locate(l, env)
					in.set(lc, in.convertAssign(vals[i], srcT[i], lc.t))
				}
			}
		}
	}
	c := in.execList(cc.Body, cenv)
	if c == cBreak && (env.fr.label == "" || env.fr.label == label) {
		env.fr.label = ""
		return cNone
	}
	return c
}

// recvExpr extracts the <-ch expression of a receive communication clause.
func recvExpr(s ast.Stmt) *ast.UnaryExpr {
	var e ast.Expr
	switch s := s.(type) {
	case *ast.ExprStmt:
		e = s.X
	case *ast.AssignStmt:
		e = s.Rhs[0]
	}
	return unparen(e).(*ast.UnaryExpr)
}
