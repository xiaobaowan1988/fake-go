package types

import (
	"go/constant"
	"strings"

	"github.com/xiaobaowan1988/fake-go/ast"
	"github.com/xiaobaowan1988/fake-go/token"
)

func (c *Checker) call(x *operand, e *ast.CallExpr) {
	c.rawExprG(x, e.Fun, nil, true) // may be a type (conversion), a built-in or a generic function
	var args []*operand
	haveArgs := false
	if x.mode == genericMode {
		if !x.gen.isFunc() {
			c.errorf(e.Fun.Pos(), "cannot use generic type %s without instantiation", ast.ExprString(e.Fun))
			x.mode = invalidMode
		} else {
			args = c.evalArgs(e.Args)
			haveArgs = true
			c.genericCall(x, e, args)
		}
	}
	c.singleValue(x)
	if x.mode == novalue {
		c.errorf(e.Fun.Pos(), "%s (no value) used as value", ast.ExprString(e.Fun))
		x.mode = invalidMode
	}
	switch x.mode {
	case invalidMode:
		if !haveArgs {
			c.useArgs(e.Args)
		}
		x.expr = e
		return

	case typexpr: // conversion
		T := x.typ
		x.mode = invalidMode
		switch n := len(e.Args); {
		case n == 0:
			c.errorf(e.Rparen, "missing argument in conversion to %s", T)
		case n > 1:
			c.errorf(e.Args[n-1].Pos(), "too many arguments in conversion to %s", T)
			c.useArgs(e.Args)
		case e.Ellipsis:
			c.errorf(e.Args[0].Pos(), "invalid use of ... in conversion to %s", T)
			c.useArgs(e.Args)
		default:
			c.expr(x, e.Args[0])
			if x.mode != invalidMode {
				c.conversion(x, T)
			}
		}
		x.expr = e
		return

	case builtinMode:
		id := x.id
		if !c.builtin(x, e, id) {
			x.mode = invalidMode
		}
		x.expr = e
		return
	}

	sig, ok := under(x.typ).(*Signature)
	if !ok {
		c.errorf(e.Pos(), "invalid operation: cannot call non-function %s", x)
		c.useArgs(e.Args)
		x.mode = invalidMode
		x.expr = e
		return
	}

	if !haveArgs {
		args = c.evalArgs(e.Args)
	}
	c.arguments(e, sig, args)

	switch sig.results.Len() {
	case 0:
		x.mode = novalue
		x.typ = NewTuple()
	case 1:
		x.mode = value
		x.typ = sig.results.vars[0].typ
	default:
		x.mode = value
		x.typ = sig.results
	}
	x.val = nil
	x.expr = e
}

// useArgs evaluates arguments only to mark variables as used and find errors.
func (c *Checker) useArgs(args []ast.Expr) {
	for _, a := range args {
		var x operand
		c.rawExpr(&x, a)
	}
}

// evalArgs evaluates call arguments. A single multi-value call argument is
// expanded into several operands.
func (c *Checker) evalArgs(args []ast.Expr) []*operand {
	if len(args) == 1 {
		x := new(operand)
		c.rawExpr(x, args[0])
		if t, ok := x.typ.(*Tuple); ok && x.mode == value {
			ops := make([]*operand, t.Len())
			for i, v := range t.vars {
				ops[i] = &operand{mode: value, typ: v.typ, expr: args[0]}
			}
			return ops
		}
		c.exclude(x)
		return []*operand{x}
	}
	ops := make([]*operand, len(args))
	for i, a := range args {
		ops[i] = new(operand)
		c.expr(ops[i], a)
	}
	return ops
}

