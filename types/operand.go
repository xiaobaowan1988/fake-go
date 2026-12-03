package types

import (
	"go/constant"
	"strings"

	"github.com/xiaobaowan1988/fake-go/ast"
)

type operandMode byte

const (
	invalidMode  operandMode = iota // operand is invalid
	novalue                         // operand represents no value (result of a function call w/o result)
	builtinMode                     // operand is a built-in function
	typexpr                         // operand is a type
	constantMode                    // operand is a constant; the operand's typ is a Basic type
	variable                        // operand is an addressable variable
	mapindex                        // operand is a map index expression (acts like a variable on lhs, commaok on rhs of an assignment)
	value                           // operand is a computed value
	commaok                         // like value, but operand may be used in a comma,ok expression
	genericMode                     // operand is a generic function or type that is not instantiated yet
)

var operandModeString = [...]string{
	invalidMode:  "invalid operand",
	novalue:      "no value",
	builtinMode:  "built-in",
	typexpr:      "type",
	constantMode: "constant",
	variable:     "variable",
	mapindex:     "map index expression",
	value:        "value",
	commaok:      "comma, ok expression",
	genericMode:  "generic",
}

// An operand is the result of evaluating an expression.
type operand struct {
	mode operandMode
	typ  Type
	val  constant.Value
	expr ast.Expr
	id   BuiltinID // for builtinMode

	gen   *tmpl  // for genericMode: the generic declaration
	targs []Type // for genericMode: explicitly supplied type arguments
}

// String formats the operand for diagnostics, e.g. `x (variable of type int)`
// or `1 (untyped int constant)`.
func (x *operand) String() string {
	var expr string
	if x.expr != nil {
		expr = ast.ExprString(x.expr)
	}
	if x.mode == value && x.typ == Type(Typ[UntypedNil]) {
		return "nil"
	}

	var b strings.Builder
	if expr != "" {
		b.WriteString(expr)
		b.WriteString(" (")
	}
	hasType := false
	switch x.mode {
	case invalidMode, novalue, builtinMode, typexpr:
	default:
		if x.typ != nil {
			if isUntyped(x.typ) {
				b.WriteString(x.typ.(*Basic).name + " ")
			} else {
				hasType = true
			}
		}
	}
	b.WriteString(operandModeString[x.mode])
	if x.mode == constantMode && x.val != nil {
		if s := x.val.String(); s != expr {
			b.WriteString(" " + s)
		}
	}
	if hasType {
		if isValid(x.typ) {
			b.WriteString(" of type " + x.typ.String())
		} else {
			b.WriteString(" with invalid type")
		}
	}
	if expr != "" {
		b.WriteString(")")
	}
	return b.String()
}

func (x *operand) isNil() bool {
	return x.mode == value && x.typ == Type(Typ[UntypedNil])
}

func unparen(e ast.Expr) ast.Expr {
	for {
		p, ok := e.(*ast.ParenExpr)
		if !ok {
			return e
		}
		e = p.X
	}
}
