package interp

import (
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/xiaobaowan1988/fake-go/ast"
	"github.com/xiaobaowan1988/fake-go/token"
	"github.com/xiaobaowan1988/fake-go/types"
)

const maxDepth = 20000

// Panic is a fake-go panic travelling up the Go stack.
type Panic struct {
	Val Value // an interface value: *Iface or nil
}

type exitSignal struct{ code int }

// fatal is an unrecoverable error (unsupported feature, stack overflow).
type fatal struct{ msg string }

// Env is a lexical scope at run time.
type Env struct {
	vars   map[*types.Var]*Cell
	parent *Env
	fr     *Frame
}

func newEnv(parent *Env) *Env { return &Env{parent: parent, fr: parent.fr} }

func (e *Env) define(v *types.Var, val Value) *Cell {
	if e.vars == nil {
		e.vars = make(map[*types.Var]*Cell, 4)
	}
	c := &Cell{val}
	e.vars[v] = c
	return c
}

func (e *Env) lookup(v *types.Var) *Cell {
	for ; e != nil; e = e.parent {
		if c, ok := e.vars[v]; ok {
			return c
		}
	}
	return nil
}

// Frame is the state of one function activation.
type Frame struct {
	sig         *types.Signature
	results     []*Cell // named results (nil if the results are unnamed)
	ret         []Value
	defers      []func()
	panic       *Panic
	deferParent *Frame // set when this frame runs as a deferred call
	label       string // pending labeled break/continue/goto
}

// Function values.
type (
	Closure struct {
		name     string
		ftype    *ast.FuncType
		recv     *ast.FieldList // non-nil for methods
		body     *ast.BlockStmt
		sig      *types.Signature
		env      *Env
		isMethod bool
		vm       *vmFunc
		caps     []*Cell // captured variables of a compiled function literal
		vmState  int8    // 0 untried, 1 compiled, 2 interpreted
	}
	Native struct {
		name string
		fn   func(in *Interp, args []Value) []Value
	}
	Bound struct {
		fn   Value
		recv Value
	}
)

type gspec struct {
	spec  *ast.ValueSpec
	state int // 0 pending, 1 running, 2 done
}

// Interp executes one type-checked main package.
type Interp struct {
	Stdout  io.Writer
	Stdin   io.Reader
	Stderr  io.Writer
	Args    []string
	NoVM    bool // run everything in the tree-walking interpreter
	TraceVM bool // report functions the bytecode compiler rejects

	files []*ast.File // one per package, dependencies first, main last
	local map[*types.Package]bool
	info  *types.Info
	imp   types.Importer

	decls    map[*types.Func]*ast.FuncDecl
	funcVals map[*types.Func]Value
	globals  map[*types.Var]*Cell
	ginit    map[*types.Var]*gspec
	natVars  map[string]*Cell
	root     *Env

	consts map[ast.Expr]Value
	captur map[ast.Stmt]bool

	rtErrT      types.Type // *runtime.rtError
	errStrT     types.Type // *errors.errorString
	errorT      types.Type
	stringerT   types.Type
	deferParent *Frame
	depth       int
	addrs       map[any]uintptr
	sched
	dying bool // an exit or fatal error is unwinding the stack
}

// New prepares an interpreter for the checked file. info must be the Info
// filled in by types.Check and imp the importer that was used for the check.
func New(file *ast.File, pkg *types.Package, info *types.Info, imp types.Importer) *Interp {
	return NewProgram([]*ast.File{file}, []*types.Package{pkg}, info, imp)
}

// NewProgram prepares an interpreter for several checked packages (all
// sharing info), given in dependency order with the main package last.
func NewProgram(files []*ast.File, pkgs []*types.Package, info *types.Info, imp types.Importer) *Interp {
	in := &Interp{
		Stdout:   os.Stdout,
		Stdin:    os.Stdin,
		Stderr:   os.Stderr,
		files:    files,
		local:    map[*types.Package]bool{},
		info:     info,
		imp:      imp,
		decls:    map[*types.Func]*ast.FuncDecl{},
		funcVals: map[*types.Func]Value{},
		globals:  map[*types.Var]*Cell{},
		ginit:    map[*types.Var]*gspec{},
		natVars:  map[string]*Cell{},
		consts:   map[ast.Expr]Value{},
		captur:   map[ast.Stmt]bool{},
	}
	for _, p := range pkgs {
		in.local[p] = true
	}
	in.root = &Env{fr: &Frame{}}
	in.errorT = types.Universe.Lookup("error").Type()
	in.rtErrT = in.stubPtrType("runtime", "rtError")
	in.errStrT = in.stubPtrType("errors", "errorString")
	if p, err := imp.Import("fmt"); err == nil {
		in.stringerT = p.Scope.Lookup("Stringer").Type()
	}
	in.registerNatives()
	in.initSched()
	return in
}

