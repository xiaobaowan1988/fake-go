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
	opConst        opcode = iota // x: Value
	opLoad                       // a: slot
	opStore                      // a: slot
	opStoreAgg                   // a: slot, x: type (copy into the existing aggregate)
	opLoadBox                    // a: slot holding a *Cell
	opStoreBox                   // a: slot, x: type or nil (aggregate: copy into)
	opNewBox                     // a: slot; pops the value into a fresh *Cell
	opBox                        // a: slot; wraps the slot's current value in a *Cell
	opRebox                      // a: slot, x: type; replaces the cell by a copy (per-iteration loop variables)
	opLoadCell                   // a: slot; pushes the *Cell itself (the variable's address)
	opLoadFree                   // a: index into the closure's captured cells
	opStoreFree                  // a: index, x: type or nil
	opLoadCellFree               // a: index
	opLoadG                      // x: *types.Var (package variable)
	opStoreG                     // x: *gstore
	opAddrG                      // x: *types.Var
	opLoadF                      // x: *types.Func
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
	opRet    // a: number of results on the stack, -1: collect the named results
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
	opRecover
	opClose
	opSend
	opRecv // a: 1 for comma-ok
	opSelect
	opMatch // x: type; pops an interface, pushes whether its dynamic type matches
	opUnbox // x: type
	opAddrLoc
	opPrint     // a: argc; x: *printInfo
	opMkClosure // x: *closureInfo
	opMethodVal // x: *callInfo
	opDefer     // a: argc; x: *deferInfo (also `go`)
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

type capSrc struct {
	free bool // taken from the enclosing function's captured cells (else from its slot)
	idx  int
}

type closureInfo struct {
	fn   *vmFunc
	caps []capSrc
	sig  *types.Signature
}

type deferInfo struct {
	kind int // 0 function value, 1 static function, 2 method, 3 close(ch)
	ci   *callInfo
	isGo bool
}

type printInfo struct {
	ln bool
	ts []types.Type
}

type selInfo struct {
	sends []bool
	def   bool
}

type vmFunc struct {
	name       string
	code       []instr
	nlocals    int
	hasDefer   bool
	named      bool // has named results
	resSlots   []int
	resBoxed   []bool
	resTypes   []types.Type // of the named results
	allResults []types.Type
}

type compileErr struct{ msg string }

type loopCtx struct {
	label    string
	isSwitch bool
	breaks   []int
	conts    []int
}

type refKind int

const (
	refSlot refKind = iota
	refBox
	refFree
	refGlobal
)

