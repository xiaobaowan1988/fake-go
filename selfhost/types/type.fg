// Package types implements the fake-go type checker.
//
// It follows the structure of go/types: a Type hierarchy, Objects living in
// Scopes, and a Checker that annotates the syntax tree through an Info. It
// supports everything the parser accepts, including generics (implemented by
// instantiating generic declarations per type-argument list; see generic.go).
package types

import (
	"sort"
	"strconv"
	"strings"
)

// Type is the interface implemented by all types.
type Type interface {
	// Underlying returns the underlying type; for a Named type it follows
	// the chain of definitions, for every other type it is the type itself.
	Underlying() Type
	String() string
}

// ---------------------------------------------------------------------------
// Basic types

type BasicKind int

const (
	Invalid BasicKind = iota

	Bool
	Int
	Int8
	Int16
	Int32
	Int64
	Uint
	Uint8
	Uint16
	Uint32
	Uint64
	Uintptr
	Float32
	Float64
	String

	UntypedBool
	UntypedInt
	UntypedRune
	UntypedFloat
	UntypedString
	UntypedNil
)

// BasicInfo is a set of properties of a basic type.
type BasicInfo int

const (
	IsBoolean BasicInfo = 1 << iota
	IsInteger
	IsUnsigned
	IsFloat
	IsString
	IsUntyped

	IsNumeric   = IsInteger | IsFloat
	IsOrdered   = IsNumeric | IsString
	IsConstType = IsBoolean | IsNumeric | IsString
)

// Basic is a predeclared (or untyped) basic type.
type Basic struct {
	kind BasicKind
	info BasicInfo
	name string
}

func (b *Basic) Kind() BasicKind { return b.kind }
func (b *Basic) Info() BasicInfo { return b.info }
func (b *Basic) Name() string    { return b.name }

// Typ holds the basic types, indexed by kind.
var Typ = [...]*Basic{
	Invalid: {Invalid, 0, "invalid type"},

	Bool:    {Bool, IsBoolean, "bool"},
	Int:     {Int, IsInteger, "int"},
	Int8:    {Int8, IsInteger, "int8"},
	Int16:   {Int16, IsInteger, "int16"},
	Int32:   {Int32, IsInteger, "int32"},
	Int64:   {Int64, IsInteger, "int64"},
	Uint:    {Uint, IsInteger | IsUnsigned, "uint"},
	Uint8:   {Uint8, IsInteger | IsUnsigned, "uint8"},
	Uint16:  {Uint16, IsInteger | IsUnsigned, "uint16"},
	Uint32:  {Uint32, IsInteger | IsUnsigned, "uint32"},
	Uint64:  {Uint64, IsInteger | IsUnsigned, "uint64"},
	Uintptr: {Uintptr, IsInteger | IsUnsigned, "uintptr"},
	Float32: {Float32, IsFloat, "float32"},
	Float64: {Float64, IsFloat, "float64"},
	String:  {String, IsString, "string"},

	UntypedBool:   {UntypedBool, IsBoolean | IsUntyped, "untyped bool"},
	UntypedInt:    {UntypedInt, IsInteger | IsUntyped, "untyped int"},
	UntypedRune:   {UntypedRune, IsInteger | IsUntyped, "untyped rune"},
	UntypedFloat:  {UntypedFloat, IsFloat | IsUntyped, "untyped float"},
	UntypedString: {UntypedString, IsString | IsUntyped, "untyped string"},
	UntypedNil:    {UntypedNil, IsUntyped, "untyped nil"},
}

// bits returns the size in bits of a sized integer kind (0 otherwise).
func (b *Basic) bits() uint {
	switch b.kind {
	case Int8, Uint8:
		return 8
	case Int16, Uint16:
		return 16
	case Int32, Uint32:
		return 32
	case Int, Int64, Uint, Uint64, Uintptr:
		return 64
	}
	return 0
}

func (b *Basic) Underlying() Type { return b }
func (b *Basic) String() string   { return b.name }

// ---------------------------------------------------------------------------
// Composite types

type (
	Pointer struct{ elem Type }
	Slice   struct{ elem Type }
	Array   struct {
		len  int64
		elem Type
	}
	Map struct{ key, elem Type }

	// ChanDir is the direction of a channel.
	Chan struct {
		dir  ChanDir
		elem Type
	}

	Struct struct{ fields []*Var }

	// Tuple is an ordered list of variables: parameters, results, or the
	// values of a multi-value call.
	Tuple struct{ vars []*Var }

	Signature struct {
		recv     *Var
		params   *Tuple
		results  *Tuple
		variadic bool
	}
)

