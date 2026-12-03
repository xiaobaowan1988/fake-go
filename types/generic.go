package types

// Generics are implemented by instantiation ("monomorphization"): a generic
// function or type is kept as syntax (a template); each distinct list of type
// arguments produces a clone of the declaration that is type-checked as an
// ordinary declaration in which the type parameter names are bound to the
// type arguments. The interpreter and VM therefore never see a type
// parameter: they run the instances.
//
// Consequences of this template-style design: the body of a generic function
// is only checked when it is instantiated, and inside it operations are
// checked against the actual type arguments rather than against the
// constraints. Constraints are still enforced where type arguments are
// supplied, and signatures are always analysed (with TypeParam types) so that
// type arguments can be inferred from call arguments.

import (
	"strings"

	"github.com/xiaobaowan1988/fake-go/ast"
	"github.com/xiaobaowan1988/fake-go/token"
)

// ---------------------------------------------------------------------------
// Types

// TypeParam is a type parameter. It appears only in the signature of a
// generic declaration while type arguments are being inferred.
type TypeParam struct {
	obj        *TypeName
	index      int
	constraint Type
}

func (t *TypeParam) Underlying() Type { return t }
func (t *TypeParam) String() string   { return t.obj.name }

// Term is one element of a union: T or ~T.
type Term struct {
	Tilde bool
	Typ   Type
}

// Union is a type-set element of a constraint interface: ~int | string.
type Union struct{ terms []*Term }

func (u *Union) Underlying() Type { return u }
func (u *Union) String() string {
	parts := make([]string, len(u.terms))
	for i, t := range u.terms {
		s := t.Typ.String()
		if t.Tilde {
			s = "~" + s
		}
		parts[i] = s
	}
	return strings.Join(parts, " | ")
}

// tset is the type set of a constraint interface.
type tset struct {
	all   bool // every type (no union restricts the set)
	terms []*Term
	comp  bool // all types must be comparable
}

// typeSet computes the type set of an interface from its embedded elements.
func (t *Interface) typeSet() *tset {
	ts := &tset{all: true, comp: t.isComparable}
	for _, e := range t.embeddeds {
		ts.intersect(elemTypeSet(e))
	}
	return ts
}

func elemTypeSet(e Type) *tset {
	switch u := e.Underlying().(type) {
	case *Interface:
		return u.typeSet()
	case *Union:
		res := &tset{}
		for _, t := range u.terms {
			if it, ok := t.Typ.Underlying().(*Interface); ok && !t.Tilde {
				sub := it.typeSet()
				if sub.all {
					return &tset{all: true}
				}
				res.terms = append(res.terms, sub.terms...)
				continue
			}
			res.terms = append(res.terms, t)
		}
		return res
	}
	return &tset{terms: []*Term{{Typ: e}}}
}

func (ts *tset) intersect(o *tset) {
	if o.comp {
		ts.comp = true
	}
	if o.all {
		return
	}
	if ts.all {
		ts.all = false
		ts.terms = o.terms
		return
	}
	var keep []*Term
	for _, x := range ts.terms {
		for _, y := range o.terms {
			if termIncludes(y, x) {
				keep = append(keep, x)
				break
			}
		}
	}
	ts.terms = keep
}

// termIncludes reports whether every type of term x is in term y.
func termIncludes(y, x *Term) bool {
	if y.Tilde {
		return Identical(under(x.Typ), under(y.Typ))
	}
	return !x.Tilde && Identical(x.Typ, y.Typ)
}

func (ts *tset) has(t Type) bool {
	if ts.all {
		return true
	}
	for _, term := range ts.terms {
		if term.Tilde && Identical(under(t), under(term.Typ)) || !term.Tilde && Identical(t, term.Typ) {
			return true
		}
	}
	return false
}

// ---------------------------------------------------------------------------
// Templates

// tmpl is a generic function or type declaration.
type tmpl struct {
	c     *Checker // the checker of the declaring package
	name  string
	names []string   // type parameter names, one per parameter
	cons  []ast.Expr // constraint expression of each type parameter
	fdecl *ast.FuncDecl
	spec  *ast.TypeSpec
	insts []*instance

	built   bool
	tparams []*TypeParam // type parameters as seen by the template signature
	tsig    *Signature   // signature with TypeParam types (functions only)
}