func (in *Interp) stubPtrType(pkg, name string) types.Type {
	p, err := in.imp.Import(pkg)
	if err != nil {
		panic(err)
	}
	return types.NewPointer(p.Scope.Lookup(name).Type())
}

// ---------------------------------------------------------------------------
// Running a program

// Run initializes the package, runs init functions and main.main and
// returns the process exit code.
func (in *Interp) Run() (code int) {
	defer func() {
		if r := recover(); r != nil {
			code = in.topLevelRecover(r)
		}
	}()
	in.natVars["os.Args"].V = strSlice(append([]string{"fakego"}, in.Args...))
	var inits []*ast.FuncDecl
	var mainFn *ast.FuncDecl
	for ui, file := range in.files {
		for _, d := range file.Decls {
			switch d := d.(type) {
			case *ast.FuncDecl:
				obj, _ := in.info.Defs[d.Name].(*types.Func)
				if obj == nil {
					continue
				}
				in.decls[obj] = d
				if d.Recv == nil && d.Name.Name == "init" {
					inits = append(inits, d)
				} else if d.Recv == nil && d.Name.Name == "main" && ui == len(in.files)-1 {
					mainFn = d
				}
			case *ast.GenDecl:
				if d.Tok != token.VAR {
					continue
				}
				for _, s := range d.Specs {
					spec := s.(*ast.ValueSpec)
					gs := &gspec{spec: spec}
					for _, n := range spec.Names {
						if v, ok := in.info.Defs[n].(*types.Var); ok {
							in.globals[v] = &Cell{zeroValue(v.Type())}
							in.ginit[v] = gs
						}
					}
				}
			}
		}
	}
	// Instances of generic functions and of the methods of generic types.
	for _, inst := range in.info.Instances {
		in.decls[inst.Func] = inst.Decl
	}
	// Initialise globals package by package (dependencies first), in source
	// order; references force dependencies first (see cellOf).
	for _, file := range in.files {
		for _, d := range file.Decls {
			if gd, ok := d.(*ast.GenDecl); ok && gd.Tok == token.VAR {
				for _, s := range gd.Specs {
					for _, n := range s.(*ast.ValueSpec).Names {
						if v, ok := in.info.Defs[n].(*types.Var); ok {
							in.forceGlobal(v)
						}
					}
				}
			}
		}
	}
	for _, d := range inits {
		in.callDecl(d)
	}
	if mainFn == nil {
		fmt.Fprintln(in.Stderr, "fakego: function main is undeclared in the main package")
		return 2
	}
	in.callDecl(mainFn)
	return 0
}

func (in *Interp) callDecl(d *ast.FuncDecl) {
	fn := in.info.Defs[d.Name].(*types.Func)
	in.call(in.funcValue(fn), nil)
}

func (in *Interp) topLevelRecover(r any) int {
	switch r := r.(type) {
	case exitSignal:
		return r.code
	case *Panic:
		fmt.Fprintf(in.Stderr, "panic: %s\n\ngoroutine 1 [running]:\nmain.main()\n\t...\nexit status 2\n", in.panicString(r))
		return 2
	case *fatal:
		fmt.Fprintf(in.Stderr, "fatal error: %s\n", r.msg)
		return 2
	}
	panic(r) // an interpreter bug: keep the Go stack trace
}

