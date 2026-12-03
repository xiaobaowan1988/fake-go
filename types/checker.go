package types

import (
	"fmt"
	"go/constant"
	"sort"
	"strconv"

	"github.com/xiaobaowan1988/fake-go/ast"
	"github.com/xiaobaowan1988/fake-go/token"
)

// Importer resolves import paths to type-checked packages.
type Importer interface {
	Import(path string) (*Package, error)
}

// Config controls type checking.
type Config struct {
	Importer    Importer
	AllowNoBody bool // permit function declarations without a body (stub packages)
}

// Error is a type error.
type Error struct {
	Pos token.Pos
	Msg string
}

func (e Error) Error() string { return fmt.Sprintf("%s: %s", e.Pos, e.Msg) }

// TypeAndValue is what the checker records for an expression.
type TypeAndValue struct {
	Type   Type
	Value  constant.Value // non-nil for constant expressions
	IsType bool           // the expression denotes a type
	IsVoid bool           // a call without result
}

type SelectionKind int

const (
	FieldVal  SelectionKind = iota // x.f is a struct field
	MethodVal                      // x.f is a method value or call
)

// Selection describes a field or method selector x.f.
type Selection struct {
	Kind     SelectionKind
	Recv     Type   // type of x
	Obj      Object // *Var (field) or *Func (method)
	Index    []int  // path of field indices; the last is the field (or the method's position is irrelevant)
	Indirect bool   // a pointer was dereferenced on the way
}

// Info collects the results of type checking.
type Info struct {
	Types      map[ast.Expr]TypeAndValue
	Defs       map[*ast.Ident]Object
	Uses       map[*ast.Ident]Object
	Selections map[*ast.SelectorExpr]*Selection
	// Implicits maps an *ast.ImportSpec to its *PkgName and a *ast.CaseClause
	// of a type switch to the variable implicitly declared by the clause.
	Implicits map[ast.Node]Object
	// Instances lists every instantiated generic function and every method of
	// an instantiated generic type, with the cloned declaration that was
	// checked for it. Insts maps an expression denoting an instantiated
	// generic function (F, pkg.F or F[T]) to that instance.
	Instances []*Instance
	Insts     map[ast.Expr]*Func
}

func NewInfo() *Info {
	return &Info{
		Types:      map[ast.Expr]TypeAndValue{},
		Defs:       map[*ast.Ident]Object{},
		Uses:       map[*ast.Ident]Object{},
		Selections: map[*ast.SelectorExpr]*Selection{},
		Implicits:  map[ast.Node]Object{},
		Insts:      map[ast.Expr]*Func{},
	}
}

type declKind int

const (
	constDecl declKind = iota
	varDecl
	typeDecl
	funcDecl
)

// declInfo describes a package-level object until it is resolved.
type declInfo struct {
	kind  declKind
	typ   ast.Expr // declared type, or nil
	init  ast.Expr // initializer, or nil
	lhs   []*Var   // all variables of a `var a, b = f()` declaration
	iota  int
	tspec *ast.TypeSpec
	fdecl *ast.FuncDecl
	scope *Scope // parent scope of the declaration (instances); nil means the file scope
}

type funcBody struct {
	sig   *Signature
	body  *ast.BlockStmt
	scope *Scope
}

type labelInfo struct {
	stmt *ast.LabeledStmt
	used bool
}

type labelCtx struct {
	name   string
	isLoop bool
}

// environment is the context in which an expression or statement is checked.
type environment struct {
	scope     *Scope
	iota      constant.Value // value of iota in a constant declaration, else nil
	sig       *Signature     // enclosing function's signature
	labels    map[string]*labelInfo
	enclosing []labelCtx // labeled statements enclosing the current statement
}

