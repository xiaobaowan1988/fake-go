package types

import (
	"go/constant"

	"github.com/xiaobaowan1988/fake-go/ast"
	"github.com/xiaobaowan1988/fake-go/token"
)

// ---------------------------------------------------------------------------
// Untyped conversion

// convertUntyped converts an untyped operand to target (or unifies two
// untyped kinds). It reports why the conversion failed without emitting an
// error itself.
func (c *Checker) convertUntyped(x *operand, target Type) convErr {
	if x.mode == invalidMode || !isUntyped(x.typ) || !isValid(target) {
		return convOK
	}
	if isUntyped(target) {
		xb, tb := x.typ.(*Basic), target.(*Basic)
		if xb.kind == tb.kind {
			return convOK
		}
		if xb.info&IsNumeric != 0 && tb.info&IsNumeric != 0 {
			if xb.kind < tb.kind {
				x.typ = target
				c.updateExprType(x.expr, target, nil)
			}
			return convOK
		}
		return convMismatch
	}
	newTyp, newVal, code := c.implicitTypeAndValue(x, target)
	if code != convOK {
		return code
	}
	if newVal != nil {
		x.val = newVal
	}
	if newTyp != x.typ {
		x.typ = newTyp
	}
	c.updateExprType(x.expr, x.typ, x.val)
	return convOK
}

func (c *Checker) implicitTypeAndValue(x *operand, target Type) (Type, constant.Value, convErr) {
	kind := x.typ.(*Basic).kind
	switch t := under(target).(type) {
	case *Basic:
		if x.mode == constantMode {
			v, code := representableConst(x.val, t)
			if code != convOK {
				return nil, nil, code
			}
			return target, v, convOK
		}
		switch kind {
		case UntypedBool:
			if !isBoolean(target) {
				return nil, nil, convMismatch
			}
		case UntypedInt, UntypedRune, UntypedFloat:
			if !isNumeric(target) {
				return nil, nil, convMismatch
			}
		case UntypedString:
			if !isString(target) {
				return nil, nil, convMismatch
			}
		default: // nil cannot become a basic type
			return nil, nil, convMismatch
		}
		return target, nil, convOK
	case *Interface:
		if kind == UntypedNil {
			return target, nil, convOK
		}
		def := Default(x.typ)
		if x.mode == constantMode {
			v, code := representableConst(x.val, def.(*Basic))
			if code != convOK {
				return nil, nil, code
			}
			return def, v, convOK
		}
		return def, nil, convOK
	case *Pointer, *Signature, *Slice, *Map, *Chan:
		if kind != UntypedNil {
			return nil, nil, convMismatch
		}
		return target, nil, convOK
	}
	return nil, nil, convMismatch
}

// updateExprType records the final type (and constant value) of an
// expression whose type was untyped when it was first checked.
func (c *Checker) updateExprType(e ast.Expr, typ Type, val constant.Value) {
	if e == nil {
		return
	}
	old, ok := c.info.Types[e]
	if !ok || !isUntyped(old.Type) {
		return
	}
	switch x := e.(type) {
	case *ast.ParenExpr:
		c.updateExprType(x.X, typ, nil)
	case *ast.UnaryExpr:
		if x.Op != token.ARROW {
			c.updateExprType(x.X, typ, nil)
		}
	case *ast.BinaryExpr:
		switch {
		case isComparison(x.Op): // operands are independent of the result
		case isShift(x.Op):
			c.updateExprType(x.X, typ, nil)
		default:
			c.updateExprType(x.X, typ, nil)
			c.updateExprType(x.Y, typ, nil)
		}
	}
	old.Type = typ
	if val != nil && old.Value != nil {
		old.Value = val
	}
	c.info.Types[e] = old
}

// ---------------------------------------------------------------------------
// Assignability

