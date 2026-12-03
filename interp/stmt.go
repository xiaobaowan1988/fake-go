package interp

import (
	"fmt"
	"unicode/utf8"

	"github.com/xiaobaowan1988/fake-go/ast"
	"github.com/xiaobaowan1988/fake-go/token"
	"github.com/xiaobaowan1988/fake-go/types"
)

// ctl is the control-flow outcome of executing a statement.
type ctl int

const (
	cNone ctl = iota
	cBreak
	cContinue
	cReturn
	cGoto
	cFall
)

func (in *Interp) execList(list []ast.Stmt, env *Env) ctl {
	for i := 0; i < len(list); i++ {
		c := in.exec(list[i], env)
		if c == cGoto {
			jumped := false
			for j, s := range list {
				if ls, ok := s.(*ast.LabeledStmt); ok && ls.Label.Name == env.fr.label {
					env.fr.label = ""
					i = j - 1
					jumped = true
					break
				}
			}
			if jumped {
				continue
			}
		}
		if c != cNone {
			return c
		}
	}
	return cNone
}

func (in *Interp) execBlock(b *ast.BlockStmt, env *Env) ctl {
	return in.execList(b.List, newEnv(env))
}

func (in *Interp) exec(s ast.Stmt, env *Env) ctl {
	switch s := s.(type) {
	case *ast.ExprStmt:
		in.eval(s.X, env)
	case *ast.AssignStmt:
		in.assign(s, env)
	case *ast.IncDecStmt:
		l := in.locate(s.X, env)
		t := in.typeOf(s.X)
		op := token.ADD
		if s.Tok == token.DEC {
			op = token.SUB
		}
		in.set(l, in.arith(op, in.get(l), oneOf(t), t))
	case *ast.DeclStmt:
		in.declStmt(s.Decl, env)
	case *ast.ReturnStmt:
		in.returnStmt(s, env)
		return cReturn
	case *ast.BlockStmt:
		return in.execBlock(s, env)
	case *ast.IfStmt:
		ienv := newEnv(env)
		if s.Init != nil {
			in.exec(s.Init, ienv)
		}
		if in.eval(s.Cond, ienv).(bool) {
			return in.execBlock(s.Body, ienv)
		} else if s.Else != nil {
			return in.exec(s.Else, ienv)
		}
	case *ast.ForStmt:
		return in.execFor(s, env, "")
	case *ast.RangeStmt:
		return in.execRange(s, env, "")
	case *ast.SwitchStmt:
		return in.execSwitch(s, env, "")
	case *ast.TypeSwitchStmt:
		return in.execTypeSwitch(s, env, "")
	case *ast.LabeledStmt:
		switch inner := s.Stmt.(type) {
		case *ast.ForStmt:
			return in.execFor(inner, env, s.Label.Name)
		case *ast.RangeStmt:
			return in.execRange(inner, env, s.Label.Name)
		case *ast.SwitchStmt:
			return in.execSwitch(inner, env, s.Label.Name)
		case *ast.TypeSwitchStmt:
			return in.execTypeSwitch(inner, env, s.Label.Name)
		case *ast.SelectStmt:
			return in.execSelect(inner, env, s.Label.Name)
		}
		return in.exec(s.Stmt, env)
	case *ast.BranchStmt:
		if s.Label != nil {
			env.fr.label = s.Label.Name
		} else {
			env.fr.label = ""
		}
		switch s.Tok {
		case token.BREAK:
			return cBreak
		case token.CONTINUE:
			return cContinue
		case token.GOTO:
			return cGoto
		case token.FALLTHROUGH:
			return cFall
		}
	case *ast.DeferStmt:
		env.fr.defers = append(env.fr.defers, in.prepareDefer(s.Call, env))
	case *ast.GoStmt:
		in.spawn(in.prepareDefer(s.Call, env))
	case *ast.SendStmt:
		ch := asChan(in.eval(s.Chan, env))
		et := under(in.typeOf(s.Chan)).(*types.Chan).Elem()
		in.chanSend(ch, in.evalAs(s.Value, et, env))
	case *ast.SelectStmt:
		return in.execSelect(s, env, "")
	case *ast.EmptyStmt:
	default:
		panic(fmt.Sprintf("interp: cannot execute %T", s))
	}
	return cNone
}

func oneOf(t types.Type) Value {
	b := under(t).(*types.Basic)
	switch {
	case b.Info()&types.IsFloat != 0:
		return float64(1)
	case b.Info()&types.IsUnsigned != 0:
		return uint64(1)
	}
	return int64(1)
}

