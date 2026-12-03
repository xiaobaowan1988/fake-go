package types

import (
	"go/constant"
	gotoken "go/token"
	"unicode"
	"unicode/utf8"

	"github.com/xiaobaowan1988/fake-go/ast"
	"github.com/xiaobaowan1988/fake-go/token"
)

// rawExpr evaluates e; the result may be a type, a built-in, or a
// multi-value call.
func (c *Checker) rawExpr(x *operand, e ast.Expr) { c.rawExprHint(x, e, nil) }

// rawExprHint is rawExpr with the expected type, used only to resolve the
// elided type of composite literals nested in other composite literals.
func (c *Checker) rawExprHint(x *operand, e ast.Expr, hint Type) {
	c.rawExprG(x, e, hint, false)
}

// rawExprG is rawExprHint; with allowGeneric the result may be a generic
// function or type that has not been instantiated (the caller instantiates
// it or reports the error).
func (c *Checker) rawExprG(x *operand, e ast.Expr, hint Type, allowGeneric bool) {
	x.mode = invalidMode
	x.typ = Typ[Invalid]
	x.val = nil
	x.gen, x.targs = nil, nil
	x.expr = e
	c.exprInternal(x, e, hint)
	x.expr = e
	if x.mode == genericMode && !allowGeneric {
		c.errorf(e.Pos(), "cannot use generic %s %s without instantiation", x.gen.kind(), ast.ExprString(e))
		x.mode = invalidMode
	}
	c.record(x)
}

// expr evaluates e, which must denote a single value.
func (c *Checker) expr(x *operand, e ast.Expr) {
	c.rawExpr(x, e)
	c.exclude(x)
	c.singleValue(x)
}

// exprOrType evaluates e, which may also denote a type.
func (c *Checker) exprOrType(x *operand, e ast.Expr) {
	c.rawExpr(x, e)
	switch x.mode {
	case novalue:
		c.errorf(e.Pos(), "%s (no value) used as value or type", ast.ExprString(e))
		x.mode = invalidMode
	case builtinMode:
		c.errorf(e.Pos(), "%s (built-in) must be called", ast.ExprString(e))
		x.mode = invalidMode
	}
	c.singleValue(x)
}

func (c *Checker) record(x *operand) {
	if x.expr == nil {
		return
	}
	var tv TypeAndValue
	switch x.mode {
	case invalidMode, builtinMode, genericMode:
		return
	case novalue:
		tv = TypeAndValue{Type: NewTuple(), IsVoid: true}
	case typexpr:
		tv = TypeAndValue{Type: x.typ, IsType: true}
	case constantMode:
		tv = TypeAndValue{Type: x.typ, Value: x.val}
	default:
		tv = TypeAndValue{Type: x.typ}
	}
	c.info.Types[x.expr] = tv
}

func (c *Checker) exprInternal(x *operand, e ast.Expr, hint Type) {
	switch e := e.(type) {
	case *ast.BadExpr:
	case *ast.Ident:
		c.ident(x, e)
	case *ast.Ellipsis:
		c.errorf(e.Pos(), "invalid use of '...'")
	case *ast.BasicLit:
		c.basicLit(x, e)
	case *ast.FuncLit:
		c.funcLit(x, e)
	case *ast.CompositeLit:
		c.compositeLit(x, e, hint)
	case *ast.ParenExpr:
		c.rawExprHint(x, e.X, hint)
	case *ast.SelectorExpr:
		c.selector(x, e)
	case *ast.IndexExpr:
		c.indexExpr(x, e)
	case *ast.IndexListExpr:
		c.rawExprG(x, e.X, nil, true)
		c.instExpr(x, e, e.X, e.Indices)
	case *ast.SliceExpr:
		c.sliceExpr(x, e)
	case *ast.TypeAssertExpr:
		c.typeAssert(x, e)
	case *ast.CallExpr:
		c.call(x, e)
	case *ast.StarExpr:
		c.starExpr(x, e)
	case *ast.UnaryExpr:
		c.unary(x, e)
	case *ast.BinaryExpr:
		c.binary(x, e, e.X, e.Y, e.Op)
	case *ast.KeyValueExpr:
		c.errorf(e.Pos(), "unexpected key:value expression")
	case *ast.ArrayType, *ast.StructType, *ast.FuncType, *ast.InterfaceType, *ast.MapType, *ast.ChanType:
		t := c.typ(e)
		if isValid(t) {
			x.mode, x.typ = typexpr, t
		}
	default:
		c.errorf(e.Pos(), "unexpected expression")
	}
}