func (c *Checker) arguments(call *ast.CallExpr, sig *Signature, args []*operand) {
	nargs := len(args)
	npars := sig.params.Len()
	name := ast.ExprString(call.Fun)

	// The parameter types this call must satisfy.
	var want []Type
	for _, v := range sig.params.vars {
		want = append(want, v.typ)
	}
	switch {
	case sig.variadic && call.Ellipsis:
		if len(call.Args) == 1 && nargs > 1 {
			c.errorf(call.Args[0].Pos(), "cannot use ... with multi-valued expression %s", ast.ExprString(call.Args[0]))
			return
		}
	case sig.variadic:
		slice := want[npars-1].(*Slice)
		want = want[:npars-1]
		for i := npars - 1; i < nargs; i++ {
			want = append(want, slice.elem)
		}
		if nargs < npars-1 { // not enough for the fixed parameters
			want = want[:npars-1]
		}
	case call.Ellipsis:
		c.errorf(call.Args[len(call.Args)-1].Pos(), "have (...) but function is not variadic: cannot use ... in call to non-variadic %s", name)
		return
	}

	if nargs != len(want) {
		have := make([]string, nargs)
		for i, a := range args {
			switch {
			case a.mode == invalidMode:
				return // an earlier error
			case a.isNil():
				have[i] = "nil"
			default:
				have[i] = a.typ.String()
			}
		}
		wantStr := typeList(sig.params.vars)
		if sig.variadic {
			wantStr = "(" + varList(sig.params.vars, true) + ")"
			wantStr = stripNames(wantStr)
		}
		msg := "not enough arguments in call to %s\n\thave (%s)\n\twant %s"
		pos := call.Rparen
		if nargs > len(want) {
			msg = "too many arguments in call to %s\n\thave (%s)\n\twant %s"
			pos = args[len(want)].expr.Pos()
		}
		c.errorf(pos, msg, name, strings.Join(have, ", "), wantStr)
		return
	}

	for i, a := range args {
		c.assignment(a, want[i], "argument to "+name)
	}
}

// stripNames turns "(a int, b ...string)" into "(int, ...string)".
func stripNames(s string) string {
	inner := strings.TrimSuffix(strings.TrimPrefix(s, "("), ")")
	parts := strings.Split(inner, ", ")
	for i, p := range parts {
		if j := strings.Index(p, " "); j >= 0 {
			parts[i] = p[j+1:]
		}
	}
	return "(" + strings.Join(parts, ", ") + ")"
}

// ---------------------------------------------------------------------------
// Conversions

func (c *Checker) conversion(x *operand, T Type) {
	if !isValid(T) {
		x.mode = invalidMode
		return
	}
	constArg := x.mode == constantMode
	var ok bool
	var final Type = T

	switch {
	case constArg && isConstType(T):
		bt := under(T).(*Basic)
		switch {
		case isInteger(x.typ) && isString(T): // string(rune)
			s := ""
			if v, exact := constant.Int64Val(constant.ToInt(x.val)); exact && v >= 0 && v <= 0x10FFFF {
				s = string(rune(v))
			} else {
				s = "�"
			}
			x.val = constant.MakeString(s)
			ok = true
		default:
			v, code := representableConst(x.val, bt)
			if code == convOK && (isNumeric(x.typ) == isNumeric(T)) {
				x.val, ok = v, true
			} else if code != convOK && isNumeric(x.typ) && isNumeric(T) {
				c.errorf(x.expr.Pos(), "cannot convert %s to type %s%s", x, T, code.suffix())
				x.mode = invalidMode
				return
			}
		}
	case constArg && isUntyped(x.typ) && isInterface(T):
		// e.g. any(1): the constant takes its default type.
		ok = true
		final = T
	default:
		ok = c.convertibleTo(x, T)
	}
	if !ok {
		c.errorf(x.expr.Pos(), "cannot convert %s to type %s", x, T)
		x.mode = invalidMode
		return
	}

	if isUntyped(x.typ) {
		// Give the untyped operand its final type in the recorded info.
		target := T
		switch {
		case isInterface(T) || (constArg && !isConstType(T)):
			target = Default(x.typ)
		case x.isNil():
			target = T
		case !constArg && isNumeric(x.typ) != isNumeric(T):
			target = Default(x.typ)
		}
		if x.isNil() {
			c.updateExprType(x.expr, T, nil)
		} else if isValid(target) {
			c.updateExprType(x.expr, target, nil)
		}
	}

	if constArg && isConstType(T) {
		x.mode = constantMode
	} else {
		x.mode = value
		x.val = nil
	}
	x.typ = final
}

func (c *Checker) convertibleTo(x *operand, T Type) bool {
	if ok, _ := c.assignableTo(x, T); ok {
		return true
	}
	V := x.typ
	if isUntyped(V) {
		// Remaining untyped values: untyped constant to string/numeric
		// non-constant targets, e.g. []byte("abc").
		if b := V.(*Basic); b.kind == UntypedString {
			return isString(T) || isByteOrRuneSlice(T)
		}
		return isNumeric(V) && isNumeric(T) || isInteger(V) && isString(T)
	}
	Vu, Tu := under(V), under(T)
	if identicalIgnoreTags(Vu, Tu) {
		return true
	}
	if vp, ok := V.(*Pointer); ok {
		if tp, ok := T.(*Pointer); ok && identicalIgnoreTags(under(vp.elem), under(tp.elem)) {
			return true
		}
	}
	if isNumeric(Vu) && isNumeric(Tu) {
		return true
	}
	if isString(Tu) && (isInteger(Vu) || isByteOrRuneSlice(Vu)) {
		return true
	}
	if isString(Vu) && isByteOrRuneSlice(Tu) {
		return true
	}
	return false
}

