package interp

import (
	"fmt"
	"go/constant"
	"math"

	"github.com/xiaobaowan1988/fake-go/ast"
	"github.com/xiaobaowan1988/fake-go/token"
	"github.com/xiaobaowan1988/fake-go/types"
)

func unparen(e ast.Expr) ast.Expr {
	for {
		p, ok := e.(*ast.ParenExpr)
		if !ok {
			return e
		}
		e = p.X
	}
}

// constValue converts a constant recorded by the checker to a Value.
func (in *Interp) constValue(e ast.Expr, tv types.TypeAndValue) Value {
	if v, ok := in.consts[e]; ok {
		return v
	}
	t := types.Default(tv.Type)
	cv := tv.Value
	var v Value
	if b, ok := under(t).(*types.Basic); ok {
		switch {
		case b.Info()&types.IsBoolean != 0:
			v = constant.BoolVal(cv)
		case b.Info()&types.IsString != 0:
			v = constant.StringVal(cv)
		case b.Info()&types.IsUnsigned != 0:
			u, _ := constant.Uint64Val(constant.ToInt(cv))
			v = u
		case b.Info()&types.IsInteger != 0:
			i, _ := constant.Int64Val(constant.ToInt(cv))
			v = i
		case b.Info()&types.IsFloat != 0:
			f, _ := constant.Float64Val(cv)
			v = wrapFloat(f, b.Kind())
		}
	}
	if v == nil {
		switch cv.Kind() {
		case constant.Bool:
			v = constant.BoolVal(cv)
		case constant.String:
			v = constant.StringVal(cv)
		case constant.Int:
			v, _ = constant.Int64Val(cv)
		default:
			v, _ = constant.Float64Val(cv)
		}
	}
	in.consts[e] = v
	return v
}

// eval evaluates a single-valued expression.
func (in *Interp) eval(e ast.Expr, env *Env) Value {
	if tv, ok := in.info.Types[e]; ok && tv.Value != nil {
		return in.constValue(e, tv)
	}
	switch e := e.(type) {
	case *ast.ParenExpr:
		return in.eval(e.X, env)
	case *ast.Ident:
		switch o := in.info.Uses[e].(type) {
		case *types.Var:
			return in.cellOf(o, env).V
		case *types.Func:
			return in.funcValue(o)
		case *types.Nil:
			if tv, ok := in.info.Types[e]; ok {
				if b, ok := tv.Type.(*types.Basic); !ok || b.Kind() != types.UntypedNil {
					return zeroValue(tv.Type)
				}
			}
			return nil
		}
	case *ast.FuncLit:
		sig := under(in.typeOf(e)).(*types.Signature)
		return &Closure{name: "func literal", ftype: e.Type, body: e.Body, sig: sig, env: env}
	case *ast.CompositeLit:
		return in.compositeLit(e, env)
	case *ast.SelectorExpr:
		return in.selector(e, env)
	case *ast.IndexExpr:
		if fn := in.info.Insts[e]; fn != nil { // F[int]: an instantiated generic function
			return in.funcValue(fn)
		}
		return in.index(e, env)
	case *ast.IndexListExpr:
		return in.funcValue(in.info.Insts[e])
	case *ast.SliceExpr:
		return in.sliceExpr(e, env)
	case *ast.TypeAssertExpr:
		return in.typeAssert(e, env, false)[0]
	case *ast.CallExpr:
		res := in.callExpr(e, env)
		switch len(res) {
		case 0:
			return nil
		case 1:
			return res[0]
		}
		return Tuple(res)
	case *ast.StarExpr:
		p := in.eval(e.X, env)
		return in.deref(p, under(in.typeOf(e.X)).(*types.Pointer).Elem())
	case *ast.UnaryExpr:
		return in.unary(e, env)
	case *ast.BinaryExpr:
		return in.binary(e, env)
	}
	panic(fmt.Sprintf("interp: cannot evaluate %T %s", e, ast.ExprString(e)))
}

// ---------------------------------------------------------------------------
// Pointers and locations

// deref loads the value a non-nil pointer p to a value of type elem points to.
func (in *Interp) deref(p Value, elem types.Type) Value {
	if p == nil {
		in.nilDeref()
	}
	if isAgg(elem) {
		return p // the object is its own address
	}
	switch p := p.(type) {
	case *Cell:
		return p.V
	case Ref:
		return *in.slot(p)
	}
	panic(fmt.Sprintf("interp: deref of %T", p))
}

