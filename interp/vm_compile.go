package interp

import (
	"fmt"

	"github.com/xiaobaowan1988/fake-go/ast"
	"github.com/xiaobaowan1988/fake-go/token"
	"github.com/xiaobaowan1988/fake-go/types"
)

// The bytecode compiler turns the body of a top-level function or method
// into code for a stack machine (vm_run.go). Locals live in numbered slots
// instead of environments, operators on int values have dedicated opcodes,
// and control flow is jumps. Anything the compiler does not handle (closures,
// defer, go, select, labels, goto, type switches, taking the address of a
// non-aggregate local, ...) makes it give up on that function, which then
// simply keeps running in the tree-walking interpreter: both share the value
// model, natives and scheduler, so they interoperate call by call.

type opcode uint8

const (
	opConst    opcode = iota // x: Value
	opLoad                   // a: slot
	opStore                  // a: slot
	opStoreAgg               // a: slot, x: type (copy into the existing aggregate)
	opLoadG                  // x: *types.Var (package variable)
	opStoreG                 // x: *gstore
	opLoadF                  // x: *types.Func
	opPop
	opDup
	opJmp
	opJmpF
	opJmpT
	opJmpFKeep // jump if false, keeping the value (&&)
	opJmpTKeep // jump if true, keeping the value (||)
	opAddI
	opSubI
	opMulI
	opLtI
	opLeI
	opGtI
	opGeI
	opEqI
	opNeI
	opArith // x: *opInfo
	opShift // x: *opInfo (t = x type, t2 = count type)
	opCmp   // x: *opInfo
	opIsNil // a: 1 for ==, 0 for !=; x: type
	opNot
	opNeg    // x: type
	opCompl  // x: type
	opIndex  // x: container type
	opIndex2 // comma-ok map index; x: map type
	opSlice  // a: bit set of present bounds; x: container type
	opField  // x: *fieldInfo
	opDeref  // x: elem type
	opConvA  // x: *convInfo (assignment conversion)
	opConv   // x: *convInfo (explicit conversion)
	opCallStatic
	opCallMethod
	opCallValue
	opRet
	opMkLoc  // x: *locInfo
	opGetLoc // pops loc, pushes value
	opSetLoc // pops value and loc
	opUntuple
	opPack
	opMakeLit
	opAssert
	opZero
	opIterInit
	opIterNext
	opLen // a: 1 for cap; x: type
	opAppend
	opAppendSpread
	opCopy
	opDelete
	opMake
	opNew
	opPanic
)

type instr struct {
	op   opcode
	a, b int32
	x    any
}

type opInfo struct {
	op    token.Type
	t, t2 types.Type
}

type gstore struct {
	v *types.Var
	t types.Type
}

type fieldInfo struct {
	xt   types.Type
	path []int
}

type convInfo struct{ from, to types.Type }

type callInfo struct {
	fn   *types.Func
	val  Value
	xt   types.Type // method receiver static type
	path []int      // method embedding path
}

type locInfo struct {
	kind int // 0 index, 1 field, 2 deref
	xt   types.Type
	path []int
	elem types.Type
}

type litInfo struct {
	t     types.Type // literal type (never a pointer)
	ptr   bool
	pos   []int // element positions for arrays/slices, field indices for structs
	n     int
	isMap bool
}

type assertInfo struct{ src, t types.Type }

type makeInfo struct {
	t types.Type
}

type vmFunc struct {
	name     string
	code     []instr
	nlocals  int
	nparams  int // including the receiver
	resSlots []int
	resTypes []types.Type
}

type compileErr struct{ msg string }

type loopCtx struct {
	isSwitch bool
	breaks   []int
	conts    []int
}

type compiler struct {
	in    *Interp
	f     *vmFunc
	slots map[*types.Var]int
	sig   *types.Signature
	loops []*loopCtx
}

func (c *compiler) fail(format string, args ...any) {
	panic(compileErr{fmt.Sprintf(format, args...)})
}

func (c *compiler) emit(op opcode, a int, x any) int {
	c.f.code = append(c.f.code, instr{op: op, a: int32(a), x: x})
	return len(c.f.code) - 1
}

func (c *compiler) here() int { return len(c.f.code) }

func (c *compiler) patch(at, target int) { c.f.code[at].a = int32(target) }

func (c *compiler) newSlot() int {
	c.f.nlocals++
	return c.f.nlocals - 1
}

func (c *compiler) slotFor(v *types.Var) int {
	s := c.newSlot()
	c.slots[v] = s
	return s
}

// vmFor returns the compiled form of a closure, or nil if it must be
// interpreted.
func (in *Interp) vmFor(cl *Closure) *vmFunc {
	if cl.vmState != 0 {
		return cl.vm
	}
	cl.vmState = 2
	if in.NoVM || cl.env != in.root || cl.body == nil {
		return nil
	}
	f, err := in.compileFunc(cl)
	if err != nil {
		if in.TraceVM {
			fmt.Fprintf(in.Stderr, "vm: %s not compiled: %s\n", cl.name, err.msg)
		}
		return nil
	}
	cl.vm, cl.vmState = f, 1
	return f
}