func identicalIgnoreTags(x, y Type) bool { return Identical(x, y) }

func isByteOrRuneSlice(t Type) bool {
	if s, ok := under(t).(*Slice); ok {
		if b, ok := under(s.elem).(*Basic); ok {
			return b.kind == Uint8 || b.kind == Int32
		}
	}
	return false
}

// ---------------------------------------------------------------------------
// Built-in functions

// builtin type-checks a call of a built-in function. It reports false if the
// call is invalid (an error has been reported).
func (c *Checker) builtin(x *operand, call *ast.CallExpr, id BuiltinID) bool {
	name := id.String()
	args := call.Args

	// Arguments are evaluated like ordinary expressions except for
	// make and new, whose first argument is a type.
	var ops []*operand
	if id != _Make && id != _New {
		ops = c.evalArgs(args)
		for _, a := range ops {
			if a.mode == invalidMode {
				return false
			}
		}
	}

	if call.Ellipsis && id != _Append {
		c.errorf(call.Args[len(call.Args)-1].Pos(), "invalid operation: invalid use of ... with built-in %s", name)
		return false
	}

	nargs := len(args)
	if ops != nil {
		nargs = len(ops)
	}
	min, max := 0, 0
	switch id {
	case _Append:
		min, max = 1, -1
	case _Cap, _Len, _Close, _New, _Panic:
		min, max = 1, 1
	case _Copy, _Delete:
		min, max = 2, 2
	case _Make:
		min, max = 1, 3
	case _Print, _Println:
		min, max = 0, -1
	case _Recover:
		min, max = 0, 0
	}
	if nargs < min {
		c.errorf(call.Rparen, "not enough arguments for %s (expected %d, found %d)", ast.ExprString(call), min, nargs)
		return false
	}
	if max >= 0 && nargs > max {
		c.errorf(args[max].Pos(), "too many arguments for %s (expected %d, found %d)", ast.ExprString(call), max, nargs)
		return false
	}

	switch id {
	case _Append:
		s := ops[0]
		if s.isNil() {
			c.errorf(s.expr.Pos(), "first argument to append must be a typed slice; have untyped nil")
			return false
		}
		sl, ok := under(s.typ).(*Slice)
		if !ok {
			c.errorf(s.expr.Pos(), "invalid argument: %s is not a slice", s)
			return false
		}
		if call.Ellipsis {
			if len(ops) != 2 {
				c.errorf(call.Pos(), "can only use ... with final argument in list")
				return false
			}
			y := ops[1]
			// append([]byte, string...)
			if bt, ok := under(sl.elem).(*Basic); ok && bt.kind == Uint8 && isString(y.typ) {
				if isUntyped(y.typ) {
					c.convertUntyped(y, Typ[String])
				}
			} else {
				c.assignment(y, NewSlice(sl.elem), "argument to append")
				if y.mode == invalidMode {
					return false
				}
			}
		} else {
			for _, a := range ops[1:] {
				c.assignment(a, sl.elem, "argument to append")
				if a.mode == invalidMode {
					return false
				}
			}
		}
		x.mode = value
		x.typ = s.typ

	case _Cap, _Len:
		a := ops[0]
		mode := invalidMode
		var val constant.Value
		switch t := under(a.typ).(type) {
		case *Basic:
			if isString(t) && id == _Len {
				if a.mode == constantMode {
					mode = constantMode
					val = constant.MakeInt64(int64(len(constant.StringVal(a.val))))
				} else {
					mode = value
				}
			}
		case *Array:
			mode = value
			if !hasCallOrRecv(a.expr) {
				mode = constantMode
				val = constant.MakeInt64(t.len)
			}
		case *Pointer:
			if arr, ok := under(t.elem).(*Array); ok {
				mode = value
				if !hasCallOrRecv(a.expr) {
					mode = constantMode
					val = constant.MakeInt64(arr.len)
				}
			}
		case *Slice, *Chan:
			mode = value
		case *Map:
			if id == _Len {
				mode = value
			}
		}
		if mode == invalidMode {
			c.errorf(a.expr.Pos(), "invalid argument: %s for built-in %s", a, name)
			return false
		}
		if isUntyped(a.typ) {
			c.convertUntyped(a, Default(a.typ))
		}
		x.mode, x.typ, x.val = mode, Typ[Int], val

	case _Close:
		a := ops[0]
		ch, ok := under(a.typ).(*Chan)
		if !ok {
			c.errorf(a.expr.Pos(), "invalid operation: cannot close non-channel %s", a)
			return false
		}
		if ch.dir == RecvOnly {
			c.errorf(a.expr.Pos(), "invalid operation: cannot close receive-only channel %s", a)
			return false
		}
		x.mode = novalue
		x.typ = NewTuple()

	case _Copy:
		dst, src := ops[0], ops[1]
		ds, ok := under(dst.typ).(*Slice)
		if !ok {
			c.errorf(dst.expr.Pos(), "invalid argument: copy expects slice arguments; found %s and %s", dst, src)
			return false
		}
		switch s := under(src.typ).(type) {
		case *Slice:
			if !Identical(ds.elem, s.elem) {
				c.errorf(call.Pos(), "invalid argument: arguments to copy %s and %s have different element types %s and %s", dst, src, ds.elem, s.elem)
				return false
			}
		case *Basic:
			if bt, ok := under(ds.elem).(*Basic); !(isString(s) && ok && bt.kind == Uint8) {
				c.errorf(call.Pos(), "invalid argument: arguments to copy %s and %s have different element types", dst, src)
				return false
			}
			if isUntyped(src.typ) {
				c.convertUntyped(src, Typ[String])
			}
		default:
			c.errorf(src.expr.Pos(), "invalid argument: copy expects slice arguments; found %s and %s", dst, src)
			return false
		}
		x.mode = value
		x.typ = Typ[Int]

	case _Delete:
		m, k := ops[0], ops[1]
		mt, ok := under(m.typ).(*Map)
		if !ok {
			c.errorf(m.expr.Pos(), "invalid argument: %s is not a map", m)
			return false
		}
		c.assignment(k, mt.key, "argument to delete")
		if k.mode == invalidMode {
			return false
		}
		x.mode = novalue
		x.typ = NewTuple()

	case _Make:
		T := c.typ(args[0])
		if !isValid(T) {
			c.useArgs(args[1:])
			return false
		}
		var min int
		switch under(T).(type) {
		case *Slice:
			min = 2
		case *Map, *Chan:
			min = 1
		default:
			c.errorf(args[0].Pos(), "invalid argument: cannot make %s; type must be slice, map, or channel", ast.ExprString(args[0]))
			c.useArgs(args[1:])
			return false
		}
		if nargs < min || nargs > min+1 {
			c.errorf(call.Pos(), "invalid operation: %s expects %d or %d arguments; found %d", ast.ExprString(call), min, min+1, nargs)
			c.useArgs(args[1:])
			return false
		}
		sizes := make([]int64, 0, 2)
		for _, a := range args[1:] {
			var s operand
			c.expr(&s, a)
			if !c.isValidIndex(&s, "index", false) {
				continue
			}
			if s.mode == constantMode {
				if v, ok := constant.Int64Val(constant.ToInt(s.val)); ok {
					sizes = append(sizes, v)
				}
			}
		}
		if len(sizes) == 2 && sizes[0] > sizes[1] {
			c.errorf(args[1].Pos(), "invalid argument: length and capacity swapped")
		}
		x.mode = value
		x.typ = T

	case _New:
		T := c.typ(args[0])
		if !isValid(T) {
			return false
		}
		x.mode = value
		x.typ = NewPointer(T)

	case _Panic:
		a := ops[0]
		c.assignment(a, universeAny, "argument to panic")
		if a.mode == invalidMode {
			return false
		}
		x.mode = novalue
		x.typ = NewTuple()

	case _Print, _Println:
		for _, a := range ops {
			c.assignment(a, nil, "argument to "+name)
			if a.mode == invalidMode {
				return false
			}
		}
		x.mode = novalue
		x.typ = NewTuple()

	case _Recover:
		x.mode = value
		x.typ = universeAny
	}
	if x.mode != constantMode {
		x.val = nil
	}
	return true
}

// hasCallOrRecv reports whether e contains a function call or channel
// receive, which makes len/cap of an array non-constant.
func hasCallOrRecv(e ast.Expr) bool {
	found := false
	ast.Inspect(e, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.CallExpr:
			found = true
		case *ast.UnaryExpr:
			if n.Op == token.ARROW {
				found = true
			}
		}
		return !found
	})
	return found
}
