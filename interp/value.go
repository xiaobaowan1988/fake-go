// Package interp is a tree-walking interpreter for type-checked fake-go
// programs.
//
// Value representation (a Value is a Go `any`):
//
//	bool                       bool
//	int, int8, ... int64       int64 (wrapped to the static type's width)
//	uint, ... uintptr          uint64 (wrapped likewise)
//	float32, float64           float64
//	string                     string (bytes, like Go)
//	struct                     *StructVal  (value semantics by copying)
//	array                      *ArrayVal   (value semantics by copying)
//	slice                      Slice       (nil slice: base == nil)
//	map                        *MapVal     (nil map: nil)
//	pointer                    *StructVal / *ArrayVal for pointers to
//	                           aggregates (the object is its own address),
//	                           *Cell or Ref for everything else; nil: nil
//	interface                  *Iface (dynamic type + value); nil: nil
//	func                       *Closure, *Native or *Bound; nil: nil
//
// Because the static types are known from the checker, plain Go values are
// enough: operators look at the expression's static type to decide how to
// wrap integers or compare, and values are boxed into an *Iface (which
// records the dynamic type) exactly where they are converted to an
// interface type.
package interp

import (
	"fmt"
	"math"
	"sort"
	"strings"

	"github.com/xiaobaowan1988/fake-go/types"
)

type Value = any

// Tuple is the value of a call returning several results.
type Tuple []Value

type Cell struct{ V Value }

// Ref points into an aggregate: a struct field, array element or slice
// element. Owner is a *StructVal, *ArrayVal or *backing. Refs are compared by
// value, so &a[0] == &a[0].
type Ref struct {
	Owner any
	Idx   int
}

type StructVal struct{ Fields []Value }
type ArrayVal struct{ Elems []Value }

type backing struct{ elems []Value }

// Slice is a window onto a backing array.
type Slice struct {
	base *backing
	off  int
	len  int
	cap  int
}

// Iface is a non-nil interface value.
type Iface struct {
	T types.Type
	V Value
}

type mapEnt struct {
	key, val Value
	live     bool
}

// MapVal is an insertion-ordered hash map.
type MapVal struct {
	keyT types.Type
	idx  map[any]int
	ents []mapEnt
	n    int
}

func newMap(keyT types.Type) *MapVal { return &MapVal{keyT: keyT, idx: map[any]int{}} }

func (m *MapVal) Len() int {
	if m == nil {
		return 0
	}
	return m.n
}

func (m *MapVal) get(k Value) (Value, bool) {
	if m == nil {
		return nil, false
	}
	i, ok := m.idx[keyOf(k, m.keyT)]
	if !ok {
		return nil, false
	}
	return m.ents[i].val, true
}

func (m *MapVal) set(k, v Value) {
	hk := keyOf(k, m.keyT)
	if i, ok := m.idx[hk]; ok {
		m.ents[i].val = v
		return
	}
	m.idx[hk] = len(m.ents)
	m.ents = append(m.ents, mapEnt{k, v, true})
	m.n++
}

func (m *MapVal) del(k Value) {
	if m == nil {
		return
	}
	hk := keyOf(k, m.keyT)
	if i, ok := m.idx[hk]; ok {
		m.ents[i] = mapEnt{}
		delete(m.idx, hk)
		m.n--
		if len(m.ents) > 32 && m.n < len(m.ents)/2 {
			m.compact()
		}
	}
}

func (m *MapVal) compact() {
	ents := make([]mapEnt, 0, m.n)
	for _, e := range m.ents {
		if e.live {
			m.idx[keyOf(e.key, m.keyT)] = len(ents)
			ents = append(ents, e)
		}
	}
	m.ents = ents
}

// entries returns a snapshot of the live entries in insertion order.
func (m *MapVal) entries() []mapEnt {
	if m == nil {
		return nil
	}
	out := make([]mapEnt, 0, m.n)
	for _, e := range m.ents {
		if e.live {
			out = append(out, e)
		}
	}
	return out
}