// loopExit decides what a loop does with the outcome c of its body: it
// returns (stop, result).
func (in *Interp) loopExit(c ctl, env *Env, label string) (bool, ctl) {
	switch c {
	case cBreak:
		if env.fr.label == "" || env.fr.label == label {
			env.fr.label = ""
			return true, cNone
		}
		return true, cBreak
	case cContinue:
		if env.fr.label == "" || env.fr.label == label {
			env.fr.label = ""
			return false, cNone
		}
		return true, cContinue
	case cReturn, cGoto:
		return true, c
	}
	return false, cNone
}

// capturing reports whether a loop body may keep references to the loop
// variables (closures or address-of), in which case every iteration gets
// fresh copies of them.
func (in *Interp) capturing(s ast.Stmt, body ast.Node) bool {
	if v, ok := in.captur[s]; ok {
		return v
	}
	found := false
	ast.Inspect(body, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.FuncLit:
			found = true
		case *ast.UnaryExpr:
			if n.Op == token.AND {
				found = true
			}
		case *ast.DeferStmt, *ast.GoStmt:
			found = true
		}
		return !found
	})
	in.captur[s] = found
	return found
}

func (in *Interp) execFor(s *ast.ForStmt, env *Env, label string) ctl {
	cur := newEnv(env)
	if s.Init != nil {
		in.exec(s.Init, cur)
	}
	per := s.Init != nil && in.capturing(s, s.Body)
	for {
		if s.Cond != nil && !in.eval(s.Cond, cur).(bool) {
			break
		}
		c := in.execBlock(s.Body, cur)
		if stop, r := in.loopExit(c, env, label); stop {
			return r
		}
		if per {
			next := newEnv(env)
			for v, cell := range cur.vars {
				next.define(v, cell.V)
			}
			cur = next
		}
		if s.Post != nil {
			in.exec(s.Post, cur)
		}
	}
	return cNone
}

func (in *Interp) execRange(s *ast.RangeStmt, env *Env, label string) ctl {
	x := in.eval(s.X, env)
	xt := in.typeOf(s.X)

	// iter binds the key and value for one iteration and runs the body.
	iter := func(k, v Value, kt, vt types.Type) (bool, ctl) {
		ienv := newEnv(env)
		bind := func(e ast.Expr, val Value, t types.Type) {
			if e == nil {
				return
			}
			if id, ok := e.(*ast.Ident); ok && id.Name == "_" {
				return
			}
			if s.Tok == token.DEFINE {
				ienv.define(in.info.Defs[e.(*ast.Ident)].(*types.Var), copyAs(val, t))
			} else {
				l := in.locate(e, env)
				in.set(l, in.convertAssign(val, t, l.t))
			}
		}
		bind(s.Key, k, kt)
		bind(s.Value, v, vt)
		c := in.execBlock(s.Body, ienv)
		return in.loopExit(c, env, label)
	}
	intT := types.Type(types.Typ[types.Int])

	switch u := under(xt).(type) {
	case *types.Basic:
		if u.Info()&types.IsString != 0 {
			str := x.(string)
			for i := 0; i < len(str); {
				r, size := utf8.DecodeRuneInString(str[i:])
				if stop, res := iter(int64(i), int64(r), intT, types.Typ[types.Int32]); stop {
					return res
				}
				i += size
			}
			return cNone
		}
		// range over an integer
		n := toInt(x)
		for i := int64(0); i < n; i++ {
			var k Value = i
			if isUnsignedT(xt) {
				k = uint64(i)
			}
			if stop, res := iter(k, nil, xt, nil); stop {
				return res
			}
		}
	case *types.Slice:
		sl := x.(Slice)
		for i := 0; i < sl.len; i++ {
			if stop, res := iter(int64(i), sl.base.elems[sl.off+i], intT, u.Elem()); stop {
				return res
			}
		}
	case *types.Array:
		av := x.(*ArrayVal)
		if s.Value != nil { // the range expression is evaluated (copied) once
			av = copyAs(av, xt).(*ArrayVal)
		}
		for i := 0; i < len(av.Elems); i++ {
			if stop, res := iter(int64(i), av.Elems[i], intT, u.Elem()); stop {
				return res
			}
		}
	case *types.Pointer:
		av, _ := x.(*ArrayVal)
		if av == nil {
			in.nilDeref()
		}
		et := under(u.Elem()).(*types.Array).Elem()
		for i := 0; i < len(av.Elems); i++ {
			if stop, res := iter(int64(i), av.Elems[i], intT, et); stop {
				return res
			}
		}
	case *types.Map:
		m, _ := x.(*MapVal)
		for _, e := range m.entries() {
			cur, ok := m.get(e.key)
			if !ok { // deleted during iteration
				continue
			}
			if stop, res := iter(e.key, cur, u.Key(), u.Elem()); stop {
				return res
			}
		}
	case *types.Chan:
		ch := asChan(x)
		for {
			v, ok := in.chanRecv(ch)
			if !ok {
				break
			}
			if stop, res := iter(v, nil, u.Elem(), nil); stop {
				return res
			}
		}
	default:
		in.unsupported("range over " + typeString(xt))
	}
	return cNone
}