// Checker type-checks one package.
type Checker struct {
	conf *Config
	info *Info
	pkg  *Package
	errs []Error

	fileScope   *Scope
	objMap      map[Object]*declInfo
	color       map[Object]int // 0 unresolved, 1 in progress, 2 done
	objList     []Object       // package-level objects in source order
	methodDecls map[string][]*ast.FuncDecl
	methodsDone map[string]bool
	inits       []*Func

	bodies    []*funcBody
	bodyNext  int // bodies[:bodyNext] have been checked
	delayed   []func()
	localVars []*Var
	imports   []*PkgName
	named     []*Named

	env environment
}

// Check type-checks file as package path and returns the package together
// with all errors found, sorted by position. info may be nil.
func Check(path string, file *ast.File, conf *Config, info *Info) (*Package, []Error) {
	if conf == nil {
		conf = &Config{}
	}
	if info == nil {
		info = NewInfo()
	}
	pkg := &Package{Path: path, Name: file.Name.Name, Scope: NewScope(Universe)}
	c := &Checker{
		conf:        conf,
		info:        info,
		pkg:         pkg,
		objMap:      map[Object]*declInfo{},
		color:       map[Object]int{},
		methodDecls: map[string][]*ast.FuncDecl{},
		methodsDone: map[string]bool{},
	}
	c.fileScope = NewScope(pkg.Scope)
	c.checkFile(file)

	sort.SliceStable(c.errs, func(i, j int) bool {
		a, b := c.errs[i].Pos, c.errs[j].Pos
		return a.Line < b.Line || a.Line == b.Line && a.Col < b.Col
	})
	return pkg, c.errs
}

func (c *Checker) errorf(pos token.Pos, format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	for _, e := range c.errs { // drop exact duplicates
		if e.Pos == pos && e.Msg == msg {
			return
		}
	}
	c.errs = append(c.errs, Error{Pos: pos, Msg: msg})
}

func (c *Checker) later(f func()) { c.delayed = append(c.delayed, f) }

// drain checks all queued function bodies and delayed actions until nothing
// is left; checking a body may instantiate generics, which queue more work.
func (c *Checker) drain() {
	for {
		progress := false
		for c.bodyNext < len(c.bodies) {
			b := c.bodies[c.bodyNext]
			c.bodyNext++
			c.funcBody(b.sig, b.body, b.scope)
			progress = true
		}
		if len(c.delayed) > 0 {
			c.processDelayed()
			progress = true
		}
		if !progress {
			return
		}
	}
}

func (c *Checker) processDelayed() {
	for i := 0; i < len(c.delayed); i++ {
		c.delayed[i]()
	}
	c.delayed = nil
}

// ---------------------------------------------------------------------------
// Package-level checking

func (c *Checker) checkFile(file *ast.File) {
	c.env = environment{scope: c.fileScope}
	c.collectObjects(file)

	for i := 0; i < len(c.objList); i++ { // the list grows as methods are found
		c.objDecl(c.objList[i])
	}
	c.reportOrphanMethods()
	c.validTypes()
	c.processDelayed()

	c.drain()
	c.validTypes() // types declared in function bodies and instantiated types
	c.drain()

	for _, p := range c.imports {
		if !p.used {
			c.errorf(p.pos, "%q imported and not used", p.Imported.Path)
		}
	}
	for _, v := range c.localVars {
		if !v.used {
			c.errorf(v.pos, "declared and not used: %s", v.name)
		}
	}
	if c.pkg.Name == "main" && c.pkg.Scope.Lookup("main") == nil {
		c.errorf(file.Name.Pos(), "function main is undeclared in the main package")
	}
}

func (c *Checker) declarePkgObj(ident *ast.Ident, obj Object, d *declInfo) {
	c.info.Defs[ident] = obj
	c.objMap[obj] = d
	c.objList = append(c.objList, obj)
	if ident.Name == "_" {
		return
	}
	if alt := c.pkg.Scope.Insert(obj); alt != nil {
		c.redeclared(ident, alt)
		delete(c.objMap, obj)
	}
}

func (c *Checker) redeclared(ident *ast.Ident, alt Object) {
	c.errorf(ident.Pos(), "%s redeclared in this block\n\tother declaration of %s at %s", ident.Name, ident.Name, alt.Pos())
}