// panicString renders a panic value like the Go runtime does.
func (in *Interp) panicString(p *Panic) string {
	iv, ok := p.Val.(*Iface)
	if !ok {
		return "nil"
	}
	if types.Implements(iv.T, in.errorT) {
		s := in.callStringMethod(iv, "Error")
		if types.Identical(iv.T, in.rtErrT) {
			return s
		}
		return s
	}
	if in.stringerT != nil && types.Implements(iv.T, in.stringerT) {
		return in.callStringMethod(iv, "String")
	}
	switch v := iv.V.(type) {
	case string:
		if _, ok := iv.T.(*types.Named); ok {
			return fmt.Sprintf("%s(%q)", typeString(iv.T), v)
		}
		return v
	case int64, uint64, float64, bool:
		if _, ok := iv.T.(*types.Named); ok {
			return fmt.Sprintf("%s(%v)", typeString(iv.T), v)
		}
		if b, ok := iv.T.(*types.Basic); ok && b.Kind() == types.Int {
			return fmt.Sprintf("%v", v)
		}
		return fmt.Sprintf("%s(%v)", typeString(iv.T), v)
	}
	return in.formatValue(iv.T, iv.V, 'v', false, false)
}

func (in *Interp) callStringMethod(iv *Iface, name string) string {
	fn, recv := in.dynMethod(iv, name)
	res := in.callWith(fn, recv, true, nil)
	return res[0].(string)
}

// ---------------------------------------------------------------------------
// Panics

// die unwinds the whole stack without running defers or recovers.
func (in *Interp) die(v any) {
	in.dying = true
	panic(v)
}

func (in *Interp) rtPanic(format string, args ...any) {
	msg := "runtime error: " + fmt.Sprintf(format, args...)
	panic(&Panic{Val: &Iface{T: in.rtErrT, V: &StructVal{Fields: []Value{msg}}}})
}

func (in *Interp) nilDeref() { in.rtPanic("invalid memory address or nil pointer dereference") }

func (in *Interp) unsupported(what string) {
	in.die(&fatal{what + " is not supported yet"})
}

// ---------------------------------------------------------------------------
// Globals

func (in *Interp) cellOf(v *types.Var, env *Env) *Cell {
	if c := env.lookup(v); c != nil {
		return c
	}
	if c, ok := in.globals[v]; ok {
		in.forceGlobal(v)
		return c
	}
	if v.Pkg() != nil && !in.local[v.Pkg()] {
		key := v.Pkg().Path + "." + v.Name()
		c := in.natVars[key]
		if c == nil {
			in.unsupported("variable " + key)
		}
		return c
	}
	panic(fmt.Sprintf("interp: unbound variable %s", v.Name()))
}

func (in *Interp) forceGlobal(v *types.Var) {
	gs := in.ginit[v]
	if gs == nil || gs.state != 0 {
		return // done, or running (a cycle the checker should have rejected)
	}
	gs.state = 1
	spec := gs.spec
	var vars []*types.Var
	for _, n := range spec.Names {
		vars = append(vars, nil)
		if gv, ok := in.info.Defs[n].(*types.Var); ok {
			vars[len(vars)-1] = gv
		}
	}
	if len(spec.Values) > 0 {
		vals := in.evalList(spec.Values, len(spec.Names), varTypes(vars), in.root)
		for i, gv := range vars {
			if gv != nil {
				in.globals[gv].V = vals[i]
			}
		}
	}
	gs.state = 2
}

func varTypes(vars []*types.Var) []types.Type {
	ts := make([]types.Type, len(vars))
	for i, v := range vars {
		if v != nil {
			ts[i] = v.Type()
		}
	}
	return ts
}

// ---------------------------------------------------------------------------
// Function values and calls

func (in *Interp) funcValue(fn *types.Func) Value {
	if v, ok := in.funcVals[fn]; ok {
		return v
	}
	var v Value
	if d, ok := in.decls[fn]; ok && d.Body != nil {
		v = &Closure{
			name:     fn.FullName(),
			ftype:    d.Type,
			recv:     d.Recv,
			body:     d.Body,
			sig:      fn.Signature(),
			env:      in.root,
			isMethod: d.Recv != nil,
		}
	} else {
		path := ""
		if fn.Pkg() != nil {
			path = fn.Pkg().Path
		}
		key := path + "." + fn.FullName()
		if tn, ok := typedNatives[key]; ok { // generic native: needs the type arguments
			targs := fn.TypeArgs()
			v = &Native{name: key, fn: func(in *Interp, a []Value) []Value { return tn(in, targs, a) }}
		} else {
			nat, ok := natives[key]
			if !ok {
				in.unsupported("function " + key)
			}
			v = &Native{name: key, fn: nat}
		}
	}
	in.funcVals[fn] = v
	return v
}

