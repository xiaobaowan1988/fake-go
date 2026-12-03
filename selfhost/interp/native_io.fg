package interp

import (
	"bufio"
	"io"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Natives for io, bufio, os files, time, sort.Sort, unicode and friends.
// Structs of the stub packages keep their Go-side state (a *bufio.Scanner,
// a *strings.Reader, ...) in their first field.

func goBytes(v Value) []byte {
	s, _ := v.(Slice)
	b := make([]byte, s.len)
	for i, e := range s.elems() {
		b[i] = byte(e.(uint64))
	}
	return b
}

func fakeBytes(b []byte) Slice {
	vs := make([]Value, len(b))
	for i, c := range b {
		vs[i] = uint64(c)
	}
	return mkSlice(vs)
}

func isFile(v Value) (*StructVal, bool) {
	iv, ok := v.(*Iface)
	if !ok || typeString(iv.T) != "*os.File" {
		return nil, false
	}
	return iv.V.(*StructVal), true
}

// goErr converts a Go error to a fake-go error value (io.EOF keeps its
// identity).
func (in *Interp) goErr(err error) Value {
	switch err {
	case nil:
		return nil
	case io.EOF:
		return in.natVars["io.EOF"].V
	}
	return in.newError(err.Error())
}

// vmErr converts a fake-go error value into a Go error.
func (in *Interp) vmErr(v Value) error {
	iv, _ := v.(*Iface)
	if iv == nil {
		return nil
	}
	if v == in.natVars["io.EOF"].V {
		return io.EOF
	}
	return &strError{in.callStringMethod(iv, "Error")}
}

type strError struct{ s string }

func (e *strError) Error() string { return e.s }

// writeTo writes s to a fake-go io.Writer and returns its error.
func (in *Interp) writeTo(w Value, s string) Value {
	iv, _ := w.(*Iface)
	if iv == nil {
		in.nilDeref()
	}
	if sv, ok := isFile(w); ok {
		switch sv.Fields[0].(int64) {
		case 1:
			io.WriteString(in.Stdout, s)
		case 2:
			io.WriteString(in.Stderr, s)
		default:
			return in.newError("write: bad file descriptor")
		}
		return nil
	}
	fn, recv := in.dynMethod(iv, "Write")
	res := in.callWith(fn, recv, true, []Value{stringToBytes(s)})
	return res[1]
}

// vmReader adapts a fake-go io.Reader to a Go one.
type vmReader struct {
	in *Interp
	r  Value
}

func (v *vmReader) Read(p []byte) (int, error) {
	in := v.in
	iv, _ := v.r.(*Iface)
	if iv == nil {
		in.nilDeref()
	}
	if _, ok := isFile(v.r); ok {
		return in.Stdin.Read(p)
	}
	if typeString(iv.T) == "*strings.Reader" {
		return iv.V.(*StructVal).Fields[0].(*strings.Reader).Read(p)
	}
	fn, recv := in.dynMethod(iv, "Read")
	buf := make([]Value, len(p))
	for i := range buf {
		buf[i] = uint64(0)
	}
	res := in.callWith(fn, recv, true, []Value{mkSlice(buf)})
	n := int(res[0].(int64))
	for i := 0; i < n; i++ {
		p[i] = byte(buf[i].(uint64))
	}
	return n, in.vmErr(res[1])
}

type scanState struct {
	sc  *bufio.Scanner
	err error
}

type wrState struct {
	w   Value
	buf []byte
}

type vmSorter struct {
	in                *Interp
	n                 int
	less, swap        Value
	lessRecv, swapRcv Value
}

func (s *vmSorter) Len() int { return s.n }
func (s *vmSorter) Less(i, j int) bool {
	return s.in.callWith(s.less, s.lessRecv, true, []Value{int64(i), int64(j)})[0].(bool)
}
func (s *vmSorter) Swap(i, j int) {
	s.in.callWith(s.swap, s.swapRcv, true, []Value{int64(i), int64(j)})
}

func newVMSorter(in *Interp, v Value) *vmSorter {
	iv, _ := v.(*Iface)
	if iv == nil {
		in.nilDeref()
	}
	s := &vmSorter{in: in}
	lf, lr := in.dynMethod(iv, "Len")
	s.n = int(in.callWith(lf, lr, true, nil)[0].(int64))
	s.less, s.lessRecv = in.dynMethod(iv, "Less")
	s.swap, s.swapRcv = in.dynMethod(iv, "Swap")
	return s
}

func init() {
	// ---- fmt.Fprint*
	natives["fmt.Fprint"] = func(in *Interp, a []Value) []Value {
		s := in.sprint(ifaceArgs(a[1]), false)
		return ret(int64(len(s)), in.writeTo(a[0], s))
	}
	natives["fmt.Fprintln"] = func(in *Interp, a []Value) []Value {
		s := in.sprint(ifaceArgs(a[1]), true)
		return ret(int64(len(s)), in.writeTo(a[0], s))
	}
	natives["fmt.Fprintf"] = func(in *Interp, a []Value) []Value {
		s := in.sprintf(a[1].(string), ifaceArgs(a[2]))
		return ret(int64(len(s)), in.writeTo(a[0], s))
	}

	// ---- io
	natives["io.WriteString"] = func(in *Interp, a []Value) []Value {
		s := a[1].(string)
		return ret(int64(len(s)), in.writeTo(a[0], s))
	}
	natives["io.ReadAll"] = func(in *Interp, a []Value) []Value {
		b, err := io.ReadAll(&vmReader{in, a[0]})
		return ret(fakeBytes(b), in.goErr(err))
	}

	// ---- os
	natives["os.File.Write"] = func(in *Interp, a []Value) []Value {
		s := string(goBytes(a[1]))
		return ret(int64(len(s)), in.writeTo(&Iface{T: in.stubPtrType("os", "File"), V: a[0]}, s))
	}
	natives["os.File.WriteString"] = func(in *Interp, a []Value) []Value {
		s := a[1].(string)
		return ret(int64(len(s)), in.writeTo(&Iface{T: in.stubPtrType("os", "File"), V: a[0]}, s))
	}
	natives["os.File.Read"] = func(in *Interp, a []Value) []Value {
		s := a[1].(Slice)
		buf := make([]byte, s.len)
		n, err := in.Stdin.Read(buf)
		for i := 0; i < n; i++ {
			s.base.elems[s.off+i] = uint64(buf[i])
		}
		return ret(int64(n), in.goErr(err))
	}
	natives["os.File.Close"] = func(in *Interp, a []Value) []Value { return ret(nil) }
	natives["os.ReadFile"] = func(in *Interp, a []Value) []Value {
		b, err := os.ReadFile(a[0].(string))
		if err != nil {
			return ret(Slice{}, in.goErr(err))
		}
		return ret(fakeBytes(b), nil)
	}
	natives["os.WriteFile"] = func(in *Interp, a []Value) []Value {
		err := os.WriteFile(a[0].(string), goBytes(a[1]), os.FileMode(a[2].(uint64)))
		return ret(in.goErr(err))
	}
	natives["os.Getenv"] = func(in *Interp, a []Value) []Value { return ret(os.Getenv(a[0].(string))) }

	natives["os.dirEnt.Name"] = func(in *Interp, a []Value) []Value { return ret(a[0].(*StructVal).Fields[0]) }
	natives["os.dirEnt.IsDir"] = func(in *Interp, a []Value) []Value { return ret(a[0].(*StructVal).Fields[1]) }
	natives["os.ReadDir"] = func(in *Interp, a []Value) []Value {
		ents, err := os.ReadDir(a[0].(string))
		if err != nil {
			return ret(Slice{}, in.goErr(err))
		}
		t := in.stubPtrType("os", "dirEnt")
		vs := make([]Value, len(ents))
		for i, e := range ents {
			vs[i] = &Iface{T: t, V: &StructVal{Fields: []Value{e.Name(), e.IsDir()}}}
		}
		return ret(mkSlice(vs), nil)
	}
	natives["os.Stat"] = func(in *Interp, a []Value) []Value {
		st, err := os.Stat(a[0].(string))
		if err != nil {
			return ret(nil, in.goErr(err))
		}
		return ret(&Iface{T: in.stubPtrType("os", "dirEnt"), V: &StructVal{Fields: []Value{st.Name(), st.IsDir()}}}, nil)
	}
	natives["path/filepath.Join"] = func(in *Interp, a []Value) []Value {
		var parts []string
		for _, e := range ifaceArgs(a[0]) {
			parts = append(parts, e.(string))
		}
		return ret(filepath.Join(parts...))
	}
	natives["path/filepath.Dir"] = func(in *Interp, a []Value) []Value { return ret(filepath.Dir(a[0].(string))) }
	natives["path/filepath.Base"] = func(in *Interp, a []Value) []Value { return ret(filepath.Base(a[0].(string))) }
	natives["path/filepath.Abs"] = func(in *Interp, a []Value) []Value {
		p, err := filepath.Abs(a[0].(string))
		return ret(p, in.goErr(err))
	}

	natives["strings.Map"] = func(in *Interp, a []Value) []Value {
		return ret(strings.Map(func(r rune) rune {
			return rune(in.callWith(a[0], nil, false, []Value{int64(r)})[0].(int64))
		}, a[1].(string)))
	}
	natives["unicode.ToTitle"] = func(in *Interp, a []Value) []Value { return ret(int64(unicode.ToTitle(rune(a[0].(int64))))) }
	natives["strconv.QuoteRune"] = func(in *Interp, a []Value) []Value { return ret(strconv.QuoteRune(rune(a[0].(int64)))) }
	natives["strconv.FormatUint"] = func(in *Interp, a []Value) []Value {
		return ret(strconv.FormatUint(a[0].(uint64), int(a[1].(int64))))
	}
	natives["sort.Search"] = func(in *Interp, a []Value) []Value {
		return ret(int64(sort.Search(int(a[0].(int64)), func(i int) bool {
			return in.callWith(a[1], nil, false, []Value{int64(i)})[0].(bool)
		})))
	}

	// ---- strings extras
	natives["strings.TrimLeft"] = func(in *Interp, a []Value) []Value {
		return ret(strings.TrimLeft(a[0].(string), a[1].(string)))
	}
	natives["strings.TrimRight"] = func(in *Interp, a []Value) []Value {
		return ret(strings.TrimRight(a[0].(string), a[1].(string)))
	}
	natives["strings.SplitN"] = func(in *Interp, a []Value) []Value {
		return ret(strSlice(strings.SplitN(a[0].(string), a[1].(string), int(a[2].(int64)))))
	}
	natives["strings.ContainsRune"] = func(in *Interp, a []Value) []Value {
		return ret(strings.ContainsRune(a[0].(string), rune(a[1].(int64))))
	}
	natives["strings.ContainsAny"] = func(in *Interp, a []Value) []Value {
		return ret(strings.ContainsAny(a[0].(string), a[1].(string)))
	}
	natives["strings.Compare"] = func(in *Interp, a []Value) []Value {
		return ret(int64(strings.Compare(a[0].(string), a[1].(string))))
	}
	natives["strings.IndexByte"] = func(in *Interp, a []Value) []Value {
		return ret(int64(strings.IndexByte(a[0].(string), byte(a[1].(uint64)))))
	}
	natives["strings.NewReader"] = func(in *Interp, a []Value) []Value {
		return ret(&StructVal{Fields: []Value{strings.NewReader(a[0].(string))}})
	}
	natives["strings.Reader.Read"] = func(in *Interp, a []Value) []Value {
		r := a[0].(*StructVal).Fields[0].(*strings.Reader)
		s := a[1].(Slice)
		buf := make([]byte, s.len)
		n, err := r.Read(buf)
		for i := 0; i < n; i++ {
			s.base.elems[s.off+i] = uint64(buf[i])
		}
		return ret(int64(n), in.goErr(err))
	}
	natives["strings.Reader.Len"] = func(in *Interp, a []Value) []Value {
		return ret(int64(a[0].(*StructVal).Fields[0].(*strings.Reader).Len()))
	}
	natives["strings.Builder.Write"] = func(in *Interp, a []Value) []Value {
		sv := a[0].(*StructVal)
		b, _ := sv.Fields[0].([]byte)
		p := goBytes(a[1])
		sv.Fields[0] = append(b, p...)
		return ret(int64(len(p)), nil)
	}

	// ---- strconv extras
	natives["strconv.ParseInt"] = func(in *Interp, a []Value) []Value {
		n, err := strconv.ParseInt(a[0].(string), int(a[1].(int64)), int(a[2].(int64)))
		if err != nil {
			return ret(n, in.newError(err.Error()))
		}
		return ret(n, nil)
	}
	natives["strconv.ParseBool"] = func(in *Interp, a []Value) []Value {
		b, err := strconv.ParseBool(a[0].(string))
		if err != nil {
			return ret(false, in.newError(err.Error()))
		}
		return ret(b, nil)
	}
	natives["strconv.FormatBool"] = func(in *Interp, a []Value) []Value { return ret(strconv.FormatBool(a[0].(bool))) }

	// ---- math extras
	m1 := func(name string, f func(float64) float64) {
		natives["math."+name] = func(in *Interp, a []Value) []Value { return ret(f(a[0].(float64))) }
	}
	m1("Atan", math.Atan)
	m1("Tan", math.Tan)
	m1("Exp", math.Exp)
	m1("Log2", math.Log2)
	m1("Log10", math.Log10)
	m1("Cbrt", math.Cbrt)
	natives["math.Atan2"] = func(in *Interp, a []Value) []Value { return ret(math.Atan2(a[0].(float64), a[1].(float64))) }
	natives["math.Hypot"] = func(in *Interp, a []Value) []Value { return ret(math.Hypot(a[0].(float64), a[1].(float64))) }

	// ---- unicode
	u1 := func(name string, f func(rune) bool) {
		natives["unicode."+name] = func(in *Interp, a []Value) []Value { return ret(f(rune(a[0].(int64)))) }
	}
	u1("IsLetter", unicode.IsLetter)
	u1("IsDigit", unicode.IsDigit)
	u1("IsSpace", unicode.IsSpace)
	u1("IsUpper", unicode.IsUpper)
	u1("IsLower", unicode.IsLower)
	u1("IsPunct", unicode.IsPunct)
	natives["unicode.ToUpper"] = func(in *Interp, a []Value) []Value { return ret(int64(unicode.ToUpper(rune(a[0].(int64))))) }
	natives["unicode.ToLower"] = func(in *Interp, a []Value) []Value { return ret(int64(unicode.ToLower(rune(a[0].(int64))))) }
	natives["unicode/utf8.RuneCountInString"] = func(in *Interp, a []Value) []Value {
		return ret(int64(utf8.RuneCountInString(a[0].(string))))
	}
	natives["unicode/utf8.DecodeRune"] = func(in *Interp, a []Value) []Value {
		r, n := utf8.DecodeRune(goBytes(a[0]))
		return ret(int64(r), int64(n))
	}
	natives["unicode/utf8.DecodeRuneInString"] = func(in *Interp, a []Value) []Value {
		r, n := utf8.DecodeRuneInString(a[0].(string))
		return ret(int64(r), int64(n))
	}
	natives["unicode/utf8.RuneLen"] = func(in *Interp, a []Value) []Value { return ret(int64(utf8.RuneLen(rune(a[0].(int64))))) }
	natives["unicode/utf8.ValidString"] = func(in *Interp, a []Value) []Value { return ret(utf8.ValidString(a[0].(string))) }

	// ---- sort
	natives["sort.Sort"] = func(in *Interp, a []Value) []Value { sort.Sort(newVMSorter(in, a[0])); return nil }
	natives["sort.Stable"] = func(in *Interp, a []Value) []Value { sort.Stable(newVMSorter(in, a[0])); return nil }
	natives["sort.SliceStable"] = func(in *Interp, a []Value) []Value {
		iv, _ := a[0].(*Iface)
		if iv == nil {
			return nil
		}
		s, ok := iv.V.(Slice)
		if !ok {
			in.rtPanic("sort.SliceStable: argument is not a slice")
		}
		sort.Stable(&sliceSorter{in: in, s: s, less: a[1]})
		return nil
	}

	// ---- time
	natives["time.Duration.Seconds"] = func(in *Interp, a []Value) []Value {
		return ret(time.Duration(a[0].(int64)).Seconds())
	}
	natives["time.Duration.Milliseconds"] = func(in *Interp, a []Value) []Value {
		return ret(time.Duration(a[0].(int64)).Milliseconds())
	}
	natives["time.Duration.String"] = func(in *Interp, a []Value) []Value {
		return ret(time.Duration(a[0].(int64)).String())
	}
	natives["time.Now"] = func(in *Interp, a []Value) []Value {
		return ret(&StructVal{Fields: []Value{time.Now().UnixNano() + in.now}})
	}
	natives["time.Since"] = func(in *Interp, a []Value) []Value {
		return ret(time.Now().UnixNano() + in.now - a[0].(*StructVal).Fields[0].(int64))
	}
	natives["time.Time.Sub"] = func(in *Interp, a []Value) []Value {
		return ret(a[0].(*StructVal).Fields[0].(int64) - a[1].(*StructVal).Fields[0].(int64))
	}
	natives["time.Time.UnixNano"] = func(in *Interp, a []Value) []Value { return ret(a[0].(*StructVal).Fields[0]) }
	natives["time.Time.Unix"] = func(in *Interp, a []Value) []Value { return ret(a[0].(*StructVal).Fields[0].(int64) / 1e9) }

	// ---- bufio
	natives["bufio.NewScanner"] = func(in *Interp, a []Value) []Value {
		return ret(&StructVal{Fields: []Value{&scanState{sc: bufio.NewScanner(&vmReader{in, a[0]})}}})
	}
	scanner := func(a []Value) *scanState { return a[0].(*StructVal).Fields[0].(*scanState) }
	natives["bufio.Scanner.Scan"] = func(in *Interp, a []Value) []Value {
		st := scanner(a)
		ok := st.sc.Scan()
		st.err = st.sc.Err()
		return ret(ok)
	}
	natives["bufio.Scanner.Text"] = func(in *Interp, a []Value) []Value { return ret(scanner(a).sc.Text()) }
	natives["bufio.Scanner.Err"] = func(in *Interp, a []Value) []Value { return ret(in.goErr(scanner(a).err)) }
	natives["bufio.Scanner.Buffer"] = func(in *Interp, a []Value) []Value {
		scanner(a).sc.Buffer(nil, int(a[2].(int64)))
		return nil
	}
	natives["bufio.Scanner.Split"] = func(in *Interp, a []Value) []Value {
		nat, _ := a[1].(*Native)
		if nat != nil {
			switch nat.name {
			case "bufio.ScanLines":
				scanner(a).sc.Split(bufio.ScanLines)
				return nil
			case "bufio.ScanWords":
				scanner(a).sc.Split(bufio.ScanWords)
				return nil
			case "bufio.ScanRunes":
				scanner(a).sc.Split(bufio.ScanRunes)
				return nil
			}
		}
		// A user-defined split function: call it from the Go scanner.
		f := a[1]
		scanner(a).sc.Split(func(data []byte, atEOF bool) (int, []byte, error) {
			vs := make([]Value, len(data))
			for i, b := range data {
				vs[i] = uint64(b)
			}
			res := in.call(f, []Value{mkSlice(vs), atEOF})
			var tok []byte
			if t, ok := res[1].(Slice); ok {
				if t.base != nil {
					tok = []byte{} // an empty but non-nil token is a real (empty) token
				}
				for _, e := range t.elems() {
					tok = append(tok, byte(e.(uint64)))
				}
			}
			return int(res[0].(int64)), tok, in.vmErr(res[2])
		})
		return nil
	}
	// The predeclared split functions, callable from user split functions.
	splitNative := func(f bufio.SplitFunc) nativeFn {
		return func(in *Interp, a []Value) []Value {
			es := a[0].(Slice).elems()
			data := make([]byte, len(es))
			for i, e := range es {
				data[i] = byte(e.(uint64))
			}
			adv, tok, err := f(data, a[1].(bool))
			var tv Value = Slice{}
			if tok != nil {
				vs := make([]Value, len(tok))
				for i, b := range tok {
					vs[i] = uint64(b)
				}
				tv = mkSlice(vs)
			}
			return ret(int64(adv), tv, in.goErr(err))
		}
	}
	natives["bufio.ScanLines"] = splitNative(bufio.ScanLines)
	natives["bufio.ScanWords"] = splitNative(bufio.ScanWords)
	natives["bufio.ScanRunes"] = splitNative(bufio.ScanRunes)

	natives["bufio.NewReader"] = func(in *Interp, a []Value) []Value {
		return ret(&StructVal{Fields: []Value{bufio.NewReader(&vmReader{in, a[0]})}})
	}
	natives["bufio.Reader.ReadString"] = func(in *Interp, a []Value) []Value {
		s, err := a[0].(*StructVal).Fields[0].(*bufio.Reader).ReadString(byte(a[1].(uint64)))
		return ret(s, in.goErr(err))
	}

	natives["bufio.NewWriter"] = func(in *Interp, a []Value) []Value {
		return ret(&StructVal{Fields: []Value{&wrState{w: a[0]}}})
	}
	writer := func(a []Value) *wrState { return a[0].(*StructVal).Fields[0].(*wrState) }
	natives["bufio.Writer.Write"] = func(in *Interp, a []Value) []Value {
		w := writer(a)
		p := goBytes(a[1])
		w.buf = append(w.buf, p...)
		return ret(int64(len(p)), nil)
	}
	natives["bufio.Writer.WriteString"] = func(in *Interp, a []Value) []Value {
		w := writer(a)
		s := a[1].(string)
		w.buf = append(w.buf, s...)
		return ret(int64(len(s)), nil)
	}
	natives["bufio.Writer.Flush"] = func(in *Interp, a []Value) []Value {
		w := writer(a)
		s := string(w.buf)
		w.buf = nil
		if s == "" {
			return ret(nil)
		}
		return ret(in.writeTo(w.w, s))
	}
}