// ChanDir is the direction of a channel type.
type ChanDir int

const (
	SendRecv ChanDir = iota
	SendOnly
	RecvOnly
)

func NewPointer(elem Type) *Pointer        { return &Pointer{elem} }
func NewSlice(elem Type) *Slice            { return &Slice{elem} }
func NewArray(elem Type, n int64) *Array   { return &Array{n, elem} }
func NewMap(key, elem Type) *Map           { return &Map{key, elem} }
func NewChan(dir ChanDir, elem Type) *Chan { return &Chan{dir, elem} }
func NewStruct(fields []*Var) *Struct      { return &Struct{fields} }
func NewTuple(vars ...*Var) *Tuple         { return &Tuple{vars} }
func (p *Pointer) Elem() Type              { return p.elem }
func (s *Slice) Elem() Type                { return s.elem }
func (a *Array) Elem() Type                { return a.elem }
func (a *Array) Len() int64                { return a.len }
func (m *Map) Key() Type                   { return m.key }
func (m *Map) Elem() Type                  { return m.elem }
func (c *Chan) Dir() ChanDir               { return c.dir }
func (c *Chan) Elem() Type                 { return c.elem }
func (s *Struct) NumFields() int           { return len(s.fields) }
func (s *Struct) Field(i int) *Var         { return s.fields[i] }
func (t *Tuple) Len() int {
	if t == nil {
		return 0
	}
	return len(t.vars)
}
func (t *Tuple) At(i int) *Var      { return t.vars[i] }
func (s *Signature) Recv() *Var     { return s.recv }
func (s *Signature) Params() *Tuple { return s.params }
func (s *Signature) Results() *Tuple {
	return s.results
}
func (s *Signature) Variadic() bool { return s.variadic }

func (t *Pointer) Underlying() Type   { return t }
func (t *Slice) Underlying() Type     { return t }
func (t *Array) Underlying() Type     { return t }
func (t *Map) Underlying() Type       { return t }
func (t *Chan) Underlying() Type      { return t }
func (t *Struct) Underlying() Type    { return t }
func (t *Tuple) Underlying() Type     { return t }
func (t *Signature) Underlying() Type { return t }

// Interface is an interface type. Its method set is the union of the
// explicitly declared methods and the methods of the embedded interfaces.
type Interface struct {
	methods   []*Func
	embeddeds []Type

	all      []*Func // complete, sorted method set
	complete bool

	isComparable bool // the predeclared constraint "comparable"
}

func NewInterface(methods []*Func, embeddeds []Type) *Interface {
	return &Interface{methods: methods, embeddeds: embeddeds}
}

func (t *Interface) Underlying() Type { return t }

// NumMethods returns the size of the complete method set.
func (t *Interface) NumMethods() int { return len(t.allMethods()) }

// Method returns the i-th method of the complete, name-sorted method set.
func (t *Interface) Method(i int) *Func { return t.allMethods()[i] }

// Empty reports whether the interface has no methods.
func (t *Interface) Empty() bool { return len(t.allMethods()) == 0 }

func (t *Interface) allMethods() []*Func {
	if t.complete {
		return t.all
	}
	var all []*Func
	seen := map[string]bool{}
	add := func(m *Func) {
		if !seen[m.name] {
			seen[m.name] = true
			all = append(all, m)
		}
	}
	for _, m := range t.methods {
		add(m)
	}
	complete := true
	for _, e := range t.embeddeds {
		switch u := e.Underlying().(type) {
		case *Interface:
			for _, m := range u.allMethods() {
				add(m)
			}
		case nil:
			complete = false // embedded type not resolved yet
		}
		// Unions and plain types (type-set elements) have no methods.
	}
	sort.Slice(all, func(i, j int) bool { return all[i].name < all[j].name })
	if complete {
		t.all, t.complete = all, true
	}
	return all
}

// Named is a defined type (type T U) or a predeclared named type (error).
type Named struct {
	obj        *TypeName
	underlying Type // possibly another *Named; nil while being resolved
	methods    []*Func

	// For an instance of a generic type: the generic declaration and the
	// type arguments. Placeholders (type arguments that mention type
	// parameters) exist only while a generic signature is analysed.
	origin *tmpl
	targs  []Type
}

// TypeArgs returns the type arguments of an instantiated generic type.
func (n *Named) TypeArgs() []Type { return n.targs }