type instance struct {
	targs []Type
	fn    *Func
	typ   *Named
}

// Instance records an instantiated generic function or method together with
// the cloned declaration the checker analysed for it.
type Instance struct {
	Func *Func
	Decl *ast.FuncDecl
}

func newTmpl(c *Checker, name string, tparams *ast.FieldList) *tmpl {
	tm := &tmpl{c: c, name: name}
	for _, f := range tparams.List {
		for _, n := range f.Names {
			tm.names = append(tm.names, n.Name)
			tm.cons = append(tm.cons, f.Type)
		}
	}
	return tm
}

func (tm *tmpl) isFunc() bool { return tm.fdecl != nil }

func (tm *tmpl) kind() string {
	if tm.fdecl != nil {
		return "function"
	}
	return "type"
}

// typIn checks e as a type with scope s as the innermost scope.
func (c *Checker) typIn(s *Scope, e ast.Expr) Type {
	saved := c.env
	c.env = environment{scope: s}
	t := c.typ(e)
	c.env = saved
	return t
}

// bindScope returns a scope in which each name denotes the matching type.
func (c *Checker) bindScope(names []string, targs []Type) *Scope {
	s := NewScope(c.fileScope)
	for i, n := range names {
		if n == "_" || i >= len(targs) {
			continue
		}
		s.Insert(&TypeName{object: object{pkg: c.pkg, name: n, typ: targs[i]}})
	}
	return s
}

// build analyses the declaration with type parameters left abstract: it
// reports errors in the signature, prepares inference, and marks the imports
// used by the (not yet instantiated) body.
func (tm *tmpl) build() {
	if tm.built {
		return
	}
	tm.built = true
	c := tm.c
	s := NewScope(c.fileScope)
	for i, n := range tm.names {
		obj := &TypeName{object: object{pkg: c.pkg, name: n}}
		tp := &TypeParam{obj: obj, index: i}
		obj.typ = tp
		tm.tparams = append(tm.tparams, tp)
		if n != "_" {
			s.Insert(obj)
		}
	}
	for i, ce := range tm.cons {
		tm.tparams[i].constraint = c.typIn(s, ast.CloneExpr(ce))
	}
	saved := c.env
	c.env = environment{scope: s}
	if tm.fdecl != nil {
		cl := ast.CloneFuncDecl(tm.fdecl)
		tm.tsig = c.collectSignature(nil, cl.Type, nil)
		c.markImports(tm.fdecl)
	} else {
		c.typ(ast.CloneExpr(tm.spec.Type))
		for _, fd := range c.methodDecls[tm.name] {
			c.markImports(fd)
		}
	}
	c.env = saved
}

// markImports marks the packages referred to inside n as used.
func (c *Checker) markImports(n ast.Node) {
	ast.Inspect(n, func(x ast.Node) bool {
		if sel, ok := x.(*ast.SelectorExpr); ok {
			if id, ok := sel.X.(*ast.Ident); ok {
				if pn, ok := c.fileScope.Lookup(id.Name).(*PkgName); ok {
					pn.used = true
				}
			}
		}
		return true
	})
}

func hasTypeParam(t Type) bool {
	switch t := t.(type) {
	case *TypeParam:
		return true
	case *Pointer:
		return hasTypeParam(t.elem)
	case *Slice:
		return hasTypeParam(t.elem)
	case *Array:
		return hasTypeParam(t.elem)
	case *Map:
		return hasTypeParam(t.key) || hasTypeParam(t.elem)
	case *Chan:
		return hasTypeParam(t.elem)
	case *Struct:
		for _, f := range t.fields {
			if hasTypeParam(f.typ) {
				return true
			}
		}
	case *Tuple:
		if t != nil {
			for _, v := range t.vars {
				if hasTypeParam(v.typ) {
					return true
				}
			}
		}
	case *Signature:
		return hasTypeParam(t.params) || hasTypeParam(t.results)
	case *Named:
		for _, a := range t.targs {
			if hasTypeParam(a) {
				return true
			}
		}
	case *Union:
		for _, x := range t.terms {
			if hasTypeParam(x.Typ) {
				return true
			}
		}
	}
	return false
}