func (in *Interp) slot(r Ref) *Value {
	switch o := r.Owner.(type) {
	case *StructVal:
		return &o.Fields[r.Idx]
	case *ArrayVal:
		return &o.Elems[r.Idx]
	case *backing:
		return &o.elems[r.Idx]
	}
	panic("interp: bad Ref")
}

type loc struct {
	cell  *Cell
	owner any // *StructVal, *ArrayVal or *backing
	idx   int
	m     *MapVal
	key   Value
	isMap bool
	agg   Value // the aggregate itself (assignment through a pointer to it)
	blank bool
	t     types.Type
}

func (in *Interp) get(l loc) Value {
	switch {
	case l.blank:
		return nil
	case l.cell != nil:
		return l.cell.V
	case l.isMap:
		v, ok := l.m.get(l.key)
		if !ok {
			return zeroValue(l.t)
		}
		return v
	case l.owner != nil:
		return *in.slot(Ref{l.owner, l.idx})
	}
	return l.agg
}

// set stores v (already converted for the location's type).
func (in *Interp) set(l loc, v Value) {
	switch {
	case l.blank:
	case l.cell != nil:
		l.cell.V = merge(l.cell.V, v, l.t)
	case l.isMap:
		if l.m == nil {
			panic(&Panic{Val: &Iface{T: in.rtErrT, V: &StructVal{Fields: []Value{"assignment to entry in nil map"}}}})
		}
		l.m.set(l.key, copyAs(v, l.t))
	case l.owner != nil:
		p := in.slot(Ref{l.owner, l.idx})
		*p = merge(*p, v, l.t)
	default:
		copyInto(l.agg, v, l.t)
	}
}

func (in *Interp) locate(e ast.Expr, env *Env) loc {
	switch e := e.(type) {
	case *ast.ParenExpr:
		return in.locate(e.X, env)
	case *ast.Ident:
		if e.Name == "_" {
			return loc{blank: true}
		}
		obj := in.info.Uses[e]
		if obj == nil {
			obj = in.info.Defs[e]
		}
		v := obj.(*types.Var)
		return loc{cell: in.cellOf(v, env), t: v.Type()}
	case *ast.SelectorExpr:
		if sel, ok := in.info.Selections[e]; ok && sel.Kind == types.FieldVal {
			_, _, parent, idx := in.fieldAccess(e, sel, env)
			return loc{owner: parent, idx: idx, t: in.typeOf(e)}
		}
		v := in.info.Uses[e.Sel].(*types.Var)
		return loc{cell: in.cellOf(v, env), t: v.Type()}
	case *ast.IndexExpr:
		xt := in.typeOf(e.X)
		x := in.eval(e.X, env)
		if mt, ok := under(xt).(*types.Map); ok {
			return in.locIndex(x, in.evalAs(e.Index, mt.Key(), env), xt)
		}
		return in.locIndex(x, in.eval(e.Index, env), xt)
	case *ast.StarExpr:
		return in.locDeref(in.eval(e.X, env), under(in.typeOf(e.X)).(*types.Pointer).Elem())
	}
	panic(fmt.Sprintf("interp: cannot assign to %s", ast.ExprString(e)))
}

// addrOf evaluates &e.
func (in *Interp) addrOf(e ast.Expr, env *Env) Value {
	e = unparen(e)
	if cl, ok := e.(*ast.CompositeLit); ok {
		v := in.compositeLit(cl, env)
		if isAgg(in.typeOf(cl)) {
			return v
		}
		return &Cell{v}
	}
	return in.locAddr(in.locate(e, env))
}

// locAddr converts a location into a pointer value.
func (in *Interp) locAddr(l loc) Value {
	switch {
	case l.cell != nil:
		if isAgg(l.t) {
			return l.cell.V
		}
		return l.cell
	case l.owner != nil:
		if isAgg(l.t) {
			return *in.slot(Ref{l.owner, l.idx})
		}
		return Ref{l.owner, l.idx}
	case l.agg != nil:
		return l.agg
	}
	panic("interp: cannot take the address of this location")
}

// ---------------------------------------------------------------------------
// Selectors, methods

// walkFields follows a path of (possibly embedded) field indices.
func (in *Interp) walkFields(base Value, t types.Type, path []int) (Value, types.Type, *StructVal, int) {
	var parent *StructVal
	idx := -1
	for _, i := range path {
		if p, ok := under(t).(*types.Pointer); ok {
			t = p.Elem()
		}
		if base == nil {
			in.nilDeref()
		}
		sv := base.(*StructVal)
		parent, idx = sv, i
		base = sv.Fields[i]
		t = under(t).(*types.Struct).Field(i).Type()
	}
	return base, t, parent, idx
}