func isExported(name string) bool {
	r, _ := utf8.DecodeRuneInString(name)
	return unicode.IsUpper(r)
}

// ---------------------------------------------------------------------------
// Identifiers and literals

func (c *Checker) ident(x *operand, e *ast.Ident) {
	_, obj := c.env.scope.LookupParent(e.Name)
	if obj == nil {
		if e.Name == "_" {
			c.errorf(e.Pos(), "cannot use _ as value")
		} else {
			c.errorf(e.Pos(), "undefined: %s", e.Name)
		}
		return
	}
	c.info.Uses[e] = obj
	c.useObject(x, obj, e)
}

// useObject sets x to the operand denoted by obj.
func (c *Checker) useObject(x *operand, obj Object, at ast.Expr) {
	c.objDecl(obj)
	typ := obj.Type()
	switch obj := obj.(type) {
	case *PkgName:
		c.errorf(at.Pos(), "use of package %s without selector", obj.name)
		return
	case *Const:
		if obj == universeIota {
			if c.env.iota == nil {
				c.errorf(at.Pos(), "cannot use iota outside constant declaration")
				return
			}
			x.val = c.env.iota
		} else {
			x.val = obj.Val
		}
		if typ == nil || !isValid(typ) || x.val == nil {
			return
		}
		x.mode = constantMode
	case *TypeName:
		if obj.tm != nil {
			x.mode, x.gen = genericMode, obj.tm
			return
		}
		if typ == nil {
			c.errorf(at.Pos(), "invalid recursive type %s", obj.name)
			return
		}
		x.mode = typexpr
	case *Var:
		if obj.pkg == c.pkg {
			obj.used = true
		}
		if typ == nil || !isValid(typ) {
			return
		}
		x.mode = variable
	case *Func:
		if obj.tm != nil {
			x.mode, x.gen = genericMode, obj.tm
			return
		}
		if typ == nil {
			return
		}
		x.mode = value
	case *Builtin:
		x.id = obj.ID
		x.mode = builtinMode
		x.typ = Typ[Invalid]
		return
	case *Nil:
		x.mode = value
	}
	x.typ = typ
}

func (c *Checker) basicLit(x *operand, e *ast.BasicLit) {
	var kind gotoken.Token
	var typ BasicKind
	switch e.Kind {
	case token.INT:
		kind, typ = gotoken.INT, UntypedInt
	case token.FLOAT:
		kind, typ = gotoken.FLOAT, UntypedFloat
	case token.CHAR:
		kind, typ = gotoken.CHAR, UntypedRune
	case token.STRING:
		kind, typ = gotoken.STRING, UntypedString
	default:
		return
	}
	v := constant.MakeFromLiteral(e.Value, kind, 0)
	if v.Kind() == constant.Unknown {
		c.errorf(e.Pos(), "malformed constant: %s", e.Value)
		return
	}
	x.mode, x.typ, x.val = constantMode, Typ[typ], v
}

func (c *Checker) funcLit(x *operand, e *ast.FuncLit) {
	scope := NewScope(c.env.scope)
	sig := c.collectSignature(nil, e.Type, scope)
	c.info.Types[e.Type] = TypeAndValue{Type: sig, IsType: true}
	c.funcBody(sig, e.Body, scope)
	x.mode, x.typ = value, sig
}

// ---------------------------------------------------------------------------
// Composite literals

func (c *Checker) compositeLit(x *operand, e *ast.CompositeLit, hint Type) {
	var typ, base Type
	switch {
	case e.Type != nil:
		if at, ok := e.Type.(*ast.ArrayType); ok {
			if _, dots := at.Len.(*ast.Ellipsis); dots { // [...]T{...}
				elem := c.typ(at.Elt)
				n := c.indexedElts(e.Elts, elem, -1)
				typ = NewArray(elem, n)
				c.info.Types[e.Type] = TypeAndValue{Type: typ, IsType: true}
				x.mode, x.typ = value, typ
				return
			}
		}
		typ = c.typ(e.Type)
		base = typ
	case hint != nil:
		typ, base = hint, hint
		if p, ok := under(hint).(*Pointer); ok { // elided &T
			base = p.elem
		}
	default:
		c.errorf(e.Pos(), "invalid composite literal type: missing type")
		return
	}

	switch u := under(base).(type) {
	case *Struct:
		c.structLit(u, e, base)
	case *Array:
		c.indexedElts(e.Elts, u.elem, u.len)
	case *Slice:
		c.indexedElts(e.Elts, u.elem, -1)
	case *Map:
		c.mapLit(u, e)
	default:
		if isValid(u) {
			c.errorf(e.Pos(), "invalid composite literal type %s", typ)
		}
		return
	}
	x.mode, x.typ = value, typ
}

