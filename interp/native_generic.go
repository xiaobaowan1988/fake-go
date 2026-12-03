package interp

import (
	"sort"

	"github.com/xiaobaowan1988/fake-go/types"
)

// typedNatives implement generic stub functions (package slices, maps, cmp).
// They receive the type arguments of the instance being called, because
// values do not carry enough type information for == on structs and the like.
var typedNatives = map[string]func(in *Interp, targs []types.Type, a []Value) []Value{}

func cmpVals(a, b Value) int {
	switch {
	case lessVal(a, b):
		return -1
	case lessVal(b, a):
		return 1
	}
	return 0
}

// cmpNaN orders like cmp.Compare: NaN is less than any other float.
func cmpOrdered(a, b Value) int {
	if x, ok := a.(float64); ok {
		y := b.(float64)
		xn, yn := x != x, y != y
		switch {
		case xn && yn:
			return 0
		case xn:
			return -1
		case yn:
			return 1
		}
	}
	return cmpVals(a, b)
}

func init() {
	// ---- cmp
	typedNatives["cmp.Compare"] = func(in *Interp, _ []types.Type, a []Value) []Value {
		return ret(int64(cmpOrdered(a[0], a[1])))
	}
	typedNatives["cmp.Less"] = func(in *Interp, _ []types.Type, a []Value) []Value {
		return ret(cmpOrdered(a[0], a[1]) < 0)
	}

	// ---- slices (targs: S, E)
	elemT := func(targs []types.Type) types.Type { return targs[1] }
	typedNatives["slices.Sort"] = func(in *Interp, _ []types.Type, a []Value) []Value {
		es := a[0].(Slice).elems()
		sort.SliceStable(es, func(i, j int) bool { return cmpOrdered(es[i], es[j]) < 0 })
		return nil
	}
	sortFunc := func(stable bool) func(in *Interp, _ []types.Type, a []Value) []Value {
		return func(in *Interp, _ []types.Type, a []Value) []Value {
			es := a[0].(Slice).elems()
			cmp := a[1]
			sort.SliceStable(es, func(i, j int) bool {
				return in.call(cmp, []Value{es[i], es[j]})[0].(int64) < 0
			})
			return nil
		}
	}
	typedNatives["slices.SortFunc"] = sortFunc(false)
	typedNatives["slices.SortStableFunc"] = sortFunc(true)
	typedNatives["slices.IsSorted"] = func(in *Interp, _ []types.Type, a []Value) []Value {
		es := a[0].(Slice).elems()
		for i := 1; i < len(es); i++ {
			if cmpOrdered(es[i], es[i-1]) < 0 {
				return ret(false)
			}
		}
		return ret(true)
	}
	index := func(in *Interp, targs []types.Type, a []Value) int {
		et := elemT(targs)
		for i, e := range a[0].(Slice).elems() {
			if in.equal(e, a[1], et) {
				return i
			}
		}
		return -1
	}
	typedNatives["slices.Index"] = func(in *Interp, targs []types.Type, a []Value) []Value {
		return ret(int64(index(in, targs, a)))
	}
	typedNatives["slices.Contains"] = func(in *Interp, targs []types.Type, a []Value) []Value {
		return ret(index(in, targs, a) >= 0)
	}
	indexFunc := func(in *Interp, a []Value) int {
		for i, e := range a[0].(Slice).elems() {
			if in.call(a[1], []Value{e})[0].(bool) {
				return i
			}
		}
		return -1
	}
	typedNatives["slices.IndexFunc"] = func(in *Interp, _ []types.Type, a []Value) []Value {
		return ret(int64(indexFunc(in, a)))
	}
	typedNatives["slices.ContainsFunc"] = func(in *Interp, _ []types.Type, a []Value) []Value {
		return ret(indexFunc(in, a) >= 0)
	}
	typedNatives["slices.Equal"] = func(in *Interp, targs []types.Type, a []Value) []Value {
		x, y := a[0].(Slice).elems(), a[1].(Slice).elems()
		if len(x) != len(y) {
			return ret(false)
		}
		for i := range x {
			if !in.equal(x[i], y[i], elemT(targs)) {
				return ret(false)
			}
		}
		return ret(true)
	}
	typedNatives["slices.Reverse"] = func(in *Interp, _ []types.Type, a []Value) []Value {
		es := a[0].(Slice).elems()
		for i, j := 0, len(es)-1; i < j; i, j = i+1, j-1 {
			es[i], es[j] = es[j], es[i]
		}
		return nil
	}
	extreme := func(name string, want int) func(in *Interp, _ []types.Type, a []Value) []Value {
		return func(in *Interp, _ []types.Type, a []Value) []Value {
			es := a[0].(Slice).elems()
			if len(es) == 0 {
				in.rtPanic("slices.%s: empty list", name)
			}
			best := es[0]
			for _, e := range es[1:] {
				if cmpOrdered(e, best) == want {
					best = e
				}
			}
			return ret(best)
		}
	}
	typedNatives["slices.Max"] = extreme("Max", 1)
	typedNatives["slices.Min"] = extreme("Min", -1)
	typedNatives["slices.Clone"] = func(in *Interp, targs []types.Type, a []Value) []Value {
		s := a[0].(Slice)
		if s.base == nil {
			return ret(Slice{})
		}
		out := make([]Value, s.len)
		for i, e := range s.elems() {
			out[i] = copyAs(e, elemT(targs))
		}
		return ret(mkSlice(out))
	}
	typedNatives["slices.BinarySearch"] = func(in *Interp, _ []types.Type, a []Value) []Value {
		es := a[0].(Slice).elems()
		i := sort.Search(len(es), func(i int) bool { return cmpOrdered(es[i], a[1]) >= 0 })
		return ret(int64(i), i < len(es) && cmpOrdered(es[i], a[1]) == 0)
	}

	// ---- maps (targs: M, K, V)
	typedNatives["maps.Clone"] = func(in *Interp, targs []types.Type, a []Value) []Value {
		m, _ := a[0].(*MapVal)
		if m == nil {
			return ret((*MapVal)(nil))
		}
		out := newMap(m.keyT)
		for _, e := range m.entries() {
			out.set(e.key, copyAs(e.val, targs[2]))
		}
		return ret(out)
	}
	typedNatives["maps.Copy"] = func(in *Interp, targs []types.Type, a []Value) []Value {
		dst, _ := a[0].(*MapVal)
		src, _ := a[1].(*MapVal)
		for _, e := range src.entries() {
			if dst == nil {
				in.rtPanic("assignment to entry in nil map")
			}
			dst.set(e.key, copyAs(e.val, targs[3]))
		}
		return nil
	}
	typedNatives["maps.DeleteFunc"] = func(in *Interp, _ []types.Type, a []Value) []Value {
		m, _ := a[0].(*MapVal)
		for _, e := range m.entries() {
			if in.call(a[1], []Value{e.key, e.val})[0].(bool) {
				m.del(e.key)
			}
		}
		return nil
	}
	typedNatives["maps.Equal"] = func(in *Interp, targs []types.Type, a []Value) []Value {
		x, _ := a[0].(*MapVal)
		y, _ := a[1].(*MapVal)
		if x.Len() != y.Len() {
			return ret(false)
		}
		for _, e := range x.entries() {
			v, ok := y.get(e.key)
			if !ok || !in.equal(e.val, v, targs[3]) {
				return ret(false)
			}
		}
		return ret(true)
	}
}