func (c *Checker) newObject(ident *ast.Ident) object {
	return object{pos: ident.Pos(), pkg: c.pkg, name: ident.Name}
}

func (c *Checker) collectObjects(file *ast.File) {
	for _, decl := range file.Decls {
		switch d := decl.(type) {
		case *ast.GenDecl:
			switch d.Tok {
			case token.IMPORT:
				for _, s := range d.Specs {
					c.collectImport(s.(*ast.ImportSpec))
				}
			case token.CONST:
				var last *ast.ValueSpec
				for _, s := range d.Specs {
					spec := s.(*ast.ValueSpec)
					typ, values := spec.Type, spec.Values
					if typ == nil && len(values) == 0 && last != nil {
						typ, values = last.Type, last.Values // implicit repetition
					} else {
						last = spec
					}
					for i, name := range spec.Names {
						var init ast.Expr
						if i < len(values) {
							init = values[i]
						}
						obj := &Const{object: c.newObject(name)}
						c.declarePkgObj(name, obj, &declInfo{kind: constDecl, typ: typ, init: init, iota: spec.Iota})
					}
					c.constArity(spec, values)
				}
			case token.VAR:
				for _, s := range d.Specs {
					c.collectVarSpec(s.(*ast.ValueSpec))
				}
			case token.TYPE:
				for _, s := range d.Specs {
					spec := s.(*ast.TypeSpec)
					obj := &TypeName{object: c.newObject(spec.Name)}
					if spec.TParams != nil {
						if spec.Assign {
							c.errorf(spec.Name.Pos(), "generic type cannot be an alias")
						}
						obj.tm = newTmpl(c, spec.Name.Name, spec.TParams)
						obj.tm.spec = spec
					}
					c.declarePkgObj(spec.Name, obj, &declInfo{kind: typeDecl, tspec: spec})
				}
			}
		case *ast.FuncDecl:
			name := d.Name.Name
			switch {
			case d.Recv != nil:
				base := recvBaseName(d.Recv)
				c.methodDecls[base] = append(c.methodDecls[base], d)
			case name == "init":
				fn := &Func{object: c.newObject(d.Name)}
				c.info.Defs[d.Name] = fn
				c.objMap[fn] = &declInfo{kind: funcDecl, fdecl: d}
				c.objList = append(c.objList, fn)
				c.inits = append(c.inits, fn)
			default:
				fn := &Func{object: c.newObject(d.Name)}
				if d.TParams != nil {
					fn.tm = newTmpl(c, d.Name.Name, d.TParams)
					fn.tm.fdecl = d
				}
				c.declarePkgObj(d.Name, fn, &declInfo{kind: funcDecl, fdecl: d})
			}
		}
	}

	// Imported names live in the file scope and must not clash with
	// package-level declarations.
	for _, name := range c.fileScope.Names() {
		if alt := c.pkg.Scope.Lookup(name); alt != nil {
			c.errorf(alt.Pos(), "%s already declared through import of package", name)
		}
	}
}

func (c *Checker) constArity(spec *ast.ValueSpec, values []ast.Expr) {
	switch {
	case len(values) == 0 && len(spec.Names) > 0:
		c.errorf(spec.Names[0].Pos(), "missing init expr for const declaration")
	case len(values) < len(spec.Names):
		c.errorf(spec.Names[len(values)].Pos(), "missing init expr for const declaration")
	case len(values) > len(spec.Names):
		c.errorf(values[len(spec.Names)].Pos(), "extra init expr")
	}
}