func (in *Interp) fieldAccess(e *ast.SelectorExpr, sel *types.Selection, env *Env) (Value, types.Type, *StructVal, int) {
	base := in.eval(e.X, env)
	v, t, parent, idx := in.walkFields(base, in.typeOf(e.X), sel.Index)
	return v, t, parent, idx
}

func (in *Interp) selector(e *ast.SelectorExpr, env *Env) Value {
	if sel, ok := in.info.Selections[e]; ok {
		if sel.Kind == types.FieldVal {
			v, _, _, _ := in.fieldAccess(e, sel, env)
			return v
		}
		fn, recv := in.methodTarget(e, sel, env)
		return &Bound{fn: fn, recv: recv}
	}
	switch o := in.info.Uses[e.Sel].(type) {
	case *types.Var:
		return in.cellOf(o, env).V
	case *types.Func:
		return in.funcValue(o)
	}
	panic(fmt.Sprintf("interp: cannot evaluate selector %s", ast.ExprString(e)))
}

// methodTarget resolves x.M to the function and its receiver value.
func (in *Interp) methodTarget(e *ast.SelectorExpr, sel *types.Selection, env *Env) (Value, Value) {
	base := in.eval(e.X, env)
	xt := in.typeOf(e.X)
	fn := sel.Obj.(*types.Func)
	addr := func() Value { return in.addrOf(e.X, env) }
	return in.resolveMethod(base, xt, sel.Index, fn, addr)
}

func (in *Interp) resolveMethod(base Value, t types.Type, path []int, fn *types.Func, addr func() Value) (Value, Value) {
	base, t, parent, idx := in.walkFields(base, t, path)
	if types.IsInterface(t) {
		iv, _ := base.(*Iface)
		if iv == nil {
			in.nilDeref()
		}
		return in.dynMethod(iv, fn.Name())
	}
	ptr, isPtr := under(t).(*types.Pointer)
	target := in.funcValue(fn)
	if fn.PtrRecv {
		switch {
		case isPtr:
			return target, base
		case isAgg(t):
			return target, base
		case parent != nil:
			return target, Ref{parent, idx}
		default:
			return target, addr()
		}
	}
	if isPtr {
		return target, copyAs(in.deref(base, ptr.Elem()), ptr.Elem())
	}
	return target, copyAs(base, t)
}

// dynMethod finds method name of the dynamic type of an interface value.
func (in *Interp) dynMethod(iv *Iface, name string) (Value, Value) {
	obj, path, _ := types.LookupFieldOrMethod(iv.T, name)
	fn, ok := obj.(*types.Func)
	if !ok {
		panic(fmt.Sprintf("interp: %s has no method %s", typeString(iv.T), name))
	}
	return in.resolveMethod(iv.V, iv.T, path, fn, func() Value {
		panic("interp: cannot take the address of a value in an interface")
	})
}

// ---------------------------------------------------------------------------
// Index, slice

func (in *Interp) evalIndex(e ast.Expr, env *Env, n int) int {
	i := toInt(in.eval(e, env))
	if i < 0 {
		in.rtPanic("index out of range [%d]", i)
	}
	if i >= int64(n) {
		in.rtPanic("index out of range [%d] with length %d", i, n)
	}
	return int(i)
}

func (in *Interp) index(e *ast.IndexExpr, env *Env) Value {
	xt := in.typeOf(e.X)
	x := in.eval(e.X, env)
	if mt, ok := under(xt).(*types.Map); ok {
		return in.indexVal(x, in.evalAs(e.Index, mt.Key(), env), xt)
	}
	return in.indexVal(x, in.eval(e.Index, env), xt)
}

func (in *Interp) sliceExpr(e *ast.SliceExpr, env *Env) Value {
	x := in.eval(e.X, env)
	bound := func(b ast.Expr) *int {
		if b == nil {
			return nil
		}
		n := int(toInt(in.eval(b, env)))
		return &n
	}
	return in.sliceVal(x, in.typeOf(e.X), bound(e.Low), bound(e.High), bound(e.Max))
}

