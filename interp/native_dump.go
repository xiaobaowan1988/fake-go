package interp

import (
	"fmt"
	"strings"

	"github.com/xiaobaowan1988/fake-go/types"
)

// A tiny stand-in for the reflection that ast.Dump needs: the self-hosted
// ast package declares `func Dump(n Node) string` without a body and this
// native walks the interpreter's values guided by their static types.

func init() {
	natives["github.com/xiaobaowan1988/fake-go/selfhost/ast.Dump"] = func(in *Interp, a []Value) []Value {
		var b strings.Builder
		in.dumpValue(&b, a[0], nil, 0)
		return ret(b.String())
	}
}

func (in *Interp) dumpValue(b *strings.Builder, v Value, t types.Type, indent int) {
	pad := strings.Repeat("  ", indent)
	if t == nil || types.IsInterface(t) {
		iv, _ := v.(*Iface)
		if iv == nil {
			b.WriteString("nil")
			return
		}
		t, v = iv.T, iv.V
	}
	if p, ok := under(t).(*types.Pointer); ok {
		if v == nil {
			b.WriteString("nil")
			return
		}
		t = p.Elem()
	}
	switch u := under(t).(type) {
	case *types.Struct:
		sv := v.(*StructVal)
		name := ""
		if n, ok := t.(*types.Named); ok {
			name = n.Obj().Name()
		}
		field := func(n string) (Value, types.Type) {
			for i := 0; i < u.NumFields(); i++ {
				if u.Field(i).Name() == n {
					return sv.Fields[i], u.Field(i).Type()
				}
			}
			panic("interp: Dump: no field " + n)
		}
		switch name {
		case "Ident":
			nm, _ := field("Name")
			fmt.Fprintf(b, "Ident(%s)", nm)
			return
		case "BasicLit":
			k, kt := field("Kind")
			val, _ := field("Value")
			fmt.Fprintf(b, "BasicLit(%s %s)", in.sprint([]Value{&Iface{T: kt, V: k}}, false), val)
			return
		}
		b.WriteString(name + " {\n")
		for i := 0; i < u.NumFields(); i++ {
			f := u.Field(i)
			if typeString(f.Type()) == "token.Pos" || in.dumpEmpty(sv.Fields[i], f.Type()) {
				continue
			}
			b.WriteString(pad + "  " + f.Name() + ": ")
			in.dumpValue(b, sv.Fields[i], f.Type(), indent+1)
			b.WriteString("\n")
		}
		b.WriteString(pad + "}")
	case *types.Slice:
		b.WriteString("[\n")
		for _, e := range v.(Slice).elems() {
			b.WriteString(pad + "  ")
			in.dumpValue(b, e, u.Elem(), indent+1)
			b.WriteString("\n")
		}
		b.WriteString(pad + "]")
	case *types.Basic:
		if basicKind(t) == types.String {
			fmt.Fprintf(b, "%q", v)
			return
		}
		b.WriteString(in.sprint([]Value{&Iface{T: t, V: v}}, false))
	default:
		panic(fmt.Sprintf("interp: Dump of %s", typeString(t)))
	}
}

func (in *Interp) dumpEmpty(v Value, t types.Type) bool {
	switch under(t).(type) {
	case *types.Slice:
		s, _ := v.(Slice)
		return s.len == 0
	case *types.Interface, *types.Pointer:
		if iv, ok := v.(*Iface); ok {
			return iv == nil
		}
		return v == nil
	case *types.Basic:
		switch x := v.(type) {
		case string:
			return x == ""
		case bool:
			return !x
		case int64:
			return x == 0
		case uint64:
			return x == 0
		case float64:
			return x == 0
		}
	}
	return false
}

func init() {
	natives["github.com/xiaobaowan1988/fake-go/selfhost/ast.Inspect"] = func(in *Interp, a []Value) []Value {
		if a[0] != nil {
			in.inspectValue(a[0], nil, a[1])
		}
		return nil
	}
}

// inspectValue is ast.Inspect: a depth-first walk over the interpreter's
// values, guided by static types, calling f for every pointer that has a Pos
// method (every ast.Node).
func (in *Interp) inspectValue(v Value, t types.Type, f Value) {
	if t == nil || types.IsInterface(t) {
		iv, _ := v.(*Iface)
		if iv == nil {
			return
		}
		in.inspectValue(iv.V, iv.T, f)
		return
	}
	switch u := under(t).(type) {
	case *types.Pointer:
		if v == nil {
			return
		}
		if obj, _, _ := types.LookupFieldOrMethod(t, "Pos"); obj != nil {
			if _, ok := obj.(*types.Func); ok {
				if !in.callWith(f, nil, false, []Value{&Iface{T: t, V: v}})[0].(bool) {
					return
				}
			}
		}
		in.inspectValue(v, u.Elem(), f)
	case *types.Struct:
		sv := v.(*StructVal)
		for i := 0; i < u.NumFields(); i++ {
			in.inspectValue(sv.Fields[i], u.Field(i).Type(), f)
		}
	case *types.Slice:
		s, _ := v.(Slice)
		for _, e := range s.elems() {
			in.inspectValue(e, u.Elem(), f)
		}
	}
}