func fieldIndex(st *Struct, name string) int {
	for i, f := range st.fields {
		if f.name == name && name != "_" {
			return i
		}
	}
	return -1
}

func (c *Checker) structLit(st *Struct, e *ast.CompositeLit, typ Type) {
	if len(e.Elts) == 0 {
		return
	}
	if _, keyed := e.Elts[0].(*ast.KeyValueExpr); keyed {
		seen := map[int]bool{}
		for _, el := range e.Elts {
			kv, ok := el.(*ast.KeyValueExpr)
			if !ok {
				c.errorf(el.Pos(), "mixture of field:value and value elements in struct literal")
				var x operand
				c.rawExpr(&x, el)
				continue
			}
			key, ok := kv.Key.(*ast.Ident)
			if !ok {
				c.errorf(kv.Key.Pos(), "invalid field name %s in struct literal", ast.ExprString(kv.Key))
				var x operand
				c.rawExpr(&x, kv.Value)
				continue
			}
			i := fieldIndex(st, key.Name)
			if i < 0 {
				c.errorf(key.Pos(), "unknown field %s in struct literal of type %s", key.Name, typ)
				var x operand
				c.rawExpr(&x, kv.Value)
				continue
			}
			fld := st.fields[i]
			c.info.Uses[key] = fld
			if seen[i] {
				c.errorf(key.Pos(), "duplicate field name %s in struct literal", key.Name)
			}
			seen[i] = true
			var x operand
			c.rawExprHint(&x, kv.Value, fld.typ)
			c.assignment(&x, fld.typ, "struct literal")
		}
		return
	}
	for i, el := range e.Elts {
		if kv, ok := el.(*ast.KeyValueExpr); ok {
			c.errorf(kv.Pos(), "mixture of field:value and value elements in struct literal")
			continue
		}
		if i >= len(st.fields) {
			c.errorf(el.Pos(), "too many values in struct literal of type %s", typ)
			break
		}
		fld := st.fields[i]
		var x operand
		c.rawExprHint(&x, el, fld.typ)
		c.assignment(&x, fld.typ, "struct literal")
	}
	if len(e.Elts) < len(st.fields) {
		c.errorf(e.Rbrace, "too few values in struct literal of type %s", typ)
	}
}

// indexedElts checks the elements of an array or slice literal and returns
// the number of elements (the largest index plus one). length < 0 means
// unbounded.
func (c *Checker) indexedElts(elts []ast.Expr, elem Type, length int64) int64 {
	var index, max int64
	for _, el := range elts {
		valid := true
		val := el
		if kv, ok := el.(*ast.KeyValueExpr); ok {
			valid = false
			var k operand
			c.expr(&k, kv.Key)
			if k.mode == constantMode {
				if iv := constant.ToInt(k.val); iv.Kind() == constant.Int && constant.Sign(iv) >= 0 {
					if v, ok := constant.Int64Val(iv); ok {
						index, valid = v, true
						if isUntyped(k.typ) {
							c.convertUntyped(&k, Typ[Int])
						}
					}
				}
			}
			if !valid && k.mode != invalidMode {
				c.errorf(kv.Key.Pos(), "index %s must be integer constant", ast.ExprString(kv.Key))
			}
			val = kv.Value
		}
		if valid && length >= 0 && index >= length {
			c.errorf(val.Pos(), "index %d is out of bounds (>= %d)", index, length)
		}
		index++
		if index > max {
			max = index
		}
		var x operand
		c.rawExprHint(&x, val, elem)
		c.assignment(&x, elem, "array or slice literal")
	}
	return max
}

func (c *Checker) mapLit(m *Map, e *ast.CompositeLit) {
	seen := map[string]bool{}
	for _, el := range e.Elts {
		kv, ok := el.(*ast.KeyValueExpr)
		if !ok {
			c.errorf(el.Pos(), "missing key in map literal")
			var x operand
			c.rawExpr(&x, el)
			continue
		}
		var k operand
		c.rawExprHint(&k, kv.Key, m.key)
		c.assignment(&k, m.key, "map literal")
		if k.mode == constantMode && !isInterface(m.key) {
			key := k.val.ExactString()
			if seen[key] {
				c.errorf(kv.Key.Pos(), "duplicate key %s in map literal", ast.ExprString(kv.Key))
			}
			seen[key] = true
		}
		var v operand
		c.rawExprHint(&v, kv.Value, m.elem)
		c.assignment(&v, m.elem, "map literal")
	}
}