type compiler struct {
	in      *Interp
	f       *vmFunc
	slots   map[*types.Var]int
	locals  map[*types.Var]bool // every local variable of the top-level function
	boxed   map[*types.Var]bool // locals living in cells (shared with nested compilers)
	sig     *types.Signature
	loops   []*loopCtx
	parent  *compiler
	free    []capSrc
	freeIdx map[*types.Var]int
	label   string           // label waiting for the next loop or switch
	falls   []int            // pending fallthrough jumps
	labelAt map[string]int   // code address of each label seen so far
	gotos   map[string][]int // forward gotos waiting for their label
	resVars []*types.Var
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

func (c *compiler) takeLabel() string {
	l := c.label
	c.label = ""
	return l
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

// analyze finds the local variables of a function and those that must live in
// heap cells: variables used inside a function literal but declared outside
// it, and variables whose address is taken (aggregates are their own address).
func (in *Interp) analyze(nodes ...ast.Node) (locals, boxed map[*types.Var]bool) {
	locals, boxed = map[*types.Var]bool{}, map[*types.Var]bool{}
	defs := func(n ast.Node, into map[*types.Var]bool) {
		ast.Inspect(n, func(m ast.Node) bool {
			switch m := m.(type) {
			case *ast.Ident:
				if v, ok := in.info.Defs[m].(*types.Var); ok {
					into[v] = true
				}
			case *ast.CaseClause:
				if v, ok := in.info.Implicits[m].(*types.Var); ok {
					into[v] = true
				}
			}
			return true
		})
	}
	for _, n := range nodes {
		if n != nil {
			defs(n, locals)
		}
	}
	for _, n := range nodes {
		if n == nil {
			continue
		}
		ast.Inspect(n, func(m ast.Node) bool {
			switch m := m.(type) {
			case *ast.FuncLit:
				inner := map[*types.Var]bool{}
				defs(m, inner)
				ast.Inspect(m.Body, func(k ast.Node) bool {
					if id, ok := k.(*ast.Ident); ok {
						if v, ok := in.info.Uses[id].(*types.Var); ok && locals[v] && !inner[v] {
							boxed[v] = true
						}
					}
					return true
				})
			case *ast.UnaryExpr:
				if m.Op == token.AND {
					if id, ok := unparen(m.X).(*ast.Ident); ok {
						if v, ok := in.info.Uses[id].(*types.Var); ok && locals[v] && !isAgg(v.Type()) {
							boxed[v] = true
						}
					}
				}
			}
			return true
		})
	}
	return
}

func (in *Interp) compileFunc(cl *Closure) (f *vmFunc, cerr *compileErr) {
	var recvN ast.Node
	if cl.recv != nil {
		recvN = cl.recv
	}
	locals, boxed := in.analyze(recvN, cl.ftype, cl.body)
	c := &compiler{in: in, f: &vmFunc{name: cl.name}, slots: map[*types.Var]int{}, sig: cl.sig,
		locals: locals, boxed: boxed, freeIdx: map[*types.Var]int{}}
	defer func() {
		if r := recover(); r != nil {
			ce, ok := r.(compileErr)
			if !ok {
				panic(r)
			}
			f, cerr = nil, &ce
		}
	}()
	var rl *ast.FieldList
	if cl.isMethod {
		rl = cl.recv
	}
	c.compileBody(cl.ftype, rl, cl.body)
	return c.f, nil
}

// compileBody binds parameters and results, then compiles the statements.
func (c *compiler) compileBody(ftype *ast.FuncType, recv *ast.FieldList, body *ast.BlockStmt) {
	in := c.in
	var boxedSlots []int
	bind := func(n *ast.Ident) {
		if v, ok := in.info.Defs[n].(*types.Var); ok {
			c.slots[v] = c.f.nlocals
			if c.boxed[v] {
				boxedSlots = append(boxedSlots, c.f.nlocals)
			}
		}
		c.f.nlocals++
	}
	fields := func(l *ast.FieldList) {
		if l == nil {
			return
		}
		for _, fld := range l.List {
			if len(fld.Names) == 0 {
				c.f.nlocals++
			}
			for _, n := range fld.Names {
				bind(n)
			}
		}
	}
	fields(recv)
	fields(ftype.Params)
	for i := 0; i < c.sig.Results().Len(); i++ {
		c.f.allResults = append(c.f.allResults, c.sig.Results().At(i).Type())
	}
	if ftype.Results != nil {
		for _, fld := range ftype.Results.List {
			for _, n := range fld.Names {
				if v, ok := in.info.Defs[n].(*types.Var); ok {
					s := c.newSlot()
					c.slots[v] = s
					c.f.resSlots = append(c.f.resSlots, s)
					c.f.resBoxed = append(c.f.resBoxed, c.boxed[v])
					c.f.resTypes = append(c.f.resTypes, v.Type())
					c.resVars = append(c.resVars, v)
					if c.boxed[v] {
						boxedSlots = append(boxedSlots, s)
					}
				}
			}
		}
	}
	c.f.named = len(c.f.resSlots) > 0
	ast.Inspect(body, func(n ast.Node) bool {
		switch n.(type) {
		case *ast.FuncLit:
			return false
		case *ast.DeferStmt:
			c.f.hasDefer = true
		}
		return true
	})
	for _, s := range boxedSlots {
		c.emit(opBox, s, nil)
	}
	c.stmts(body.List)
	if len(c.gotos) > 0 {
		c.fail("goto target not found")
	}
	if c.f.hasDefer && c.f.named {
		c.emit(opRet, -1, nil)
	} else {
		c.emit(opRet, 0, nil)
	}
}

// ref resolves how variable v is reached from the code being compiled.
func (c *compiler) ref(v *types.Var) (refKind, int) {
	if s, ok := c.slots[v]; ok {
		if c.boxed[v] {
			return refBox, s
		}
		return refSlot, s
	}
	if i, ok := c.freeIdx[v]; ok {
		return refFree, i
	}
	if !c.locals[v] {
		return refGlobal, 0
	}
	if c.parent == nil {
		c.fail("unbound variable %s", v.Name())
	}
	pk, pi := c.parent.ref(v)
	if pk == refSlot {
		c.fail("captured variable %s is not boxed", v.Name())
	}
	idx := len(c.free)
	c.free = append(c.free, capSrc{free: pk == refFree, idx: pi})
	c.freeIdx[v] = idx
	return refFree, idx
}

// defineVar allocates a slot for a variable declared by the code and stores
// the initial value on top of the stack into it.
func (c *compiler) defineVar(v *types.Var) {
	s := c.newSlot()
	c.slots[v] = s
	if c.boxed[v] {
		c.emit(opNewBox, s, nil)
	} else {
		c.emit(opStore, s, nil)
	}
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
		c.forStmt(s)
	case *ast.RangeStmt:
		c.rangeStmt(s)
	case *ast.SwitchStmt:
		c.switchStmt(s)
	case *ast.TypeSwitchStmt:
		c.typeSwitchStmt(s)
	case *ast.SelectStmt:
		c.selectStmt(s)
	case *ast.LabeledStmt:
		if c.labelAt == nil {
			c.labelAt = map[string]int{}
		}
		c.labelAt[s.Label.Name] = c.here()
		for _, j := range c.gotos[s.Label.Name] {
			c.patch(j, c.here())
		}
		delete(c.gotos, s.Label.Name)
		switch s.Stmt.(type) {
		case *ast.ForStmt, *ast.RangeStmt, *ast.SwitchStmt, *ast.TypeSwitchStmt, *ast.SelectStmt:
			c.label = s.Label.Name
		}
		c.stmt(s.Stmt)
		c.label = ""
	case *ast.ReturnStmt:
		c.returnStmt(s)
	case *ast.BranchStmt:
		c.branch(s)
	case *ast.DeferStmt:
		c.deferCall(s.Call, false)
	case *ast.GoStmt:
		c.deferCall(s.Call, true)
	case *ast.SendStmt:
		ct := under(in.typeOf(s.Chan)).(*types.Chan)
		c.expr(s.Chan)
		c.exprAs(s.Value, ct.Elem())
		c.emit(opSend, 0, nil)
	default:
		c.fail("statement %T", s)
	}
}

func (c *compiler) branch(s *ast.BranchStmt) {
	switch s.Tok {
	case token.BREAK:
		for i := len(c.loops) - 1; i >= 0; i-- {
			lc := c.loops[i]
			if s.Label == nil || lc.label == s.Label.Name {
				lc.breaks = append(lc.breaks, c.emit(opJmp, 0, nil))
				return
			}
		}
		c.fail("break target not found")
	case token.CONTINUE:
		for i := len(c.loops) - 1; i >= 0; i-- {
			lc := c.loops[i]
			if lc.isSwitch {
				continue
			}
			if s.Label == nil || lc.label == s.Label.Name {
				lc.conts = append(lc.conts, c.emit(opJmp, 0, nil))
				return
			}
		}
		c.fail("continue target not found")
	case token.FALLTHROUGH:
		c.falls = append(c.falls, c.emit(opJmp, 0, nil))
	case token.GOTO:
		// Statements leave the operand stack empty and all loop/switch state
		// lives in local slots, so a goto is a plain jump.
		if at, ok := c.labelAt[s.Label.Name]; ok {
			c.emit(opJmp, at, nil)
			return
		}
		if c.gotos == nil {
			c.gotos = map[string][]int{}
		}
		c.gotos[s.Label.Name] = append(c.gotos[s.Label.Name], c.emit(opJmp, 0, nil))
	default:
		c.fail("%s", s.Tok)
	}
}

func (c *compiler) forStmt(s *ast.ForStmt) {
	lc := &loopCtx{label: c.takeLabel()}
	var loopVars []*types.Var
	if s.Init != nil {
		c.stmt(s.Init)
		if as, ok := s.Init.(*ast.AssignStmt); ok && as.Tok == token.DEFINE {
			for _, l := range as.Lhs {
				if id, ok := l.(*ast.Ident); ok {
					if v, ok := c.in.info.Defs[id].(*types.Var); ok && c.boxed[v] {
						loopVars = append(loopVars, v)
					}
				}
			}
		}
	}
	top := c.here()
	jf := -1
	if s.Cond != nil {
		c.expr(s.Cond)
		jf = c.emit(opJmpF, 0, nil)
	}
	c.loops = append(c.loops, lc)
	c.stmts(s.Body.List)
	c.loops = c.loops[:len(c.loops)-1]
	contAt := c.here()
	for _, v := range loopVars { // every iteration gets its own copy of the variable
		c.emit(opRebox, c.slots[v], v.Type())
	}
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
				case types.BuiltinDelete, types.BuiltinPanic, types.BuiltinClose, types.BuiltinPrint, types.BuiltinPrintln:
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
				c.defineVar(v)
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
				c.defineVar(vars[i])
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
		c.emit(opUntuple, n, nil)
	case *ast.IndexExpr:
		mt, ok := under(c.in.typeOf(x.X)).(*types.Map)
		if !ok {
			c.fail("comma-ok index")
		}
		c.expr(x.X)
		c.exprAs(x.Index, mt.Key())
		c.emit(opIndex2, 0, c.in.typeOf(x.X))
	case *ast.TypeAssertExpr:
		c.expr(x.X)
		c.emit(opAssert, 1, &assertInfo{c.in.typeOf(x.X), c.in.typeOf(x.Type)})
	case *ast.UnaryExpr:
		if x.Op != token.ARROW {
			c.fail("multi-value %s", x.Op)
		}
		c.expr(x.X)
		c.emit(opRecv, 1, nil)
	default:
		c.fail("multi-value %T", e)
	}
	need := false
	for i := 0; i < n; i++ {
		need = need || targets[i] != nil && c.needsConv(srcs[i], targets[i])
	}
	if !need {
		return
	}
	tmp := make([]int, n)
	for i := n - 1; i >= 0; i-- {
		tmp[i] = c.newSlot()
		c.emit(opStore, tmp[i], nil)
	}
	for i := 0; i < n; i++ {
		c.emit(opLoad, tmp[i], nil)
		if targets[i] != nil && c.needsConv(srcs[i], targets[i]) {
			c.emit(opConvA, 0, &convInfo{srcs[i], targets[i]})
		}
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

type lvKind int

const (
	lvBlank lvKind = iota
	lvSlot
	lvBox
	lvFree
	lvGlobal
	lvLoc // a loc value was pushed
)

type lval struct {
	kind   lvKind
	slot   int
	global *types.Var
	t      types.Type
	fresh  bool // a new variable (defined by :=)
}

// lvalue classifies the assignment target e. For targets with operands
// (index, field, deref) it emits code leaving a loc on the stack; a variable
// defined by := gets its slot allocated here.
func (c *compiler) lvalue(e ast.Expr, define bool) lval {
	in := c.in
	e = unparen(e)
	switch e := e.(type) {
	case *ast.Ident:
		if e.Name == "_" {
			return lval{kind: lvBlank}
		}
		if define {
			if v, ok := in.info.Defs[e].(*types.Var); ok {
				s := c.newSlot()
				c.slots[v] = s
				if c.boxed[v] {
					return lval{kind: lvBox, slot: s, t: v.Type(), fresh: true}
				}
				return lval{kind: lvSlot, slot: s, t: v.Type(), fresh: true}
			}
		}
		v, _ := in.info.Uses[e].(*types.Var)
		if v == nil {
			c.fail("assign to %s", e.Name)
		}
		return c.varLval(v)
	case *ast.IndexExpr:
		xt := in.typeOf(e.X)
		c.expr(e.X)
		if mt, ok := under(xt).(*types.Map); ok {
			c.exprAs(e.Index, mt.Key())
		} else {
			c.expr(e.Index)
		}
		c.emit(opMkLoc, 0, &locInfo{kind: 0, xt: xt})
		return lval{kind: lvLoc, t: in.typeOf(e)}
	case *ast.SelectorExpr:
		sel, ok := in.info.Selections[e]
		if !ok || sel.Kind != types.FieldVal {
			v, isVar := in.info.Uses[e.Sel].(*types.Var)
			if !isVar {
				c.fail("assign to selector")
			}
			return lval{kind: lvGlobal, global: v, t: v.Type()}
		}
		c.expr(e.X)
		c.emit(opMkLoc, 0, &locInfo{kind: 1, xt: in.typeOf(e.X), path: sel.Index})
		return lval{kind: lvLoc, t: in.typeOf(e)}
	case *ast.StarExpr:
		c.expr(e.X)
		elem := under(in.typeOf(e.X)).(*types.Pointer).Elem()
		c.emit(opMkLoc, 0, &locInfo{kind: 2, elem: elem})
		return lval{kind: lvLoc, t: elem}
	}
	c.fail("assign to %T", e)
	return lval{}
}

func (c *compiler) varLval(v *types.Var) lval {
	k, i := c.ref(v)
	switch k {
	case refSlot:
		return lval{kind: lvSlot, slot: i, t: v.Type()}
	case refBox:
		return lval{kind: lvBox, slot: i, t: v.Type()}
	case refFree:
		return lval{kind: lvFree, slot: i, t: v.Type()}
	}
	return lval{kind: lvGlobal, global: v, t: v.Type()}
}

func (l lval) isLoc() bool { return l.kind == lvLoc }

func aggType(l lval) any {
	if isAgg(l.t) {
		return l.t
	}
	return nil
}

// storeTop stores the value on top of the stack into a non-loc target.
func (c *compiler) storeTop(l lval) {
	switch l.kind {
	case lvBlank:
		c.emit(opPop, 0, nil)
	case lvSlot:
		if isAgg(l.t) && !l.fresh { // a new variable gets a new object
			c.emit(opStoreAgg, l.slot, l.t)
		} else {
			c.emit(opStore, l.slot, nil)
		}
	case lvBox:
		if l.fresh {
			c.emit(opNewBox, l.slot, nil)
		} else {
			c.emit(opStoreBox, l.slot, aggType(l))
		}
	case lvFree:
		c.emit(opStoreFree, l.slot, aggType(l))
	default:
		c.emit(opStoreG, 0, &gstore{l.global, l.t})
	}
}

func (c *compiler) loadLval(l lval) {
	switch l.kind {
	case lvSlot:
		c.emit(opLoad, l.slot, nil)
	case lvBox:
		c.emit(opLoadBox, l.slot, nil)
	case lvFree:
		c.emit(opLoadFree, l.slot, nil)
	case lvGlobal:
		c.emit(opLoadG, 0, l.global)
	default:
		c.fail("load of a blank or computed target")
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
			lvals[i] = c.lvalue(e, define)
			if lvals[i].isLoc() {
				locTmp[i] = c.newSlot()
				c.emit(opStore, locTmp[i], nil)
			}
		}
		targets := make([]types.Type, n)
		for i, l := range lvals {
			if l.kind != lvBlank {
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
	c.loadLval(l)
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
	targets := make([]types.Type, n)
	for i := range targets {
		targets[i] = c.sig.Results().At(i).Type()
	}
	if c.f.hasDefer && c.f.named {
		// Store into the named results (deferred calls may change them) and
		// let the epilogue collect them.
		if len(s.Results) > 0 {
			c.rhsList(s.Results, n, targets)
			for i := n - 1; i >= 0; i-- {
				c.storeTop(c.varLval(c.resVars[i]))
			}
		}
		c.emit(opRet, -1, nil)
		return
	}
	if len(s.Results) == 0 {
		for _, v := range c.resVars {
			c.loadLval(c.varLval(v))
		}
		c.emit(opRet, len(c.resVars), nil)
		return
	}
	c.rhsList(s.Results, n, targets)
	c.emit(opRet, n, nil)
}

func (c *compiler) rangeStmt(s *ast.RangeStmt) {
	in := c.in
	lc := &loopCtx{label: c.takeLabel()}
	xt := in.typeOf(s.X)
	switch under(xt).(type) {
	case *types.Basic, *types.Slice, *types.Array, *types.Map, *types.Pointer, *types.Chan:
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
	if s.Value != nil {
		vl = c.rangeTarget(s.Value, define)
	}
	if s.Key != nil {
		kl = c.rangeTarget(s.Key, define)
	}
	if s.Value != nil && vl.kind != lvBlank { // the value is on top
		c.storeTop(vl)
	} else {
		c.emit(opPop, 0, nil)
	}
	if s.Key != nil && kl.kind != lvBlank {
		c.storeTop(kl)
	} else {
		c.emit(opPop, 0, nil)
	}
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
	lc := &loopCtx{label: c.takeLabel(), isSwitch: true}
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
		for _, j := range c.falls { // fallthrough from the previous clause
			c.patch(j, c.here())
		}
		c.falls = nil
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
}

func (c *compiler) typeSwitchStmt(s *ast.TypeSwitchStmt) {
	in := c.in
	lc := &loopCtx{label: c.takeLabel(), isSwitch: true}
	if s.Init != nil {
		c.stmt(s.Init)
	}
	var ta *ast.TypeAssertExpr
	switch a := s.Assign.(type) {
	case *ast.AssignStmt:
		ta = a.Rhs[0].(*ast.TypeAssertExpr)
	case *ast.ExprStmt:
		ta = a.X.(*ast.TypeAssertExpr)
	}
	xt := in.typeOf(ta.X)
	c.expr(ta.X)
	tmp := c.newSlot()
	c.emit(opStore, tmp, nil)

	clauses := s.Body.List
	bodyJumps := make([][]int, len(clauses))
	def := -1
	for i, st := range clauses {
		cc := st.(*ast.CaseClause)
		if cc.List == nil {
			def = i
			continue
		}
		for _, te := range cc.List {
			c.emit(opLoad, tmp, nil)
			if in.isNilIdent(te) {
				c.emit(opIsNil, 1, xt)
			} else {
				c.emit(opMatch, 0, in.typeOf(te))
			}
			bodyJumps[i] = append(bodyJumps[i], c.emit(opJmpT, 0, nil))
		}
	}
	noMatch := c.emit(opJmp, 0, nil)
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
		if v, ok := in.info.Implicits[cc].(*types.Var); ok {
			c.emit(opLoad, tmp, nil)
			if len(cc.List) == 1 && !in.isNilIdent(cc.List[0]) {
				c.emit(opUnbox, 0, in.typeOf(cc.List[0]))
			}
			c.defineVar(v)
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
}

func (c *compiler) selectStmt(s *ast.SelectStmt) {
	in := c.in
	lc := &loopCtx{label: c.takeLabel(), isSwitch: true}
	info := &selInfo{}
	var clauses []*ast.CommClause
	var def *ast.CommClause
	for _, st := range s.Body.List {
		cc := st.(*ast.CommClause)
		if cc.Comm == nil {
			def = cc
			continue
		}
		if comm, ok := cc.Comm.(*ast.SendStmt); ok {
			ct := under(in.typeOf(comm.Chan)).(*types.Chan)
			c.expr(comm.Chan)
			c.exprAs(comm.Value, ct.Elem())
			info.sends = append(info.sends, true)
		} else {
			c.expr(recvExpr(cc.Comm).X)
			info.sends = append(info.sends, false)
		}
		clauses = append(clauses, cc)
	}
	info.def = def != nil
	c.emit(opSelect, len(clauses), info)
	tmpOk, tmpVal, tmpIdx := c.newSlot(), c.newSlot(), c.newSlot()
	c.emit(opStore, tmpOk, nil)
	c.emit(opStore, tmpVal, nil)
	c.emit(opStore, tmpIdx, nil)

	c.loops = append(c.loops, lc)
	var ends []int
	for i, cc := range clauses {
		c.emit(opLoad, tmpIdx, nil)
		c.emit(opConst, 0, int64(i))
		c.emit(opEqI, 0, nil)
		next := c.emit(opJmpF, 0, nil)
		if as, ok := cc.Comm.(*ast.AssignStmt); ok {
			et := under(in.typeOf(recvExpr(as).X)).(*types.Chan).Elem()
			define := as.Tok == token.DEFINE
			for k, lhs := range as.Lhs {
				l := c.lvalue(lhs, define)
				if l.isLoc() {
					c.fail("select assignment to %s", ast.ExprString(lhs))
				}
				if l.kind == lvBlank {
					continue
				}
				if k == 0 {
					c.emit(opLoad, tmpVal, nil)
					if c.needsConv(et, l.t) {
						c.emit(opConvA, 0, &convInfo{et, l.t})
					}
				} else {
					c.emit(opLoad, tmpOk, nil)
				}
				c.storeTop(l)
			}
		}
		c.stmts(cc.Body)
		ends = append(ends, c.emit(opJmp, 0, nil))
		c.patch(next, c.here())
	}
	if def != nil {
		c.stmts(def.Body)
	}
	c.loops = c.loops[:len(c.loops)-1]
	end := c.here()
	for _, j := range ends {
		c.patch(j, end)
	}
	for _, b := range lc.breaks {
		c.patch(b, end)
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
			c.loadVar(o)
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
	case *ast.FuncLit:
		c.funcLit(e)
	case *ast.SelectorExpr:
		c.selector(e)
	case *ast.BinaryExpr:
		c.binary(e)
	case *ast.UnaryExpr:
		c.unary(e)
	case *ast.StarExpr:
		c.expr(e.X)
		c.emit(opDeref, 0, under(in.typeOf(e.X)).(*types.Pointer).Elem())
	case *ast.IndexListExpr:
		c.emit(opLoadF, 0, in.info.Insts[e])
	case *ast.IndexExpr:
		if fn := in.info.Insts[e]; fn != nil { // F[int]: an instantiated generic function
			c.emit(opLoadF, 0, fn)
			return
		}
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

func (c *compiler) loadVar(v *types.Var) {
	k, i := c.ref(v)
	switch k {
	case refSlot:
		c.emit(opLoad, i, nil)
	case refBox:
		c.emit(opLoadBox, i, nil)
	case refFree:
		c.emit(opLoadFree, i, nil)
	default:
		c.emit(opLoadG, 0, v)
	}
}

func (c *compiler) funcLit(e *ast.FuncLit) {
	sub := &compiler{in: c.in, f: &vmFunc{name: "func literal"}, slots: map[*types.Var]int{},
		locals: c.locals, boxed: c.boxed, sig: under(c.in.typeOf(e)).(*types.Signature),
		parent: c, freeIdx: map[*types.Var]int{}}
	sub.compileBody(e.Type, nil, e.Body)
	c.emit(opMkClosure, 0, &closureInfo{fn: sub.f, caps: sub.free, sig: sub.sig})
}

func (c *compiler) selector(e *ast.SelectorExpr) {
	in := c.in
	if sel, ok := in.info.Selections[e]; ok {
		if sel.Kind != types.FieldVal {
			xt := in.typeOf(e.X)
			fn := sel.Obj.(*types.Func)
			c.checkPtrRecv(fn, sel, xt)
			c.expr(e.X)
			c.emit(opMethodVal, 0, &callInfo{fn: fn, xt: xt, path: sel.Index})
			return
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

// checkPtrRecv rejects a pointer-method call that needs the address of a
// non-aggregate value.
func (c *compiler) checkPtrRecv(fn *types.Func, sel *types.Selection, xt types.Type) {
	if fn.PtrRecv && len(sel.Index) == 0 && !types.IsInterface(xt) {
		if _, isPtr := under(xt).(*types.Pointer); !isPtr && !isAgg(xt) {
			c.fail("pointer method on addressable non-aggregate")
		}
	}
}

func (c *compiler) unary(e *ast.UnaryExpr) {
	in := c.in
	switch e.Op {
	case token.AND:
		c.addrOf(e.X)
		return
	case token.ARROW:
		c.expr(e.X)
		c.emit(opRecv, 0, nil)
		return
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

// addrOf compiles &x.
func (c *compiler) addrOf(x ast.Expr) {
	in := c.in
	x = unparen(x)
	t := in.typeOf(x)
	if cl, ok := x.(*ast.CompositeLit); ok {
		if !isAgg(t) {
			c.fail("address of non-aggregate literal")
		}
		c.compositeLit(cl)
		return
	}
	if isAgg(t) {
		c.expr(x) // an aggregate is its own address
		return
	}
	if id, ok := x.(*ast.Ident); ok {
		v, _ := in.info.Uses[id].(*types.Var)
		if v == nil {
			c.fail("address-of %s", id.Name)
		}
		switch k, i := c.ref(v); k {
		case refBox:
			c.emit(opLoadCell, i, nil)
		case refFree:
			c.emit(opLoadCellFree, i, nil)
		case refGlobal:
			c.emit(opAddrG, 0, v)
		default:
			c.fail("address of unboxed variable")
		}
		return
	}
	l := c.lvalue(x, false)
	switch l.kind {
	case lvLoc:
		c.emit(opAddrLoc, 0, nil)
	case lvGlobal:
		c.emit(opAddrG, 0, l.global)
	default:
		c.fail("address-of %s", ast.ExprString(x))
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
	kind, ci := c.callee(e)
	argc := c.args(e, sig)
	op := opCallValue
	switch kind {
	case 1:
		op = opCallStatic
	case 2:
		op = opCallMethod
	}
	at := c.emit(op, argc, ci)
	c.f.code[at].b = int32(nres)
}

// callee pushes whatever the call needs below its arguments (the receiver of
// a method call or the function value) and classifies the call: 0 for a
// function value, 1 for a static function, 2 for a method.
func (c *compiler) callee(e *ast.CallExpr) (int, *callInfo) {
	in := c.in
	fun := unparen(e.Fun)
	if se, ok := fun.(*ast.SelectorExpr); ok {
		if sel, ok := in.info.Selections[se]; ok && sel.Kind == types.MethodVal {
			xt := in.typeOf(se.X)
			fn := sel.Obj.(*types.Func)
			c.checkPtrRecv(fn, sel, xt)
			c.expr(se.X)
			return 2, &callInfo{fn: fn, xt: xt, path: sel.Index}
		}
		if fn, ok := in.info.Uses[se.Sel].(*types.Func); ok && in.info.Selections[se] == nil {
			return 1, &callInfo{fn: fn}
		}
	}
	if id, ok := fun.(*ast.Ident); ok {
		if fn, ok := in.info.Uses[id].(*types.Func); ok {
			return 1, &callInfo{fn: fn}
		}
	}
	c.expr(fun)
	return 0, nil
}

// deferCall compiles `defer f(args)` and `go f(args)`: the function value
// and the arguments are evaluated now, the call happens later.
func (c *compiler) deferCall(call *ast.CallExpr, isGo bool) {
	in := c.in
	if tv, ok := in.info.Types[call.Fun]; ok && tv.IsType {
		c.fail("deferred conversion")
	}
	if id, ok := unparen(call.Fun).(*ast.Ident); ok {
		if b, ok := in.info.Uses[id].(*types.Builtin); ok {
			if b.ID == types.BuiltinClose {
				c.expr(call.Args[0])
				c.emit(opDefer, 1, &deferInfo{kind: 3, isGo: isGo})
				return
			}
			c.fail("deferred builtin")
		}
	}
	sig := under(in.typeOf(call.Fun)).(*types.Signature)
	kind, ci := c.callee(call)
	argc := c.args(call, sig)
	c.emit(opDefer, argc, &deferInfo{kind: kind, ci: ci, isGo: isGo})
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
		for _, a := range args[1:] {
			c.expr(a)
		}
		c.emit(opMake, len(args)-1, &makeInfo{t})
	case types.BuiltinNew:
		c.emit(opNew, 0, in.typeOf(args[0]))
	case types.BuiltinPanic:
		c.exprAs(args[0], types.NewInterface(nil, nil))
		c.emit(opPanic, 0, nil)
	case types.BuiltinPrint, types.BuiltinPrintln:
		pi := &printInfo{ln: id == types.BuiltinPrintln}
		for _, a := range args {
			c.expr(a)
			pi.ts = append(pi.ts, in.typeOf(a))
		}
		c.emit(opPrint, len(args), pi)
	case types.BuiltinRecover:
		c.emit(opRecover, 0, nil)
	case types.BuiltinClose:
		c.expr(args[0])
		c.emit(opClose, 0, nil)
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