func (in *Interp) compileFunc(cl *Closure) (f *vmFunc, cerr *compileErr) {
	c := &compiler{in: in, f: &vmFunc{name: cl.name}, slots: map[*types.Var]int{}, sig: cl.sig}
	defer func() {
		if r := recover(); r != nil {
			ce, ok := r.(compileErr)
			if !ok {
				panic(r)
			}
			f, cerr = nil, &ce
		}
	}()
	bind := func(n *ast.Ident) {
		if v, ok := in.info.Defs[n].(*types.Var); ok {
			c.slots[v] = c.f.nlocals
		}
		c.f.nlocals++
	}
	if cl.isMethod && cl.recv != nil {
		for _, fld := range cl.recv.List {
			if len(fld.Names) == 0 {
				c.f.nlocals++
			}
			for _, n := range fld.Names {
				bind(n)
			}
		}
	}
	for _, fld := range cl.ftype.Params.List {
		if len(fld.Names) == 0 {
			c.f.nlocals++
		}
		for _, n := range fld.Names {
			bind(n)
		}
	}
	c.f.nparams = c.f.nlocals
	if cl.ftype.Results != nil {
		for _, fld := range cl.ftype.Results.List {
			for _, n := range fld.Names {
				if v, ok := in.info.Defs[n].(*types.Var); ok {
					c.f.resSlots = append(c.f.resSlots, c.slotFor(v))
					c.f.resTypes = append(c.f.resTypes, v.Type())
				}
			}
		}
	}
	c.stmts(cl.body.List)
	c.emit(opRet, 0, nil)
	return c.f, nil
}

// ---------------------------------------------------------------------------
// Statements

func (c *compiler) stmts(list []ast.Stmt) {
	for _, s := range list {
		c.stmt(s)
	}
}

func (c *compiler) stmt(s ast.Stmt) {
	in := c.in
	switch s := s.(type) {
	case *ast.EmptyStmt:
	case *ast.ExprStmt:
		c.expr(s.X)
		if c.pushes(s.X) {
			c.emit(opPop, 0, nil)
		}
	case *ast.BlockStmt:
		c.stmts(s.List)
	case *ast.DeclStmt:
		c.declStmt(s.Decl)
	case *ast.AssignStmt:
		c.assign(s)
	case *ast.IncDecStmt:
		op := token.ADD
		if s.Tok == token.DEC {
			op = token.SUB
		}
		c.opAssign(s.X, op, nil, in.typeOf(s.X))
	case *ast.IfStmt:
		if s.Init != nil {
			c.stmt(s.Init)
		}
		c.expr(s.Cond)
		jf := c.emit(opJmpF, 0, nil)
		c.stmts(s.Body.List)
		if s.Else != nil {
			je := c.emit(opJmp, 0, nil)
			c.patch(jf, c.here())
			c.stmt(s.Else)
			c.patch(je, c.here())
		} else {
			c.patch(jf, c.here())
		}
	case *ast.ForStmt:
		if s.Init != nil {
			c.stmt(s.Init)
		}
		top := c.here()
		jf := -1
		if s.Cond != nil {
			c.expr(s.Cond)
			jf = c.emit(opJmpF, 0, nil)
		}
		lc := &loopCtx{}
		c.loops = append(c.loops, lc)
		c.stmts(s.Body.List)
		c.loops = c.loops[:len(c.loops)-1]
		contAt := c.here()
		if s.Post != nil {
			c.stmt(s.Post)
		}
		c.emit(opJmp, top, nil)
		end := c.here()
		if jf >= 0 {
			c.patch(jf, end)
		}
		for _, b := range lc.breaks {
			c.patch(b, end)
		}
		for _, k := range lc.conts {
			c.patch(k, contAt)
		}
	case *ast.RangeStmt:
		c.rangeStmt(s)
	case *ast.SwitchStmt:
		c.switchStmt(s)
	case *ast.ReturnStmt:
		c.returnStmt(s)
	case *ast.BranchStmt:
		if s.Label != nil {
			c.fail("labeled %s", s.Tok)
		}
		switch s.Tok {
		case token.BREAK:
			if len(c.loops) == 0 {
				c.fail("break outside loop")
			}
			lc := c.loops[len(c.loops)-1]
			lc.breaks = append(lc.breaks, c.emit(opJmp, 0, nil))
		case token.CONTINUE:
			for i := len(c.loops) - 1; i >= 0; i-- {
				if !c.loops[i].isSwitch {
					c.loops[i].conts = append(c.loops[i].conts, c.emit(opJmp, 0, nil))
					return
				}
			}
			c.fail("continue outside loop")
		default:
			c.fail("%s", s.Tok)
		}
	default:
		c.fail("statement %T", s)
	}
}

// pushes reports whether evaluating e leaves a value on the stack.
func (c *compiler) pushes(e ast.Expr) bool {
	e = unparen(e)
	if call, ok := e.(*ast.CallExpr); ok {
		if tv, ok := c.in.info.Types[call]; ok && tv.IsVoid {
			return false
		}
		if id, ok := unparen(call.Fun).(*ast.Ident); ok {
			if b, ok := c.in.info.Uses[id].(*types.Builtin); ok {
				switch b.ID {
				case types.BuiltinDelete, types.BuiltinPanic:
					return false
				}
			}
		}
	}
	return true
}

