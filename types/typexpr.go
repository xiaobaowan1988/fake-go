package types

import (
	"go/constant"
	gotoken "go/token"

	"github.com/xiaobaowan1988/fake-go/ast"
	"github.com/xiaobaowan1988/fake-go/token"
)

// typ type-checks e as a type and returns it (Typ[Invalid] on error).
func (c *Checker) typ(e ast.Expr) Type {
	t := c.typInternal(e)
	c.info.Types[e] = TypeAndValue{Type: t, IsType: true}
	return t
}

func (c *Checker) typInternal(e ast.Expr) Type {
	switch e := e.(type) {
	case *ast.BadExpr:
		return Typ[Invalid]
	case *ast.Ident, *ast.SelectorExpr:
		var x operand
		c.rawExpr(&x, e)
		switch x.mode {
		case typexpr:
			return x.typ
		case invalidMode:
		case novalue:
			c.errorf(e.Pos(), "%s used as type", ast.ExprString(e))
		default:
			c.errorf(e.Pos(), "%s is not a type", &x)
		}
		return Typ[Invalid]
	case *ast.IndexExpr, *ast.IndexListExpr:
		var x operand
		c.rawExpr(&x, e)
		switch x.mode {
		case typexpr:
			return x.typ
		case invalidMode:
		default:
			c.errorf(e.Pos(), "%s is not a type", ast.ExprString(e))
		}
		return Typ[Invalid]
	case *ast.UnaryExpr:
		if e.Op == token.TILDE {
			return &Union{terms: []*Term{{Tilde: true, Typ: c.typ(e.X)}}}
		}
	case *ast.BinaryExpr:
		if e.Op == token.OR {
			u := &Union{}
			for _, part := range flattenUnion(e) {
				switch pt := c.typ(part).(type) {
				case *Union:
					u.terms = append(u.terms, pt.terms...)
				default:
					u.terms = append(u.terms, &Term{Typ: pt})
				}
			}
			return u
		}
	case *ast.ParenExpr:
		return c.typ(e.X)
	case *ast.StarExpr:
		return NewPointer(c.typ(e.X))
	case *ast.ArrayType:
		if e.Len == nil {
			return NewSlice(c.typ(e.Elt))
		}
		if _, ok := e.Len.(*ast.Ellipsis); ok {
			c.errorf(e.Len.Pos(), "invalid use of [...] array (outside a composite literal)")
			c.typ(e.Elt)
			return Typ[Invalid]
		}
		n := c.arrayLength(e.Len)
		elem := c.typ(e.Elt)
		if n < 0 {
			return Typ[Invalid]
		}
		return NewArray(elem, n)
	case *ast.MapType:
		key, elem := c.typ(e.Key), c.typ(e.Value)
		c.later(func() {
			if isValid(key) && !comparable(key) {
				c.errorf(e.Key.Pos(), "invalid map key type %s", key)
			}
		})
		return NewMap(key, elem)
	case *ast.ChanType:
		dir := SendRecv
		switch e.Dir {
		case ast.SEND:
			dir = SendOnly
		case ast.RECV:
			dir = RecvOnly
		}
		return NewChan(dir, c.typ(e.Value))
	case *ast.FuncType:
		return c.collectSignature(nil, e, nil)
	case *ast.StructType:
		return c.structType(e)
	case *ast.InterfaceType:
		return c.interfaceType(e)
	case *ast.Ellipsis:
		c.errorf(e.Pos(), "invalid use of ...")
		return Typ[Invalid]
	}
	c.errorf(e.Pos(), "%s is not a type", ast.ExprString(e))
	return Typ[Invalid]
}

// flattenUnion lists the operands of a chain a | b | c.
func flattenUnion(e ast.Expr) []ast.Expr {
	if b, ok := e.(*ast.BinaryExpr); ok && b.Op == token.OR {
		return append(flattenUnion(b.X), flattenUnion(b.Y)...)
	}
	return []ast.Expr{e}
}

// arrayLength evaluates a constant array length; it returns -1 on error.
func (c *Checker) arrayLength(e ast.Expr) int64 {
	var x operand
	c.expr(&x, e)
	if x.mode == invalidMode {
		return -1
	}
	if x.mode != constantMode {
		c.errorf(e.Pos(), "array length %s must be constant", &x)
		return -1
	}
	if isUntyped(x.typ) || isInteger(x.typ) {
		if v, ok := constant.Int64Val(constant.ToInt(x.val)); ok && constant.ToInt(x.val).Kind() == constant.Int {
			if v < 0 {
				c.errorf(e.Pos(), "invalid array length %s", &x)
				return -1
			}
			return v
		}
	}
	c.errorf(e.Pos(), "array length %s must be integer", &x)
	return -1
}