func anyTypeParam(ts []Type) bool {
	for _, t := range ts {
		if hasTypeParam(t) {
			return true
		}
	}
	return false
}

func identicalLists(a, b []Type) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if !Identical(a[i], b[i]) {
			return false
		}
	}
	return true
}

func instName(base string, targs []Type) string {
	parts := make([]string, len(targs))
	for i, t := range targs {
		parts[i] = t.String()
	}
	return base + "[" + strings.Join(parts, ",") + "]"
}

// ---------------------------------------------------------------------------
// Constraint satisfaction

// satisfies reports why type argument targ does not satisfy the constraint
// ct ("" if it does).
func (c *Checker) satisfies(targ, ct Type) string {
	var iface *Interface
	switch u := under(ct).(type) {
	case *Interface:
		iface = u
	default: // a plain type or union used as a constraint
		iface = &Interface{embeddeds: []Type{ct}}
	}
	if m, why := c.missingMethod(targ, iface); m != nil {
		return why
	}
	ts := iface.typeSet()
	if ts.comp && !comparable(targ) {
		return targ.String() + " is not comparable"
	}
	if !ts.has(targ) {
		if len(ts.terms) == 0 {
			return "empty type set"
		}
		return targ.String() + " missing in " + (&Union{terms: ts.terms}).String()
	}
	return ""
}

// verifyTArgs checks the type arguments against the constraints, reporting
// errors through rep. s is the scope in which the type parameters are bound.
func (rep *Checker) verifyTArgs(tm *tmpl, s *Scope, targs []Type, pos token.Pos) bool {
	d := tm.c
	ok := true
	for i, ce := range tm.cons {
		ct := d.typIn(s, ast.CloneExpr(ce))
		if !isValid(ct) {
			continue
		}
		if why := d.satisfies(targs[i], ct); why != "" {
			rep.errorf(pos, "%s does not satisfy %s (%s)", targs[i], ast.ExprString(ce), why)
			ok = false
		}
	}
	return ok
}

// ---------------------------------------------------------------------------
// Instantiation

// forward lets the checker rep collect errors found while the declaring
// checker d analyses an instance, and finishes the instance's bodies.
func (rep *Checker) finish(d *Checker, nerrs int) {
	if d == rep {
		return
	}
	d.drain()
	for _, e := range d.errs[nerrs:] {
		rep.errorf(e.Pos, "%s", e.Msg)
	}
}

// instantiateType returns the instance of generic type tm for targs.
func (rep *Checker) instantiateType(tm *tmpl, targs []Type, pos token.Pos) Type {
	if len(targs) != len(tm.names) {
		rep.errorf(pos, "got %d type arguments but %s has %d type parameters", len(targs), tm.name, len(tm.names))
		return Typ[Invalid]
	}
	for _, t := range targs {
		if !isValid(t) {
			return Typ[Invalid]
		}
	}
	d := tm.c
	if anyTypeParam(targs) { // placeholder, used only for inference
		obj := &TypeName{object: object{pos: tm.spec.Name.Pos(), pkg: d.pkg, name: instName(tm.name, targs)}}
		n := &Named{obj: obj, origin: tm, targs: targs, underlying: Typ[Invalid]}
		obj.typ = n
		return n
	}
	for _, in := range tm.insts {
		if in.typ != nil && identicalLists(in.targs, targs) {
			return in.typ
		}
	}
	nerrs := len(d.errs)
	tm.build()

	obj := &TypeName{object: object{pos: tm.spec.Name.Pos(), pkg: d.pkg, name: instName(tm.name, targs)}}
	named := &Named{obj: obj, origin: tm, targs: targs}
	obj.typ = named
	obj.parent = d.pkg.Scope
	tm.insts = append(tm.insts, &instance{targs: targs, typ: named})
	d.named = append(d.named, named)

	s := d.bindScope(tm.names, targs)
	if !rep.verifyTArgs(tm, s, targs, pos) {
		named.underlying = Typ[Invalid]
		return named
	}
	rhs := d.typIn(s, ast.CloneExpr(tm.spec.Type))
	if !isValid(rhs) {
		rhs = Typ[Invalid]
	}
	named.underlying = rhs

	// Instantiate the methods declared for the generic type.
	for _, fd := range d.methodDecls[tm.name] {
		cl := ast.CloneFuncDecl(fd)
		rnames := recvTypeParams(cl.Recv)
		if len(rnames) != len(targs) {
			rep.errorf(cl.Recv.Pos(), "receiver declares %d type parameters, but receiver base type declares %d", len(rnames), len(targs))
			continue
		}
		fn := &Func{object: d.newObject(cl.Name), PtrRecv: isStarRecv(cl.Recv)}
		d.info.Defs[cl.Name] = fn
		d.objMap[fn] = &declInfo{kind: funcDecl, fdecl: cl, scope: d.bindScope(rnames, targs)}
		d.objList = append(d.objList, fn)
		named.methods = append(named.methods, fn)
		d.info.Instances = append(d.info.Instances, &Instance{Func: fn, Decl: cl})
	}
	for _, fn := range named.methods {
		d.objDecl(fn)
	}
	rep.finish(d, nerrs)
	return named
}