func (c *compiler) declStmt(d *ast.GenDecl) {
	if d.Tok != token.VAR {
		return
	}
	for _, sp := range d.Specs {
		vs := sp.(*ast.ValueSpec)
		vars := make([]*types.Var, len(vs.Names))
		for i, n := range vs.Names {
			vars[i], _ = c.in.info.Defs[n].(*types.Var)
		}
		if len(vs.Values) == 0 {
			for i, v := range vars {
				if v == nil || vs.Names[i].Name == "_" {
					continue
				}
				c.emit(opZero, 0, v.Type())
				c.emit(opStore, c.slotFor(v), nil)
			}
			continue
		}
		targets := make([]types.Type, len(vars))
		for i, v := range vars {
			if v != nil {
				targets[i] = v.Type()
			}
		}
		c.rhsList(vs.Values, len(vars), targets)
		for i := len(vars) - 1; i >= 0; i-- {
			if vars[i] == nil || vs.Names[i].Name == "_" {
				c.emit(opPop, 0, nil)
			} else {
				c.emit(opStore, c.slotFor(vars[i]), nil)
			}
		}
	}
}

// rhsList pushes n converted values: either one per expression or the
// results of one multi-valued expression.
func (c *compiler) rhsList(exprs []ast.Expr, n int, targets []types.Type) {
	if len(exprs) == n {
		for i, e := range exprs {
			c.exprAs(e, targets[i])
		}
		return
	}
	e := unparen(exprs[0])
	srcs := c.in.tupleTypes(e, n)
	switch x := e.(type) {
	case *ast.CallExpr:
		c.expr(x)
	case *ast.IndexExpr:
		mt, ok := under(c.in.typeOf(x.X)).(*types.Map)
		if !ok {
			c.fail("comma-ok index")
		}
		c.expr(x.X)
		c.exprAs(x.Index, mt.Key())
		c.emit(opIndex2, 0, c.in.typeOf(x.X))
		for i := 0; i < n; i++ {
			c.checkNoConv(srcs[i], targets[i])
		}
		return
	case *ast.TypeAssertExpr:
		c.expr(x.X)
		c.emit(opAssert, 1, &assertInfo{c.in.typeOf(x.X), c.in.typeOf(x.Type)})
		for i := 0; i < n; i++ {
			c.checkNoConv(srcs[i], targets[i])
		}
		return
	default:
		c.fail("multi-value %T", e)
	}
	c.emit(opUntuple, n, nil)
	for i := 0; i < n; i++ {
		c.checkNoConv(srcs[i], targets[i])
	}
}

func (c *compiler) checkNoConv(from, to types.Type) {
	if to != nil && c.needsConv(from, to) {
		c.fail("conversion of tuple element")
	}
}

func (c *compiler) needsConv(from, to types.Type) bool {
	if to == nil {
		return false
	}
	if types.IsInterface(to) {
		return !types.IsInterface(from)
	}
	return isAgg(to)
}

// exprAs compiles e converted for a location of type to.
func (c *compiler) exprAs(e ast.Expr, to types.Type) {
	if c.in.isNilIdent(e) {
		if to == nil {
			c.fail("nil to blank")
		}
		c.emit(opConst, 0, zeroValue(to))
		return
	}
	c.expr(e)
	from := c.in.typeOf(e)
	if c.needsConv(from, to) {
		c.emit(opConvA, 0, &convInfo{from, to})
	}
}

// ---- assignment

type lval struct {
	local  bool
	blank  bool
	slot   int
	global *types.Var
	t      types.Type
	expr   ast.Expr
}

// lvalue classifies the assignment target e. For targets with operands
// (index, field, deref) it emits code leaving a loc on the stack.
func (c *compiler) lvalue(e ast.Expr, define bool) lval {
	in := c.in
	e = unparen(e)
	switch e := e.(type) {
	case *ast.Ident:
		if e.Name == "_" {
			return lval{blank: true}
		}
		var v *types.Var
		if define {
			v, _ = in.info.Defs[e].(*types.Var)
		}
		fresh := v != nil
		if v == nil {
			v, _ = in.info.Uses[e].(*types.Var)
		}
		if v == nil {
			c.fail("assign to %s", e.Name)
		}
		if fresh {
			return lval{local: true, slot: c.slotFor(v), t: v.Type()}
		}
		if s, ok := c.slots[v]; ok {
			return lval{local: true, slot: s, t: v.Type()}
		}
		if _, ok := in.globals[v]; ok || v.Pkg() != nil && v.Pkg() != in.pkg {
			return lval{global: v, t: v.Type()}
		}
		if _, ok := in.globals[v]; !ok && v.Pkg() == in.pkg {
			return lval{global: v, t: v.Type()}
		}
		c.fail("unbound variable %s", e.Name)
	case *ast.IndexExpr:
		xt := in.typeOf(e.X)
		c.expr(e.X)
		if mt, ok := under(xt).(*types.Map); ok {
			c.exprAs(e.Index, mt.Key())
		} else {
			c.expr(e.Index)
		}
		c.emit(opMkLoc, 0, &locInfo{kind: 0, xt: xt})
		return lval{expr: e, t: in.typeOf(e)}
	case *ast.SelectorExpr:
		sel, ok := in.info.Selections[e]
		if !ok || sel.Kind != types.FieldVal {
			v, isVar := in.info.Uses[e.Sel].(*types.Var)
			if !isVar {
				c.fail("assign to selector")
			}
			return lval{global: v, t: v.Type()}
		}
		c.expr(e.X)
		c.emit(opMkLoc, 0, &locInfo{kind: 1, xt: in.typeOf(e.X), path: sel.Index})
		return lval{expr: e, t: in.typeOf(e)}
	case *ast.StarExpr:
		c.expr(e.X)
		elem := under(in.typeOf(e.X)).(*types.Pointer).Elem()
		c.emit(opMkLoc, 0, &locInfo{kind: 2, elem: elem})
		return lval{expr: e, t: elem}
	}
	c.fail("assign to %T", e)
	return lval{}
}

