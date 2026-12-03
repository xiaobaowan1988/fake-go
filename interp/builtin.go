package interp

import (
	"fmt"
	"os"

	"github.com/xiaobaowan1988/fake-go/ast"
	"github.com/xiaobaowan1988/fake-go/types"
)

// builtin executes a call of a predeclared function.
func (in *Interp) builtin(id types.BuiltinID, call *ast.CallExpr, env *Env) []Value {
	args := call.Args
	switch id {
	case types.BuiltinLen, types.BuiltinCap:
		return []Value{in.lenCap(id == types.BuiltinCap, args[0], env)}

	case types.BuiltinAppend:
		st := in.typeOf(call)
		et := under(st).(*types.Slice).Elem()
		s := in.evalAs(args[0], st, env).(Slice)
		var vs []Value
		if call.Ellipsis {
			src := in.eval(args[1], env)
			if str, ok := src.(string); ok {
				for i := 0; i < len(str); i++ {
					vs = append(vs, uint64(str[i]))
				}
			} else {
				for _, v := range src.(Slice).elems() {
					vs = append(vs, copyAs(v, et))
				}
			}
		} else {
			for _, a := range args[1:] {
				vs = append(vs, in.evalAs(a, et, env))
			}
		}
		return []Value{appendVals(s, vs, et)}

	case types.BuiltinCopy:
		dst := in.eval(args[0], env).(Slice)
		src := in.eval(args[1], env)
		var from []Value
		if str, ok := src.(string); ok {
			for i := 0; i < len(str); i++ {
				from = append(from, uint64(str[i]))
			}
		} else {
			from = append([]Value(nil), src.(Slice).elems()...)
		}
		n := min(dst.len, len(from))
		for i := 0; i < n; i++ {
			dst.base.elems[dst.off+i] = copyAs(from[i], under(in.typeOf(args[0])).(*types.Slice).Elem())
		}
		return []Value{int64(n)}

	case types.BuiltinDelete:
		mt := under(in.typeOf(args[0])).(*types.Map)
		m, _ := in.eval(args[0], env).(*MapVal)
		m.del(in.evalAs(args[1], mt.Key(), env))
		return nil

	case types.BuiltinMake:
		return []Value{in.make(call, env)}

	case types.BuiltinNew:
		t := in.typeOf(args[0])
		z := zeroValue(t)
		if isAgg(t) {
			return []Value{z}
		}
		return []Value{&Cell{z}}

	case types.BuiltinPanic:
		v := in.evalAs(args[0], types.NewInterface(nil, nil), env)
		panic(&Panic{Val: v})

	case types.BuiltinPrint, types.BuiltinPrintln:
		var parts []string
		for _, a := range args {
			parts = append(parts, in.printArg(in.eval(a, env), in.typeOf(a)))
		}
		sep := ""
		if id == types.BuiltinPrintln {
			sep = " "
		}
		s := ""
		for i, p := range parts {
			if i > 0 {
				s += sep
			}
			s += p
		}
		if id == types.BuiltinPrintln {
			s += "\n"
		}
		fmt.Fprint(in.Stderr, s)
		return nil

	case types.BuiltinRecover:
		p := env.fr.deferParent
		if p == nil || p.panic == nil {
			return []Value{nil}
		}
		v := p.panic.Val
		p.panic = nil
		return []Value{v}

	case types.BuiltinClose:
		in.chanClose(asChan(in.eval(args[0], env)))
		return nil
	}
	panic(fmt.Sprintf("interp: builtin %s", id))
}

func (in *Interp) printArg(v Value, t types.Type) string {
	if types.IsInterface(t) {
		if iv, ok := v.(*Iface); ok {
			return fmt.Sprintf("(%s) %v", typeString(iv.T), iv.V)
		}
		return "nil"
	}
	if f, ok := v.(float64); ok {
		return fmt.Sprintf("%e", f)
	}
	return fmt.Sprint(v)
}

func (in *Interp) lenCap(isCap bool, arg ast.Expr, env *Env) Value {
	v := in.eval(arg, env)
	switch u := under(in.typeOf(arg)).(type) {
	case *types.Basic:
		return int64(len(v.(string)))
	case *types.Slice:
		s := v.(Slice)
		if isCap {
			return int64(s.cap)
		}
		return int64(s.len)
	case *types.Array:
		return int64(u.Len())
	case *types.Pointer:
		return int64(under(u.Elem()).(*types.Array).Len())
	case *types.Map:
		m, _ := v.(*MapVal)
		return int64(m.Len())
	case *types.Chan:
		ch := asChan(v)
		if ch == nil {
			return int64(0)
		}
		if isCap {
			return int64(ch.cap)
		}
		return int64(len(ch.buf))
	}
	panic("interp: bad len argument")
}

// appendVals appends vs to s, reallocating like Go when the capacity is
// exceeded. Slots beyond the length of a fresh array stay nil until used.
func appendVals(s Slice, vs []Value, et types.Type) Slice {
	n := s.len + len(vs)
	if n <= s.cap {
		copy(s.base.elems[s.off+s.len:], vs)
		return Slice{base: s.base, off: s.off, len: n, cap: s.cap}
	}
	newCap := s.cap * 2
	if newCap < n {
		newCap = n
	}
	elems := make([]Value, newCap)
	for i, v := range s.elems() {
		if v != nil {
			elems[i] = copyAs(v, et)
		}
	}
	copy(elems[s.len:], vs)
	return Slice{base: &backing{elems}, off: 0, len: n, cap: newCap}
}

func (in *Interp) make(call *ast.CallExpr, env *Env) Value {
	t := in.typeOf(call.Args[0])
	intArg := func(i int) int {
		n := toInt(in.eval(call.Args[i], env))
		if n < 0 {
			in.rtPanic("makeslice: len out of range")
		}
		return int(n)
	}
	switch u := under(t).(type) {
	case *types.Slice:
		n := intArg(1)
		c := n
		if len(call.Args) > 2 {
			c = intArg(2)
			if c < n {
				in.rtPanic("makeslice: cap out of range")
			}
		}
		elems := make([]Value, c)
		for i := 0; i < n; i++ {
			elems[i] = zeroValue(u.Elem())
		}
		return Slice{base: &backing{elems}, len: n, cap: c}
	case *types.Map:
		return newMap(u.Key())
	case *types.Chan:
		n := 0
		if len(call.Args) > 1 {
			n = intArg(1)
		}
		return &Chan{elem: u.Elem(), cap: n}
	}
	panic("interp: bad make")
}

var _ = os.Stdout