type ifaceKey struct {
	t string
	k any
}

// keyOf maps a Value of static type t to a Go-comparable map key with
// fake-go equality (pointers by identity, aggregates by content).
func keyOf(v Value, t types.Type) any {
	switch u := under(t).(type) {
	case *types.Struct:
		sv := v.(*StructVal)
		var sb strings.Builder
		sb.WriteString("S{")
		for i, f := range sv.Fields {
			fmt.Fprintf(&sb, "%#v;", keyOf(f, u.Field(i).Type()))
		}
		return sb.String()
	case *types.Array:
		av := v.(*ArrayVal)
		var sb strings.Builder
		sb.WriteString("A[")
		for _, f := range av.Elems {
			fmt.Fprintf(&sb, "%#v;", keyOf(f, u.Elem()))
		}
		return sb.String()
	case *types.Interface:
		iv, _ := v.(*Iface)
		if iv == nil {
			return nil
		}
		return ifaceKey{typeString(iv.T), keyOf(iv.V, iv.T)}
	case *types.Basic:
		if f, ok := v.(float64); ok && f == 0 {
			return float64(0) // +0 and -0 are equal
		}
	}
	return v
}

// ---------------------------------------------------------------------------
// Types

func under(t types.Type) types.Type { return t.Underlying() }

func isAgg(t types.Type) bool {
	switch under(t).(type) {
	case *types.Struct, *types.Array:
		return true
	}
	return false
}

func basicKind(t types.Type) types.BasicKind {
	if b, ok := under(t).(*types.Basic); ok {
		return b.Kind()
	}
	return types.Invalid
}

func isUnsignedT(t types.Type) bool {
	b, ok := under(t).(*types.Basic)
	return ok && b.Info()&types.IsUnsigned != 0
}

func isIntegerT(t types.Type) bool {
	b, ok := under(t).(*types.Basic)
	return ok && b.Info()&types.IsInteger != 0
}

func isFloatT(t types.Type) bool {
	b, ok := under(t).(*types.Basic)
	return ok && b.Info()&types.IsFloat != 0
}

func isStringT(t types.Type) bool {
	b, ok := under(t).(*types.Basic)
	return ok && b.Info()&types.IsString != 0
}

// typeString renders a type the way %T does ("main.T", "[]int", ...).
func typeString(t types.Type) string {
	switch t := t.(type) {
	case *types.Named:
		o := t.Obj()
		if o.Pkg() != nil && o.Pkg().Name != "" {
			return o.Pkg().Name + "." + o.Name()
		}
		return o.Name()
	case *types.Basic:
		return t.Name()
	case *types.Pointer:
		return "*" + typeString(t.Elem())
	case *types.Slice:
		return "[]" + typeString(t.Elem())
	case *types.Array:
		return fmt.Sprintf("[%d]%s", t.Len(), typeString(t.Elem()))
	case *types.Map:
		return "map[" + typeString(t.Key()) + "]" + typeString(t.Elem())
	case *types.Chan:
		return "chan " + typeString(t.Elem())
	case *types.Signature:
		var ps, rs []string
		for i := 0; i < t.Params().Len(); i++ {
			s := typeString(t.Params().At(i).Type())
			if t.Variadic() && i == t.Params().Len()-1 {
				s = "..." + strings.TrimPrefix(s, "[]")
			}
			ps = append(ps, s)
		}
		for i := 0; i < t.Results().Len(); i++ {
			rs = append(rs, typeString(t.Results().At(i).Type()))
		}
		s := "func(" + strings.Join(ps, ", ") + ")"
		switch len(rs) {
		case 0:
		case 1:
			s += " " + rs[0]
		default:
			s += " (" + strings.Join(rs, ", ") + ")"
		}
		return s
	case *types.Struct:
		var fs []string
		for i := 0; i < t.NumFields(); i++ {
			f := t.Field(i)
			if f.Embedded {
				fs = append(fs, typeString(f.Type()))
			} else {
				fs = append(fs, f.Name()+" "+typeString(f.Type()))
			}
		}
		return "struct { " + strings.Join(fs, "; ") + " }"
	case *types.Interface:
		if t.Empty() {
			return "interface {}"
		}
		var ms []string
		for i := 0; i < t.NumMethods(); i++ {
			m := t.Method(i)
			ms = append(ms, m.Name()+strings.TrimPrefix(typeString(m.Signature()), "func"))
		}
		return "interface { " + strings.Join(ms, "; ") + " }"
	}
	return t.String()
}

