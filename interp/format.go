package interp

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/xiaobaowan1988/fake-go/types"
)

// spec holds the flags of one formatting directive.
type spec struct {
	plus, plusV, minus, sharp, space, zero bool
	wid, prec                              int
	hasWid, hasPrec                        bool
}

// formatValue renders a value for %v (or another verb, without flags).
func (in *Interp) formatValue(t types.Type, v Value, verb rune, plus, sharp bool) string {
	var sb strings.Builder
	in.fmtValue(&sb, t, v, verb, spec{plusV: plus, sharp: sharp}, 0)
	return sb.String()
}

func (in *Interp) fakeAddr(p Value) string {
	if p == nil {
		return "0x0"
	}
	if in.addrs == nil {
		in.addrs = map[any]uintptr{}
	}
	a, ok := in.addrs[p]
	if !ok {
		a = 0xc000010000 + uintptr(len(in.addrs))*0x10
		in.addrs[p] = a
	}
	return fmt.Sprintf("0x%x", a)
}

func pad(s string, sp spec) string {
	if !sp.hasWid {
		return s
	}
	n := sp.wid - utf8.RuneCountInString(s)
	if n <= 0 {
		return s
	}
	switch {
	case sp.minus:
		return s + strings.Repeat(" ", n)
	case sp.zero:
		// zeros go after the sign
		sign := ""
		if len(s) > 0 && (s[0] == '-' || s[0] == '+') {
			sign, s = s[:1], s[1:]
		}
		return sign + strings.Repeat("0", n) + s
	}
	return strings.Repeat(" ", n) + s
}

func (in *Interp) badVerb(sb *strings.Builder, verb rune, t types.Type, v Value) {
	sb.WriteString("%!" + string(verb) + "(" + typeString(t) + "=")
	in.fmtValue(sb, t, v, 'v', spec{}, 1)
	sb.WriteString(")")
}