// assignableTo reports whether x can be assigned to a variable of type T.
// If not, reason may explain why.
func (c *Checker) assignableTo(x *operand, T Type) (bool, string) {
	if x.mode == invalidMode || !isValid(T) || !isValid(x.typ) {
		return true, "" // an error was reported already
	}
	V := x.typ
	if Identical(V, T) {
		return true, ""
	}
	Vu, Tu := under(V), under(T)

	if isUntyped(V) {
		if x.isNil() || V == Type(Typ[UntypedNil]) {
			return hasNil(T), ""
		}
		if b, ok := Tu.(*Basic); ok && x.mode == constantMode {
			_, code := representableConst(x.val, b)
			return code == convOK, ""
		}
		return false, ""
	}

	if Identical(Vu, Tu) && (!isNamed(V) || !isNamed(T)) {
		return true, ""
	}
	if Ti, ok := Tu.(*Interface); ok {
		m, reason := c.missingMethod(V, Ti)
		if m == nil {
			return true, ""
		}
		return false, reason
	}
	if Vc, ok := Vu.(*Chan); ok && Vc.dir == SendRecv {
		if Tc, ok := Tu.(*Chan); ok && Identical(Vc.elem, Tc.elem) {
			return !isNamed(V) || !isNamed(T), ""
		}
	}
	return false, ""
}

// singleValue reports an error if x is a multi-value call result.
func (c *Checker) singleValue(x *operand) {
	if x.mode == value {
		if t, ok := x.typ.(*Tuple); ok {
			c.errorf(x.expr.Pos(), "multiple-value %s (value of type %s) in single-value context", ast.ExprString(x.expr), t)
			x.mode = invalidMode
		}
	}
}

// assignment checks that x can be assigned to a variable of type T, first
// converting an untyped x. T == nil means "infer": x gets its default type.
// context describes the assignment for diagnostics.
func (c *Checker) assignment(x *operand, T Type, context string) {
	c.singleValue(x)
	switch x.mode {
	case invalidMode:
		return
	case constantMode, variable, mapindex, value, commaok:
	default:
		c.errorf(x.expr.Pos(), "cannot assign %s to %s in %s", x, typeOrNone(T), context)
		x.mode = invalidMode
		return
	}

	if isUntyped(x.typ) {
		target := T
		if T == nil {
			if x.isNil() {
				c.errorf(x.expr.Pos(), "use of untyped nil in %s", context)
				x.mode = invalidMode
				return
			}
			target = Default(x.typ)
		}
		if code := c.convertUntyped(x, target); code != convOK {
			c.errorf(x.expr.Pos(), "cannot use %s as %s value in %s%s", x, target, context, code.suffix())
			x.mode = invalidMode
			return
		}
	}
	if T == nil {
		return
	}
	if ok, reason := c.assignableTo(x, T); !ok {
		if reason != "" {
			c.errorf(x.expr.Pos(), "cannot use %s as %s value in %s: %s does not implement %s (%s)", x, T, context, x.typ, T, reason)
		} else {
			c.errorf(x.expr.Pos(), "cannot use %s as %s value in %s", x, T, context)
		}
		x.mode = invalidMode
	}
}

func typeOrNone(t Type) string {
	if t == nil {
		return "(inferred type)"
	}
	return t.String()
}

// ---------------------------------------------------------------------------
// Variable initialization and assignment

// initVar initializes lhs with x; if lhs has no type yet it is inferred.
func (c *Checker) initVar(lhs *Var, x *operand, context string) {
	if x.mode == invalidMode || !isValid(x.typ) || (lhs.typ != nil && !isValid(lhs.typ)) {
		if lhs.typ == nil {
			lhs.typ = Typ[Invalid]
		}
		x.mode = invalidMode
		return
	}
	if lhs.typ == nil {
		typ := x.typ
		if isUntyped(typ) {
			if typ == Type(Typ[UntypedNil]) {
				c.errorf(x.expr.Pos(), "use of untyped nil in %s", context)
				lhs.typ = Typ[Invalid]
				x.mode = invalidMode
				return
			}
			typ = Default(typ)
		}
		lhs.typ = typ
	}
	c.assignment(x, lhs.typ, context)
}