// sliceVal computes x[lo:hi:max] (nil bounds are absent).
func (in *Interp) sliceVal(x Value, xt types.Type, loP, hiP, maxP *int) Value {
	get := func(b *int, def int) int {
		if b == nil {
			return def
		}
		return *b
	}
	var s Slice
	kind := "capacity"
	switch under(xt).(type) {
	case *types.Basic:
		str := x.(string)
		lo, hi := get(loP, 0), get(hiP, len(str))
		if hi < 0 || hi > len(str) {
			in.rtPanic("slice bounds out of range [:%d] with length %d", hi, len(str))
		}
		if lo < 0 || lo > hi {
			in.rtPanic("slice bounds out of range [%d:%d]", lo, hi)
		}
		return str[lo:hi]
	case *types.Slice:
		s = x.(Slice)
	case *types.Array:
		av := x.(*ArrayVal)
		s = Slice{base: &backing{av.Elems}, len: len(av.Elems), cap: len(av.Elems)}
		kind = "length"
	case *types.Pointer:
		av, _ := x.(*ArrayVal)
		if av == nil {
			in.nilDeref()
		}
		s = Slice{base: &backing{av.Elems}, len: len(av.Elems), cap: len(av.Elems)}
		kind = "length"
	}
	lo, hi, max := get(loP, 0), get(hiP, s.len), get(maxP, s.cap)
	if maxP != nil && (max < 0 || max > s.cap) {
		in.rtPanic("slice bounds out of range [::%d] with capacity %d", max, s.cap)
	}
	if hi < 0 || hi > max {
		in.rtPanic("slice bounds out of range [:%d] with %s %d", hi, kind, max)
	}
	if lo < 0 || lo > hi {
		in.rtPanic("slice bounds out of range [%d:%d]", lo, hi)
	}
	if s.base == nil {
		return Slice{}
	}
	// Slots beyond len that were never written hold nil: materialise them.
	if hi > s.len {
		et := sliceElemType(xt)
		for i := s.off + s.len; i < s.off+hi; i++ {
			if s.base.elems[i] == nil {
				s.base.elems[i] = zeroValue(et)
			}
		}
	}
	return Slice{base: s.base, off: s.off + lo, len: hi - lo, cap: max - lo}
}

func sliceElemType(t types.Type) types.Type {
	switch u := under(t).(type) {
	case *types.Slice:
		return u.Elem()
	case *types.Array:
		return u.Elem()
	case *types.Pointer:
		return under(u.Elem()).(*types.Array).Elem()
	}
	return types.Typ[types.Invalid]
}

// ---------------------------------------------------------------------------
// Composite literals

func (in *Interp) compositeLit(e *ast.CompositeLit, env *Env) Value {
	t := in.typeOf(e)
	if p, ok := under(t).(*types.Pointer); ok { // elided &T in a literal of []*T
		inner := in.buildLit(e, p.Elem(), env)
		if isAgg(p.Elem()) {
			return inner
		}
		return &Cell{inner}
	}
	return in.buildLit(e, t, env)
}

func (in *Interp) buildLit(e *ast.CompositeLit, t types.Type, env *Env) Value {
	switch u := under(t).(type) {
	case *types.Struct:
		sv := zeroValue(t).(*StructVal)
		for i, el := range e.Elts {
			if kv, ok := el.(*ast.KeyValueExpr); ok {
				name := kv.Key.(*ast.Ident).Name
				for j := 0; j < u.NumFields(); j++ {
					if u.Field(j).Name() == name {
						sv.Fields[j] = in.evalAs(kv.Value, u.Field(j).Type(), env)
					}
				}
			} else {
				sv.Fields[i] = in.evalAs(el, u.Field(i).Type(), env)
			}
		}
		return sv
	case *types.Array:
		av := zeroValue(t).(*ArrayVal)
		in.fillElems(e, av.Elems, u.Elem(), env)
		return av
	case *types.Slice:
		n := 0
		next := 0
		for _, el := range e.Elts {
			if kv, ok := el.(*ast.KeyValueExpr); ok {
				next = int(toInt(in.eval(kv.Key, env)))
			}
			next++
			if next > n {
				n = next
			}
		}
		elems := make([]Value, n)
		for i := range elems {
			elems[i] = nil
		}
		in.fillElems(e, elems, u.Elem(), env)
		for i, v := range elems {
			if v == nil {
				elems[i] = zeroValue(u.Elem())
			}
		}
		return mkSlice(elems)
	case *types.Map:
		m := newMap(u.Key())
		for _, el := range e.Elts {
			kv := el.(*ast.KeyValueExpr)
			k := in.evalAs(kv.Key, u.Key(), env)
			m.set(k, in.evalAs(kv.Value, u.Elem(), env))
		}
		return m
	}
	panic(fmt.Sprintf("interp: composite literal of %s", typeString(t)))
}