// recvTypeParams returns the type parameter names declared by a receiver
// such as (s *Stack[K, V]).
func recvTypeParams(recv *ast.FieldList) []string {
	if len(recv.List) == 0 {
		return nil
	}
	t := recv.List[0].Type
	for {
		switch x := t.(type) {
		case *ast.ParenExpr:
			t = x.X
			continue
		case *ast.StarExpr:
			t = x.X
			continue
		case *ast.IndexExpr:
			return identNames([]ast.Expr{x.Index})
		case *ast.IndexListExpr:
			return identNames(x.Indices)
		}
		return nil
	}
}

func identNames(list []ast.Expr) []string {
	out := make([]string, len(list))
	for i, e := range list {
		if id, ok := e.(*ast.Ident); ok {
			out[i] = id.Name
		} else {
			out[i] = "_"
		}
	}
	return out
}

// instantiateFunc returns the instance of generic function tm for targs, or
// nil if the type arguments do not satisfy the constraints.
func (rep *Checker) instantiateFunc(tm *tmpl, targs []Type, pos token.Pos) *Func {
	for _, in := range tm.insts {
		if in.fn != nil && identicalLists(in.targs, targs) {
			return in.fn
		}
	}
	d := tm.c
	nerrs := len(d.errs)
	tm.build()
	s := d.bindScope(tm.names, targs)
	if !rep.verifyTArgs(tm, s, targs, pos) {
		return nil
	}
	cl := ast.CloneFuncDecl(tm.fdecl)
	fn := &Func{object: d.newObject(cl.Name), origin: tm, targs: targs}
	d.info.Defs[cl.Name] = fn
	d.objMap[fn] = &declInfo{kind: funcDecl, fdecl: cl, scope: s}
	d.objList = append(d.objList, fn)
	tm.insts = append(tm.insts, &instance{targs: targs, fn: fn})
	d.info.Instances = append(d.info.Instances, &Instance{Func: fn, Decl: cl})
	d.objDecl(fn)
	rep.finish(d, nerrs)
	return fn
}

// instSig returns the signature of instance fn as seen by a caller.
func (c *Checker) instSig(fn *Func) *Signature {
	sig := c.funcSig(fn)
	return &Signature{params: sig.params, results: sig.results, variadic: sig.variadic}
}

// ---------------------------------------------------------------------------
// Inference

type inferrer struct {
	bind     map[*TypeParam]Type
	conflict *TypeParam
	was      Type
	now      Type
}