func (l lval) isLoc() bool { return !l.local && !l.blank && l.global == nil }

// storeTop stores the value on top of the stack into a non-loc target.
func (c *compiler) storeTop(l lval) {
	switch {
	case l.blank:
		c.emit(opPop, 0, nil)
	case l.local:
		if isAgg(l.t) {
			c.emit(opStoreAgg, l.slot, l.t)
		} else {
			c.emit(opStore, l.slot, nil)
		}
	default:
		c.emit(opStoreG, 0, &gstore{l.global, l.t})
	}
}

func (c *compiler) assign(s *ast.AssignStmt) {
	in := c.in
	switch s.Tok {
	case token.DEFINE, token.ASSIGN:
		define := s.Tok == token.DEFINE
		n := len(s.Lhs)
		if n == 1 && len(s.Rhs) == 1 {
			l := c.lvalue(s.Lhs[0], define)
			if define && !l.local && !l.blank { // redeclared variable: plain store
				_ = l
			}
			c.exprAs(s.Rhs[0], l.t)
			if l.isLoc() {
				c.emit(opSetLoc, 0, nil)
			} else {
				c.storeTop(l)
			}
			return
		}
		// General case: operands of the targets first, then all values,
		// then the stores left to right (via temporaries).
		lvals := make([]lval, n)
		locTmp := make([]int, n)
		for i, e := range s.Lhs {
			// A variable defined by := must not be visible to the
			// right-hand side, but slots are per object, so no clash.
			lvals[i] = c.lvalue(e, define)
			if lvals[i].isLoc() {
				locTmp[i] = c.newSlot()
				c.emit(opStore, locTmp[i], nil)
			}
		}
		targets := make([]types.Type, n)
		for i, l := range lvals {
			if !l.blank {
				targets[i] = l.t
			}
		}
		valTmp := make([]int, n)
		c.rhsList(s.Rhs, n, targets)
		for i := n - 1; i >= 0; i-- {
			valTmp[i] = c.newSlot()
			c.emit(opStore, valTmp[i], nil)
		}
		for i, l := range lvals {
			if l.isLoc() {
				c.emit(opLoad, locTmp[i], nil)
				c.emit(opLoad, valTmp[i], nil)
				c.emit(opSetLoc, 0, nil)
			} else {
				c.emit(opLoad, valTmp[i], nil)
				c.storeTop(l)
			}
		}
	default:
		c.opAssign(s.Lhs[0], opAssign[s.Tok], s.Rhs[0], in.typeOf(s.Lhs[0]))
	}
}

// opAssign compiles x op= y (y == nil means the constant 1, for ++/--).
func (c *compiler) opAssign(x ast.Expr, op token.Type, y ast.Expr, t types.Type) {
	in := c.in
	operand := func() {
		if y == nil {
			c.emit(opConst, 0, oneOf(t))
		} else {
			c.expr(y)
		}
	}
	combine := func() {
		if op == token.SHL || op == token.SHR {
			c.emit(opShift, 0, &opInfo{op: op, t: t, t2: in.typeOf(y)})
		} else if fast := fastArith(op, t); fast != opConst {
			c.emit(fast, 0, nil)
		} else {
			c.emit(opArith, 0, &opInfo{op: op, t: t})
		}
	}
	l := c.lvalue(x, false)
	if l.isLoc() {
		c.emit(opDup, 0, nil)
		c.emit(opGetLoc, 0, nil)
		operand()
		combine()
		c.emit(opSetLoc, 0, nil)
		return
	}
	switch {
	case l.local:
		c.emit(opLoad, l.slot, nil)
	case l.global != nil:
		c.emit(opLoadG, 0, l.global)
	default:
		c.fail("op-assign to blank")
	}
	operand()
	combine()
	c.storeTop(l)
}

func fastArith(op token.Type, t types.Type) opcode {
	b, ok := under(t).(*types.Basic)
	if !ok || (b.Kind() != types.Int && b.Kind() != types.Int64) {
		return opConst
	}
	switch op {
	case token.ADD:
		return opAddI
	case token.SUB:
		return opSubI
	case token.MUL:
		return opMulI
	}
	return opConst
}