func (n *Named) Obj() *TypeName     { return n.obj }
func (n *Named) NumMethods() int    { return len(n.methods) }
func (n *Named) Method(i int) *Func { return n.methods[i] }

func (n *Named) Underlying() Type {
	u := n.underlying
	for i := 0; i < 64; i++ {
		nn, ok := u.(*Named)
		if !ok {
			return u
		}
		u = nn.underlying
	}
	return Typ[Invalid] // cyclic definition
}

// ---------------------------------------------------------------------------
// String

func (n *Named) String() string {
	if n.obj.pkg != nil && n.obj.pkg.Name != "main" {
		return n.obj.pkg.Name + "." + n.obj.name
	}
	return n.obj.name
}

func (t *Pointer) String() string { return "*" + t.elem.String() }
func (t *Slice) String() string   { return "[]" + t.elem.String() }
func (t *Array) String() string   { return "[" + strconv.FormatInt(t.len, 10) + "]" + t.elem.String() }
func (t *Map) String() string     { return "map[" + t.key.String() + "]" + t.elem.String() }
func (t *Chan) String() string {
	switch t.dir {
	case SendOnly:
		return "chan<- " + t.elem.String()
	case RecvOnly:
		return "<-chan " + t.elem.String()
	}
	if c, ok := t.elem.(*Chan); ok && c.dir == RecvOnly {
		return "chan (" + t.elem.String() + ")"
	}
	return "chan " + t.elem.String()
}

func (t *Struct) String() string {
	var b strings.Builder
	b.WriteString("struct{")
	for i, f := range t.fields {
		if i > 0 {
			b.WriteString("; ")
		}
		if !f.Embedded {
			b.WriteString(f.name + " ")
		}
		b.WriteString(f.typ.String())
	}
	b.WriteString("}")
	return b.String()
}

func (t *Tuple) String() string {
	if t == nil {
		return "()"
	}
	return "(" + varList(t.vars, false) + ")"
}

func varList(vars []*Var, variadic bool) string {
	var b strings.Builder
	for i, v := range vars {
		if i > 0 {
			b.WriteString(", ")
		}
		if v.name != "" {
			b.WriteString(v.name + " ")
		}
		if variadic && i == len(vars)-1 {
			if s, ok := v.typ.(*Slice); ok {
				b.WriteString("..." + s.elem.String())
				continue
			}
		}
		b.WriteString(v.typ.String())
	}
	return b.String()
}

func (t *Signature) String() string { return "func" + t.sigString() }

func (t *Signature) sigString() string {
	s := "(" + varList(t.params.vars, t.variadic) + ")"
	switch n := t.results.Len(); {
	case n == 1 && t.results.vars[0].name == "":
		s += " " + t.results.vars[0].typ.String()
	case n > 0:
		s += " (" + varList(t.results.vars, false) + ")"
	}
	return s
}

func (t *Interface) String() string {
	if t.isComparable {
		return "comparable"
	}
	ms := t.allMethods()
	if len(ms) == 0 && len(t.embeddeds) == 0 {
		return "any"
	}
	var b strings.Builder
	b.WriteString("interface{")
	for i, m := range ms {
		if i > 0 {
			b.WriteString("; ")
		}
		b.WriteString(m.name)
		if sig, ok := m.typ.(*Signature); ok {
			b.WriteString(sig.sigString())
		}
	}
	for _, e := range t.embeddeds {
		if _, ok := e.(*Named); ok {
			continue
		}
		if b.Len() > len("interface{") {
			b.WriteString("; ")
		}
		b.WriteString(e.String())
	}
	b.WriteString("}")
	return b.String()
}

// ---------------------------------------------------------------------------
// Predicates

func under(t Type) Type { return t.Underlying() }

func basicInfo(t Type) BasicInfo {
	if b, ok := under(t).(*Basic); ok {
		return b.info
	}
	return 0
}

func isBoolean(t Type) bool   { return basicInfo(t)&IsBoolean != 0 }
func isInteger(t Type) bool   { return basicInfo(t)&IsInteger != 0 }
func isUnsigned(t Type) bool  { return basicInfo(t)&IsUnsigned != 0 }
func isFloat(t Type) bool     { return basicInfo(t)&IsFloat != 0 }
func isNumeric(t Type) bool   { return basicInfo(t)&IsNumeric != 0 }
func isString(t Type) bool    { return basicInfo(t)&IsString != 0 }
func isOrdered(t Type) bool   { return basicInfo(t)&IsOrdered != 0 }
func isConstType(t Type) bool { return basicInfo(t)&IsConstType != 0 }