func (c *Checker) collectVarSpec(spec *ast.ValueSpec) {
	lhs := make([]*Var, len(spec.Names))
	var shared *declInfo
	if len(spec.Values) == 1 && len(spec.Names) > 1 {
		shared = &declInfo{kind: varDecl, typ: spec.Type, init: spec.Values[0], lhs: lhs}
	}
	for i, name := range spec.Names {
		obj := &Var{object: c.newObject(name)}
		obj.used = true
		lhs[i] = obj
		d := shared
		if d == nil {
			d = &declInfo{kind: varDecl, typ: spec.Type}
			if i < len(spec.Values) {
				d.init = spec.Values[i]
			}
		}
		c.declarePkgObj(name, obj, d)
	}
	switch {
	case len(spec.Values) == 0 && spec.Type == nil:
		c.errorf(spec.Names[0].Pos(), "missing type or init expr")
	case len(spec.Values) > 1 && len(spec.Values) != len(spec.Names):
		c.errorf(spec.Names[0].Pos(), "assignment mismatch: %d variables but %d values", len(spec.Names), len(spec.Values))
	}
}

func (c *Checker) collectImport(s *ast.ImportSpec) {
	path, err := strconv.Unquote(s.Path.Value)
	if err != nil || path == "" {
		c.errorf(s.Path.Pos(), "invalid import path %s", s.Path.Value)
		return
	}
	var imp *Package
	if c.conf.Importer == nil {
		err = fmt.Errorf("no importer configured")
	} else {
		imp, err = c.conf.Importer.Import(path)
	}
	name := ""
	if imp != nil {
		name = imp.Name
	}
	if err != nil {
		c.errorf(s.Path.Pos(), "could not import %s (%v)", path, err)
		imp = nil
		name = path
		if i := lastSlash(path); i >= 0 {
			name = path[i+1:]
		}
	}
	if s.Name != nil {
		name = s.Name.Name
	}
	switch name {
	case "_":
		return
	case ".":
		c.errorf(s.Pos(), "dot imports are not supported")
		return
	}
	pn := &PkgName{object: object{pos: s.Pos(), pkg: c.pkg, name: name}, Imported: imp}
	if imp == nil {
		pn.used = true // already reported
	} else {
		c.pkg.Imports = append(c.pkg.Imports, imp)
		c.imports = append(c.imports, pn)
	}
	c.info.Implicits[s] = pn
	if alt := c.fileScope.Insert(pn); alt != nil {
		c.errorf(s.Pos(), "%s redeclared in this block\n\tother declaration of %s at %s", name, name, alt.Pos())
	}
}

func lastSlash(s string) int {
	for i := len(s) - 1; i >= 0; i-- {
		if s[i] == '/' {
			return i
		}
	}
	return -1
}

// recvBaseName returns the name of the receiver's base type ("" if unknown).
func recvBaseName(recv *ast.FieldList) string {
	if len(recv.List) == 0 {
		return ""
	}
	t := recv.List[0].Type
	for {
		switch x := t.(type) {
		case *ast.ParenExpr:
			t = x.X
		case *ast.StarExpr:
			t = x.X
		case *ast.IndexExpr:
			t = x.X
		case *ast.IndexListExpr:
			t = x.X
		case *ast.Ident:
			return x.Name
		default:
			return ""
		}
	}
}

func isStarRecv(recv *ast.FieldList) bool {
	if len(recv.List) == 0 {
		return false
	}
	t := recv.List[0].Type
	for {
		switch x := t.(type) {
		case *ast.ParenExpr:
			t = x.X
		case *ast.StarExpr:
			return true
		default:
			return false
		}
	}
}

