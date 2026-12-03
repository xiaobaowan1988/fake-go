package types

// This file exports a few type-system queries the interpreter needs at run
// time (dynamic method dispatch and type assertions).

// LookupFieldOrMethod looks up a field or method called name in T. It returns
// the object, the path of field indices leading to it and whether a pointer
// was dereferenced on the way. obj is nil if there is no (unambiguous) match.
func LookupFieldOrMethod(T Type, name string) (obj Object, index []int, indirect bool) {
	var c Checker
	obj, index, indirect, _ = c.lookupFieldOrMethod(T, name)
	return
}

// Implements reports whether type T implements the interface type iface
// (which may be a named interface).
func Implements(T Type, iface Type) bool {
	it, ok := under(iface).(*Interface)
	if !ok {
		return false
	}
	var c Checker
	f, _ := c.missingMethod(T, it)
	return f == nil
}

// IsInterface reports whether the underlying type of t is an interface.
func IsInterface(t Type) bool { return isInterface(t) }

// Exported names of the built-in function IDs.
const (
	BuiltinAppend  = _Append
	BuiltinCap     = _Cap
	BuiltinClose   = _Close
	BuiltinCopy    = _Copy
	BuiltinDelete  = _Delete
	BuiltinLen     = _Len
	BuiltinMake    = _Make
	BuiltinNew     = _New
	BuiltinPanic   = _Panic
	BuiltinPrint   = _Print
	BuiltinPrintln = _Println
	BuiltinRecover = _Recover
)