// call calls a function value with already converted arguments and returns
// its results.
func (in *Interp) call(f Value, args []Value) []Value {
	return in.callWith(f, nil, false, args)
}

func (in *Interp) callWith(f Value, recv Value, hasRecv bool, args []Value) []Value {
	switch f := f.(type) {
	case *Closure:
		return in.callClosure(f, recv, hasRecv, args)
	case *Native:
		in.deferParent = nil
		if hasRecv {
			args = append([]Value{recv}, args...)
		}
		return f.fn(in, args)
	case *Bound:
		return in.callWith(f.fn, f.recv, true, args)
	case nil:
		in.nilDeref()
	}
	panic(fmt.Sprintf("interp: call of %T", f))
}

func (in *Interp) callClosure(c *Closure, recv Value, hasRecv bool, args []Value) []Value {
	in.depth++
	if in.depth > maxDepth {
		in.die(&fatal{"stack overflow: goroutine stack exceeds limit"})
	}
	defer func() { in.depth-- }()

	if f := in.vmFor(c); f != nil {
		dp := in.deferParent
		in.deferParent = nil
		return in.runVM(f, c, recv, hasRecv, args, dp)
	}
	fr := &Frame{sig: c.sig, deferParent: in.deferParent}
	in.deferParent = nil
	env := &Env{parent: c.env, fr: fr}

	if c.isMethod && hasRecv && c.recv != nil {
		for _, f := range c.recv.List {
			for _, n := range f.Names {
				if v, ok := in.info.Defs[n].(*types.Var); ok {
					env.define(v, recv)
				}
			}
		}
	}
	i := 0
	for _, f := range c.ftype.Params.List {
		if len(f.Names) == 0 {
			i++
			continue
		}
		for _, n := range f.Names {
			if v, ok := in.info.Defs[n].(*types.Var); ok {
				env.define(v, args[i])
			}
			i++
		}
	}
	if c.ftype.Results != nil {
		for _, f := range c.ftype.Results.List {
			for _, n := range f.Names {
				if v, ok := in.info.Defs[n].(*types.Var); ok {
					fr.results = append(fr.results, env.define(v, zeroValue(v.Type())))
				}
			}
		}
	}

	func() {
		defer func() {
			if in.dying {
				return
			}
			if r := recover(); r != nil {
				fr.panic = in.asPanic(r)
			}
		}()
		in.execList(c.body.List, env)
	}()
	in.runDefers(fr)
	if fr.panic != nil {
		panic(fr.panic)
	}

	nres := c.sig.Results().Len()
	switch {
	case nres == 0:
		return nil
	case fr.results != nil:
		out := make([]Value, len(fr.results))
		for i, c := range fr.results {
			out[i] = c.V
		}
		return out
	case fr.ret != nil:
		return fr.ret
	}
	// recovered from a panic with unnamed results: zero values
	out := make([]Value, nres)
	for i := range out {
		out[i] = zeroValue(c.sig.Results().At(i).Type())
	}
	return out
}

// asPanic converts a recovered Go panic value into a *Panic, re-panicking
// for exits, fatal errors and interpreter bugs.
func (in *Interp) asPanic(r any) *Panic {
	if p, ok := r.(*Panic); ok {
		return p
	}
	panic(r)
}

func (in *Interp) runDefers(fr *Frame) {
	for len(fr.defers) > 0 {
		d := fr.defers[len(fr.defers)-1]
		fr.defers = fr.defers[:len(fr.defers)-1]
		func() {
			defer func() {
				if in.dying {
					return
				}
				if r := recover(); r != nil {
					fr.panic = in.asPanic(r) // a new panic replaces the old one
				}
			}()
			in.deferParent = fr
			d()
			in.deferParent = nil
		}()
	}
}

// ---------------------------------------------------------------------------
// Boxing

