package ast

import (
	"strings"
)

// ExprString renders an expression or type as compact source text. Binary
// expressions are always parenthesized, so the output makes operator
// precedence and associativity visible; it is not meant to round-trip.
func ExprString(e Expr) string {
	var b strings.Builder
	writeExpr(&b, e)
	return b.String()
}

func writeExprs(b *strings.Builder, list []Expr) {
	for i, e := range list {
		if i > 0 {
			b.WriteString(", ")
		}
		writeExpr(b, e)
	}
}

func writeFields(b *strings.Builder, fl *FieldList, sep string) {
	if fl == nil {
		return
	}
	for i, f := range fl.List {
		if i > 0 {
			b.WriteString(sep)
		}
		for j, n := range f.Names {
			if j > 0 {
				b.WriteString(", ")
			}
			b.WriteString(n.Name)
		}
		if len(f.Names) > 0 && f.Type != nil {
			if _, isMethod := f.Type.(*FuncType); isMethod && sep == "; " {
				writeSignature(b, f.Type.(*FuncType))
				continue
			}
			b.WriteString(" ")
		}
		if f.Type != nil {
			writeExpr(b, f.Type)
		}
		if f.Tag != nil {
			b.WriteString(" " + f.Tag.Value)
		}
	}
}

func writeSignature(b *strings.Builder, t *FuncType) {
	b.WriteString("(")
	writeFields(b, t.Params, ", ")
	b.WriteString(")")
	if r := t.Results; r != nil && len(r.List) > 0 {
		b.WriteString(" ")
		if r.Opening.Line > 0 {
			b.WriteString("(")
			writeFields(b, r, ", ")
			b.WriteString(")")
		} else {
			writeFields(b, r, ", ")
		}
	}
}

func writeExpr(b *strings.Builder, e Expr) {
	switch x := e.(type) {
	case nil:
		b.WriteString("<nil>")
	case *BadExpr:
		b.WriteString("<bad>")
	case *Ident:
		b.WriteString(x.Name)
	case *BasicLit:
		b.WriteString(x.Value)
	case *Ellipsis:
		b.WriteString("...")
		if x.Elt != nil {
			writeExpr(b, x.Elt)
		}
	case *FuncLit:
		b.WriteString("func")
		writeSignature(b, x.Type)
		b.WriteString(" {...}")
	case *CompositeLit:
		if x.Type != nil {
			writeExpr(b, x.Type)
		}
		b.WriteString("{")
		writeExprs(b, x.Elts)
		b.WriteString("}")
	case *ParenExpr:
		b.WriteString("(")
		writeExpr(b, x.X)
		b.WriteString(")")
	case *SelectorExpr:
		writeExpr(b, x.X)
		b.WriteString("." + x.Sel.Name)
	case *IndexExpr:
		writeExpr(b, x.X)
		b.WriteString("[")
		writeExpr(b, x.Index)
		b.WriteString("]")
	case *IndexListExpr:
		writeExpr(b, x.X)
		b.WriteString("[")
		writeExprs(b, x.Indices)
		b.WriteString("]")
	case *SliceExpr:
		writeExpr(b, x.X)
		b.WriteString("[")
		if x.Low != nil {
			writeExpr(b, x.Low)
		}
		b.WriteString(":")
		if x.High != nil {
			writeExpr(b, x.High)
		}
		if x.Slice3 {
			b.WriteString(":")
			if x.Max != nil {
				writeExpr(b, x.Max)
			}
		}
		b.WriteString("]")
	case *TypeAssertExpr:
		writeExpr(b, x.X)
		b.WriteString(".(")
		if x.Type == nil {
			b.WriteString("type")
		} else {
			writeExpr(b, x.Type)
		}
		b.WriteString(")")
	case *CallExpr:
		writeExpr(b, x.Fun)
		b.WriteString("(")
		writeExprs(b, x.Args)
		if x.Ellipsis {
			b.WriteString("...")
		}
		b.WriteString(")")
	case *StarExpr:
		b.WriteString("*")
		writeExpr(b, x.X)
	case *UnaryExpr:
		b.WriteString(x.Op.String())
		writeExpr(b, x.X)
	case *BinaryExpr:
		b.WriteString("(")
		writeExpr(b, x.X)
		b.WriteString(" " + x.Op.String() + " ")
		writeExpr(b, x.Y)
		b.WriteString(")")
	case *KeyValueExpr:
		writeExpr(b, x.Key)
		b.WriteString(": ")
		writeExpr(b, x.Value)
	case *ArrayType:
		b.WriteString("[")
		if x.Len != nil {
			writeExpr(b, x.Len)
		}
		b.WriteString("]")
		writeExpr(b, x.Elt)
	case *StructType:
		b.WriteString("struct{")
		writeFields(b, x.Fields, "; ")
		b.WriteString("}")
	case *FuncType:
		b.WriteString("func")
		writeSignature(b, x)
	case *InterfaceType:
		b.WriteString("interface{")
		writeFields(b, x.Methods, "; ")
		b.WriteString("}")
	case *MapType:
		b.WriteString("map[")
		writeExpr(b, x.Key)
		b.WriteString("]")
		writeExpr(b, x.Value)
	case *ChanType:
		switch x.Dir {
		case SEND:
			b.WriteString("chan<- ")
		case RECV:
			b.WriteString("<-chan ")
		default:
			b.WriteString("chan ")
		}
		writeExpr(b, x.Value)
	default:
		b.WriteString("<unknown>")
	}
}