func (in *Interp) fillElems(e *ast.CompositeLit, elems []Value, et types.Type, env *Env) {
	next := 0
	for _, el := range e.Elts {
		val := el
		if kv, ok := el.(*ast.KeyValueExpr); ok {
			next = int(toInt(in.eval(kv.Key, env)))
			val = kv.Value
		}
		elems[next] = in.evalAs(val, et, env)
		next++
	}
}

// ---------------------------------------------------------------------------
// Type assertions

func (in *Interp) matches(iv *Iface, t types.Type) bool {
	if types.IsInterface(t) {
		return types.Implements(iv.T, t)
	}
	return types.Identical(iv.T, t)
}

func (in *Interp) typeAssert(e *ast.TypeAssertExpr, env *Env, commaOk bool) []Value {
	return in.assertVal(in.eval(e.X, env), in.typeOf(e.X), in.typeOf(e.Type), commaOk)
}

// assertVal implements x.(T) for an interface value x of static type src.
func (in *Interp) assertVal(v Value, src, T types.Type, commaOk bool) []Value {
	iv, _ := v.(*Iface)
	ok := iv != nil && in.matches(iv, T)
	if commaOk {
		if !ok {
			return []Value{zeroValue(T), false}
		}
		return []Value{in.unbox(iv, T), true}
	}
	if !ok {
		var msg string
		switch {
		case iv == nil:
			msg = fmt.Sprintf("interface conversion: interface is nil, not %s", typeString(T))
		case types.IsInterface(T):
			msg = fmt.Sprintf("interface conversion: %s is not %s: missing method %s", typeString(iv.T), typeString(T), in.missingMethodName(iv.T, T))
		default:
			msg = fmt.Sprintf("interface conversion: %s is %s, not %s", typeString(src), typeString(iv.T), typeString(T))
		}
		panic(&Panic{Val: &Iface{T: in.rtErrT, V: &StructVal{Fields: []Value{msg}}}})
	}
	return []Value{in.unbox(iv, T)}
}

func (in *Interp) missingMethodName(dyn, iface types.Type) string {
	it := under(iface).(*types.Interface)
	for i := 0; i < it.NumMethods(); i++ {
		if obj, _, _ := types.LookupFieldOrMethod(dyn, it.Method(i).Name()); obj == nil {
			return it.Method(i).Name()
		}
	}
	return "?"
}

func (in *Interp) unbox(iv *Iface, t types.Type) Value {
	if types.IsInterface(t) {
		return iv
	}
	return copyAs(iv.V, t)
}

// ---------------------------------------------------------------------------
// Calls

func (in *Interp) callExpr(call *ast.CallExpr, env *Env) []Value {
	if tv, ok := in.info.Types[call.Fun]; ok && tv.IsType {
		return []Value{in.conversion(call, tv.Type, env)}
	}
	if id, ok := unparen(call.Fun).(*ast.Ident); ok {
		if b, ok := in.info.Uses[id].(*types.Builtin); ok {
			return in.builtin(b.ID, call, env)
		}
	}
	fn, recv, hasRecv, args := in.prepareCall(call, env)
	return in.callWith(fn, recv, hasRecv, args)
}

func (in *Interp) callMulti(call *ast.CallExpr, env *Env) []Value { return in.callExpr(call, env) }

// prepareCall evaluates the callee and the arguments of a call.
func (in *Interp) prepareCall(call *ast.CallExpr, env *Env) (fn, recv Value, hasRecv bool, args []Value) {
	fun := unparen(call.Fun)
	if se, ok := fun.(*ast.SelectorExpr); ok {
		if sel, ok := in.info.Selections[se]; ok && sel.Kind == types.MethodVal {
			fn, recv = in.methodTarget(se, sel, env)
			hasRecv = true
		}
	}
	if !hasRecv {
		fn = in.eval(fun, env)
	}
	sig := under(in.typeOf(call.Fun)).(*types.Signature)
	args = in.evalArgs(call, sig, env)
	return
}

func (in *Interp) evalArgs(call *ast.CallExpr, sig *types.Signature, env *Env) []Value {
	params := sig.Params()
	n := params.Len()
	target := func(i int) types.Type {
		if sig.Variadic() && i >= n-1 {
			if call.Ellipsis {
				return params.At(n - 1).Type()
			}
			return params.At(n - 1).Type().(*types.Slice).Elem()
		}
		return params.At(i).Type()
	}
	var vals []Value
	if len(call.Args) == 1 {
		if tup, ok := in.info.Types[call.Args[0]].Type.(*types.Tuple); ok && tup.Len() > 1 {
			res := in.callMulti(unparen(call.Args[0]).(*ast.CallExpr), env)
			for i, v := range res {
				vals = append(vals, in.convertAssign(v, tup.At(i).Type(), target(i)))
			}
		}
	}
	if vals == nil {
		for i, a := range call.Args {
			vals = append(vals, in.evalAs(a, target(i), env))
		}
	}
	if sig.Variadic() && !call.Ellipsis {
		fixed := n - 1
		var extra Slice
		if len(vals) > fixed {
			extra = mkSlice(append([]Value(nil), vals[fixed:]...))
		}
		vals = append(vals[:fixed:fixed], extra)
	}
	return vals
}