// ---------------------------------------------------------------------------
// Selectors

func (c *Checker) selector(x *operand, e *ast.SelectorExpr) {
	sel := e.Sel.Name

	// Package-qualified identifier?
	if ident, ok := e.X.(*ast.Ident); ok {
		if _, obj := c.env.scope.LookupParent(ident.Name); obj != nil {
			if pname, ok := obj.(*PkgName); ok {
				c.info.Uses[ident] = pname
				pname.used = true
				if pname.Imported == nil {
					return // the failed import was reported already
				}
				exp := pname.Imported.Scope.Lookup(sel)
				if exp == nil || !isExported(sel) {
					if exp != nil {
						c.errorf(e.Sel.Pos(), "name %s not exported by package %s", sel, pname.Imported.Name)
					} else {
						c.errorf(e.Sel.Pos(), "undefined: %s.%s", ident.Name, sel)
					}
					return
				}
				c.info.Uses[e.Sel] = exp
				c.useObject(x, exp, e)
				return
			}
		}
	}

	c.exprOrType(x, e.X)
	switch x.mode {
	case invalidMode:
		return
	case typexpr:
		c.errorf(e.Pos(), "method expressions are not supported: %s", ast.ExprString(e))
		x.mode = invalidMode
		return
	}
	if !isValid(x.typ) {
		x.mode = invalidMode
		return
	}

	obj, index, indirect, ambiguous := c.lookupFieldOrMethod(x.typ, sel)
	if obj == nil {
		switch {
		case ambiguous:
			c.errorf(e.Sel.Pos(), "ambiguous selector %s", ast.ExprString(e))
		default:
			c.errorf(e.Sel.Pos(), "%s undefined (type %s has no field or method %s)", ast.ExprString(e), x.typ, sel)
		}
		x.mode = invalidMode
		return
	}

	if !isExported(sel) && obj.Pkg() != nil && obj.Pkg() != c.pkg {
		c.errorf(e.Sel.Pos(), "%s undefined (cannot refer to unexported field or method %s)", ast.ExprString(e), sel)
		x.mode = invalidMode
		return
	}

	switch obj := obj.(type) {
	case *Var: // field
		c.info.Selections[e] = &Selection{Kind: FieldVal, Recv: x.typ, Obj: obj, Index: index, Indirect: indirect}
		c.info.Uses[e.Sel] = obj
		if x.mode == variable || indirect {
			x.mode = variable
		} else {
			x.mode = value
		}
		x.typ = obj.typ
	case *Func:
		sig := c.funcSig(obj)
		if obj.PtrRecv && !indirect && x.mode != variable {
			c.errorf(e.Sel.Pos(), "cannot call pointer method %s on %s", sel, x.typ)
			x.mode = invalidMode
			return
		}
		c.info.Selections[e] = &Selection{Kind: MethodVal, Recv: x.typ, Obj: obj, Index: index, Indirect: indirect}
		c.info.Uses[e.Sel] = obj
		x.mode = value
		x.typ = &Signature{params: sig.params, results: sig.results, variadic: sig.variadic}
	}
	x.val = nil
}

// ---------------------------------------------------------------------------
// Index, slice, assertion, dereference

func (c *Checker) isValidIndex(x *operand, what string, allowNegative bool) bool {
	if x.mode == invalidMode {
		return false
	}
	if isUntyped(x.typ) {
		if code := c.convertUntyped(x, Typ[Int]); code != convOK {
			c.errorf(x.expr.Pos(), "invalid argument: %s %s must be integer%s", what, x, code.suffix())
			return false
		}
	}
	if !isInteger(x.typ) {
		c.errorf(x.expr.Pos(), "invalid argument: %s %s must be integer", what, x)
		return false
	}
	if x.mode == constantMode && !allowNegative && constant.Sign(x.val) < 0 {
		c.errorf(x.expr.Pos(), "invalid argument: %s %s must not be negative", what, x)
		return false
	}
	return true
}

// index checks an index expression and returns its constant value, or -1.
func (c *Checker) index(e ast.Expr, max int64) int64 {
	var x operand
	c.expr(&x, e)
	if !c.isValidIndex(&x, "index", false) || x.mode != constantMode {
		return -1
	}
	v, ok := constant.Int64Val(constant.ToInt(x.val))
	if !ok {
		return -1
	}
	if max >= 0 && v >= max {
		c.errorf(e.Pos(), "invalid argument: index %d out of bounds [0:%d]", v, max)
		return -1
	}
	return v
}