// ---------------------------------------------------------------------------
// Zero values, copying, equality

func zeroValue(t types.Type) Value {
	switch u := under(t).(type) {
	case *types.Basic:
		switch {
		case u.Info()&types.IsBoolean != 0:
			return false
		case u.Info()&types.IsUnsigned != 0:
			return uint64(0)
		case u.Info()&types.IsInteger != 0:
			return int64(0)
		case u.Info()&types.IsFloat != 0:
			return float64(0)
		case u.Info()&types.IsString != 0:
			return ""
		}
		return nil
	case *types.Struct:
		sv := &StructVal{Fields: make([]Value, u.NumFields())}
		for i := range sv.Fields {
			sv.Fields[i] = zeroValue(u.Field(i).Type())
		}
		return sv
	case *types.Array:
		av := &ArrayVal{Elems: make([]Value, u.Len())}
		for i := range av.Elems {
			av.Elems[i] = zeroValue(u.Elem())
		}
		return av
	case *types.Slice:
		return Slice{}
	}
	return nil // pointer, map, chan, func, interface
}

// copyAs returns a copy of v, a value of static type t, suitable for storing
// in a new location: struct and array values are cloned (recursively, but
// pointer fields keep pointing at the same object); everything else is
// immutable or a reference.
func copyAs(v Value, t types.Type) Value {
	switch u := under(t).(type) {
	case *types.Struct:
		sv := v.(*StructVal)
		out := &StructVal{Fields: make([]Value, len(sv.Fields))}
		for i, f := range sv.Fields {
			out.Fields[i] = copyAs(f, u.Field(i).Type())
		}
		return out
	case *types.Array:
		av := v.(*ArrayVal)
		out := &ArrayVal{Elems: make([]Value, len(av.Elems))}
		for i, f := range av.Elems {
			out.Elems[i] = copyAs(f, u.Elem())
		}
		return out
	}
	return v
}

// copyInto overwrites the aggregate dst with the contents of src (both of
// static type t).
func copyInto(dst, src Value, t types.Type) {
	switch u := under(t).(type) {
	case *types.Struct:
		d, s := dst.(*StructVal), src.(*StructVal)
		if d == s {
			return
		}
		for i, f := range s.Fields {
			d.Fields[i] = copyAs(f, u.Field(i).Type())
		}
	case *types.Array:
		d, s := dst.(*ArrayVal), src.(*ArrayVal)
		if d == s {
			return
		}
		for i, f := range s.Elems {
			d.Elems[i] = copyAs(f, u.Elem())
		}
	}
}

// merge computes what a location of static type t holds after assigning nv:
// aggregates are updated in place so that pointers to them stay valid.
func merge(old, nv Value, t types.Type) Value {
	if isAgg(t) && old != nil {
		copyInto(old, nv, t)
		return old
	}
	return copyAs(nv, t)
}

func (s Slice) elems() []Value {
	if s.base == nil {
		return nil
	}
	return s.base.elems[s.off : s.off+s.len]
}

func mkSlice(vs []Value) Slice {
	return Slice{base: &backing{vs}, off: 0, len: len(vs), cap: len(vs)}
}