// ---------------------------------------------------------------------------
// Conversions

func (in *Interp) conversion(call *ast.CallExpr, to types.Type, env *Env) Value {
	arg := call.Args[0]
	if in.isNilIdent(arg) {
		return zeroValue(to)
	}
	v := in.eval(arg, env)
	from := in.typeOf(arg)
	return in.convert(v, from, to)
}

func (in *Interp) convert(v Value, from, to types.Type) Value {
	if types.IsInterface(to) {
		return in.convertAssign(v, from, to)
	}
	fu, tu := under(from), under(to)
	switch tb := tu.(type) {
	case *types.Basic:
		fb, _ := fu.(*types.Basic)
		switch {
		case tb.Info()&types.IsString != 0:
			switch {
			case fb != nil && fb.Info()&types.IsInteger != 0:
				r := toInt(v)
				if fb.Info()&types.IsUnsigned != 0 && toUint(v) > math.MaxInt32 {
					r = 0xFFFD
				}
				if r < 0 || r > 0x10FFFF {
					r = 0xFFFD
				}
				return string(rune(r))
			case fb != nil:
				return v
			}
			if s, ok := fu.(*types.Slice); ok {
				if isIntegerT(s.Elem()) && basicKind(s.Elem()) == types.Uint8 {
					return bytesToString(v.(Slice))
				}
				return runesToString(v.(Slice))
			}
		case tb.Info()&types.IsFloat != 0:
			return wrapFloat(toFloat(v), tb.Kind())
		case tb.Info()&types.IsUnsigned != 0:
			if f, ok := v.(float64); ok {
				return wrapUint(uint64(floatToInt(f)), tb.Kind())
			}
			return wrapUint(toUint(v), tb.Kind())
		case tb.Info()&types.IsInteger != 0:
			if f, ok := v.(float64); ok {
				return wrapInt(floatToInt(f), tb.Kind())
			}
			return wrapInt(toInt(v), tb.Kind())
		}
		return v
	case *types.Slice:
		if fb, ok := fu.(*types.Basic); ok && fb.Info()&types.IsString != 0 {
			if basicKind(tb.Elem()) == types.Uint8 {
				return stringToBytes(v.(string))
			}
			return stringToRunes(v.(string))
		}
	}
	return copyAs(v, to)
}

func bytesToString(s Slice) string {
	b := make([]byte, s.len)
	for i, v := range s.elems() {
		b[i] = byte(v.(uint64))
	}
	return string(b)
}

func runesToString(s Slice) string {
	r := make([]rune, s.len)
	for i, v := range s.elems() {
		r[i] = rune(v.(int64))
	}
	return string(r)
}

func stringToBytes(s string) Slice {
	vs := make([]Value, len(s))
	for i := 0; i < len(s); i++ {
		vs[i] = uint64(s[i])
	}
	return mkSlice(vs)
}

func stringToRunes(s string) Slice {
	var vs []Value
	for _, r := range s {
		vs = append(vs, int64(r))
	}
	if vs == nil {
		vs = []Value{}
	}
	return mkSlice(vs)
}

// ---------------------------------------------------------------------------
// Operators

func (in *Interp) isNilVal(v Value, t types.Type) bool {
	if _, ok := under(t).(*types.Slice); ok {
		return v.(Slice).base == nil
	}
	return v == nil
}

func (in *Interp) unary(e *ast.UnaryExpr, env *Env) Value {
	switch e.Op {
	case token.AND:
		return in.addrOf(e.X, env)
	case token.ARROW:
		v, _ := in.chanRecv(asChan(in.eval(e.X, env)))
		return v
	}
	x := in.eval(e.X, env)
	t := in.typeOf(e)
	b := under(t).(*types.Basic)
	switch e.Op {
	case token.NOT:
		return !x.(bool)
	case token.ADD:
		return x
	case token.SUB:
		switch {
		case b.Info()&types.IsFloat != 0:
			return -x.(float64)
		case b.Info()&types.IsUnsigned != 0:
			return wrapUint(-x.(uint64), b.Kind())
		default:
			return wrapInt(-x.(int64), b.Kind())
		}
	case token.XOR:
		if b.Info()&types.IsUnsigned != 0 {
			return wrapUint(^x.(uint64), b.Kind())
		}
		return wrapInt(^x.(int64), b.Kind())
	}
	panic("interp: bad unary operator " + e.Op.String())
}

