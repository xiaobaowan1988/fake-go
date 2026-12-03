package types

import (
	"go/constant"
)

// Universe is the outermost scope holding the predeclared identifiers.
var Universe = NewScope(nil)

// Predeclared types that need to be referenced by the checker.
var (
	universeError *Named
	universeAny   Type
	universeIota  *Const
	universeNil   *Nil
)

func init() {
	def := func(obj Object) { Universe.Insert(obj) }

	for _, t := range Typ {
		if t.kind == Invalid || t.info&IsUntyped != 0 {
			continue
		}
		def(&TypeName{object{name: t.name, typ: t}})
	}
	// byte and rune are aliases.
	def(&TypeName{object{name: "byte", typ: Typ[Uint8]}})
	def(&TypeName{object{name: "rune", typ: Typ[Int32]}})

	// any is an alias for the empty interface.
	universeAny = NewInterface(nil, nil)
	def(&TypeName{object{name: "any", typ: universeAny}})

	// type error interface{ Error() string }
	errObj := &TypeName{object{name: "error"}}
	universeError = &Named{obj: errObj}
	errObj.typ = universeError
	errSig := &Signature{params: NewTuple(), results: NewTuple(&Var{object: object{typ: Typ[String]}})}
	errMeth := &Func{object: object{name: "Error", typ: errSig}}
	errSig.recv = &Var{object: object{typ: universeError}}
	universeError.underlying = NewInterface([]*Func{errMeth}, nil)
	def(errObj)

	def(&Const{object{name: "true", typ: Typ[UntypedBool]}, constant.MakeBool(true)})
	def(&Const{object{name: "false", typ: Typ[UntypedBool]}, constant.MakeBool(false)})
	universeIota = &Const{object{name: "iota", typ: Typ[UntypedInt]}, constant.MakeInt64(0)}
	def(universeIota)

	universeNil = &Nil{object{name: "nil", typ: Typ[UntypedNil]}}
	def(universeNil)

	for id, name := range builtinNames {
		def(&Builtin{object{name: name, typ: Typ[Invalid]}, BuiltinID(id)})
	}
}