// eqTyped compares two values of static type t.
func eqTyped(a, b Value, t types.Type) bool {
	switch u := under(t).(type) {
	case *types.Pointer:
		return a == b
	case *types.Struct:
		as, bs := a.(*StructVal), b.(*StructVal)
		for i := range as.Fields {
			if !eqTyped(as.Fields[i], bs.Fields[i], u.Field(i).Type()) {
				return false
			}
		}
		return true
	case *types.Array:
		as, bs := a.(*ArrayVal), b.(*ArrayVal)
		for i := range as.Elems {
			if !eqTyped(as.Elems[i], bs.Elems[i], u.Elem()) {
				return false
			}
		}
		return true
	case *types.Interface:
		ai, _ := a.(*Iface)
		bi, _ := b.(*Iface)
		if ai == nil || bi == nil {
			return ai == bi
		}
		if !types.Identical(ai.T, bi.T) {
			return false
		}
		return eqTyped(ai.V, bi.V, ai.T)
	case *types.Basic:
		if af, ok := a.(float64); ok {
			return af == b.(float64)
		}
		return a == b
	}
	return a == b
}

// ---------------------------------------------------------------------------
// Integer helpers

func wrapInt(v int64, k types.BasicKind) int64 {
	switch k {
	case types.Int8:
		return int64(int8(v))
	case types.Int16:
		return int64(int16(v))
	case types.Int32:
		return int64(int32(v))
	}
	return v
}

func wrapUint(v uint64, k types.BasicKind) uint64 {
	switch k {
	case types.Uint8:
		return uint64(uint8(v))
	case types.Uint16:
		return uint64(uint16(v))
	case types.Uint32:
		return uint64(uint32(v))
	}
	return v
}

func wrapFloat(v float64, k types.BasicKind) float64 {
	if k == types.Float32 {
		return float64(float32(v))
	}
	return v
}

func toInt(v Value) int64 {
	switch v := v.(type) {
	case int64:
		return v
	case uint64:
		return int64(v)
	case float64:
		return int64(v)
	}
	panic(fmt.Sprintf("toInt(%T)", v))
}

func toUint(v Value) uint64 {
	switch v := v.(type) {
	case int64:
		return uint64(v)
	case uint64:
		return v
	case float64:
		return uint64(v)
	}
	panic(fmt.Sprintf("toUint(%T)", v))
}

func toFloat(v Value) float64 {
	switch v := v.(type) {
	case int64:
		return float64(v)
	case uint64:
		return float64(v)
	case float64:
		return v
	}
	panic(fmt.Sprintf("toFloat(%T)", v))
}

// floatToInt converts like Go does on amd64 for in-range values.
func floatToInt(f float64) int64 {
	if math.IsNaN(f) || f >= 9.223372036854775807e18 || f < -9.223372036854775808e18 {
		return math.MinInt64
	}
	return int64(f)
}

func sortedKeys(ents []mapEnt, keyT types.Type) []mapEnt {
	out := append([]mapEnt(nil), ents...)
	sort.SliceStable(out, func(i, j int) bool { return lessVal(out[i].key, out[j].key) })
	return out
}

func lessVal(a, b Value) bool {
	switch a := a.(type) {
	case int64:
		return a < b.(int64)
	case uint64:
		return a < b.(uint64)
	case float64:
		return a < b.(float64)
	case string:
		return a < b.(string)
	case bool:
		return !a && b.(bool)
	case *Iface:
		bi := b.(*Iface)
		if ta, tb := typeString(a.T), typeString(bi.T); ta != tb {
			return ta < tb
		}
		return lessVal(a.V, bi.V)
	case *StructVal:
		bs := b.(*StructVal)
		for i := range a.Fields {
			if lessVal(a.Fields[i], bs.Fields[i]) {
				return true
			}
			if lessVal(bs.Fields[i], a.Fields[i]) {
				return false
			}
		}
	case *ArrayVal:
		bs := b.(*ArrayVal)
		for i := range a.Elems {
			if lessVal(a.Elems[i], bs.Elems[i]) {
				return true
			}
			if lessVal(bs.Elems[i], a.Elems[i]) {
				return false
			}
		}
	}
	return false
}