func (in *Interp) binary(e *ast.BinaryExpr, env *Env) Value {
	switch e.Op {
	case token.LAND:
		if !in.eval(e.X, env).(bool) {
			return false
		}
		return in.eval(e.Y, env)
	case token.LOR:
		if in.eval(e.X, env).(bool) {
			return true
		}
		return in.eval(e.Y, env)
	case token.EQL, token.NEQ, token.LSS, token.LEQ, token.GTR, token.GEQ:
		return in.comparison(e, env)
	}
	x := in.eval(e.X, env)
	y := in.eval(e.Y, env)
	if e.Op == token.SHL || e.Op == token.SHR {
		return in.shift(e.Op, x, y, in.typeOf(e.X), in.typeOf(e.Y))
	}
	return in.arith(e.Op, x, y, in.typeOf(e))
}

func (in *Interp) comparison(e *ast.BinaryExpr, env *Env) Value {
	xnil, ynil := in.isNilIdent(e.X), in.isNilIdent(e.Y)
	if xnil || ynil {
		other, ot := e.X, in.typeOf(e.X)
		if xnil {
			other, ot = e.Y, in.typeOf(e.Y)
		}
		isNil := in.isNilVal(in.eval(other, env), ot)
		if e.Op == token.EQL {
			return isNil
		}
		return !isNil
	}
	x, y := in.eval(e.X, env), in.eval(e.Y, env)
	xt, yt := in.typeOf(e.X), in.typeOf(e.Y)
	if xi, yi := types.IsInterface(xt), types.IsInterface(yt); xi != yi {
		if xi {
			y, yt = in.convertAssign(y, yt, xt), xt
		} else {
			x, xt = in.convertAssign(x, xt, yt), yt
		}
	}
	return in.compare(e.Op, x, y, xt)
}

func (in *Interp) compare(op token.Type, x, y Value, t types.Type) bool {
	switch op {
	case token.EQL:
		return in.equal(x, y, t)
	case token.NEQ:
		return !in.equal(x, y, t)
	}
	var c int // -1, 0, 1
	switch xv := x.(type) {
	case int64:
		c = cmp3(xv < y.(int64), xv > y.(int64))
	case uint64:
		c = cmp3(xv < y.(uint64), xv > y.(uint64))
	case float64:
		yv := y.(float64)
		if math.IsNaN(xv) || math.IsNaN(yv) {
			return false
		}
		c = cmp3(xv < yv, xv > yv)
	case string:
		c = cmp3(xv < y.(string), xv > y.(string))
	}
	switch op {
	case token.LSS:
		return c < 0
	case token.LEQ:
		return c <= 0
	case token.GTR:
		return c > 0
	}
	return c >= 0
}

func cmp3(lt, gt bool) int {
	switch {
	case lt:
		return -1
	case gt:
		return 1
	}
	return 0
}

// equal implements == for values of static type t; comparing uncomparable
// dynamic types inside interfaces panics like Go.
func (in *Interp) equal(x, y Value, t types.Type) bool {
	if types.IsInterface(t) {
		xi, _ := x.(*Iface)
		yi, _ := y.(*Iface)
		if xi != nil && yi != nil && types.Identical(xi.T, yi.T) {
			switch under(xi.T).(type) {
			case *types.Slice, *types.Map, *types.Signature:
				in.rtPanic("comparing uncomparable type %s", typeString(xi.T))
			}
		}
	}
	return eqTyped(x, y, t)
}

func (in *Interp) shift(op token.Type, x, y Value, xt, yt types.Type) Value {
	var n uint64
	if isUnsignedT(yt) {
		n = y.(uint64)
	} else {
		s := toInt(y)
		if s < 0 {
			in.rtPanic("negative shift amount")
		}
		n = uint64(s)
	}
	b := under(xt).(*types.Basic)
	if b.Info()&types.IsUnsigned != 0 {
		v := x.(uint64)
		switch {
		case op == token.SHL && n >= 64:
			return uint64(0)
		case op == token.SHL:
			return wrapUint(v<<n, b.Kind())
		case n >= 64:
			return uint64(0)
		}
		return v >> n
	}
	v := toInt(x)
	switch {
	case op == token.SHL && n >= 64:
		return int64(0)
	case op == token.SHL:
		return wrapInt(v<<n, b.Kind())
	case n >= 64:
		if v < 0 {
			return int64(-1)
		}
		return int64(0)
	}
	return v >> n
}