func (in *inferrer) unify(p, a Type) {
	if tp, ok := p.(*TypeParam); ok {
		if b, ok := in.bind[tp]; ok {
			if !Identical(b, a) && in.conflict == nil {
				in.conflict, in.was, in.now = tp, b, a
			}
			return
		}
		in.bind[tp] = a
		return
	}
	if !hasTypeParam(p) {
		return
	}
	if pn, ok := p.(*Named); ok {
		if an, ok := a.(*Named); ok && an.origin == pn.origin && pn.origin != nil && len(an.targs) == len(pn.targs) {
			for i := range pn.targs {
				in.unify(pn.targs[i], an.targs[i])
			}
		}
		return
	}
	if an, ok := a.(*Named); ok { // a named argument matches a type literal
		a = an.Underlying()
	}
	switch p := p.(type) {
	case *Pointer:
		if x, ok := a.(*Pointer); ok {
			in.unify(p.elem, x.elem)
		}
	case *Slice:
		if x, ok := a.(*Slice); ok {
			in.unify(p.elem, x.elem)
		}
	case *Array:
		if x, ok := a.(*Array); ok && x.len == p.len {
			in.unify(p.elem, x.elem)
		}
	case *Map:
		if x, ok := a.(*Map); ok {
			in.unify(p.key, x.key)
			in.unify(p.elem, x.elem)
		}
	case *Chan:
		if x, ok := a.(*Chan); ok {
			in.unify(p.elem, x.elem)
		}
	case *Signature:
		if x, ok := a.(*Signature); ok && p.params.Len() == x.params.Len() && p.results.Len() == x.results.Len() {
			for i := 0; i < p.params.Len(); i++ {
				in.unify(p.params.vars[i].typ, x.params.vars[i].typ)
			}
			for i := 0; i < p.results.Len(); i++ {
				in.unify(p.results.vars[i].typ, x.results.vars[i].typ)
			}
		}
	case *Struct:
		if x, ok := a.(*Struct); ok && len(p.fields) == len(x.fields) {
			for i := range p.fields {
				in.unify(p.fields[i].typ, x.fields[i].typ)
			}
		}
	}
}

// untypedRank orders untyped numeric kinds: the "largest" default wins.
func untypedRank(b *Basic) int {
	switch b.kind {
	case UntypedInt:
		return 1
	case UntypedRune:
		return 2
	case UntypedFloat:
		return 3
	}
	return 0
}

// paramTypesFor lists the parameter types matching nargs arguments.
func paramTypesFor(sig *Signature, nargs int, ellipsis bool) []Type {
	var want []Type
	for _, v := range sig.params.vars {
		want = append(want, v.typ)
	}
	if sig.variadic && !ellipsis {
		n := len(want)
		if sl, ok := want[n-1].(*Slice); ok {
			want = want[:n-1]
			for i := n - 1; i < nargs; i++ {
				want = append(want, sl.elem)
			}
		}
	}
	return want
}

// coreTerm returns the single term of constraint ct, if it has exactly one.
func coreTerm(ct Type) (*Term, bool) {
	if ct == nil {
		return nil, false
	}
	if u, ok := under(ct).(*Union); ok {
		if len(u.terms) == 1 {
			return u.terms[0], true
		}
		return nil, false
	}
	it, ok := under(ct).(*Interface)
	if !ok {
		return &Term{Typ: ct}, true
	}
	ts := it.typeSet()
	if !ts.all && len(ts.terms) == 1 {
		return ts.terms[0], true
	}
	return nil, false
}

// inferAndInstantiate infers the missing type arguments of a call of generic
// function tm from the argument operands and returns the instance.
func (c *Checker) inferAndInstantiate(tm *tmpl, explicit []Type, call *ast.CallExpr, args []*operand) *Func {
	tm.build()
	in := &inferrer{bind: map[*TypeParam]Type{}}
	for i, t := range explicit {
		in.bind[tm.tparams[i]] = t
	}
	want := paramTypesFor(tm.tsig, len(args), call.Ellipsis)
	for i, a := range args {
		if a.mode == invalidMode {
			return nil
		}
		if i >= len(want) || isUntyped(a.typ) || a.typ == nil {
			continue
		}
		in.unify(want[i], a.typ)
		if in.conflict != nil {
			c.errorf(a.expr.Pos(), "type %s of %s does not match inferred type %s for %s",
				in.now, ast.ExprString(a.expr), in.was, in.conflict)
			return nil
		}
	}
	// Untyped constants determine a still unbound parameter by default type.
	cand := map[*TypeParam]*Basic{}
	for i, a := range args {
		if i >= len(want) || a.typ == nil || !isUntyped(a.typ) {
			continue
		}
		tp, ok := want[i].(*TypeParam)
		if !ok {
			continue
		}
		if _, bound := in.bind[tp]; bound {
			continue
		}
		b := a.typ.(*Basic)
		if b.kind == UntypedNil {
			continue
		}
		if old := cand[tp]; old == nil || untypedRank(b) > untypedRank(old) {
			cand[tp] = b
		}
	}
	for _, tp := range tm.tparams {
		if b := cand[tp]; b != nil {
			in.bind[tp] = Default(b)
		}
	}
	// Core types: S ~[]E binds E once S is known.
	for changed := true; changed; {
		changed = false
		before := len(in.bind)
		for _, tp := range tm.tparams {
			b, ok := in.bind[tp]
			if !ok {
				continue
			}
			if core, ok := coreTerm(tp.constraint); ok && hasTypeParam(core.Typ) {
				if core.Tilde {
					b = under(b)
				}
				in.unify(core.Typ, b)
			}
		}
		if len(in.bind) != before {
			changed = true
		}
	}
	targs := make([]Type, len(tm.tparams))
	for i, tp := range tm.tparams {
		t, ok := in.bind[tp]
		if !ok {
			c.errorf(call.Rparen, "in call to %s, cannot infer %s", ast.ExprString(call.Fun), tp)
			return nil
		}
		targs[i] = t
	}
	return c.instantiateFunc(tm, targs, call.Fun.Pos())
}