// convertAssign converts v, whose static type is from, for storing in a
// location of static type to: values are boxed when assigned to interfaces
// and aggregates are copied.
func (in *Interp) convertAssign(v Value, from, to types.Type) Value {
	if to != nil && types.IsInterface(to) {
		if from == nil || types.IsInterface(from) {
			return v
		}
		if b, ok := from.(*types.Basic); ok && b.Kind() == types.UntypedNil {
			return nil
		}
		from = types.Default(from)
		return &Iface{T: from, V: copyAs(v, from)}
	}
	if to == nil {
		to = from
	}
	return copyAs(v, to)
}

// typeOf returns the static type recorded for e.
func (in *Interp) typeOf(e ast.Expr) types.Type {
	tv, ok := in.info.Types[e]
	if !ok {
		panic(fmt.Sprintf("interp: no type for %s", ast.ExprString(e)))
	}
	return types.Default(tv.Type)
}

func (in *Interp) isNilIdent(e ast.Expr) bool {
	for {
		p, ok := e.(*ast.ParenExpr)
		if !ok {
			break
		}
		e = p.X
	}
	id, ok := e.(*ast.Ident)
	if !ok {
		return false
	}
	_, isNil := in.info.Uses[id].(*types.Nil)
	return isNil
}

// evalAs evaluates e for storing into a location of type to.
func (in *Interp) evalAs(e ast.Expr, to types.Type, env *Env) Value {
	if in.isNilIdent(e) {
		return zeroValue(to)
	}
	v := in.eval(e, env)
	return in.convertAssign(v, in.typeOf(e), to)
}

// evalList evaluates the right-hand sides of an assignment-like statement
// for targets of the given types (nil entries mean "no conversion").
func (in *Interp) evalList(exprs []ast.Expr, n int, targets []types.Type, env *Env) []Value {
	if len(exprs) == n {
		out := make([]Value, n)
		for i, e := range exprs {
			out[i] = in.evalAs(e, targets[i], env)
		}
		return out
	}
	// one multi-valued expression
	vals := in.evalMulti(exprs[0], env)
	srcs := in.tupleTypes(exprs[0], n)
	out := make([]Value, n)
	for i := range out {
		out[i] = in.convertAssign(vals[i], srcs[i], targets[i])
	}
	return out
}

// evalMulti evaluates a call or comma-ok expression yielding several values.
func (in *Interp) evalMulti(e ast.Expr, env *Env) []Value {
	for {
		p, ok := e.(*ast.ParenExpr)
		if !ok {
			break
		}
		e = p.X
	}
	switch x := e.(type) {
	case *ast.CallExpr:
		return in.callMulti(x, env)
	case *ast.IndexExpr:
		m, _ := in.eval(x.X, env).(*MapVal)
		mt := under(in.typeOf(x.X)).(*types.Map)
		k := in.evalAs(x.Index, mt.Key(), env)
		v, ok := m.get(k)
		if !ok {
			v = zeroValue(mt.Elem())
		}
		return []Value{v, ok}
	case *ast.TypeAssertExpr:
		return in.typeAssert(x, env, true)
	case *ast.UnaryExpr:
		v, ok := in.chanRecv(asChan(in.eval(x.X, env)))
		return []Value{v, ok}
	}
	panic(fmt.Sprintf("interp: evalMulti(%T)", e))
}

// tupleTypes returns the static types of the n values of a multi-value
// expression.
func (in *Interp) tupleTypes(e ast.Expr, n int) []types.Type {
	for {
		p, ok := e.(*ast.ParenExpr)
		if !ok {
			break
		}
		e = p.X
	}
	if tv, ok := in.info.Types[e]; ok {
		if tup, ok := tv.Type.(*types.Tuple); ok && tup.Len() == n {
			out := make([]types.Type, n)
			for i := range out {
				out[i] = tup.At(i).Type()
			}
			return out
		}
	}
	// comma-ok forms
	out := make([]types.Type, n)
	switch x := e.(type) {
	case *ast.IndexExpr:
		out[0] = under(in.typeOf(x.X)).(*types.Map).Elem()
	case *ast.TypeAssertExpr:
		out[0] = in.typeOf(x.Type)
	case *ast.UnaryExpr:
		out[0] = under(in.typeOf(x.X)).(*types.Chan).Elem()
	}
	out[1] = types.Typ[types.Bool]
	return out
}

func (in *Interp) sprintPos(p token.Pos) string { return fmt.Sprintf("%d:%d", p.Line, p.Col) }

var _ = strings.TrimSpace