// arith implements the binary arithmetic operators for operands of type t.
func (in *Interp) arith(op token.Type, x, y Value, t types.Type) Value {
	b := under(t).(*types.Basic)
	switch {
	case b.Info()&types.IsString != 0:
		return x.(string) + y.(string)
	case b.Info()&types.IsFloat != 0:
		a, c := x.(float64), y.(float64)
		var r float64
		switch op {
		case token.ADD:
			r = a + c
		case token.SUB:
			r = a - c
		case token.MUL:
			r = a * c
		case token.QUO:
			r = a / c
		}
		return wrapFloat(r, b.Kind())
	case b.Info()&types.IsUnsigned != 0:
		a, c := x.(uint64), y.(uint64)
		var r uint64
		switch op {
		case token.ADD:
			r = a + c
		case token.SUB:
			r = a - c
		case token.MUL:
			r = a * c
		case token.QUO, token.REM:
			if c == 0 {
				in.rtPanic("integer divide by zero")
			}
			if op == token.QUO {
				r = a / c
			} else {
				r = a % c
			}
		case token.AND:
			r = a & c
		case token.OR:
			r = a | c
		case token.XOR:
			r = a ^ c
		case token.AND_NOT:
			r = a &^ c
		}
		return wrapUint(r, b.Kind())
	default:
		a, c := x.(int64), y.(int64)
		var r int64
		switch op {
		case token.ADD:
			r = a + c
		case token.SUB:
			r = a - c
		case token.MUL:
			r = a * c
		case token.QUO, token.REM:
			if c == 0 {
				in.rtPanic("integer divide by zero")
			}
			switch {
			case c == -1: // avoid the Go-level overflow trap
				if op == token.QUO {
					r = -a
				}
			case op == token.QUO:
				r = a / c
			default:
				r = a % c
			}
		case token.AND:
			r = a & c
		case token.OR:
			r = a | c
		case token.XOR:
			r = a ^ c
		case token.AND_NOT:
			r = a &^ c
		}
		return wrapInt(r, b.Kind())
	}
}

// locIndex is the location x[idx]; idx must already be converted to the key
// type for maps.
func (in *Interp) locIndex(x, idx Value, xt types.Type) loc {
	switch xt := under(xt).(type) {
	case *types.Map:
		m, _ := x.(*MapVal)
		return loc{m: m, key: idx, isMap: true, t: xt.Elem()}
	case *types.Slice:
		s := x.(Slice)
		i := in.checkIdx(idx, s.len)
		return loc{owner: s.base, idx: s.off + i, t: xt.Elem()}
	case *types.Array:
		av := x.(*ArrayVal)
		return loc{owner: av, idx: in.checkIdx(idx, len(av.Elems)), t: xt.Elem()}
	case *types.Pointer:
		av, _ := x.(*ArrayVal)
		if av == nil {
			in.nilDeref()
		}
		return loc{owner: av, idx: in.checkIdx(idx, len(av.Elems)), t: under(xt.Elem()).(*types.Array).Elem()}
	}
	panic("interp: bad index location")
}

// locDeref is the location *p for a pointer to a value of type elem.
func (in *Interp) locDeref(p Value, elem types.Type) loc {
	if p == nil {
		in.nilDeref()
	}
	if isAgg(elem) {
		return loc{agg: p, t: elem}
	}
	switch p := p.(type) {
	case *Cell:
		return loc{cell: p, t: elem}
	case Ref:
		return loc{owner: p.Owner, idx: p.Idx, t: elem}
	}
	panic("interp: bad pointer")
}

func (in *Interp) checkIdx(idx Value, n int) int {
	i := toInt(idx)
	if i < 0 {
		in.rtPanic("index out of range [%d]", i)
	}
	if i >= int64(n) {
		in.rtPanic("index out of range [%d] with length %d", i, n)
	}
	return int(i)
}

// indexVal computes x[idx] (idx converted to the key type for maps).
func (in *Interp) indexVal(x, idx Value, xt types.Type) Value {
	switch u := under(xt).(type) {
	case *types.Map:
		m, _ := x.(*MapVal)
		v, ok := m.get(idx)
		if !ok {
			return zeroValue(u.Elem())
		}
		return v
	case *types.Basic:
		s := x.(string)
		return uint64(s[in.checkIdx(idx, len(s))])
	}
	l := in.locIndex(x, idx, xt)
	return in.get(l)
}