func (c *compiler) returnStmt(s *ast.ReturnStmt) {
	n := c.sig.Results().Len()
	if len(s.Results) == 0 {
		for _, sl := range c.f.resSlots {
			c.emit(opLoad, sl, nil)
		}
		c.emit(opRet, len(c.f.resSlots), nil)
		return
	}
	targets := make([]types.Type, n)
	for i := range targets {
		targets[i] = c.sig.Results().At(i).Type()
	}
	c.rhsList(s.Results, n, targets)
	c.emit(opRet, n, nil)
}

func (c *compiler) rangeStmt(s *ast.RangeStmt) {
	in := c.in
	xt := in.typeOf(s.X)
	switch under(xt).(type) {
	case *types.Basic, *types.Slice, *types.Array, *types.Map:
	case *types.Pointer:
	default:
		c.fail("range over %s", typeString(xt))
	}
	c.expr(s.X)
	c.emit(opIterInit, boolInt(s.Value != nil), xt)
	itSlot := c.newSlot()
	c.emit(opStore, itSlot, nil)

	top := c.here()
	next := c.emit(opIterNext, 0, nil)
	c.f.code[next].b = int32(itSlot)
	// IterNext pushes key then value.
	define := s.Tok == token.DEFINE
	var vl, kl lval
	var hasV, hasK bool
	if s.Value != nil {
		vl = c.rangeTarget(s.Value, define)
		hasV = !vl.blank
	}
	if s.Key != nil {
		kl = c.rangeTarget(s.Key, define)
		hasK = !kl.blank
	}
	// value is on top
	if hasV {
		c.storeTop(vl)
	} else {
		c.emit(opPop, 0, nil)
	}
	if hasK {
		c.storeTop(kl)
	} else {
		c.emit(opPop, 0, nil)
	}
	lc := &loopCtx{}
	c.loops = append(c.loops, lc)
	c.stmts(s.Body.List)
	c.loops = c.loops[:len(c.loops)-1]
	c.emit(opJmp, top, nil)
	end := c.here()
	c.patch(next, end)
	for _, b := range lc.breaks {
		c.patch(b, end)
	}
	for _, k := range lc.conts {
		c.patch(k, top)
	}
}