func (c *Checker) reportOrphanMethods() {
	var names []string
	for name := range c.methodDecls {
		if !c.methodsDone[name] {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	for _, name := range names {
		for _, fd := range c.methodDecls[name] {
			pos := fd.Recv.Pos()
			if len(fd.Recv.List) > 0 {
				pos = fd.Recv.List[0].Type.Pos()
			}
			switch obj := c.pkg.Scope.Lookup(name); {
			case name == "":
				c.errorf(pos, "invalid receiver type")
			case obj == nil:
				if _, o := Universe.LookupParent(name); o != nil {
					c.errorf(pos, "cannot define new methods on non-local type %s", name)
				} else {
					c.errorf(pos, "undefined: %s", name)
				}
			default:
				c.errorf(pos, "invalid receiver type %s", name)
			}
			// Still check the method body so that its errors are not hidden.
		}
	}
}

// ---------------------------------------------------------------------------
// Lazy resolution of package-level objects

func (c *Checker) objDecl(obj Object) {
	d := c.objMap[obj]
	if d == nil {
		return
	}
	switch c.color[obj] {
	case 2:
		return
	case 1: // a reference to an object that is being resolved
		switch o := obj.(type) {
		case *Const:
			if o.typ == nil {
				c.errorf(o.pos, "initialization cycle: %s refers to itself", o.name)
				o.typ = Typ[Invalid]
			}
		case *Var:
			if o.typ == nil {
				c.errorf(o.pos, "initialization cycle: %s refers to itself", o.name)
				o.typ = Typ[Invalid]
			}
		}
		return // types and functions may be referenced recursively
	}
	c.color[obj] = 1

	saved := c.env
	c.env = environment{scope: c.fileScope}
	if d.scope != nil { // an instance of a generic declaration
		c.env.scope = d.scope
	}
	switch o := obj.(type) {
	case *Const:
		c.constDeclare(o, d)
	case *Var:
		c.varDeclare(o, d)
	case *TypeName:
		c.typeDeclare(o, d)
	case *Func:
		c.funcDeclare(o, d)
	}
	c.env = saved

	c.color[obj] = 2
	for _, v := range d.lhs { // all variables of a multi-value declaration are done
		c.color[v] = 2
	}
}

func (c *Checker) constDeclare(obj *Const, d *declInfo) {
	c.env.iota = constant.MakeInt64(int64(d.iota))
	var typ Type
	if d.typ != nil {
		typ = c.typ(d.typ)
		if isValid(typ) && !isConstType(typ) {
			c.errorf(d.typ.Pos(), "invalid constant type %s", typ)
			typ = Typ[Invalid]
		}
	}
	var x operand
	if d.init != nil {
		c.expr(&x, d.init)
	}
	c.initConst(obj, &x, typ)
}

func (c *Checker) initConst(obj *Const, x *operand, typ Type) {
	if x.mode == invalidMode || !isValid(x.typ) || (typ != nil && !isValid(typ)) {
		obj.typ = Typ[Invalid]
		return
	}
	if x.mode != constantMode {
		c.errorf(x.expr.Pos(), "%s is not constant", x)
		obj.typ = Typ[Invalid]
		return
	}
	if typ != nil {
		c.assignment(x, typ, "constant declaration")
		if x.mode == invalidMode {
			obj.typ = Typ[Invalid]
			return
		}
		obj.typ = typ
	} else {
		obj.typ = x.typ
	}
	obj.Val = x.val
}

func (c *Checker) varDeclare(obj *Var, d *declInfo) {
	var typ Type
	if d.typ != nil {
		typ = c.typ(d.typ)
	}
	if d.lhs != nil { // var a, b [T] = f()
		for _, v := range d.lhs {
			v.typ = typ
		}
		c.initVars(d.lhs, []ast.Expr{d.init}, "variable declaration")
		return
	}
	obj.typ = typ
	if d.init == nil {
		if typ == nil {
			obj.typ = Typ[Invalid]
		}
		return
	}
	var x operand
	c.rawExprHint(&x, d.init, typ)
	c.initVar(obj, &x, "variable declaration")
}

func (c *Checker) typeDeclare(obj *TypeName, d *declInfo) {
	spec := d.tspec
	if obj.tm != nil { // generic: instantiated on demand
		obj.typ = Typ[Invalid]
		c.methodsDone[obj.name] = true
		obj.tm.build()
		return
	}
	if spec.Assign { // alias
		obj.typ = nil
		t := c.typ(spec.Type)
		obj.typ = t
		return
	}
	named := &Named{obj: obj}
	obj.typ = named
	c.named = append(c.named, named)
	rhs := c.typ(spec.Type)
	if !isValid(rhs) {
		rhs = Typ[Invalid]
	}
	named.underlying = rhs

	// Attach the methods declared for this type.
	if obj.parent == c.pkg.Scope {
		c.methodsDone[obj.name] = true
		seen := map[string]*Func{}
		for _, fd := range c.methodDecls[obj.name] {
			mname := fd.Name.Name
			fn := &Func{object: c.newObject(fd.Name), PtrRecv: isStarRecv(fd.Recv)}
			c.info.Defs[fd.Name] = fn
			if mname != "_" {
				if prev := seen[mname]; prev != nil {
					c.errorf(fd.Name.Pos(), "method %s.%s already declared at %s", obj.name, mname, prev.pos)
					continue
				}
				seen[mname] = fn
			}
			c.objMap[fn] = &declInfo{kind: funcDecl, fdecl: fd}
			c.objList = append(c.objList, fn)
			named.methods = append(named.methods, fn)
		}
		c.later(func() {
			st, ok := named.Underlying().(*Struct)
			if !ok {
				return
			}
			for _, m := range named.methods {
				for _, f := range st.fields {
					if f.name == m.name {
						c.errorf(m.pos, "field and method with the same name %s", m.name)
					}
				}
			}
		})
	}
}

func (c *Checker) funcDeclare(obj *Func, d *declInfo) {
	fd := d.fdecl
	if obj.tm != nil { // generic: instantiated on demand
		obj.typ = Typ[Invalid]
		obj.tm.build()
		return
	}
	parent := c.fileScope
	if d.scope != nil {
		parent = d.scope
	}
	fscope := NewScope(parent)
	sig := c.collectSignature(fd.Recv, fd.Type, fscope)
	obj.typ = sig

	if fd.Recv != nil && sig.recv != nil {
		base := sig.recv.typ
		if p, ok := base.(*Pointer); ok {
			base = p.elem
		}
		c.later(func() {
			switch u := under(base).(type) {
			case *Pointer, *Interface:
				c.errorf(fd.Recv.Pos(), "invalid receiver type %s (pointer or interface type)", sig.recv.typ)
			default:
				_ = u
			}
		})
	}
	if fd.Recv == nil && (fd.Name.Name == "init" || fd.Name.Name == "main" && c.pkg.Name == "main") {
		if sig.params.Len() > 0 || sig.results.Len() > 0 {
			c.errorf(fd.Name.Pos(), "func %s must have no arguments and no return values", fd.Name.Name)
		}
	}
	if fd.Body != nil {
		c.bodies = append(c.bodies, &funcBody{sig: sig, body: fd.Body, scope: fscope})
	} else if !c.conf.AllowNoBody {
		c.errorf(fd.Name.Pos(), "missing function body")
	}
}

// funcSig returns the (lazily resolved) signature of f.
func (c *Checker) funcSig(f *Func) *Signature {
	c.objDecl(f)
	if sig, ok := f.typ.(*Signature); ok {
		return sig
	}
	return &Signature{params: NewTuple(), results: NewTuple()}
}

// ---------------------------------------------------------------------------
// Invalid recursive types

func (c *Checker) validTypes() {
	state := map[*Named]int{}
	for _, n := range c.named {
		c.validNamed(n, state)
	}
}

func (c *Checker) validNamed(n *Named, state map[*Named]int) {
	switch state[n] {
	case 2:
		return
	case 1:
		c.errorf(n.obj.pos, "invalid recursive type %s", n.obj.name)
		n.underlying = Typ[Invalid]
		return
	}
	state[n] = 1
	if n.underlying != nil {
		c.validUnder(n.underlying, state)
	}
	state[n] = 2
}

// validUnder follows the types that are embedded by value; pointers, slices,
// maps, channels and functions break the recursion.
func (c *Checker) validUnder(t Type, state map[*Named]int) {
	switch t := t.(type) {
	case *Named:
		c.validNamed(t, state)
	case *Array:
		c.validUnder(t.elem, state)
	case *Struct:
		for _, f := range t.fields {
			c.validUnder(f.typ, state)
		}
	case *Interface:
		for _, e := range t.embeddeds {
			c.validUnder(e, state)
		}
	}
}