func (c *Checker) indexExpr(x *operand, e *ast.IndexExpr) {
	c.rawExprG(x, e.X, nil, true)
	if x.mode == genericMode {
		c.instExpr(x, e, e.X, []ast.Expr{e.Index})
		return
	}
	switch x.mode {
	case novalue:
		c.errorf(e.X.Pos(), "%s (no value) used as value or type", ast.ExprString(e.X))
		x.mode = invalidMode
	case builtinMode:
		c.errorf(e.X.Pos(), "%s (built-in) must be called", ast.ExprString(e.X))
		x.mode = invalidMode
	}
	c.singleValue(x)
	switch x.mode {
	case invalidMode:
		c.useIndex(e.Index)
		return
	case typexpr:
		c.errorf(e.Pos(), "%s is not a generic type", x.typ)
		x.mode = invalidMode
		return
	}

	valid := false
	length := int64(-1)
	switch typ := under(x.typ).(type) {
	case *Basic:
		if isString(typ) {
			valid = true
			if x.mode == constantMode {
				length = int64(len(constant.StringVal(x.val)))
			}
			x.mode = value
			x.typ = Typ[Uint8]
		}
	case *Array:
		valid = true
		length = typ.len
		if x.mode != variable {
			x.mode = value
		}
		x.typ = typ.elem
	case *Pointer:
		if a, ok := under(typ.elem).(*Array); ok {
			valid = true
			length = a.len
			x.mode = variable
			x.typ = a.elem
		}
	case *Slice:
		valid = true
		x.mode = variable
		x.typ = typ.elem
	case *Map:
		var k operand
		c.expr(&k, e.Index)
		c.assignment(&k, typ.key, "map index")
		x.mode = mapindex
		x.typ = typ.elem
		x.val = nil
		return
	}
	if !valid {
		c.errorf(e.Pos(), "invalid operation: cannot index %s", x)
		c.useIndex(e.Index)
		x.mode = invalidMode
		return
	}
	x.val = nil
	c.index(e.Index, length)
}

func (c *Checker) useIndex(e ast.Expr) {
	if e == nil {
		return // an omitted slice index
	}
	var x operand
	c.rawExpr(&x, e)
}

func (c *Checker) sliceExpr(x *operand, e *ast.SliceExpr) {
	c.expr(x, e.X)
	if x.mode == invalidMode {
		c.useIndex(e.Low)
		c.useIndex(e.High)
		c.useIndex(e.Max)
		return
	}

	valid := false
	length := int64(-1)
	switch u := under(x.typ).(type) {
	case *Basic:
		if isString(u) {
			if e.Slice3 {
				c.errorf(e.Pos(), "invalid operation: 3-index slice of string")
				x.mode = invalidMode
				return
			}
			valid = true
			if x.mode == constantMode {
				length = int64(len(constant.StringVal(x.val)))
			}
			if isUntyped(x.typ) {
				x.typ = Typ[String]
			}
			x.mode = value
		}
	case *Array:
		valid = true
		length = u.len
		if x.mode != variable {
			c.errorf(e.Pos(), "invalid operation: %s (slice of unaddressable value)", x)
			x.mode = invalidMode
			return
		}
		x.typ = NewSlice(u.elem)
		x.mode = value
	case *Pointer:
		if a, ok := under(u.elem).(*Array); ok {
			valid = true
			length = a.len
			x.typ = NewSlice(a.elem)
			x.mode = value
		}
	case *Slice:
		valid = true
		x.mode = value
	}
	if !valid {
		c.errorf(e.Pos(), "cannot slice %s", x)
		x.mode = invalidMode
		return
	}
	x.val = nil

	var ind [3]int64
	for i, ie := range []ast.Expr{e.Low, e.High, e.Max} {
		ind[i] = -1
		if ie != nil {
			max := int64(-1)
			if length >= 0 {
				max = length + 1
			}
			ind[i] = c.index(ie, max)
		}
	}
	// Constant indices must be ordered.
	for i := 0; i < 3; i++ {
		for j := i + 1; j < 3; j++ {
			if ind[i] >= 0 && ind[j] >= 0 && ind[i] > ind[j] {
				c.errorf(e.Pos(), "invalid slice indices: %d < %d", ind[j], ind[i])
				return
			}
		}
	}
}