// ---------------------------------------------------------------------------
// Hooks used by the expression checker

// recordInst notes that the function expression e denotes instance fn.
func (c *Checker) recordInst(e ast.Expr, fn *Func) {
	sig := c.instSig(fn)
	c.info.Types[e] = TypeAndValue{Type: sig}
	e = unparen(e)
	c.info.Insts[e] = fn
	c.info.Types[e] = TypeAndValue{Type: sig}
	switch f := e.(type) {
	case *ast.Ident:
		c.info.Uses[f] = fn
	case *ast.SelectorExpr:
		c.info.Uses[f.Sel] = fn
	case *ast.IndexExpr:
		c.recordInst(f.X, fn)
	case *ast.IndexListExpr:
		c.recordInst(f.X, fn)
	}
}

// instExpr handles F[A, B] and T[A, B]. x is the (possibly already evaluated)
// operand for the base expression.
func (c *Checker) instExpr(x *operand, e ast.Expr, base ast.Expr, idx []ast.Expr) {
	if x.mode != genericMode {
		if x.mode != invalidMode {
			c.errorf(base.Pos(), "%s is not a generic function or type", ast.ExprString(base))
		}
		c.useTypes(idx)
		x.mode = invalidMode
		return
	}
	tm := x.gen
	targs := append([]Type(nil), x.targs...)
	for _, ie := range idx {
		targs = append(targs, c.typ(ie))
	}
	x.gen, x.targs = nil, nil
	if !tm.isFunc() {
		t := c.instantiateType(tm, targs, e.Pos())
		if isValid(t) {
			x.mode, x.typ = typexpr, t
		} else {
			x.mode = invalidMode
		}
		return
	}
	switch {
	case len(targs) > len(tm.names):
		c.errorf(idx[len(idx)-1].Pos(), "got %d type arguments but %s has %d type parameters", len(targs), tm.name, len(tm.names))
		x.mode = invalidMode
	case len(targs) < len(tm.names): // the rest is inferred at the call
		x.mode, x.gen, x.targs = genericMode, tm, targs
	default:
		for _, t := range targs {
			if !isValid(t) {
				x.mode = invalidMode
				return
			}
		}
		fn := c.instantiateFunc(tm, targs, e.Pos())
		if fn == nil {
			x.mode = invalidMode
			return
		}
		c.recordInst(e, fn)
		x.mode, x.typ, x.val = value, c.instSig(fn), nil
	}
}

func (c *Checker) useTypes(list []ast.Expr) {
	for _, e := range list {
		c.typ(e)
	}
}

// genericCall infers and instantiates the generic function in x for call e;
// afterwards x denotes the instance. args are the evaluated arguments.
func (c *Checker) genericCall(x *operand, e *ast.CallExpr, args []*operand) {
	tm := x.gen
	explicit := x.targs
	x.gen, x.targs = nil, nil
	fn := c.inferAndInstantiate(tm, explicit, e, args)
	if fn == nil {
		x.mode = invalidMode
		return
	}
	c.recordInst(e.Fun, fn)
	x.mode, x.typ, x.val = value, c.instSig(fn), nil
}