func isUntyped(t Type) bool {
	b, ok := t.(*Basic)
	return ok && b.info&IsUntyped != 0
}
func isTyped(t Type) bool { return !isUntyped(t) }

func isInterface(t Type) bool {
	_, ok := under(t).(*Interface)
	return ok
}

func isNamed(t Type) bool {
	switch t.(type) {
	case *Basic, *Named:
		return true
	}
	return false
}

func isValid(t Type) bool { return t != nil && under(t) != Type(Typ[Invalid]) }

// hasNil reports whether nil is a value of type t.
func hasNil(t Type) bool {
	switch u := under(t).(type) {
	case *Basic:
		return u.kind == UntypedNil
	case *Pointer, *Signature, *Slice, *Map, *Chan, *Interface:
		return true
	}
	return false
}

// comparable reports whether values of type t can be compared with ==.
func comparable(t Type) bool { return comparableRec(t, map[Type]bool{}) }

func comparableRec(t Type, seen map[Type]bool) bool {
	if seen[t] {
		return true // a recursive type: reported elsewhere
	}
	seen[t] = true
	switch u := under(t).(type) {
	case *Basic:
		return u.kind != UntypedNil
	case *Pointer, *Chan, *Interface, *TypeParam:
		return true
	case *Struct:
		for _, f := range u.fields {
			if !comparableRec(f.typ, seen) {
				return false
			}
		}
		return true
	case *Array:
		return comparableRec(u.elem, seen)
	}
	return false
}

// Default returns the default type of an untyped type, or t itself.
func Default(t Type) Type {
	if b, ok := t.(*Basic); ok {
		switch b.kind {
		case UntypedBool:
			return Typ[Bool]
		case UntypedInt:
			return Typ[Int]
		case UntypedRune:
			return Typ[Int32]
		case UntypedFloat:
			return Typ[Float64]
		case UntypedString:
			return Typ[String]
		}
	}
	return t
}

// ---------------------------------------------------------------------------
// Identity

// Identical reports whether x and y are identical types.
func Identical(x, y Type) bool {
	if x == y {
		return true
	}
	switch x := x.(type) {
	case *Basic:
		y, ok := y.(*Basic)
		return ok && x.kind == y.kind
	case *Array:
		y, ok := y.(*Array)
		return ok && x.len == y.len && Identical(x.elem, y.elem)
	case *Slice:
		y, ok := y.(*Slice)
		return ok && Identical(x.elem, y.elem)
	case *Pointer:
		y, ok := y.(*Pointer)
		return ok && Identical(x.elem, y.elem)
	case *Map:
		y, ok := y.(*Map)
		return ok && Identical(x.key, y.key) && Identical(x.elem, y.elem)
	case *Chan:
		y, ok := y.(*Chan)
		return ok && x.dir == y.dir && Identical(x.elem, y.elem)
	case *Struct:
		y, ok := y.(*Struct)
		if !ok || len(x.fields) != len(y.fields) {
			return false
		}
		for i, f := range x.fields {
			g := y.fields[i]
			if f.name != g.name || f.Embedded != g.Embedded || !Identical(f.typ, g.typ) {
				return false
			}
		}
		return true
	case *Tuple:
		y, ok := y.(*Tuple)
		if !ok || x.Len() != y.Len() {
			return false
		}
		for i := 0; i < x.Len(); i++ {
			if !Identical(x.vars[i].typ, y.vars[i].typ) {
				return false
			}
		}
		return true
	case *Signature:
		y, ok := y.(*Signature)
		return ok && x.variadic == y.variadic &&
			Identical(x.params, y.params) && Identical(x.results, y.results)
	case *Interface:
		y, ok := y.(*Interface)
		if !ok {
			return false
		}
		xm, ym := x.allMethods(), y.allMethods()
		if len(xm) != len(ym) {
			return false
		}
		for i, m := range xm {
			if m.name != ym[i].name || !Identical(m.typ, ym[i].typ) {
				return false
			}
		}
		return true
	}
	return false // distinct Named types, or different kinds
}

// typeList formats the types of vars for diagnostics.
func typeList(vars []*Var) string {
	s := make([]string, len(vars))
	for i, v := range vars {
		s[i] = v.typ.String()
	}
	return "(" + strings.Join(s, ", ") + ")"
}
