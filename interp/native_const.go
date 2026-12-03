package interp

import (
	"go/constant"
	gotoken "go/token"
	"strconv"
)

// Natives for the go/constant stub: a constant.Value is an *Iface whose
// dynamic value is a struct holding the real Go constant.

func (in *Interp) wrapConst(v constant.Value) Value {
	return &Iface{T: in.stubPtrType("go/constant", "val"), V: &StructVal{Fields: []Value{v}}}
}

func unwrapConst(v Value) constant.Value {
	switch x := v.(type) {
	case *Iface:
		return x.V.(*StructVal).Fields[0].(constant.Value)
	case *StructVal:
		return x.Fields[0].(constant.Value)
	}
	panic("interp: not a constant value")
}

func init() {
	c := func(name string, f nativeFn) { natives["go/constant."+name] = f }
	c("val.Kind", func(in *Interp, a []Value) []Value { return ret(int64(unwrapConst(a[0]).Kind())) })
	c("val.String", func(in *Interp, a []Value) []Value { return ret(unwrapConst(a[0]).String()) })
	c("val.ExactString", func(in *Interp, a []Value) []Value { return ret(unwrapConst(a[0]).ExactString()) })
	c("MakeUnknown", func(in *Interp, a []Value) []Value { return ret(in.wrapConst(constant.MakeUnknown())) })
	c("MakeBool", func(in *Interp, a []Value) []Value { return ret(in.wrapConst(constant.MakeBool(a[0].(bool)))) })
	c("MakeString", func(in *Interp, a []Value) []Value { return ret(in.wrapConst(constant.MakeString(a[0].(string)))) })
	c("MakeInt64", func(in *Interp, a []Value) []Value { return ret(in.wrapConst(constant.MakeInt64(a[0].(int64)))) })
	c("MakeUint64", func(in *Interp, a []Value) []Value { return ret(in.wrapConst(constant.MakeUint64(a[0].(uint64)))) })
	c("MakeFloat64", func(in *Interp, a []Value) []Value { return ret(in.wrapConst(constant.MakeFloat64(a[0].(float64)))) })
	c("MakeFromLiteral", func(in *Interp, a []Value) []Value {
		return ret(in.wrapConst(constant.MakeFromLiteral(a[0].(string), gotoken.Token(a[1].(int64)), uint(a[2].(uint64)))))
	})
	c("BoolVal", func(in *Interp, a []Value) []Value { return ret(constant.BoolVal(unwrapConst(a[0]))) })
	c("StringVal", func(in *Interp, a []Value) []Value { return ret(constant.StringVal(unwrapConst(a[0]))) })
	c("Int64Val", func(in *Interp, a []Value) []Value {
		v, ok := constant.Int64Val(unwrapConst(a[0]))
		return ret(v, ok)
	})
	c("Uint64Val", func(in *Interp, a []Value) []Value {
		v, ok := constant.Uint64Val(unwrapConst(a[0]))
		return ret(v, ok)
	})
	c("Float32Val", func(in *Interp, a []Value) []Value {
		v, ok := constant.Float32Val(unwrapConst(a[0]))
		return ret(float64(v), ok)
	})
	c("Float64Val", func(in *Interp, a []Value) []Value {
		v, ok := constant.Float64Val(unwrapConst(a[0]))
		return ret(v, ok)
	})
	c("Sign", func(in *Interp, a []Value) []Value { return ret(int64(constant.Sign(unwrapConst(a[0])))) })
	c("ToInt", func(in *Interp, a []Value) []Value { return ret(in.wrapConst(constant.ToInt(unwrapConst(a[0])))) })
	c("ToFloat", func(in *Interp, a []Value) []Value { return ret(in.wrapConst(constant.ToFloat(unwrapConst(a[0])))) })
	c("BinaryOp", func(in *Interp, a []Value) []Value {
		return ret(in.wrapConst(constant.BinaryOp(unwrapConst(a[0]), gotoken.Token(a[1].(int64)), unwrapConst(a[2]))))
	})
	c("UnaryOp", func(in *Interp, a []Value) []Value {
		return ret(in.wrapConst(constant.UnaryOp(gotoken.Token(a[0].(int64)), unwrapConst(a[1]), uint(a[2].(uint64)))))
	})
	c("Shift", func(in *Interp, a []Value) []Value {
		return ret(in.wrapConst(constant.Shift(unwrapConst(a[0]), gotoken.Token(a[1].(int64)), uint(a[2].(uint64)))))
	})
	c("Compare", func(in *Interp, a []Value) []Value {
		return ret(constant.Compare(unwrapConst(a[0]), gotoken.Token(a[1].(int64)), unwrapConst(a[2])))
	})

	natives["strconv.Unquote"] = func(in *Interp, a []Value) []Value {
		s, err := strconv.Unquote(a[0].(string))
		if err != nil {
			return ret("", in.newError(err.Error()))
		}
		return ret(s, nil)
	}
}
