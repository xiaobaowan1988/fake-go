package types

import (
	"go/constant"
	gotoken "go/token"
	"math"

	"github.com/xiaobaowan1988/fake-go/token"
)

// convErr describes why an implicit conversion of a constant failed.
type convErr int

const (
	convOK convErr = iota
	convMismatch
	convTruncated
	convOverflows
)

func (e convErr) suffix() string {
	switch e {
	case convTruncated:
		return " (truncated)"
	case convOverflows:
		return " (overflows)"
	}
	return ""
}

// goOp maps an operator to its go/token counterpart.
func goOp(t token.Type) gotoken.Token {
	switch t {
	case token.ADD:
		return gotoken.ADD
	case token.SUB:
		return gotoken.SUB
	case token.MUL:
		return gotoken.MUL
	case token.QUO:
		return gotoken.QUO
	case token.REM:
		return gotoken.REM
	case token.AND:
		return gotoken.AND
	case token.OR:
		return gotoken.OR
	case token.XOR:
		return gotoken.XOR
	case token.SHL:
		return gotoken.SHL
	case token.SHR:
		return gotoken.SHR
	case token.AND_NOT:
		return gotoken.AND_NOT
	case token.LAND:
		return gotoken.LAND
	case token.LOR:
		return gotoken.LOR
	case token.EQL:
		return gotoken.EQL
	case token.NEQ:
		return gotoken.NEQ
	case token.LSS:
		return gotoken.LSS
	case token.LEQ:
		return gotoken.LEQ
	case token.GTR:
		return gotoken.GTR
	case token.GEQ:
		return gotoken.GEQ
	case token.NOT:
		return gotoken.NOT
	}
	return gotoken.ILLEGAL
}

func isComparison(op token.Type) bool {
	switch op {
	case token.EQL, token.NEQ, token.LSS, token.LEQ, token.GTR, token.GEQ:
		return true
	}
	return false
}

func isShift(op token.Type) bool { return op == token.SHL || op == token.SHR }

// representableConst reports whether the constant x can be represented as a
// value of the basic type typ, returning the possibly rounded value.
func representableConst(x constant.Value, typ *Basic) (constant.Value, convErr) {
	if x.Kind() == constant.Unknown {
		return x, convOK // an earlier error already produced this
	}
	switch info := typ.info; {
	case info&IsInteger != 0:
		if k := x.Kind(); k != constant.Int && k != constant.Float {
			return nil, convMismatch
		}
		xi := constant.ToInt(x)
		if xi.Kind() != constant.Int {
			return nil, convTruncated
		}
		if info&IsUntyped != 0 {
			return xi, convOK
		}
		if !fitsInt(xi, typ) {
			return nil, convOverflows
		}
		return xi, convOK
	case info&IsFloat != 0:
		if k := x.Kind(); k != constant.Int && k != constant.Float {
			return nil, convMismatch
		}
		xf := constant.ToFloat(x)
		if xf.Kind() != constant.Float {
			return nil, convMismatch
		}
		switch typ.kind {
		case Float32:
			f, _ := constant.Float32Val(xf)
			if math.IsInf(float64(f), 0) {
				return nil, convOverflows
			}
			return constant.MakeFloat64(float64(f)), convOK
		case Float64:
			f, _ := constant.Float64Val(xf)
			if math.IsInf(f, 0) {
				return nil, convOverflows
			}
			return constant.MakeFloat64(f), convOK
		}
		return xf, convOK
	case info&IsString != 0:
		if x.Kind() == constant.String {
			return x, convOK
		}
	case info&IsBoolean != 0:
		if x.Kind() == constant.Bool {
			return x, convOK
		}
	}
	return nil, convMismatch
}

// fitsInt reports whether the integer constant x fits the sized integer type t.
func fitsInt(x constant.Value, t *Basic) bool {
	bits := t.bits()
	if t.info&IsUnsigned != 0 {
		max := constant.Shift(constant.MakeInt64(1), gotoken.SHL, bits)
		max = constant.BinaryOp(max, gotoken.SUB, constant.MakeInt64(1))
		return constant.Sign(x) >= 0 && constant.Compare(x, gotoken.LEQ, max)
	}
	one := constant.MakeInt64(1)
	max := constant.BinaryOp(constant.Shift(one, gotoken.SHL, bits-1), gotoken.SUB, one)
	min := constant.UnaryOp(gotoken.SUB, constant.Shift(one, gotoken.SHL, bits-1), 0)
	return constant.Compare(x, gotoken.GEQ, min) && constant.Compare(x, gotoken.LEQ, max)
}

// foldBinary evaluates x op y for constants. intDiv selects integer division.
func foldBinary(x, y constant.Value, op token.Type, intDiv bool) constant.Value {
	tok := goOp(op)
	if op == token.QUO && intDiv {
		tok = gotoken.QUO_ASSIGN // integer division
	}
	return constant.BinaryOp(x, tok, y)
}
