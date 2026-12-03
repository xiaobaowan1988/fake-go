package types

import (
	"fmt"
	gotoken "go/token"
	"strings"
)

// go/token and go/constant are stubbed for the self-hosted type checker:
// constants are opaque values implemented natively by the interpreter (see
// interp/native_const.go). The token numbers are those of the real go/token,
// so natives can pass them straight through.
func init() {
	toks := map[string]gotoken.Token{
		"ILLEGAL": gotoken.ILLEGAL, "INT": gotoken.INT, "FLOAT": gotoken.FLOAT, "CHAR": gotoken.CHAR,
		"STRING": gotoken.STRING, "ADD": gotoken.ADD, "SUB": gotoken.SUB, "MUL": gotoken.MUL,
		"QUO": gotoken.QUO, "REM": gotoken.REM, "AND": gotoken.AND, "OR": gotoken.OR, "XOR": gotoken.XOR,
		"SHL": gotoken.SHL, "SHR": gotoken.SHR, "AND_NOT": gotoken.AND_NOT, "LAND": gotoken.LAND,
		"LOR": gotoken.LOR, "EQL": gotoken.EQL, "LSS": gotoken.LSS, "GTR": gotoken.GTR, "NOT": gotoken.NOT,
		"NEQ": gotoken.NEQ, "LEQ": gotoken.LEQ, "GEQ": gotoken.GEQ, "QUO_ASSIGN": gotoken.QUO_ASSIGN,
	}
	var b strings.Builder
	b.WriteString("package token\n\ntype Token int\n\nconst (\n")
	for name, t := range toks {
		fmt.Fprintf(&b, "\t%s Token = %d\n", name, int(t))
	}
	b.WriteString(")\n")
	stubSources["go/token"] = b.String()

	stubSources["go/constant"] = `package constant

import "go/token"

type Kind int

const (
	Unknown Kind = iota
	Bool
	String
	Int
	Float
	Complex
)

type Value interface {
	Kind() Kind
	String() string
	ExactString() string
}

type val struct {
	v any
}

func (x *val) Kind() Kind
func (x *val) String() string
func (x *val) ExactString() string

func MakeUnknown() Value
func MakeBool(b bool) Value
func MakeString(s string) Value
func MakeInt64(x int64) Value
func MakeUint64(x uint64) Value
func MakeFloat64(x float64) Value
func MakeFromLiteral(lit string, tok token.Token, zero uint) Value
func BoolVal(x Value) bool
func StringVal(x Value) string
func Int64Val(x Value) (int64, bool)
func Uint64Val(x Value) (uint64, bool)
func Float32Val(x Value) (float32, bool)
func Float64Val(x Value) (float64, bool)
func Sign(x Value) int
func ToInt(x Value) Value
func ToFloat(x Value) Value
func BinaryOp(x_ Value, op token.Token, y_ Value) Value
func UnaryOp(op token.Token, y Value, prec uint) Value
func Shift(x Value, op token.Token, s uint) Value
func Compare(x_ Value, op token.Token, y_ Value) bool
`
}