func (in *Interp) fmtValue(sb *strings.Builder, t types.Type, v Value, verb rune, sp spec, depth int) {
	// Interfaces hold their dynamic type.
	if types.IsInterface(t) {
		iv, _ := v.(*Iface)
		if iv == nil {
			if verb == 'v' {
				sb.WriteString(pad("<nil>", sp))
			} else {
				sb.WriteString("%!" + string(verb) + "(<nil>)")
			}
			return
		}
		t, v = iv.T, iv.V
	}

	// Error and String methods.
	if (verb == 'v' || verb == 's' || verb == 'q' || verb == 'x' || verb == 'X') && !sp.sharp {
		if p, ok := under(t).(*types.Pointer); ok && v == nil {
			_ = p
			if types.Implements(t, in.errorT) || (in.stringerT != nil && types.Implements(t, in.stringerT)) {
				sb.WriteString("<nil>")
				return
			}
		}
		var s string
		have := false
		switch {
		case types.Implements(t, in.errorT):
			s, have = in.callStringMethod(&Iface{T: t, V: v}, "Error"), true
		case in.stringerT != nil && types.Implements(t, in.stringerT):
			s, have = in.callStringMethod(&Iface{T: t, V: v}, "String"), true
		}
		if have {
			in.fmtString(sb, s, verb, sp)
			return
		}
	}

	switch u := under(t).(type) {
	case *types.Basic:
		in.fmtBasic(sb, u, t, v, verb, sp)
	case *types.Struct:
		sv := v.(*StructVal)
		if sp.sharp && verb == 'v' {
			sb.WriteString(typeString(t))
		}
		sb.WriteByte('{')
		for i, f := range sv.Fields {
			if i > 0 {
				if sp.sharp && verb == 'v' {
					sb.WriteString(", ")
				} else {
					sb.WriteByte(' ')
				}
			}
			if sp.plusV || (sp.sharp && verb == 'v') {
				sb.WriteString(u.Field(i).Name() + ":")
			}
			in.fmtValue(sb, u.Field(i).Type(), f, verb, sp, depth+1)
		}
		sb.WriteByte('}')
	case *types.Array:
		in.fmtList(sb, t, u.Elem(), v.(*ArrayVal).Elems, verb, sp, depth)
	case *types.Slice:
		s := v.(Slice)
		if verb == 's' || verb == 'x' || verb == 'X' || verb == 'q' {
			if basicKind(u.Elem()) == types.Uint8 {
				in.fmtString(sb, bytesToString(s), verb, sp)
				return
			}
		}
		if sp.sharp && verb == 'v' && s.base == nil {
			sb.WriteString(typeString(t) + "(nil)")
			return
		}
		in.fmtList(sb, t, u.Elem(), s.elems(), verb, sp, depth)
	case *types.Map:
		m, _ := v.(*MapVal)
		if sp.sharp && verb == 'v' {
			if m == nil {
				sb.WriteString(typeString(t) + "(nil)")
				return
			}
			sb.WriteString(typeString(t) + "{")
		} else {
			sb.WriteString("map[")
		}
		for i, e := range sortedKeys(m.entries(), u.Key()) {
			if i > 0 {
				if sp.sharp && verb == 'v' {
					sb.WriteString(", ")
				} else {
					sb.WriteByte(' ')
				}
			}
			in.fmtValue(sb, u.Key(), e.key, verb, sp, depth+1)
			sb.WriteByte(':')
			in.fmtValue(sb, u.Elem(), e.val, verb, sp, depth+1)
		}
		if sp.sharp && verb == 'v' {
			sb.WriteByte('}')
		} else {
			sb.WriteByte(']')
		}
	case *types.Pointer:
		if v == nil {
			if sp.sharp && verb == 'v' {
				sb.WriteString("(" + typeString(t) + ")(nil)")
			} else {
				sb.WriteString(pad("<nil>", sp))
			}
			return
		}
		if verb == 'p' || depth > 0 {
			sb.WriteString(pad(in.fakeAddr(v), sp))
			return
		}
		switch under(u.Elem()).(type) {
		case *types.Struct, *types.Array, *types.Slice, *types.Map:
			sb.WriteByte('&')
			in.fmtValue(sb, u.Elem(), in.deref(v, u.Elem()), verb, sp, depth+1)
		default:
			sb.WriteString(pad(in.fakeAddr(v), sp))
		}
	default: // func, chan
		if v == nil {
			sb.WriteString(pad("<nil>", sp))
		} else {
			sb.WriteString(pad(in.fakeAddr(v), sp))
		}
	}
}

func (in *Interp) fmtList(sb *strings.Builder, t, et types.Type, elems []Value, verb rune, sp spec, depth int) {
	if sp.sharp && verb == 'v' {
		sb.WriteString(typeString(t) + "{")
	} else {
		sb.WriteByte('[')
	}
	for i, e := range elems {
		if i > 0 {
			if sp.sharp && verb == 'v' {
				sb.WriteString(", ")
			} else {
				sb.WriteByte(' ')
			}
		}
		in.fmtValue(sb, et, e, verb, sp, depth+1)
	}
	if sp.sharp && verb == 'v' {
		sb.WriteByte('}')
	} else {
		sb.WriteByte(']')
	}
}

func (in *Interp) fmtString(sb *strings.Builder, s string, verb rune, sp spec) {
	switch verb {
	case 'v', 's':
		if sp.hasPrec {
			if r := []rune(s); len(r) > sp.prec {
				s = string(r[:sp.prec])
			}
		}
		sb.WriteString(pad(s, sp))
	case 'q':
		sb.WriteString(pad(strconv.Quote(s), sp))
	case 'x', 'X':
		h := fmt.Sprintf("%x", s)
		if verb == 'X' {
			h = strings.ToUpper(h)
		}
		sb.WriteString(pad(h, sp))
	default:
		sb.WriteString("%!" + string(verb) + "(string=" + s + ")")
	}
}

