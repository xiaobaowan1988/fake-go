package interp

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"unicode"
)

type nativeFn = func(in *Interp, args []Value) []Value

// natives implements the bodies of the stub standard library, keyed by
// "pkgpath.Func" or "pkgpath.Type.Method". Variadic arguments arrive packed
// in a Slice, exactly as for user-defined functions.
var natives = map[string]nativeFn{}

func (in *Interp) registerNatives() {
	in.natVars["os.Args"] = &Cell{Slice{}}
	in.natVars["io.EOF"] = &Cell{in.newError("EOF")}
	for fd, name := range []string{"Stdin", "Stdout", "Stderr"} {
		in.natVars["os."+name] = &Cell{&StructVal{Fields: []Value{int64(fd)}}}
	}
}

func ret(vs ...Value) []Value { return vs }

func (in *Interp) newError(msg string) Value {
	return &Iface{T: in.errStrT, V: &StructVal{Fields: []Value{msg}}}
}

func strSlice(ss []string) Slice {
	vs := make([]Value, len(ss))
	for i, s := range ss {
		vs[i] = s
	}
	return mkSlice(vs)
}

func ifaceArgs(v Value) []Value {
	s, _ := v.(Slice)
	return s.elems()
}

func init() {
	// ---- fmt
	natives["fmt.Print"] = func(in *Interp, a []Value) []Value {
		s := in.sprint(ifaceArgs(a[0]), false)
		fmt.Fprint(in.Stdout, s)
		return ret(int64(len(s)), nil)
	}
	natives["fmt.Println"] = func(in *Interp, a []Value) []Value {
		s := in.sprint(ifaceArgs(a[0]), true)
		fmt.Fprint(in.Stdout, s)
		return ret(int64(len(s)), nil)
	}
	natives["fmt.Printf"] = func(in *Interp, a []Value) []Value {
		s := in.sprintf(a[0].(string), ifaceArgs(a[1]))
		fmt.Fprint(in.Stdout, s)
		return ret(int64(len(s)), nil)
	}
	natives["fmt.Sprint"] = func(in *Interp, a []Value) []Value {
		return ret(in.sprint(ifaceArgs(a[0]), false))
	}
	natives["fmt.Sprintln"] = func(in *Interp, a []Value) []Value {
		return ret(in.sprint(ifaceArgs(a[0]), true))
	}
	natives["fmt.Sprintf"] = func(in *Interp, a []Value) []Value {
		return ret(in.sprintf(a[0].(string), ifaceArgs(a[1])))
	}
	natives["fmt.Errorf"] = func(in *Interp, a []Value) []Value {
		return ret(in.newError(in.sprintf(a[0].(string), ifaceArgs(a[1]))))
	}

	// ---- errors, runtime
	natives["errors.New"] = func(in *Interp, a []Value) []Value { return ret(in.newError(a[0].(string))) }
	natives["errors.errorString.Error"] = func(in *Interp, a []Value) []Value {
		return ret(a[0].(*StructVal).Fields[0])
	}
	natives["runtime.rtError.Error"] = natives["errors.errorString.Error"]
	natives["runtime.rtError.RuntimeError"] = func(in *Interp, a []Value) []Value { return nil }

	// ---- os
	natives["os.Exit"] = func(in *Interp, a []Value) []Value {
		in.die(exitSignal{int(a[0].(int64))})
		return nil
	}

	// ---- math
	f1 := func(name string, f func(float64) float64) {
		natives["math."+name] = func(in *Interp, a []Value) []Value { return ret(f(a[0].(float64))) }
	}
	f2 := func(name string, f func(x, y float64) float64) {
		natives["math."+name] = func(in *Interp, a []Value) []Value { return ret(f(a[0].(float64), a[1].(float64))) }
	}
	f1("Abs", math.Abs)
	f1("Ceil", math.Ceil)
	f1("Floor", math.Floor)
	f1("Sqrt", math.Sqrt)
	f1("Trunc", math.Trunc)
	f1("Round", math.Round)
	f1("Log", math.Log)
	f1("Sin", math.Sin)
	f1("Cos", math.Cos)
	f2("Max", math.Max)
	f2("Min", math.Min)
	f2("Pow", math.Pow)
	f2("Mod", math.Mod)
	natives["math.Inf"] = func(in *Interp, a []Value) []Value { return ret(math.Inf(int(a[0].(int64)))) }
	natives["math.NaN"] = func(in *Interp, a []Value) []Value { return ret(math.NaN()) }
	natives["math.IsNaN"] = func(in *Interp, a []Value) []Value { return ret(math.IsNaN(a[0].(float64))) }
	natives["math.IsInf"] = func(in *Interp, a []Value) []Value {
		return ret(math.IsInf(a[0].(float64), int(a[1].(int64))))
	}

	// ---- strings
	s2b := func(name string, f func(s, t string) bool) {
		natives["strings."+name] = func(in *Interp, a []Value) []Value { return ret(f(a[0].(string), a[1].(string))) }
	}
	s2b("Contains", strings.Contains)
	s2b("HasPrefix", strings.HasPrefix)
	s2b("HasSuffix", strings.HasSuffix)
	s2b("EqualFold", strings.EqualFold)
	s2i := func(name string, f func(s, t string) int) {
		natives["strings."+name] = func(in *Interp, a []Value) []Value { return ret(int64(f(a[0].(string), a[1].(string)))) }
	}
	s2i("Index", strings.Index)
	s2i("LastIndex", strings.LastIndex)
	s2i("Count", strings.Count)
	s2s := func(name string, f func(s, t string) string) {
		natives["strings."+name] = func(in *Interp, a []Value) []Value { return ret(f(a[0].(string), a[1].(string))) }
	}
	s2s("Trim", strings.Trim)
	s2s("TrimPrefix", strings.TrimPrefix)
	s2s("TrimSuffix", strings.TrimSuffix)
	s1s := func(name string, f func(s string) string) {
		natives["strings."+name] = func(in *Interp, a []Value) []Value { return ret(f(a[0].(string))) }
	}
	s1s("ToLower", strings.ToLower)
	s1s("ToUpper", strings.ToUpper)
	s1s("TrimSpace", strings.TrimSpace)
	s1s("Title", func(s string) string {
		prev := ' '
		return strings.Map(func(r rune) rune {
			defer func() { prev = r }()
			if unicode.IsSpace(prev) {
				return unicode.ToTitle(r)
			}
			return r
		}, s)
	})
	natives["strings.Join"] = func(in *Interp, a []Value) []Value {
		var parts []string
		for _, v := range a[0].(Slice).elems() {
			parts = append(parts, v.(string))
		}
		return ret(strings.Join(parts, a[1].(string)))
	}
	natives["strings.Repeat"] = func(in *Interp, a []Value) []Value {
		n := a[1].(int64)
		if n < 0 {
			panic(&Panic{Val: &Iface{T: in.errStrT, V: &StructVal{Fields: []Value{"strings: negative Repeat count"}}}})
		}
		return ret(strings.Repeat(a[0].(string), int(n)))
	}
	natives["strings.Replace"] = func(in *Interp, a []Value) []Value {
		return ret(strings.Replace(a[0].(string), a[1].(string), a[2].(string), int(a[3].(int64))))
	}
	natives["strings.Split"] = func(in *Interp, a []Value) []Value {
		return ret(strSlice(strings.Split(a[0].(string), a[1].(string))))
	}
	natives["strings.Fields"] = func(in *Interp, a []Value) []Value {
		return ret(strSlice(strings.Fields(a[0].(string))))
	}
	// strings.Builder keeps its bytes in Fields[0] as a Go []byte.
	builderBuf := func(a []Value) (*StructVal, []byte) {
		sv := a[0].(*StructVal)
		b, _ := sv.Fields[0].([]byte)
		return sv, b
	}
	natives["strings.Builder.WriteString"] = func(in *Interp, a []Value) []Value {
		sv, b := builderBuf(a)
		s := a[1].(string)
		sv.Fields[0] = append(b, s...)
		return ret(int64(len(s)), nil)
	}
	natives["strings.Builder.WriteByte"] = func(in *Interp, a []Value) []Value {
		sv, b := builderBuf(a)
		sv.Fields[0] = append(b, byte(a[1].(uint64)))
		return ret(nil)
	}
	natives["strings.Builder.WriteRune"] = func(in *Interp, a []Value) []Value {
		sv, b := builderBuf(a)
		s := string(rune(a[1].(int64)))
		sv.Fields[0] = append(b, s...)
		return ret(int64(len(s)), nil)
	}
	natives["strings.Builder.String"] = func(in *Interp, a []Value) []Value {
		_, b := builderBuf(a)
		return ret(string(b))
	}
	natives["strings.Builder.Len"] = func(in *Interp, a []Value) []Value {
		_, b := builderBuf(a)
		return ret(int64(len(b)))
	}
	natives["strings.Builder.Reset"] = func(in *Interp, a []Value) []Value {
		sv, _ := builderBuf(a)
		sv.Fields[0] = Slice{}
		return nil
	}

	// ---- strconv
	natives["strconv.Itoa"] = func(in *Interp, a []Value) []Value { return ret(strconv.FormatInt(a[0].(int64), 10)) }
	natives["strconv.Atoi"] = func(in *Interp, a []Value) []Value {
		n, err := strconv.Atoi(a[0].(string))
		if err != nil {
			return ret(int64(0), in.newError(err.Error()))
		}
		return ret(int64(n), nil)
	}
	natives["strconv.Quote"] = func(in *Interp, a []Value) []Value { return ret(strconv.Quote(a[0].(string))) }
	natives["strconv.FormatInt"] = func(in *Interp, a []Value) []Value {
		return ret(strconv.FormatInt(a[0].(int64), int(a[1].(int64))))
	}
	natives["strconv.ParseFloat"] = func(in *Interp, a []Value) []Value {
		f, err := strconv.ParseFloat(a[0].(string), int(a[1].(int64)))
		if err != nil {
			return ret(float64(0), in.newError(err.Error()))
		}
		return ret(f, nil)
	}
	natives["strconv.FormatFloat"] = func(in *Interp, a []Value) []Value {
		return ret(strconv.FormatFloat(a[0].(float64), byte(a[1].(uint64)), int(a[2].(int64)), int(a[3].(int64))))
	}

	// ---- sort
	sortElems := func(s Slice, less func(a, b Value) bool) {
		es := s.elems()
		sort.SliceStable(es, func(i, j int) bool { return less(es[i], es[j]) })
	}
	natives["sort.Ints"] = func(in *Interp, a []Value) []Value {
		sortElems(a[0].(Slice), func(x, y Value) bool { return x.(int64) < y.(int64) })
		return nil
	}
	natives["sort.Strings"] = func(in *Interp, a []Value) []Value {
		sortElems(a[0].(Slice), func(x, y Value) bool { return x.(string) < y.(string) })
		return nil
	}
	natives["sort.Float64s"] = func(in *Interp, a []Value) []Value {
		sortElems(a[0].(Slice), func(x, y Value) bool { return x.(float64) < y.(float64) })
		return nil
	}
	natives["sort.SearchInts"] = func(in *Interp, a []Value) []Value {
		es := a[0].(Slice).elems()
		x := a[1].(int64)
		return ret(int64(sort.Search(len(es), func(i int) bool { return es[i].(int64) >= x })))
	}
	natives["sort.Slice"] = func(in *Interp, a []Value) []Value {
		iv, _ := a[0].(*Iface)
		if iv == nil {
			return nil
		}
		s, ok := iv.V.(Slice)
		if !ok {
			in.rtPanic("sort.Slice: argument is not a slice")
		}
		less := a[1]
		sort.Sort(&sliceSorter{in: in, s: s, less: less})
		return nil
	}

	// ---- sync, time, runtime scheduling
	natives["sync.Mutex.Lock"] = func(in *Interp, a []Value) []Value {
		sv := a[0].(*StructVal)
		for sv.Fields[0].(bool) {
			in.waitOn(sv)
		}
		sv.Fields[0] = true
		return nil
	}
	natives["sync.Mutex.Unlock"] = func(in *Interp, a []Value) []Value {
		sv := a[0].(*StructVal)
		if !sv.Fields[0].(bool) {
			in.die(&fatal{"sync: unlock of unlocked Mutex"})
		}
		sv.Fields[0] = false
		in.wakeAll(sv)
		return nil
	}
	natives["sync.RWMutex.Lock"] = func(in *Interp, a []Value) []Value {
		sv := a[0].(*StructVal)
		for sv.Fields[0].(bool) || sv.Fields[1].(int64) > 0 {
			in.waitOn(sv)
		}
		sv.Fields[0] = true
		return nil
	}
	natives["sync.RWMutex.Unlock"] = func(in *Interp, a []Value) []Value {
		sv := a[0].(*StructVal)
		if !sv.Fields[0].(bool) {
			in.die(&fatal{"sync: Unlock of unlocked RWMutex"})
		}
		sv.Fields[0] = false
		in.wakeAll(sv)
		return nil
	}
	natives["sync.RWMutex.RLock"] = func(in *Interp, a []Value) []Value {
		sv := a[0].(*StructVal)
		for sv.Fields[0].(bool) {
			in.waitOn(sv)
		}
		sv.Fields[1] = sv.Fields[1].(int64) + 1
		return nil
	}
	natives["sync.RWMutex.RUnlock"] = func(in *Interp, a []Value) []Value {
		sv := a[0].(*StructVal)
		if sv.Fields[1].(int64) <= 0 {
			in.die(&fatal{"sync: RUnlock of unlocked RWMutex"})
		}
		sv.Fields[1] = sv.Fields[1].(int64) - 1
		in.wakeAll(sv)
		return nil
	}
	natives["sync.Once.Do"] = func(in *Interp, a []Value) []Value {
		sv := a[0].(*StructVal)
		if !sv.Fields[0].(bool) {
			sv.Fields[0] = true
			in.call(a[1], nil)
		}
		return nil
	}
	natives["sync.WaitGroup.Add"] = func(in *Interp, a []Value) []Value {
		sv := a[0].(*StructVal)
		n := sv.Fields[0].(int64) + a[1].(int64)
		sv.Fields[0] = n
		if n < 0 {
			in.panicMsg("sync: negative WaitGroup counter")
		}
		if n == 0 {
			in.wakeAll(sv)
		}
		return nil
	}
	natives["sync.WaitGroup.Done"] = func(in *Interp, a []Value) []Value {
		return natives["sync.WaitGroup.Add"](in, []Value{a[0], int64(-1)})
	}
	natives["sync.WaitGroup.Wait"] = func(in *Interp, a []Value) []Value {
		sv := a[0].(*StructVal)
		for sv.Fields[0].(int64) > 0 {
			in.waitOn(sv)
		}
		return nil
	}
	natives["time.Sleep"] = func(in *Interp, a []Value) []Value {
		in.sleep(a[0].(int64))
		return nil
	}
	natives["runtime.Gosched"] = func(in *Interp, a []Value) []Value {
		in.yield()
		return nil
	}
}

// sliceSorter adapts a fake-go slice and less function to sort.Interface.
type sliceSorter struct {
	in   *Interp
	s    Slice
	less Value
}

func (x *sliceSorter) Len() int { return x.s.len }
func (x *sliceSorter) Less(i, j int) bool {
	return x.in.call(x.less, []Value{int64(i), int64(j)})[0].(bool)
}
func (x *sliceSorter) Swap(i, j int) {
	es := x.s.elems()
	es[i], es[j] = es[j], es[i]
}