func (c *Checker) typeAssert(x *operand, e *ast.TypeAssertExpr) {
	c.expr(x, e.X)
	if x.mode == invalidMode {
		if e.Type != nil {
			c.typ(e.Type)
		}
		return
	}
	if e.Type == nil {
		c.errorf(e.Pos(), "use of .(type) outside type switch")
		x.mode = invalidMode
		return
	}
	iface, ok := under(x.typ).(*Interface)
	if !ok {
		c.errorf(e.X.Pos(), "invalid operation: %s is not an interface", x)
		c.typ(e.Type)
		x.mode = invalidMode
		return
	}
	T := c.typ(e.Type)
	if !isValid(T) {
		x.mode = invalidMode
		return
	}
	c.checkAssertable(e.Type.Pos(), x, T, iface, "impossible type assertion")
	x.mode = commaok
	x.typ = T
	x.val = nil
}

// checkAssertable reports an error if a value of interface type x cannot
// hold a T (because T is concrete and does not implement the interface).
func (c *Checker) checkAssertable(pos token.Pos, x *operand, T Type, iface *Interface, what string) {
	if isInterface(T) {
		return
	}
	if m, reason := c.missingMethod(T, iface); m != nil {
		c.errorf(pos, "%s: %s does not implement %s (%s)", what, T, x.typ, reason)
	}
}

func (c *Checker) starExpr(x *operand, e *ast.StarExpr) {
	c.exprOrType(x, e.X)
	switch x.mode {
	case invalidMode:
		return
	case typexpr:
		if !isValid(x.typ) {
			x.mode = invalidMode
			return
		}
		x.typ = NewPointer(x.typ)
		return
	}
	if x.isNil() {
		c.errorf(e.Pos(), "invalid operation: cannot indirect nil")
		x.mode = invalidMode
		return
	}
	p, ok := under(x.typ).(*Pointer)
	if !ok {
		c.errorf(e.Pos(), "invalid operation: cannot indirect %s", x)
		x.mode = invalidMode
		return
	}
	x.mode = variable
	x.typ = p.elem
	x.val = nil
}

// ---------------------------------------------------------------------------
// Operators

func (c *Checker) unary(x *operand, e *ast.UnaryExpr) {
	switch e.Op {
	case token.AND:
		if cl, ok := unparen(e.X).(*ast.CompositeLit); ok {
			c.rawExpr(x, cl)
			if x.mode == invalidMode {
				return
			}
			x.mode = value
			x.typ = NewPointer(x.typ)
			return
		}
		c.expr(x, e.X)
		if x.mode == invalidMode {
			return
		}
		if x.mode != variable {
			c.errorf(e.Pos(), "invalid operation: cannot take address of %s", x)
			x.mode = invalidMode
			return
		}
		x.mode = value
		x.typ = NewPointer(x.typ)
		return
	case token.ARROW:
		c.expr(x, e.X)
		if x.mode == invalidMode {
			return
		}
		ch, ok := under(x.typ).(*Chan)
		if !ok {
			c.errorf(e.Pos(), "invalid operation: cannot receive from non-channel %s", x)
			x.mode = invalidMode
			return
		}
		if ch.dir == SendOnly {
			c.errorf(e.Pos(), "invalid operation: cannot receive from send-only channel %s", x)
			x.mode = invalidMode
			return
		}
		x.mode = commaok
		x.typ = ch.elem
		x.val = nil
		return
	}

	c.expr(x, e.X)
	if x.mode == invalidMode {
		return
	}
	ok := false
	switch e.Op {
	case token.ADD, token.SUB:
		ok = isNumeric(x.typ)
	case token.XOR:
		ok = isInteger(x.typ)
	case token.NOT:
		ok = isBoolean(x.typ)
	}
	if !ok {
		c.errorf(e.Pos(), "invalid operation: operator %s not defined on %s", e.Op, x)
		x.mode = invalidMode
		return
	}
	if x.mode == constantMode {
		var prec uint
		if e.Op == token.XOR && isUnsigned(x.typ) {
			prec = under(x.typ).(*Basic).bits()
		}
		x.val = constant.UnaryOp(goOp(e.Op), x.val, prec)
		x.expr = e
		c.overflow(x)
		return
	}
	x.mode = value
}