func (c *Checker) structType(e *ast.StructType) Type {
	var fields []*Var
	seen := map[string]*Var{}
	add := func(v *Var, ident *ast.Ident) {
		if v.name != "_" {
			if prev := seen[v.name]; prev != nil {
				c.errorf(v.pos, "%s redeclared\n\tother declaration of %s at %s", v.name, v.name, prev.pos)
				return
			}
			seen[v.name] = v
		}
		fields = append(fields, v)
		if ident != nil {
			c.info.Defs[ident] = v
		}
	}
	for _, f := range e.Fields.List {
		typ := c.typ(f.Type)
		if len(f.Names) == 0 { // embedded field
			name, pos := embeddedName(f.Type)
			v := &Var{object: object{pos: pos, pkg: c.pkg, name: name, typ: typ}, Embedded: true, IsField: true, used: true}
			add(v, nil)
			continue
		}
		for _, n := range f.Names {
			v := &Var{object: c.newObject(n), IsField: true, used: true}
			v.typ = typ
			add(v, n)
		}
	}
	return &Struct{fields: fields}
}

// embeddedName returns the field name of an embedded type expression.
func embeddedName(e ast.Expr) (string, token.Pos) {
	for {
		switch x := e.(type) {
		case *ast.StarExpr:
			e = x.X
		case *ast.ParenExpr:
			e = x.X
		case *ast.IndexExpr:
			e = x.X
		case *ast.IndexListExpr:
			e = x.X
		case *ast.SelectorExpr:
			return x.Sel.Name, x.Sel.Pos()
		case *ast.Ident:
			return x.Name, x.Pos()
		default:
			return "?", e.Pos()
		}
	}
}

func (c *Checker) interfaceType(e *ast.InterfaceType) Type {
	iface := &Interface{}
	seen := map[string]*Func{}
	for _, f := range e.Methods.List {
		if len(f.Names) == 0 { // embedded interface
			t := c.typ(f.Type)
			iface.embeddeds = append(iface.embeddeds, t)
			pos := f.Type.Pos()
			_ = pos // non-interface elements are type-set terms of a constraint
			continue
		}
		name := f.Names[0]
		sig := c.collectSignature(nil, f.Type.(*ast.FuncType), nil)
		sig.recv = &Var{object: object{pkg: c.pkg, typ: iface}}
		m := &Func{object: object{pos: name.Pos(), pkg: c.pkg, name: name.Name, typ: sig}}
		if prev := seen[name.Name]; prev != nil {
			c.errorf(name.Pos(), "duplicate method %s", name.Name)
			continue
		}
		seen[name.Name] = m
		c.info.Defs[name] = m
		iface.methods = append(iface.methods, m)
	}
	return iface
}

// collectSignature builds the signature for ft (and the receiver for a
// method). If scope is non-nil, the receiver, parameters and results are
// declared in it.
func (c *Checker) collectSignature(recv *ast.FieldList, ft *ast.FuncType, scope *Scope) *Signature {
	sig := &Signature{}
	if recv != nil && len(recv.List) > 0 {
		f := recv.List[0]
		typ := c.typ(f.Type)
		v := &Var{object: object{pos: f.Type.Pos(), pkg: c.pkg, typ: typ}, used: true}
		if len(f.Names) > 0 {
			v.pos, v.name = f.Names[0].Pos(), f.Names[0].Name
			c.declareParam(scope, f.Names[0], v)
		}
		sig.recv = v
	}
	sig.params, sig.variadic = c.collectParams(scope, ft.Params, true)
	sig.results, _ = c.collectParams(scope, ft.Results, false)
	return sig
}

func (c *Checker) collectParams(scope *Scope, fl *ast.FieldList, variadicOk bool) (*Tuple, bool) {
	if fl == nil {
		return NewTuple(), false
	}
	var vars []*Var
	variadic := false
	for i, f := range fl.List {
		var typ Type
		if ell, ok := f.Type.(*ast.Ellipsis); ok {
			elem := c.typ(ell.Elt)
			typ = NewSlice(elem)
			if variadicOk && i == len(fl.List)-1 && len(f.Names) <= 1 {
				variadic = true
			} else {
				c.errorf(ell.Pos(), "can only use ... with final parameter in list")
			}
			c.info.Types[ell] = TypeAndValue{Type: typ, IsType: true}
		} else {
			typ = c.typ(f.Type)
		}
		if len(f.Names) == 0 {
			vars = append(vars, &Var{object: object{pos: f.Type.Pos(), pkg: c.pkg, typ: typ}, used: true})
			continue
		}
		for _, n := range f.Names {
			v := &Var{object: c.newObject(n), used: true}
			v.typ = typ
			c.declareParam(scope, n, v)
			vars = append(vars, v)
		}
	}
	return NewTuple(vars...), variadic
}

func (c *Checker) declareParam(scope *Scope, ident *ast.Ident, v *Var) {
	c.info.Defs[ident] = v
	if scope == nil || ident.Name == "_" {
		return
	}
	if alt := scope.Insert(v); alt != nil {
		c.errorf(ident.Pos(), "%s redeclared in this block\n\tother declaration of %s at %s", ident.Name, ident.Name, alt.Pos())
	}
}

var _ = gotoken.ADD
