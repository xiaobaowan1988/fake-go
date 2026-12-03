package ast

import (
	"fmt"
	"reflect"
	"strings"

	"github.com/xiaobaowan1988/fake-go/token"
)

// Inspect traverses the tree rooted at n in depth-first order, calling f for
// every node. If f returns false, the node's children are skipped.
//
// It uses reflection, so it needs no per-node boilerplate and cannot fall out
// of sync with the node definitions.
func Inspect(n Node, f func(Node) bool) {
	if n != nil {
		walk(reflect.ValueOf(n), f)
	}
}

func walk(v reflect.Value, f func(Node) bool) {
	switch v.Kind() {
	case reflect.Interface:
		if !v.IsNil() {
			walk(v.Elem(), f)
		}
	case reflect.Ptr:
		if v.IsNil() {
			return
		}
		if n, ok := v.Interface().(Node); ok && !f(n) {
			return
		}
		walk(v.Elem(), f)
	case reflect.Struct:
		for i := 0; i < v.NumField(); i++ {
			walk(v.Field(i), f)
		}
	case reflect.Slice:
		for i := 0; i < v.Len(); i++ {
			walk(v.Index(i), f)
		}
	}
}

var posType = reflect.TypeOf(token.Pos{})

// Dump returns an indented textual representation of the tree rooted at n,
// omitting positions and zero-valued fields. It is meant for debugging and
// golden tests.
func Dump(n Node) string {
	var b strings.Builder
	dump(&b, reflect.ValueOf(n), 0)
	return b.String()
}

func dump(b *strings.Builder, v reflect.Value, indent int) {
	pad := strings.Repeat("  ", indent)
	switch v.Kind() {
	case reflect.Interface, reflect.Ptr:
		if v.IsNil() {
			b.WriteString("nil")
			return
		}
		dump(b, v.Elem(), indent)
	case reflect.Struct:
		switch x := v.Interface().(type) {
		case Ident:
			fmt.Fprintf(b, "Ident(%s)", x.Name)
			return
		case BasicLit:
			fmt.Fprintf(b, "BasicLit(%s %s)", x.Kind, x.Value)
			return
		}
		t := v.Type()
		b.WriteString(t.Name() + " {\n")
		for i := 0; i < t.NumField(); i++ {
			f := v.Field(i)
			if t.Field(i).Type == posType || isEmpty(f) {
				continue
			}
			b.WriteString(pad + "  " + t.Field(i).Name + ": ")
			dump(b, f, indent+1)
			b.WriteString("\n")
		}
		b.WriteString(pad + "}")
	case reflect.Slice:
		b.WriteString("[\n")
		for i := 0; i < v.Len(); i++ {
			b.WriteString(pad + "  ")
			dump(b, v.Index(i), indent+1)
			b.WriteString("\n")
		}
		b.WriteString(pad + "]")
	case reflect.String:
		fmt.Fprintf(b, "%q", v.String())
	default:
		fmt.Fprint(b, v.Interface())
	}
}

func isEmpty(v reflect.Value) bool {
	if v.Kind() == reflect.Slice {
		return v.Len() == 0
	}
	return v.IsZero()
}