// initVars initializes the variables lhs from the expressions rhs, which may
// be one multi-value expression (call, map index, type assertion, receive).
func (c *Checker) initVars(lhs []*Var, rhs []ast.Expr, context string) {
	invalidate := func() {
		for _, v := range lhs {
			if v.typ == nil {
				v.typ = Typ[Invalid]
			}
		}
	}
	l, r := len(lhs), len(rhs)
	if l == r {
		for i, v := range lhs {
			var x operand
			c.rawExprHint(&x, rhs[i], v.typ)
			if l == 1 && c.tupleMismatch(rhs[i], &x, 1, context) {
				invalidate()
				return
			}
			c.singleValue(&x)
			c.exclude(&x)
			c.initVar(v, &x, context)
		}
		return
	}
	if r == 1 {
		var x operand
		c.rawExpr(&x, rhs[0])
		if x.mode == invalidMode {
			invalidate()
			return
		}
		if vals := c.unpack(&x, l); vals != nil {
			for i, v := range lhs {
				c.initVar(v, &vals[i], context)
			}
			return
		}
		c.assignMismatch(rhs[0], l, r, &x, context)
		invalidate()
		return
	}
	for _, e := range rhs { // still check the expressions for errors and uses
		var x operand
		c.rawExpr(&x, e)
	}
	c.assignMismatch(rhs[0], l, r, nil, context)
	invalidate()
}

// unpack splits a multi-value operand into n operands, or returns nil if x
// cannot supply n values.
func (c *Checker) unpack(x *operand, n int) []operand {
	if t, ok := x.typ.(*Tuple); ok && x.mode == value {
		if t.Len() != n {
			return nil
		}
		vals := make([]operand, n)
		for i, v := range t.vars {
			vals[i] = operand{mode: value, typ: v.typ, expr: x.expr}
		}
		return vals
	}
	if n == 2 && (x.mode == mapindex || x.mode == commaok) {
		return []operand{
			{mode: value, typ: x.typ, expr: x.expr},
			{mode: value, typ: Typ[UntypedBool], expr: x.expr},
		}
	}
	return nil
}

func (c *Checker) assignMismatch(at ast.Expr, l, r int, x *operand, context string) {
	if context == "return statement" {
		have := r
		if t, ok := x.typeOrNil().(*Tuple); ok {
			have = t.Len()
		}
		if have > l {
			c.errorf(at.Pos(), "too many return values: have %d, want %d", have, l)
		} else {
			c.errorf(at.Pos(), "not enough return values: have %d, want %d", have, l)
		}
		return
	}
	if call, ok := unparen(at).(*ast.CallExpr); ok && x != nil && r == 1 {
		if t, ok := x.typ.(*Tuple); ok {
			c.errorf(at.Pos(), "assignment mismatch: %d variable%s but %s returns %d value%s", l, plural(l), ast.ExprString(call.Fun)+"()", t.Len(), plural(t.Len()))
			return
		}
		c.errorf(at.Pos(), "assignment mismatch: %d variable%s but %s returns 1 value", l, plural(l), ast.ExprString(call.Fun)+"()")
		return
	}
	c.errorf(at.Pos(), "assignment mismatch: %d variable%s but %d value%s", l, plural(l), r, plural(r))
}

// tupleMismatch reports `x := f()` where f returns several values.
func (c *Checker) tupleMismatch(e ast.Expr, x *operand, l int, context string) bool {
	if t, ok := x.typ.(*Tuple); ok && x.mode == value {
		c.assignMismatch(e, l, 1, x, context)
		_ = t
		x.mode = invalidMode
		return true
	}
	return false
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}

