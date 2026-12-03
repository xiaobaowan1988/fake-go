package types

import (
	"go/constant"
	"sort"

	"github.com/xiaobaowan1988/fake-go/token"
)

// Package is a type-checked package.
type Package struct {
	Path    string
	Name    string
	Scope   *Scope
	Imports []*Package
}

// Scope maps names to objects. Scopes nest; the universe scope is the root.
type Scope struct {
	parent *Scope
	elems  map[string]Object
}

func NewScope(parent *Scope) *Scope {
	return &Scope{parent: parent, elems: map[string]Object{}}
}

func (s *Scope) Parent() *Scope { return s.parent }

// Lookup returns the object with the given name declared in this very scope.
func (s *Scope) Lookup(name string) Object { return s.elems[name] }

// LookupParent looks name up in this scope and then its ancestors.
func (s *Scope) LookupParent(name string) (*Scope, Object) {
	for ; s != nil; s = s.parent {
		if obj := s.elems[name]; obj != nil {
			return s, obj
		}
	}
	return nil, nil
}

// Insert adds obj and returns nil, or returns the existing object of that name.
func (s *Scope) Insert(obj Object) Object {
	name := obj.Name()
	if alt := s.elems[name]; alt != nil {
		return alt
	}
	s.elems[name] = obj
	if obj.Parent() == nil {
		obj.setParent(s)
	}
	return nil
}

// Names returns the names declared in this scope, sorted.
func (s *Scope) Names() []string {
	names := make([]string, 0, len(s.elems))
	for n := range s.elems {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

// Object is a declared entity: a constant, type name, variable, function,
// package name, built-in function or nil.
type Object interface {
	Name() string
	Type() Type
	Pos() token.Pos
	Pkg() *Package
	Parent() *Scope

	setParent(*Scope)
}

type object struct {
	parent *Scope
	pos    token.Pos
	pkg    *Package
	name   string
	typ    Type
}

func (o *object) Name() string       { return o.name }
func (o *object) Type() Type         { return o.typ }
func (o *object) Pos() token.Pos     { return o.pos }
func (o *object) Pkg() *Package      { return o.pkg }
func (o *object) Parent() *Scope     { return o.parent }
func (o *object) setParent(s *Scope) { o.parent = s }

type (
	// Var is a variable, parameter, result or struct field.
	Var struct {
		object
		Embedded bool // embedded struct field
		IsField  bool
		used     bool
	}

	// Const is a declared constant.
	Const struct {
		object
		Val constant.Value
	}

	// TypeName is a declared type name (a defined type or an alias).
	TypeName struct {
		object
		tm *tmpl // non-nil for a generic type
	}

	// Func is a function, method or interface method.
	Func struct {
		object
		PtrRecv bool // method declared with a pointer receiver

		tm     *tmpl  // non-nil for a generic function (the template itself)
		origin *tmpl  // for an instance of a generic function: its template
		targs  []Type // for an instance: the type arguments
	}

	// PkgName is an imported package's name in a file scope.
	PkgName struct {
		object
		Imported *Package
		used     bool
	}

	// Builtin is a predeclared function such as len or append.
	Builtin struct {
		object
		ID BuiltinID
	}

	// Nil is the predeclared identifier nil.
	Nil struct{ object }
)

// Signature returns f's signature (nil if it is not resolved yet).
func (f *Func) Signature() *Signature {
	sig, _ := f.typ.(*Signature)
	return sig
}

// TypeArgs returns the type arguments of an instance of a generic function.
func (f *Func) TypeArgs() []Type { return f.targs }

// FullName returns "T.M" for a method or "f" for a function.
func (f *Func) FullName() string {
	if sig := f.Signature(); sig != nil && sig.recv != nil {
		t := sig.recv.typ
		if p, ok := t.(*Pointer); ok {
			t = p.elem
		}
		if n, ok := t.(*Named); ok {
			return n.obj.name + "." + f.name
		}
	}
	return f.name
}

// IsMethod reports whether f has a receiver.
func (f *Func) IsMethod() bool {
	sig := f.Signature()
	return sig != nil && sig.recv != nil
}

func (v *Var) Used() bool { return v.used }

// BuiltinID identifies a built-in function.
type BuiltinID int

const (
	_Append BuiltinID = iota
	_Cap
	_Close
	_Copy
	_Delete
	_Len
	_Make
	_New
	_Panic
	_Print
	_Println
	_Recover
)

var builtinNames = [...]string{
	_Append: "append", _Cap: "cap", _Close: "close", _Copy: "copy",
	_Delete: "delete", _Len: "len", _Make: "make", _New: "new",
	_Panic: "panic", _Print: "print", _Println: "println", _Recover: "recover",
}

func (id BuiltinID) String() string { return builtinNames[id] }