// caseMatches reports whether the case expression e matches tag.
func (in *Interp) caseMatches(e ast.Expr, tag Value, tagT types.Type, env *Env) bool {
	if in.isNilIdent(e) {
		return in.isNilVal(tag, tagT)
	}
	v := in.eval(e, env)
	vt := in.typeOf(e)
	x, xt := tag, tagT
	if xi, yi := types.IsInterface(xt), types.IsInterface(vt); xi != yi {
		if xi {
			v, vt = in.convertAssign(v, vt, xt), xt
		} else {
			x, xt = in.convertAssign(x, xt, vt), vt
		}
	}
	return in.equal(x, v, xt)
}

func (in *Interp) execSwitch(s *ast.SwitchStmt, env *Env, label string) ctl {
	senv := newEnv(env)
	if s.Init != nil {
		in.exec(s.Init, senv)
	}
	var tag Value
	var tagT types.Type
	if s.Tag != nil {
		tag = in.eval(s.Tag, senv)
		tagT = in.typeOf(s.Tag)
	}
	clauses := s.Body.List
	chosen := -1
	def := -1
outer:
	for i, st := range clauses {
		cc := st.(*ast.CaseClause)
		if cc.List == nil {
			def = i
			continue
		}
		for _, e := range cc.List {
			var ok bool
			if s.Tag == nil {
				ok = in.eval(e, senv).(bool)
			} else {
				ok = in.caseMatches(e, tag, tagT, senv)
			}
			if ok {
				chosen = i
				break outer
			}
		}
	}
	if chosen < 0 {
		chosen = def
	}
	if chosen < 0 {
		return cNone
	}
	return in.runClauses(clauses, chosen, senv, label)
}

// runClauses runs clause i and any clauses reached through fallthrough.
func (in *Interp) runClauses(clauses []ast.Stmt, i int, env *Env, label string) ctl {
	for ; i < len(clauses); i++ {
		cc := clauses[i].(*ast.CaseClause)
		c := in.execList(cc.Body, newEnv(env))
		switch c {
		case cFall:
			continue
		case cBreak:
			if env.fr.label == "" || env.fr.label == label {
				env.fr.label = ""
				return cNone
			}
			return cBreak
		}
		return c
	}
	return cNone
}

func (in *Interp) execTypeSwitch(s *ast.TypeSwitchStmt, env *Env, label string) ctl {
	senv := newEnv(env)
	if s.Init != nil {
		in.exec(s.Init, senv)
	}
	var ta *ast.TypeAssertExpr
	switch a := s.Assign.(type) {
	case *ast.AssignStmt:
		ta = a.Rhs[0].(*ast.TypeAssertExpr)
	case *ast.ExprStmt:
		ta = a.X.(*ast.TypeAssertExpr)
	}
	v := in.eval(ta.X, senv)
	iv, _ := v.(*Iface)

	chosen, def := -1, -1
	var chosenT types.Type
	single := false
outer:
	for i, st := range s.Body.List {
		cc := st.(*ast.CaseClause)
		if cc.List == nil {
			def = i
			continue
		}
		for _, te := range cc.List {
			if in.isNilIdent(te) {
				if iv == nil {
					chosen, chosenT, single = i, nil, len(cc.List) == 1
					break outer
				}
				continue
			}
			T := in.typeOf(te)
			if iv != nil && in.matches(iv, T) {
				chosen, chosenT, single = i, T, len(cc.List) == 1
				break outer
			}
		}
	}
	if chosen < 0 {
		chosen, chosenT, single = def, nil, false
	}
	if chosen < 0 {
		return cNone
	}
	cc := s.Body.List[chosen].(*ast.CaseClause)
	cenv := newEnv(senv)
	if obj, ok := in.info.Implicits[cc].(*types.Var); ok {
		val := v
		if single && chosenT != nil {
			val = in.unbox(iv, chosenT)
		}
		cenv.define(obj, val)
	}
	c := in.execList(cc.Body, cenv)
	if c == cBreak && (env.fr.label == "" || env.fr.label == label) {
		env.fr.label = ""
		return cNone
	}
	return c
}