// overflow checks that a typed constant operand is representable in its type
// (rounding floats) and records the result.
func (c *Checker) overflow(x *operand) {
	if x.mode != constantMode || x.val == nil || isUntyped(x.typ) {
		return
	}
	b, ok := under(x.typ).(*Basic)
	if !ok {
		return
	}
	v, code := representableConst(x.val, b)
	if code != convOK {
		c.errorf(x.expr.Pos(), "constant %s overflows %s", x.val.String(), x.typ)
		x.mode = invalidMode
		return
	}
	x.val = v
}

func (c *Checker) opAllowed(op token.Type, t Type) bool {
	switch op {
	case token.ADD:
		return isNumeric(t) || isString(t)
	case token.SUB, token.MUL, token.QUO:
		return isNumeric(t)
	case token.REM, token.AND, token.OR, token.XOR, token.AND_NOT:
		return isInteger(t)
	case token.LAND, token.LOR:
		return isBoolean(t)
	}
	return false
}

// matchTypes brings two operands of a binary operation to a common type.
func (c *Checker) matchTypes(x, y *operand) bool {
	return c.matchTypesErr(x, y, false)
}

// matchTypesErr is matchTypes that reports constants that do not fit the
// other operand's type (when report is set) instead of a generic mismatch.
func (c *Checker) matchTypesErr(x, y *operand, report bool) bool {
	xu, yu := isUntyped(x.typ), isUntyped(y.typ)
	var code convErr
	var bad *operand
	var target Type
	switch {
	case xu && yu:
		if code = c.convertUntyped(x, y.typ); code == convOK {
			code = c.convertUntyped(y, x.typ)
		}
	case xu:
		code, bad, target = c.convertUntyped(x, y.typ), x, y.typ
	case yu:
		code, bad, target = c.convertUntyped(y, x.typ), y, x.typ
	}
	if code == convOK {
		return true
	}
	if report && bad != nil && (code == convTruncated || code == convOverflows) {
		if code == convTruncated {
			c.errorf(bad.expr.Pos(), "%s truncated to %s", bad, target)
		} else {
			c.errorf(bad.expr.Pos(), "%s overflows %s", bad, target)
		}
		x.mode = invalidMode
		return true // reported
	}
	return false
}

// binary checks `lhs op rhs`. e is the whole expression (nil for compound
// assignments).
func (c *Checker) binary(x *operand, e ast.Expr, lhs, rhs ast.Expr, op token.Type) {
	var y operand
	c.expr(x, lhs)
	c.expr(&y, rhs)
	if x.mode == invalidMode {
		return
	}
	if y.mode == invalidMode {
		x.mode = invalidMode
		return
	}
	if e == nil {
		e = lhs
	}
	if isShift(op) {
		c.shift(x, &y, e, op)
		return
	}

	xnil, ynil := x.isNil(), y.isNil()
	if !c.matchTypesErr(x, &y, true) {
		c.errorf(x.expr.Pos(), "invalid operation: %s %s %s (mismatched types %s and %s)", ast.ExprString(lhs), op, ast.ExprString(rhs), x.typ, y.typ)
		x.mode = invalidMode
		return
	}
	if x.mode == invalidMode {
		return
	}
	if isComparison(op) {
		c.comparison(x, &y, op, e, xnil, ynil)
		return
	}
	if !Identical(x.typ, y.typ) {
		if isValid(x.typ) && isValid(y.typ) {
			c.errorf(x.expr.Pos(), "invalid operation: %s %s %s (mismatched types %s and %s)", ast.ExprString(lhs), op, ast.ExprString(rhs), x.typ, y.typ)
		}
		x.mode = invalidMode
		return
	}
	if !c.opAllowed(op, x.typ) {
		c.errorf(x.expr.Pos(), "invalid operation: operator %s not defined on %s", op, x)
		x.mode = invalidMode
		return
	}
	if (op == token.QUO || op == token.REM) && y.mode == constantMode &&
		(isInteger(x.typ) || x.mode == constantMode) && constant.Sign(y.val) == 0 {
		c.errorf(y.expr.Pos(), "invalid operation: division by zero")
		x.mode = invalidMode
		return
	}
	if x.mode == constantMode && y.mode == constantMode {
		x.val = foldBinary(x.val, y.val, op, isInteger(x.typ))
		x.expr = e
		c.overflow(x)
		return
	}
	x.mode = value
	x.val = nil
	x.expr = e
}

