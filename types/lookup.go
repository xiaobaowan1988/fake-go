package types

// embeddedType is a candidate during the breadth-first field/method search.
type embeddedType struct {
	typ       Type
	index     []int
	indirect  bool
	multiples bool // the type was found more than once at this depth
}

func deref(t Type) (Type, bool) {
	if p, ok := t.(*Pointer); ok {
		return p.elem, true
	}
	return t, false
}

// lookupFieldOrMethod looks up a field or method called name in T and
// returns it with the path of field indices leading to it. indirect reports
// whether a pointer was dereferenced on the way (including T itself). If the
// name is found more than once at the shallowest depth, ambiguous is true.
func (c *Checker) lookupFieldOrMethod(T Type, name string) (obj Object, index []int, indirect, ambiguous bool) {
	if name == "_" {
		return
	}
	typ, isPtr := deref(T)
	if isPtr {
		if _, ok := under(typ).(*Interface); ok {
			return // a pointer to an interface has no methods
		}
	}
	current := []embeddedType{{typ: typ, indirect: isPtr}}
	seen := map[*Named]bool{}

	for len(current) > 0 {
		var next []embeddedType
		var found Object
		var foundIndex []int
		var foundIndirect bool
		count := 0

		for _, e := range current {
			typ := e.typ
			if n, ok := typ.(*Named); ok {
				if seen[n] {
					continue
				}
				seen[n] = true
				c.objDecl(n.obj)
				methodFound := false
				for _, m := range n.methods {
					if m.name == name {
						count++
						if e.multiples {
							count++
						}
						found, foundIndex, foundIndirect = m, e.index, e.indirect
						methodFound = true
						break
					}
				}
				if methodFound {
					continue // a method hides nothing deeper at this level
				}
			}
			switch t := under(typ).(type) {
			case *Struct:
				for i, f := range t.fields {
					if f.name == name {
						count++
						if e.multiples {
							count++
						}
						found = f
						foundIndex = concat(e.index, i)
						foundIndirect = e.indirect
						continue
					}
					if f.Embedded {
						ft, isPtr := deref(f.typ)
						next = append(next, embeddedType{
							typ:       ft,
							index:     concat(e.index, i),
							indirect:  e.indirect || isPtr,
							multiples: e.multiples,
						})
					}
				}
			case *Interface:
				for _, m := range t.allMethods() {
					if m.name == name {
						count++
						if e.multiples {
							count++
						}
						found, foundIndex, foundIndirect = m, e.index, e.indirect
					}
				}
			}
		}

		switch {
		case count == 1:
			return found, foundIndex, foundIndirect, false
		case count > 1:
			return nil, nil, false, true
		}
		current = consolidate(next)
	}
	return
}

func concat(a []int, i int) []int {
	r := make([]int, len(a)+1)
	copy(r, a)
	r[len(a)] = i
	return r
}

// consolidate merges candidates of the same named type at one depth.
func consolidate(list []embeddedType) []embeddedType {
	var out []embeddedType
	index := map[*Named]int{}
	for _, e := range list {
		if n, ok := e.typ.(*Named); ok {
			if i, dup := index[n]; dup {
				out[i].multiples = true
				continue
			}
			index[n] = len(out)
		}
		out = append(out, e)
	}
	return out
}

// missingMethod reports why T does not implement the interface iface: the
// first missing method (nil if T implements iface) and an explanation.
func (c *Checker) missingMethod(T Type, iface *Interface) (*Func, string) {
	for _, im := range iface.allMethods() {
		obj, _, indirect, _ := c.lookupFieldOrMethod(T, im.name)
		f, ok := obj.(*Func)
		if !ok {
			return im, "missing method " + im.name
		}
		isig, fsig := im.Signature(), c.funcSig(f)
		if !identicalSignatures(isig, fsig) {
			return im, "wrong type for method " + im.name + ": have " + im.name + fsig.sigString() + ", want " + im.name + isig.sigString()
		}
		if f.PtrRecv && !indirect && !isInterface(T) {
			return im, "method " + im.name + " has pointer receiver"
		}
	}
	return nil, ""
}

// identicalSignatures compares signatures ignoring receivers and names.
func identicalSignatures(x, y *Signature) bool {
	return x.variadic == y.variadic && Identical(x.params, y.params) && Identical(x.results, y.results)
}