func (in *Interp) returnStmt(s *ast.ReturnStmt, env *Env) {
	fr := env.fr
	n := fr.sig.Results().Len()
	if len(s.Results) == 0 {
		return // bare return: named results are read from their cells
	}
	targets := make([]types.Type, n)
	for i := range targets {
		targets[i] = fr.sig.Results().At(i).Type()
	}
	vals := in.evalList(s.Results, n, targets, env)
	if fr.results != nil {
		for i, c := range fr.results {
			c.V = vals[i]
		}
		return
	}
	fr.ret = vals
}

func (in *Interp) declStmt(d *ast.GenDecl, env *Env) {
	if d.Tok != token.VAR {
		return
	}
	for _, sp := range d.Specs {
		vs := sp.(*ast.ValueSpec)
		vars := make([]*types.Var, len(vs.Names))
		for i, n := range vs.Names {
			vars[i], _ = in.info.Defs[n].(*types.Var)
		}
		if len(vs.Values) == 0 {
			for i, v := range vars {
				if v != nil && vs.Names[i].Name != "_" {
					env.define(v, zeroValue(v.Type()))
				}
			}
			continue
		}
		vals := in.evalList(vs.Values, len(vars), varTypes(vars), env)
		for i, v := range vars {
			if v != nil && vs.Names[i].Name != "_" {
				env.define(v, vals[i])
			}
		}
	}
}

var opAssign = map[token.Type]token.Type{
	token.ADD_ASSIGN: token.ADD, token.SUB_ASSIGN: token.SUB, token.MUL_ASSIGN: token.MUL,
	token.QUO_ASSIGN: token.QUO, token.REM_ASSIGN: token.REM, token.AND_ASSIGN: token.AND,
	token.OR_ASSIGN: token.OR, token.XOR_ASSIGN: token.XOR, token.SHL_ASSIGN: token.SHL,
	token.SHR_ASSIGN: token.SHR, token.AND_NOT_ASSIGN: token.AND_NOT,
}

func (in *Interp) assign(s *ast.AssignStmt, env *Env) {
	switch s.Tok {
	case token.DEFINE:
		in.defineStmt(s, env)
	case token.ASSIGN:
		locs := make([]loc, len(s.Lhs))
		targets := make([]types.Type, len(s.Lhs))
		for i, l := range s.Lhs {
			locs[i] = in.locate(l, env)
			targets[i] = locs[i].t
		}
		vals := in.evalList(s.Rhs, len(s.Lhs), targets, env)
		for i, l := range locs {
			in.set(l, vals[i])
		}
	default:
		op := opAssign[s.Tok]
		l := in.locate(s.Lhs[0], env)
		cur := in.get(l)
		y := in.eval(s.Rhs[0], env)
		t := in.typeOf(s.Lhs[0])
		if op == token.SHL || op == token.SHR {
			in.set(l, in.shift(op, cur, y, t, in.typeOf(s.Rhs[0])))
		} else {
			in.set(l, in.arith(op, cur, y, t))
		}
	}
}

func (in *Interp) defineStmt(s *ast.AssignStmt, env *Env) {
	n := len(s.Lhs)
	vars := make([]*types.Var, n)
	fresh := make([]bool, n)
	targets := make([]types.Type, n)
	for i, l := range s.Lhs {
		id := l.(*ast.Ident)
		if id.Name == "_" {
			continue
		}
		if obj, ok := in.info.Defs[id].(*types.Var); ok {
			vars[i], fresh[i] = obj, true
		} else {
			vars[i], _ = in.info.Uses[id].(*types.Var)
		}
		if vars[i] != nil {
			targets[i] = vars[i].Type()
		}
	}
	vals := in.evalList(s.Rhs, n, targets, env)
	for i, v := range vars {
		switch {
		case v == nil:
		case fresh[i]:
			env.define(v, vals[i])
		default:
			c := in.cellOf(v, env)
			c.V = merge(c.V, vals[i], v.Type())
		}
	}
}

// prepareDefer evaluates the function value and arguments of a deferred
// call now and returns a thunk performing the call later.
func (in *Interp) prepareDefer(call *ast.CallExpr, env *Env) func() {
	if id, ok := unparen(call.Fun).(*ast.Ident); ok {
		if _, ok := in.info.Uses[id].(*types.Builtin); ok {
			// Arguments of deferred built-ins are evaluated late.
			return func() { in.callExpr(call, env) }
		}
	}
	if tv, ok := in.info.Types[call.Fun]; ok && tv.IsType {
		return func() {}
	}
	fn, recv, hasRecv, args := in.prepareCall(call, env)
	return func() { in.callWith(fn, recv, hasRecv, args) }
}