func (c *compiler) rangeTarget(e ast.Expr, define bool) lval {
	l := c.lvalue(e, define)
	if l.isLoc() {
		c.fail("range target %s", ast.ExprString(e))
	}
	return l
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func (c *compiler) switchStmt(s *ast.SwitchStmt) {
	in := c.in
	if s.Init != nil {
		c.stmt(s.Init)
	}
	tagSlot := -1
	var tagT types.Type
	if s.Tag != nil {
		c.expr(s.Tag)
		tagSlot = c.newSlot()
		tagT = in.typeOf(s.Tag)
		c.emit(opStore, tagSlot, nil)
	}
	clauses := s.Body.List
	bodyJumps := make([][]int, len(clauses)) // jumps into each body
	def := -1
	for i, st := range clauses {
		cc := st.(*ast.CaseClause)
		if cc.List == nil {
			def = i
			continue
		}
		for _, e := range cc.List {
			if tagSlot < 0 {
				c.expr(e)
			} else {
				c.compileEq(func() { c.emit(opLoad, tagSlot, nil) }, tagT, e)
			}
			bodyJumps[i] = append(bodyJumps[i], c.emit(opJmpT, 0, nil))
		}
	}
	noMatch := c.emit(opJmp, 0, nil)
	lc := &loopCtx{isSwitch: true}
	c.loops = append(c.loops, lc)
	var ends []int
	for i, st := range clauses {
		cc := st.(*ast.CaseClause)
		for _, j := range bodyJumps[i] {
			c.patch(j, c.here())
		}
		if i == def {
			c.patch(noMatch, c.here())
		}
		for _, bs := range cc.Body {
			if br, ok := bs.(*ast.BranchStmt); ok && br.Tok == token.FALLTHROUGH {
				c.fail("fallthrough")
			}
		}
		c.stmts(cc.Body)
		ends = append(ends, c.emit(opJmp, 0, nil))
	}
	c.loops = c.loops[:len(c.loops)-1]
	end := c.here()
	if def < 0 {
		c.patch(noMatch, end)
	}
	for _, j := range ends {
		c.patch(j, end)
	}
	for _, b := range lc.breaks {
		c.patch(b, end)
	}
	for _, k := range lc.conts { // continue inside a switch belongs to the loop
		c.loops[len(c.loops)-1].conts = append(c.loops[len(c.loops)-1].conts, k)
	}
}

// compileEq emits x == y where x is produced by emitX (static type xt) and y
// is an expression, following the rules of comparison().
func (c *compiler) compileEq(emitX func(), xt types.Type, y ast.Expr) {
	in := c.in
	if in.isNilIdent(y) {
		emitX()
		c.emit(opIsNil, 1, xt)
		return
	}
	yt := in.typeOf(y)
	cmpT := xt
	xi, yi := types.IsInterface(xt), types.IsInterface(yt)
	emitX()
	if xi != yi && !xi {
		c.emit(opConvA, 0, &convInfo{xt, yt})
		cmpT = yt
	}
	c.expr(y)
	if xi != yi && xi {
		c.emit(opConvA, 0, &convInfo{yt, xt})
	}
	c.emit(opCmp, 0, &opInfo{op: token.EQL, t: cmpT})
}

// ---------------------------------------------------------------------------
// Expressions

func (c *compiler) expr(e ast.Expr) {
	in := c.in
	if tv, ok := in.info.Types[e]; ok && tv.Value != nil {
		c.emit(opConst, 0, in.constValue(e, tv))
		return
	}
	switch e := e.(type) {
	case *ast.ParenExpr:
		c.expr(e.X)
	case *ast.Ident:
		switch o := in.info.Uses[e].(type) {
		case *types.Var:
			if s, ok := c.slots[o]; ok {
				c.emit(opLoad, s, nil)
			} else if _, isG := in.globals[o]; isG || o.Pkg() == in.pkg || o.Pkg() != nil {
				c.emit(opLoadG, 0, o)
			} else {
				c.fail("unbound %s", e.Name)
			}
		case *types.Func:
			c.emit(opLoadF, 0, o)
		case *types.Nil:
			var v Value
			if tv, ok := in.info.Types[e]; ok {
				if b, ok := tv.Type.(*types.Basic); !ok || b.Kind() != types.UntypedNil {
					v = zeroValue(tv.Type)
				}
			}
			c.emit(opConst, 0, v)
		default:
			c.fail("identifier %s", e.Name)
		}
	case *ast.SelectorExpr:
		c.selector(e)
	case *ast.BinaryExpr:
		c.binary(e)
	case *ast.UnaryExpr:
		c.unary(e)
	case *ast.StarExpr:
		c.expr(e.X)
		c.emit(opDeref, 0, under(in.typeOf(e.X)).(*types.Pointer).Elem())
	case *ast.IndexExpr:
		xt := in.typeOf(e.X)
		c.expr(e.X)
		if mt, ok := under(xt).(*types.Map); ok {
			c.exprAs(e.Index, mt.Key())
		} else {
			c.expr(e.Index)
		}
		c.emit(opIndex, 0, xt)
	case *ast.SliceExpr:
		c.expr(e.X)
		flags := 0
		for i, b := range []ast.Expr{e.Low, e.High, e.Max} {
			if b != nil {
				c.expr(b)
				flags |= 1 << i
			}
		}
		c.emit(opSlice, flags, in.typeOf(e.X))
	case *ast.TypeAssertExpr:
		c.expr(e.X)
		c.emit(opAssert, 0, &assertInfo{in.typeOf(e.X), in.typeOf(e.Type)})
	case *ast.CompositeLit:
		c.compositeLit(e)
	case *ast.CallExpr:
		c.call(e)
	default:
		c.fail("expression %T", e)
	}
}

func (c *compiler) selector(e *ast.SelectorExpr) {
	in := c.in
	if sel, ok := in.info.Selections[e]; ok {
		if sel.Kind != types.FieldVal {
			c.fail("method value")
		}
		c.expr(e.X)
		c.emit(opField, 0, &fieldInfo{in.typeOf(e.X), sel.Index})
		return
	}
	switch o := in.info.Uses[e.Sel].(type) {
	case *types.Var:
		c.emit(opLoadG, 0, o)
	case *types.Func:
		c.emit(opLoadF, 0, o)
	default:
		c.fail("selector %s", ast.ExprString(e))
	}
}

func (c *compiler) unary(e *ast.UnaryExpr) {
	in := c.in
	switch e.Op {
	case token.AND:
		x := unparen(e.X)
		switch x := x.(type) {
		case *ast.CompositeLit:
			c.compositeLit(x)
			if !isAgg(in.typeOf(x)) {
				c.fail("address of non-aggregate literal")
			}
			return
		case *ast.Ident, *ast.SelectorExpr, *ast.IndexExpr:
			if isAgg(in.typeOf(x)) {
				c.expr(x) // an aggregate is its own address
				return
			}
		}
		c.fail("address-of %s", ast.ExprString(e.X))
	case token.ARROW:
		c.fail("receive")
	}
	c.expr(e.X)
	t := in.typeOf(e)
	switch e.Op {
	case token.NOT:
		c.emit(opNot, 0, nil)
	case token.ADD:
	case token.SUB:
		c.emit(opNeg, 0, t)
	case token.XOR:
		c.emit(opCompl, 0, t)
	default:
		c.fail("unary %s", e.Op)
	}
}

func (c *compiler) binary(e *ast.BinaryExpr) {
	in := c.in
	switch e.Op {
	case token.LAND, token.LOR:
		c.expr(e.X)
		j := opJmpFKeep
		if e.Op == token.LOR {
			j = opJmpTKeep
		}
		jmp := c.emit(j, 0, nil)
		c.emit(opPop, 0, nil)
		c.expr(e.Y)
		c.patch(jmp, c.here())
		return
	case token.EQL, token.NEQ, token.LSS, token.LEQ, token.GTR, token.GEQ:
		c.comparison(e)
		return
	case token.SHL, token.SHR:
		c.expr(e.X)
		c.expr(e.Y)
		c.emit(opShift, 0, &opInfo{op: e.Op, t: in.typeOf(e.X), t2: in.typeOf(e.Y)})
		return
	}
	c.expr(e.X)
	c.expr(e.Y)
	t := in.typeOf(e)
	if fast := fastArith(e.Op, t); fast != opConst {
		c.emit(fast, 0, nil)
	} else {
		c.emit(opArith, 0, &opInfo{op: e.Op, t: t})
	}
}

func (c *compiler) comparison(e *ast.BinaryExpr) {
	in := c.in
	xnil, ynil := in.isNilIdent(e.X), in.isNilIdent(e.Y)
	if xnil || ynil {
		other := e.X
		if xnil {
			other = e.Y
		}
		c.expr(other)
		c.emit(opIsNil, boolInt(e.Op == token.EQL), in.typeOf(other))
		return
	}
	xt, yt := in.typeOf(e.X), in.typeOf(e.Y)
	if e.Op != token.EQL && e.Op != token.NEQ || types.IsInterface(xt) == types.IsInterface(yt) {
		c.expr(e.X)
		c.expr(e.Y)
		if b, ok := under(xt).(*types.Basic); ok && b.Info()&types.IsInteger != 0 && b.Info()&types.IsUnsigned == 0 {
			switch e.Op {
			case token.LSS:
				c.emit(opLtI, 0, nil)
			case token.LEQ:
				c.emit(opLeI, 0, nil)
			case token.GTR:
				c.emit(opGtI, 0, nil)
			case token.GEQ:
				c.emit(opGeI, 0, nil)
			case token.EQL:
				c.emit(opEqI, 0, nil)
			case token.NEQ:
				c.emit(opNeI, 0, nil)
			}
			return
		}
		c.emit(opCmp, 0, &opInfo{op: e.Op, t: xt})
		return
	}
	// mixed interface / concrete equality
	cmpT := xt
	c.expr(e.X)
	if !types.IsInterface(xt) {
		c.emit(opConvA, 0, &convInfo{xt, yt})
		cmpT = yt
	}
	c.expr(e.Y)
	if types.IsInterface(xt) {
		c.emit(opConvA, 0, &convInfo{yt, xt})
	}
	c.emit(opCmp, 0, &opInfo{op: e.Op, t: cmpT})
}

func (c *compiler) compositeLit(e *ast.CompositeLit) {
	in := c.in
	t := in.typeOf(e)
	info := &litInfo{}
	if p, ok := under(t).(*types.Pointer); ok {
		t, info.ptr = p.Elem(), true
	}
	info.t = t
	count := 0
	switch u := under(t).(type) {
	case *types.Struct:
		for i, el := range e.Elts {
			idx, val := i, el
			if kv, ok := el.(*ast.KeyValueExpr); ok {
				name := kv.Key.(*ast.Ident).Name
				for j := 0; j < u.NumFields(); j++ {
					if u.Field(j).Name() == name {
						idx = j
					}
				}
				val = kv.Value
			}
			c.exprAs(val, u.Field(idx).Type())
			info.pos = append(info.pos, idx)
			count++
		}
	case *types.Array, *types.Slice:
		var et types.Type
		if a, ok := u.(*types.Array); ok {
			et = a.Elem()
		} else {
			et = u.(*types.Slice).Elem()
		}
		next := 0
		for _, el := range e.Elts {
			val := el
			if kv, ok := el.(*ast.KeyValueExpr); ok {
				tv, ok := in.info.Types[kv.Key]
				if !ok || tv.Value == nil {
					c.fail("non-constant literal index")
				}
				next = int(toInt(in.constValue(kv.Key, tv)))
				val = kv.Value
			}
			c.exprAs(val, et)
			info.pos = append(info.pos, next)
			next++
			count++
		}
	case *types.Map:
		info.isMap = true
		for _, el := range e.Elts {
			kv := el.(*ast.KeyValueExpr)
			c.exprAs(kv.Key, u.Key())
			c.exprAs(kv.Value, u.Elem())
			count += 2
		}
	default:
		c.fail("composite literal of %s", typeString(t))
	}
	info.n = count
	c.emit(opMakeLit, count, info)
	if info.ptr && !isAgg(t) {
		c.fail("pointer to non-aggregate literal")
	}
}

// ---- calls

func (c *compiler) call(e *ast.CallExpr) {
	in := c.in
	if tv, ok := in.info.Types[e.Fun]; ok && tv.IsType {
		arg := e.Args[0]
		if in.isNilIdent(arg) {
			c.emit(opConst, 0, zeroValue(tv.Type))
			return
		}
		c.expr(arg)
		c.emit(opConv, 0, &convInfo{in.typeOf(arg), tv.Type})
		return
	}
	fun := unparen(e.Fun)
	if id, ok := fun.(*ast.Ident); ok {
		if b, ok := in.info.Uses[id].(*types.Builtin); ok {
			c.builtin(b.ID, e)
			return
		}
	}
	sig := under(in.typeOf(e.Fun)).(*types.Signature)
	nres := sig.Results().Len()
	// Callee.
	if se, ok := fun.(*ast.SelectorExpr); ok {
		if sel, ok := in.info.Selections[se]; ok && sel.Kind == types.MethodVal {
			xt := in.typeOf(se.X)
			fn := sel.Obj.(*types.Func)
			if fn.PtrRecv && len(sel.Index) == 0 && !types.IsInterface(xt) {
				if _, isPtr := under(xt).(*types.Pointer); !isPtr && !isAgg(xt) {
					c.fail("pointer method on addressable non-aggregate")
				}
			}
			c.expr(se.X)
			argc := c.args(e, sig)
			at := c.emit(opCallMethod, argc, &callInfo{fn: fn, xt: xt, path: sel.Index})
			c.f.code[at].b = int32(nres)
			return
		}
		if fn, ok := in.info.Uses[se.Sel].(*types.Func); ok && in.info.Selections[se] == nil {
			argc := c.args(e, sig)
			at := c.emit(opCallStatic, argc, &callInfo{fn: fn})
			c.f.code[at].b = int32(nres)
			return
		}
	}
	if id, ok := fun.(*ast.Ident); ok {
		if fn, ok := in.info.Uses[id].(*types.Func); ok {
			argc := c.args(e, sig)
			at := c.emit(opCallStatic, argc, &callInfo{fn: fn})
			c.f.code[at].b = int32(nres)
			return
		}
	}
	c.expr(fun)
	argc := c.args(e, sig)
	at := c.emit(opCallValue, argc, nil)
	c.f.code[at].b = int32(nres)
}

// args compiles the arguments (converted, variadic ones packed) and returns
// their count on the stack.
func (c *compiler) args(call *ast.CallExpr, sig *types.Signature) int {
	params := sig.Params()
	n := params.Len()
	if len(call.Args) == 1 {
		if tup, ok := c.in.info.Types[call.Args[0]].Type.(*types.Tuple); ok && tup.Len() > 1 {
			return c.spreadArgs(call, sig, tup)
		}
	}
	fixed := n
	if sig.Variadic() {
		fixed = n - 1
	}
	for i := 0; i < fixed; i++ {
		c.exprAs(call.Args[i], params.At(i).Type())
	}
	if !sig.Variadic() {
		return n
	}
	last := params.At(n - 1).Type()
	if call.Ellipsis {
		c.exprAs(call.Args[n-1], last)
		return n
	}
	et := last.(*types.Slice).Elem()
	extra := call.Args[fixed:]
	for _, a := range extra {
		c.exprAs(a, et)
	}
	c.emit(opPack, len(extra), nil)
	return n
}

func (c *compiler) builtin(id types.BuiltinID, call *ast.CallExpr) {
	in := c.in
	args := call.Args
	switch id {
	case types.BuiltinLen, types.BuiltinCap:
		c.expr(args[0])
		c.emit(opLen, boolInt(id == types.BuiltinCap), in.typeOf(args[0]))
	case types.BuiltinAppend:
		st := in.typeOf(call)
		et := under(st).(*types.Slice).Elem()
		c.exprAs(args[0], st)
		if call.Ellipsis {
			c.expr(args[1])
			c.emit(opAppendSpread, 0, et)
			return
		}
		for _, a := range args[1:] {
			c.exprAs(a, et)
		}
		c.emit(opAppend, len(args)-1, et)
	case types.BuiltinCopy:
		c.expr(args[0])
		c.expr(args[1])
		c.emit(opCopy, 0, under(in.typeOf(args[0])).(*types.Slice).Elem())
	case types.BuiltinDelete:
		mt := under(in.typeOf(args[0])).(*types.Map)
		c.expr(args[0])
		c.exprAs(args[1], mt.Key())
		c.emit(opDelete, 0, nil)
	case types.BuiltinMake:
		t := in.typeOf(args[0])
		if _, ok := under(t).(*types.Chan); ok {
			c.fail("make chan")
		}
		for _, a := range args[1:] {
			c.expr(a)
		}
		c.emit(opMake, len(args)-1, &makeInfo{t})
	case types.BuiltinNew:
		c.emit(opNew, 0, in.typeOf(args[0]))
	case types.BuiltinPanic:
		c.exprAs(args[0], types.NewInterface(nil, nil))
		c.emit(opPanic, 0, nil)
	default:
		c.fail("builtin %s", id)
	}
}

// spreadArgs compiles f(g()) where g returns several values.
func (c *compiler) spreadArgs(call *ast.CallExpr, sig *types.Signature, tup *types.Tuple) int {
	params := sig.Params()
	n := params.Len()
	c.expr(call.Args[0])
	k := tup.Len()
	c.emit(opUntuple, k, nil)
	tmp := make([]int, k)
	for i := k - 1; i >= 0; i-- {
		tmp[i] = c.newSlot()
		c.emit(opStore, tmp[i], nil)
	}
	target := func(i int) types.Type {
		if sig.Variadic() && i >= n-1 {
			return params.At(n - 1).Type().(*types.Slice).Elem()
		}
		return params.At(i).Type()
	}
	fixed := n
	if sig.Variadic() {
		fixed = n - 1
	}
	push := func(i int) {
		c.emit(opLoad, tmp[i], nil)
		if from := tup.At(i).Type(); c.needsConv(from, target(i)) {
			c.emit(opConvA, 0, &convInfo{from, target(i)})
		}
	}
	for i := 0; i < fixed; i++ {
		push(i)
	}
	if sig.Variadic() {
		for i := fixed; i < k; i++ {
			push(i)
		}
		c.emit(opPack, k-fixed, nil)
	}
	return n
}