// exclude rejects operands that are not values.
func (c *Checker) exclude(x *operand) {
	switch x.mode {
	case novalue:
		c.errorf(x.expr.Pos(), "%s (no value) used as value", ast.ExprString(x.expr))
		x.mode = invalidMode
	case builtinMode:
		c.errorf(x.expr.Pos(), "%s (built-in) must be called", ast.ExprString(x.expr))
		x.mode = invalidMode
	case typexpr:
		c.errorf(x.expr.Pos(), "%s (type) is not an expression", ast.ExprString(x.expr))
		x.mode = invalidMode
	}
}

// lhsVar checks the left-hand side of an assignment and returns the type
// of the variable, or nil for the blank identifier.
func (c *Checker) lhsVar(lhs ast.Expr) (Type, bool) {
	if id, ok := unparen(lhs).(*ast.Ident); ok && id.Name == "_" {
		c.info.Types[lhs] = TypeAndValue{Type: Typ[Invalid]}
		return nil, true
	}
	// Assigning to a variable does not count as using it.
	var v *Var
	var wasUsed bool
	if id, ok := unparen(lhs).(*ast.Ident); ok {
		if _, obj := c.env.scope.LookupParent(id.Name); obj != nil {
			if vv, ok := obj.(*Var); ok && vv.pkg == c.pkg {
				v, wasUsed = vv, vv.used
			}
		}
	}
	var x operand
	c.expr(&x, lhs)
	if v != nil {
		v.used = wasUsed
	}
	switch x.mode {
	case invalidMode:
		return Typ[Invalid], false
	case variable, mapindex:
		return x.typ, false
	}
	if sel, ok := unparen(lhs).(*ast.SelectorExpr); ok {
		var base operand
		c.rawExpr(&base, sel.X)
		if base.mode == mapindex {
			c.errorf(lhs.Pos(), "cannot assign to struct field %s in map", ast.ExprString(lhs))
			return Typ[Invalid], false
		}
	}
	c.errorf(lhs.Pos(), "cannot assign to %s (neither addressable nor a map index expression)", &x)
	return Typ[Invalid], false
}

// assignVar assigns the evaluated x to the left-hand side expression lhs.
func (c *Checker) assignVar(lhs ast.Expr, x *operand) {
	T, blank := c.lhsVar(lhs)
	if blank {
		c.assignment(x, nil, "assignment")
		return
	}
	if !isValid(T) {
		x.mode = invalidMode
		return
	}
	c.assignment(x, T, "assignment")
}

// assignVars implements `lhs... = rhs...`.
func (c *Checker) assignVars(lhs, rhs []ast.Expr) {
	l, r := len(lhs), len(rhs)
	if l == r {
		for i, e := range lhs {
			var x operand
			T, blank := c.lhsVar(e)
			var hint Type
			if !blank && isValid(T) {
				hint = T
			}
			c.rawExprHint(&x, rhs[i], hint)
			if l == 1 && c.tupleMismatch(rhs[i], &x, 1, "assignment") {
				continue
			}
			c.singleValue(&x)
			c.exclude(&x)
			switch {
			case blank:
				c.assignment(&x, nil, "assignment")
			case isValid(T):
				c.assignment(&x, T, "assignment")
			}
		}
		return
	}
	if r == 1 {
		var x operand
		c.rawExpr(&x, rhs[0])
		if x.mode == invalidMode {
			for _, e := range lhs {
				c.lhsVar(e)
			}
			return
		}
		if vals := c.unpack(&x, l); vals != nil {
			for i, e := range lhs {
				c.assignVar(e, &vals[i])
			}
			return
		}
		for _, e := range lhs {
			c.lhsVar(e)
		}
		c.assignMismatch(rhs[0], l, r, &x, "assignment")
		return
	}
	for _, e := range lhs {
		c.lhsVar(e)
	}
	for _, e := range rhs {
		var x operand
		c.rawExpr(&x, e)
	}
	c.assignMismatch(rhs[0], l, r, nil, "assignment")
}

func (x *operand) typeOrNil() Type {
	if x == nil {
		return nil
	}
	return x.typ
}