func (in *Interp) fmtBasic(sb *strings.Builder, b *types.Basic, t types.Type, v Value, verb rune, sp spec) {
	info := b.Info()
	switch {
	case info&types.IsBoolean != 0:
		if verb == 'v' || verb == 't' {
			sb.WriteString(pad(strconv.FormatBool(v.(bool)), sp))
			return
		}
	case info&types.IsString != 0:
		switch verb {
		case 'v':
			if sp.sharp {
				sb.WriteString(pad(strconv.Quote(v.(string)), sp))
				return
			}
			in.fmtString(sb, v.(string), 's', sp)
			return
		case 's', 'q', 'x', 'X':
			in.fmtString(sb, v.(string), verb, sp)
			return
		}
	case info&types.IsInteger != 0:
		var neg bool
		var u uint64
		if info&types.IsUnsigned != 0 {
			u = v.(uint64)
		} else {
			i := v.(int64)
			neg = i < 0
			if neg {
				u = uint64(-i)
			} else {
				u = uint64(i)
			}
		}
		base := 10
		prefix := ""
		switch verb {
		case 'v', 'd':
		case 'b':
			base = 2
		case 'o':
			base = 8
			if sp.sharp {
				prefix = "0"
			}
		case 'x', 'X':
			base = 16
			if sp.sharp {
				prefix = "0x"
			}
		case 'c':
			sb.WriteString(pad(string(rune(u)), sp))
			return
		case 'q':
			sb.WriteString(pad(strconv.QuoteRune(rune(u)), sp))
			return
		case 'U':
			sb.WriteString(pad(fmt.Sprintf("U+%04X", u), sp))
			return
		case 'e', 'E', 'f', 'F', 'g', 'G':
			in.badVerb(sb, verb, t, v)
			return
		default:
			in.badVerb(sb, verb, t, v)
			return
		}
		digits := strconv.FormatUint(u, base)
		if verb == 'X' {
			digits = strings.ToUpper(digits)
			if sp.sharp {
				prefix = "0X"
			}
		}
		if sp.hasPrec {
			for len(digits) < sp.prec {
				digits = "0" + digits
			}
		}
		sign := ""
		switch {
		case neg:
			sign = "-"
		case sp.plus:
			sign = "+"
		case sp.space:
			sign = " "
		}
		s := sign + prefix + digits
		if sp.zero && !sp.hasPrec && !sp.minus {
			sb.WriteString(pad(s, sp))
			return
		}
		sp.zero = false
		sb.WriteString(pad(s, sp))
		return
	case info&types.IsFloat != 0:
		f := v.(float64)
		bits := 64
		if b.Kind() == types.Float32 {
			bits = 32
		}
		var s string
		switch verb {
		case 'v', 'g', 'G':
			prec := -1
			if sp.hasPrec {
				prec = sp.prec
			}
			c := byte('g')
			if verb == 'G' {
				c = 'G'
			}
			s = strconv.FormatFloat(f, c, prec, bits)
		case 'e', 'E', 'f', 'F':
			prec := 6
			if sp.hasPrec {
				prec = sp.prec
			}
			c := byte(verb)
			if verb == 'F' {
				c = 'f'
			}
			s = strconv.FormatFloat(f, c, prec, bits)
		default:
			in.badVerb(sb, verb, t, v)
			return
		}
		if math.IsInf(f, 0) || math.IsNaN(f) {
			sp.zero = false
			if sp.plus && f > 0 || math.IsInf(f, 1) && sp.plus {
				s = "+Inf"
			}
		} else if sp.plus && f >= 0 && s[0] != '+' {
			s = "+" + s
		} else if sp.space && f >= 0 {
			s = " " + s
		}
		sb.WriteString(pad(s, sp))
		return
	}
	in.badVerb(sb, verb, t, v)
}

// ---------------------------------------------------------------------------
// Printf and friends

// argType returns the dynamic type and value of an interface argument.
func argTV(a Value) (types.Type, Value) {
	iv, _ := a.(*Iface)
	if iv == nil {
		return nil, nil
	}
	return iv.T, iv.V
}