func (c *Checker) comparison(x, y *operand, op token.Type, e ast.Expr, xnil, ynil bool) {
	ok, _ := c.assignableTo(x, y.typ)
	if !ok {
		ok, _ = c.assignableTo(y, x.typ)
	}
	if !ok {
		c.errorf(x.expr.Pos(), "invalid operation: %s %s %s (mismatched types %s and %s)", ast.ExprString(x.expr), op, ast.ExprString(y.expr), x.typ, y.typ)
		x.mode = invalidMode
		return
	}
	switch op {
	case token.EQL, token.NEQ:
		switch {
		case xnil || ynil:
			other := x
			if xnil {
				other = y
			}
			if !hasNil(other.typ) || (xnil && ynil) {
				c.errorf(x.expr.Pos(), "invalid operation: %s %s %s (operator %s not defined on nil)", ast.ExprString(x.expr), op, ast.ExprString(y.expr), op)
				x.mode = invalidMode
				return
			}
		case !comparable(x.typ):
			c.errorf(x.expr.Pos(), "invalid operation: %s %s %s (%s cannot be compared)", ast.ExprString(x.expr), op, ast.ExprString(y.expr), incomparableCause(x.typ))
			x.mode = invalidMode
			return
		case !comparable(y.typ):
			c.errorf(x.expr.Pos(), "invalid operation: %s %s %s (%s cannot be compared)", ast.ExprString(x.expr), op, ast.ExprString(y.expr), incomparableCause(y.typ))
			x.mode = invalidMode
			return
		}
	default:
		if !isOrdered(x.typ) {
			c.errorf(x.expr.Pos(), "invalid operation: %s %s %s (operator %s not defined on %s)", ast.ExprString(x.expr), op, ast.ExprString(y.expr), op, kindWord(x.typ))
			x.mode = invalidMode
			return
		}
	}

	if x.mode == constantMode && y.mode == constantMode {
		x.val = constant.MakeBool(constant.Compare(x.val, goOp(op), y.val))
	} else {
		x.mode = value
		x.val = nil
		// Operands that are still untyped (comparison results) get their
		// default type.
		c.convertUntyped(x, Default(x.typ))
		c.convertUntyped(y, Default(y.typ))
	}
	x.typ = Typ[UntypedBool]
	x.expr = e
}

func incomparableCause(t Type) string {
	switch under(t).(type) {
	case *Slice:
		return "slice"
	case *Map:
		return "map"
	case *Signature:
		return "func"
	}
	return t.String()
}

func kindWord(t Type) string {
	switch under(t).(type) {
	case *Pointer:
		return "pointer"
	case *Interface:
		return "interface"
	case *Struct:
		return "struct"
	case *Slice:
		return "slice"
	case *Map:
		return "map"
	case *Chan:
		return "chan"
	case *Signature:
		return "func"
	case *Array:
		return "array"
	}
	if isBoolean(t) {
		return "bool"
	}
	return t.String()
}

func (c *Checker) shift(x, y *operand, e ast.Expr, op token.Type) {
	var xval constant.Value
	if x.mode == constantMode {
		xval = constant.ToInt(x.val)
	}
	if !(isInteger(x.typ) || isUntyped(x.typ) && xval != nil && xval.Kind() == constant.Int) {
		c.errorf(x.expr.Pos(), "invalid operation: shifted operand %s must be integer", x)
		x.mode = invalidMode
		return
	}

	var yval constant.Value
	switch {
	case y.mode == constantMode:
		yval = constant.ToInt(y.val)
		if yval.Kind() != constant.Int || constant.Sign(yval) < 0 {
			c.errorf(y.expr.Pos(), "invalid shift count %s", y)
			x.mode = invalidMode
			return
		}
		if isUntyped(y.typ) {
			c.convertUntyped(y, Typ[Uint])
		}
	case isInteger(y.typ):
	default:
		c.errorf(y.expr.Pos(), "invalid operation: shift count %s must be integer", y)
		x.mode = invalidMode
		return
	}

	if x.mode == constantMode {
		if yval != nil {
			s, ok := constant.Uint64Val(yval)
			if !ok || s > 1023 {
				c.errorf(y.expr.Pos(), "invalid shift count %s", y)
				x.mode = invalidMode
				return
			}
			if isUntyped(x.typ) && x.typ.(*Basic).kind != UntypedRune {
				x.typ = Typ[UntypedInt]
			}
			x.val = constant.Shift(xval, goOp(op), uint(s))
			x.expr = e
			c.overflow(x)
			return
		}
		// A non-constant shift of a constant: the constant becomes an int.
		if isUntyped(x.typ) {
			c.convertUntyped(x, Typ[Int])
		}
	}
	x.mode = value
	x.val = nil
	x.expr = e
}