func (in *Interp) sprintf(format string, args []Value) string {
	var sb strings.Builder
	argi := 0
	for i := 0; i < len(format); {
		c := format[i]
		if c != '%' {
			j := strings.IndexByte(format[i:], '%')
			if j < 0 {
				sb.WriteString(format[i:])
				break
			}
			sb.WriteString(format[i : i+j])
			i += j
			continue
		}
		i++
		var sp spec
	flags:
		for ; i < len(format); i++ {
			switch format[i] {
			case '+':
				sp.plus = true
			case '-':
				sp.minus = true
			case '#':
				sp.sharp = true
			case ' ':
				sp.space = true
			case '0':
				sp.zero = true
			default:
				break flags
			}
		}
		// width
		if i < len(format) && format[i] == '*' {
			i++
			if argi < len(args) {
				if _, v := argTV(args[argi]); v != nil {
					if n, ok := v.(int64); ok {
						sp.wid, sp.hasWid = int(n), true
						if n < 0 {
							sp.wid, sp.minus = int(-n), true
						}
					}
				}
				argi++
			}
		} else {
			for i < len(format) && format[i] >= '0' && format[i] <= '9' {
				sp.wid = sp.wid*10 + int(format[i]-'0')
				sp.hasWid = true
				i++
			}
		}
		// precision
		if i < len(format) && format[i] == '.' {
			i++
			sp.hasPrec = true
			if i < len(format) && format[i] == '*' {
				i++
				if argi < len(args) {
					if _, v := argTV(args[argi]); v != nil {
						if n, ok := v.(int64); ok {
							sp.prec = int(n)
						}
					}
					argi++
				}
			} else {
				for i < len(format) && format[i] >= '0' && format[i] <= '9' {
					sp.prec = sp.prec*10 + int(format[i]-'0')
					i++
				}
			}
		}
		if i >= len(format) {
			sb.WriteString("%!(NOVERB)")
			break
		}
		r, size := utf8.DecodeRuneInString(format[i:])
		i += size
		if r == '%' {
			sb.WriteByte('%')
			continue
		}
		if argi >= len(args) {
			sb.WriteString("%!" + string(r) + "(MISSING)")
			continue
		}
		a := args[argi]
		argi++
		t, v := argTV(a)
		if r == 'w' {
			r = 'v'
		}
		if r == 'v' && sp.plus {
			sp.plus, sp.plusV = false, true
		}
		switch {
		case r == 'T':
			if t == nil {
				sb.WriteString(pad("<nil>", sp))
			} else {
				sb.WriteString(pad(typeString(t), sp))
			}
		case t == nil:
			if r == 'v' {
				sb.WriteString(pad("<nil>", sp))
			} else {
				sb.WriteString("%!" + string(r) + "(<nil>)")
			}
		case r == 'p':
			sb.WriteString(pad(in.fakeAddr(v), sp))
		default:
			in.fmtValue(&sb, t, v, r, sp, 0)
		}
	}
	if argi < len(args) {
		sb.WriteString("%!(EXTRA ")
		for k, a := range args[argi:] {
			if k > 0 {
				sb.WriteString(", ")
			}
			t, v := argTV(a)
			if t == nil {
				sb.WriteString("<nil>")
				continue
			}
			sb.WriteString(typeString(t) + "=")
			in.fmtValue(&sb, t, v, 'v', spec{}, 0)
		}
		sb.WriteString(")")
	}
	return sb.String()
}

func (in *Interp) sprint(args []Value, ln bool) string {
	var sb strings.Builder
	prevString := false
	for i, a := range args {
		t, v := argTV(a)
		isStr := t != nil && basicKind(t) == types.String && !types.IsInterface(t)
		if i > 0 && (ln || (!isStr && !prevString)) {
			sb.WriteByte(' ')
		}
		if t == nil {
			sb.WriteString("<nil>")
		} else {
			in.fmtValue(&sb, t, v, 'v', spec{}, 0)
		}
		prevString = isStr
	}
	if ln {
		sb.WriteByte('\n')
	}
	return sb.String()
}
