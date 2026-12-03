package types

import (
	"go/constant"

	"github.com/xiaobaowan1988/fake-go/ast"
	"github.com/xiaobaowan1988/fake-go/token"
)

type stmtContext uint

const (
	breakOk stmtContext = 1 << iota
	continueOk
	fallthroughOk
	finalSwitchCase
	inTypeSwitch
)

// funcBody checks a function body whose parameters are declared in scope.
func (c *Checker) funcBody(sig *Signature, body *ast.BlockStmt, scope *Scope) {
	saved := c.env
	c.env = environment{scope: scope, sig: sig, labels: map[string]*labelInfo{}}
	c.collectLabels(body)

	c.stmtList(body.List, 0)

	if sig.results.Len() > 0 && !c.terminatingList(body.List) {
		c.errorf(body.Rbrace, "missing return")
	}
	for name, l := range c.env.labels {
		if !l.used && name != "_" {
			c.errorf(l.stmt.Pos(), "label %s defined and not used", name)
		}
	}
	c.env = saved
}

func (c *Checker) collectLabels(body *ast.BlockStmt) {
	ast.Inspect(body, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.FuncLit:
			return false // labels are per function
		case *ast.LabeledStmt:
			name := n.Label.Name
			if name == "_" {
				return true
			}
			if prev := c.env.labels[name]; prev != nil {
				c.errorf(n.Label.Pos(), "label %s already defined at %s", name, prev.stmt.Label.Pos())
			} else {
				c.env.labels[name] = &labelInfo{stmt: n}
			}
		}
		return true
	})
}

func (c *Checker) openScope()  { c.env.scope = NewScope(c.env.scope) }
func (c *Checker) closeScope() { c.env.scope = c.env.scope.parent }

func (c *Checker) declare(scope *Scope, ident *ast.Ident, obj Object) {
	c.info.Defs[ident] = obj
	if ident.Name == "_" {
		return
	}
	if alt := scope.Insert(obj); alt != nil {
		c.errorf(ident.Pos(), "%s redeclared in this block\n\tother declaration of %s at %s", ident.Name, ident.Name, alt.Pos())
	}
}

func (c *Checker) newLocalVar(ident *ast.Ident, typ Type) *Var {
	v := &Var{object: c.newObject(ident)}
	v.typ = typ
	if ident.Name != "_" {
		c.localVars = append(c.localVars, v)
	}
	return v
}

func (c *Checker) stmtList(list []ast.Stmt, ctx stmtContext) {
	ok := ctx&fallthroughOk != 0
	inner := ctx &^ fallthroughOk
	last := len(list) - 1
	for last >= 0 {
		if _, empty := list[last].(*ast.EmptyStmt); !empty {
			break
		}
		last--
	}
	for i, s := range list {
		sc := inner
		if ok && i == last {
			sc |= fallthroughOk
		}
		c.stmt(s, sc)
	}
}

func (c *Checker) stmt(s ast.Stmt, ctx stmtContext) {
	inner := ctx &^ (fallthroughOk | finalSwitchCase | inTypeSwitch)

	switch s := s.(type) {
	case *ast.BadStmt, *ast.EmptyStmt:

	case *ast.DeclStmt:
		c.declStmt(s.Decl)

	case *ast.LabeledStmt:
		c.labeledStmt(s, ctx)

	case *ast.ExprStmt:
		c.exprStmt(s)

	case *ast.SendStmt:
		var ch, val operand
		c.expr(&ch, s.Chan)
		c.expr(&val, s.Value)
		if ch.mode == invalidMode || val.mode == invalidMode {
			return
		}
		u, ok := under(ch.typ).(*Chan)
		if !ok {
			c.errorf(s.Arrow, "invalid operation: cannot send to non-channel %s", &ch)
			return
		}
		if u.dir == RecvOnly {
			c.errorf(s.Arrow, "invalid operation: cannot send to receive-only channel %s", &ch)
			return
		}
		c.assignment(&val, u.elem, "send")

	case *ast.IncDecStmt:
		var x operand
		c.expr(&x, s.X)
		if x.mode == invalidMode {
			return
		}
		if !isNumeric(x.typ) {
			c.errorf(s.X.Pos(), "invalid operation: %s%s (non-numeric type %s)", ast.ExprString(s.X), s.Tok, x.typ)
			return
		}
		if x.mode != variable && x.mode != mapindex {
			c.errorf(s.X.Pos(), "cannot assign to %s (neither addressable nor a map index expression)", &x)
		}

	case *ast.AssignStmt:
		c.assignStmt(s)

	case *ast.GoStmt:
		c.suspendedCall("go", s.Call)

	case *ast.DeferStmt:
		c.suspendedCall("defer", s.Call)

	case *ast.ReturnStmt:
		c.returnStmt(s)

	case *ast.BranchStmt:
		c.branchStmt(s, ctx)

	case *ast.BlockStmt:
		c.openScope()
		c.stmtList(s.List, inner)
		c.closeScope()

	case *ast.IfStmt:
		c.openScope()
		if s.Init != nil {
			c.stmt(s.Init, 0)
		}
		c.condition(s.Cond, "if statement")
		c.stmt(s.Body, inner)
		if s.Else != nil {
			c.stmt(s.Else, inner)
		}
		c.closeScope()

	case *ast.SwitchStmt:
		c.switchStmt(s, inner)

	case *ast.TypeSwitchStmt:
		c.typeSwitchStmt(s, inner)

	case *ast.SelectStmt:
		c.selectStmt(s, inner)

	case *ast.ForStmt:
		c.openScope()
		if s.Init != nil {
			c.stmt(s.Init, 0)
		}
		if s.Cond != nil {
			c.condition(s.Cond, "for statement")
		}
		if s.Post != nil {
			if as, ok := s.Post.(*ast.AssignStmt); ok && as.Tok == token.DEFINE {
				c.errorf(as.Pos(), "cannot declare in post statement of for loop")
			}
			c.stmt(s.Post, 0)
		}
		c.stmt(s.Body, inner|breakOk|continueOk)
		c.closeScope()

	case *ast.RangeStmt:
		c.rangeStmt(s, inner)

	case *ast.CaseClause, *ast.CommClause:
		c.errorf(s.Pos(), "unexpected case clause")
	}
}

// condition checks a boolean condition of an if or for statement.
func (c *Checker) condition(e ast.Expr, what string) {
	var x operand
	c.expr(&x, e)
	if x.mode == invalidMode {
		return
	}
	if !isBoolean(x.typ) {
		c.errorf(e.Pos(), "non-boolean condition in %s", what)
		return
	}
	if isUntyped(x.typ) {
		c.convertUntyped(&x, Typ[Bool])
	}
}

func (c *Checker) exprStmt(s *ast.ExprStmt) {
	var x operand
	c.rawExpr(&x, s.X)
	switch x.mode {
	case invalidMode, novalue:
		return
	case builtinMode:
		c.errorf(s.X.Pos(), "%s (built-in) must be called", ast.ExprString(s.X))
		return
	case typexpr:
		c.errorf(s.X.Pos(), "%s (type) is not an expression", ast.ExprString(s.X))
		return
	}
	switch e := unparen(s.X).(type) {
	case *ast.CallExpr:
		if tv, ok := c.info.Types[e.Fun]; ok && tv.IsType {
			c.errorf(s.X.Pos(), "%s is not used", &x)
			return
		}
		if id, ok := unparen(e.Fun).(*ast.Ident); ok {
			if b, ok := c.info.Uses[id].(*Builtin); ok {
				switch b.ID {
				case _Append, _Cap, _Len, _Make, _New:
					c.errorf(s.X.Pos(), "%s is not used", &x)
				}
			}
		}
		return
	case *ast.UnaryExpr:
		if e.Op == token.ARROW {
			return
		}
	}
	c.errorf(s.X.Pos(), "%s is not used", &x)
}

func (c *Checker) suspendedCall(keyword string, call *ast.CallExpr) {
	var x operand
	c.rawExpr(&x, call)
	switch x.mode {
	case invalidMode, novalue:
		return
	}
	if tv, ok := c.info.Types[call.Fun]; ok && tv.IsType {
		c.errorf(call.Pos(), "%s requires function call, not conversion", keyword)
		return
	}
	if id, ok := unparen(call.Fun).(*ast.Ident); ok {
		if b, ok := c.info.Uses[id].(*Builtin); ok {
			switch b.ID {
			case _Append, _Cap, _Len, _Make, _New:
				c.errorf(call.Pos(), "%s discards result of %s", keyword, ast.ExprString(call))
			}
		}
	}
}

func assignOp(t token.Type) token.Type {
	switch t {
	case token.ADD_ASSIGN:
		return token.ADD
	case token.SUB_ASSIGN:
		return token.SUB
	case token.MUL_ASSIGN:
		return token.MUL
	case token.QUO_ASSIGN:
		return token.QUO
	case token.REM_ASSIGN:
		return token.REM
	case token.AND_ASSIGN:
		return token.AND
	case token.OR_ASSIGN:
		return token.OR
	case token.XOR_ASSIGN:
		return token.XOR
	case token.SHL_ASSIGN:
		return token.SHL
	case token.SHR_ASSIGN:
		return token.SHR
	case token.AND_NOT_ASSIGN:
		return token.AND_NOT
	}
	return token.ILLEGAL
}

func (c *Checker) assignStmt(s *ast.AssignStmt) {
	switch s.Tok {
	case token.DEFINE:
		c.shortVarDecl(s)
	case token.ASSIGN:
		c.assignVars(s.Lhs, s.Rhs)
	default:
		if len(s.Lhs) != 1 || len(s.Rhs) != 1 {
			return // reported by the parser
		}
		var x operand
		c.binary(&x, nil, s.Lhs[0], s.Rhs[0], assignOp(s.Tok))
		if x.mode == invalidMode {
			return
		}
		c.assignVar(s.Lhs[0], &x)
	}
}

func (c *Checker) shortVarDecl(s *ast.AssignStmt) {
	scope := c.env.scope
	lhsVars := make([]*Var, len(s.Lhs))
	var newVars []*Var
	var newIdents []*ast.Ident
	seen := map[string]bool{}
	hasErr := false

	for i, e := range s.Lhs {
		ident, ok := e.(*ast.Ident)
		if !ok {
			c.errorf(e.Pos(), "non-name %s on left side of :=", ast.ExprString(e))
			hasErr = true
			lhsVars[i] = &Var{object: object{pos: e.Pos(), pkg: c.pkg, typ: Typ[Invalid]}, used: true}
			continue
		}
		name := ident.Name
		if name != "_" {
			if seen[name] {
				c.errorf(ident.Pos(), "%s repeated on left side of :=", name)
				hasErr = true
				lhsVars[i] = &Var{object: c.newObject(ident), used: true}
				lhsVars[i].typ = Typ[Invalid]
				continue
			}
			seen[name] = true
		}
		if alt := scope.Lookup(name); alt != nil && name != "_" {
			if v, ok := alt.(*Var); ok {
				c.info.Uses[ident] = v
				lhsVars[i] = v
			} else {
				c.errorf(ident.Pos(), "cannot assign to %s", name)
				hasErr = true
				lhsVars[i] = &Var{object: c.newObject(ident), used: true}
				lhsVars[i].typ = Typ[Invalid]
			}
			continue
		}
		v := c.newLocalVar(ident, nil)
		lhsVars[i] = v
		if name != "_" {
			newVars = append(newVars, v)
			newIdents = append(newIdents, ident)
		} else {
			c.info.Defs[ident] = v
		}
	}

	c.initVars(lhsVars, s.Rhs, "assignment")

	if len(newVars) == 0 && !hasErr {
		c.errorf(s.TokPos, "no new variables on left side of :=")
	}
	for i, v := range newVars {
		c.declare(scope, newIdents[i], v)
	}
}

func (c *Checker) returnStmt(s *ast.ReturnStmt) {
	sig := c.env.sig
	if sig == nil {
		return
	}
	res := sig.results
	if len(s.Results) == 0 {
		if res.Len() > 0 && res.vars[0].name == "" {
			c.errorf(s.Pos(), "not enough return values: have 0, want %d", res.Len())
		}
		return
	}
	if res.Len() == 0 {
		for _, e := range s.Results {
			var x operand
			c.rawExpr(&x, e)
		}
		c.errorf(s.Results[0].Pos(), "too many return values: have %d, want 0", len(s.Results))
		return
	}
	c.initVars(res.vars, s.Results, "return statement")
}

func (c *Checker) branchStmt(s *ast.BranchStmt, ctx stmtContext) {
	switch s.Tok {
	case token.BREAK, token.CONTINUE:
		if s.Label != nil {
			name := s.Label.Name
			l := c.env.labels[name]
			if l == nil {
				c.errorf(s.Label.Pos(), "label %s not defined", name)
				return
			}
			l.used = true
			for i := len(c.env.enclosing) - 1; i >= 0; i-- {
				e := c.env.enclosing[i]
				if e.name != name {
					continue
				}
				if s.Tok == token.CONTINUE && !e.isLoop {
					c.errorf(s.Label.Pos(), "invalid continue label %s", name)
				}
				return
			}
			c.errorf(s.Label.Pos(), "invalid %s label %s", s.Tok, name)
			return
		}
		if s.Tok == token.BREAK && ctx&breakOk == 0 {
			c.errorf(s.Pos(), "break is not in a loop, switch, or select")
		}
		if s.Tok == token.CONTINUE && ctx&continueOk == 0 {
			c.errorf(s.Pos(), "continue is not in a loop")
		}
	case token.FALLTHROUGH:
		if ctx&fallthroughOk == 0 {
			switch {
			case ctx&finalSwitchCase != 0:
				c.errorf(s.Pos(), "cannot fallthrough final case in switch")
			case ctx&inTypeSwitch != 0:
				c.errorf(s.Pos(), "cannot fallthrough in type switch")
			default:
				c.errorf(s.Pos(), "fallthrough statement out of place")
			}
		}
	case token.GOTO:
		if s.Label == nil {
			return
		}
		if l := c.env.labels[s.Label.Name]; l != nil {
			l.used = true
		} else {
			c.errorf(s.Label.Pos(), "label %s not defined", s.Label.Name)
		}
	}
}

func (c *Checker) labeledStmt(s *ast.LabeledStmt, ctx stmtContext) {
	push := false
	isLoop := false
	switch s.Stmt.(type) {
	case *ast.ForStmt, *ast.RangeStmt:
		push, isLoop = true, true
	case *ast.SwitchStmt, *ast.TypeSwitchStmt, *ast.SelectStmt:
		push = true
	}
	if push {
		c.env.enclosing = append(c.env.enclosing, labelCtx{s.Label.Name, isLoop})
	}
	c.stmt(s.Stmt, ctx)
	if push {
		c.env.enclosing = c.env.enclosing[:len(c.env.enclosing)-1]
	}
}

// ---------------------------------------------------------------------------
// Local declarations

func (c *Checker) declStmt(d *ast.GenDecl) {
	scope := c.env.scope
	switch d.Tok {
	case token.CONST:
		var last *ast.ValueSpec
		for _, sp := range d.Specs {
			spec := sp.(*ast.ValueSpec)
			typExpr, values := spec.Type, spec.Values
			if typExpr == nil && len(values) == 0 && last != nil {
				typExpr, values = last.Type, last.Values
			} else {
				last = spec
			}
			objs := make([]*Const, len(spec.Names))
			for i, name := range spec.Names {
				obj := &Const{object: c.newObject(name)}
				objs[i] = obj

				savedIota := c.env.iota
				c.env.iota = constant.MakeInt64(int64(spec.Iota))
				var typ Type
				if typExpr != nil {
					typ = c.typ(typExpr)
					if isValid(typ) && !isConstType(typ) {
						c.errorf(typExpr.Pos(), "invalid constant type %s", typ)
						typ = Typ[Invalid]
					}
				}
				var x operand
				if i < len(values) {
					c.expr(&x, values[i])
				}
				c.initConst(obj, &x, typ)
				c.env.iota = savedIota
			}
			c.constArity(spec, values)
			for i, name := range spec.Names {
				c.declare(scope, name, objs[i])
			}
		}

	case token.VAR:
		for _, sp := range d.Specs {
			spec := sp.(*ast.ValueSpec)
			var typ Type
			if spec.Type != nil {
				typ = c.typ(spec.Type)
			}
			vars := make([]*Var, len(spec.Names))
			for i, name := range spec.Names {
				vars[i] = c.newLocalVar(name, typ)
			}
			switch {
			case len(spec.Values) > 0:
				c.initVars(vars, spec.Values, "variable declaration")
			case typ == nil:
				c.errorf(spec.Names[0].Pos(), "missing type or init expr")
				for _, v := range vars {
					v.typ = Typ[Invalid]
				}
			}
			for i, name := range spec.Names {
				c.declare(scope, name, vars[i])
			}
		}

	case token.TYPE:
		for _, sp := range d.Specs {
			spec := sp.(*ast.TypeSpec)
			obj := &TypeName{object: c.newObject(spec.Name)}
			if spec.TParams != nil {
				c.errorf(spec.Name.Pos(), "generic type cannot be declared inside a function")
			}
			c.declare(scope, spec.Name, obj) // visible inside its own definition
			if spec.Assign {
				obj.typ = c.typ(spec.Type)
				continue
			}
			named := &Named{obj: obj}
			obj.typ = named
			c.named = append(c.named, named)
			rhs := c.typ(spec.Type)
			if !isValid(rhs) {
				rhs = Typ[Invalid]
			}
			named.underlying = rhs
		}
	}
}

// ---------------------------------------------------------------------------
// switch, type switch, select, range

func (c *Checker) switchStmt(s *ast.SwitchStmt, ctx stmtContext) {
	c.openScope()
	defer c.closeScope()
	if s.Init != nil {
		c.stmt(s.Init, 0)
	}

	var tag operand
	if s.Tag != nil {
		c.expr(&tag, s.Tag)
		c.assignment(&tag, nil, "switch expression")
		if tag.mode != invalidMode && !comparable(tag.typ) && !hasNil(tag.typ) {
			c.errorf(s.Tag.Pos(), "cannot switch on %s", &tag)
			tag.mode = invalidMode
		}
	} else {
		tag = operand{mode: constantMode, typ: Typ[Bool], val: constant.MakeBool(true),
			expr: &ast.Ident{NamePos: s.Switch, Name: "true"}}
	}

	seen := map[string]token.Pos{}
	hasDefault := false
	clauses := s.Body.List
	for i, cl := range clauses {
		cc := cl.(*ast.CaseClause)
		if cc.List == nil {
			if hasDefault {
				c.errorf(cc.Pos(), "multiple defaults in switch")
			}
			hasDefault = true
		}
		for _, e := range cc.List {
			c.caseValue(tag, e, seen)
		}
		c.openScope()
		sc := ctx | breakOk
		if i+1 < len(clauses) {
			sc |= fallthroughOk
		} else {
			sc |= finalSwitchCase
		}
		c.stmtList(cc.Body, sc)
		c.closeScope()
	}
}

func (c *Checker) caseValue(tag operand, e ast.Expr, seen map[string]token.Pos) {
	var v operand
	c.expr(&v, e)
	if v.mode == invalidMode || tag.mode == invalidMode {
		return
	}
	vnil, tnil := v.isNil(), tag.isNil()
	if !c.matchTypes(&tag, &v) {
		c.errorf(e.Pos(), "invalid case %s in switch on %s (mismatched types %s and %s)", ast.ExprString(e), ast.ExprString(tag.expr), v.typ, tag.typ)
		return
	}
	c.comparison(&tag, &v, token.EQL, e, tnil, vnil)
	if v.mode == invalidMode || tag.mode == invalidMode {
		return
	}
	// Duplicate constant cases.
	var cv operand
	if info, ok := c.info.Types[e]; ok && info.Value != nil {
		cv = operand{mode: constantMode, typ: info.Type, val: info.Value}
	}
	if cv.mode == constantMode && !isInterface(tag.typ) {
		key := cv.typ.String() + ":" + cv.val.ExactString()
		if prev, dup := seen[key]; dup {
			c.errorf(e.Pos(), "duplicate case %s in expression switch\n\tprevious case at %s", ast.ExprString(e), prev)
		} else {
			seen[key] = e.Pos()
		}
	}
}

func (c *Checker) typeSwitchStmt(s *ast.TypeSwitchStmt, ctx stmtContext) {
	c.openScope()
	defer c.closeScope()
	if s.Init != nil {
		c.stmt(s.Init, 0)
	}

	var lhs *ast.Ident
	var guard *ast.TypeAssertExpr
	switch g := s.Assign.(type) {
	case *ast.ExprStmt:
		guard, _ = unparen(g.X).(*ast.TypeAssertExpr)
	case *ast.AssignStmt:
		lhs, _ = g.Lhs[0].(*ast.Ident)
		guard, _ = unparen(g.Rhs[0]).(*ast.TypeAssertExpr)
	}
	if guard == nil {
		return
	}
	if lhs != nil && lhs.Name == "_" {
		c.errorf(lhs.Pos(), "no new variable on left side of :=")
		lhs = nil
	}

	var x operand
	c.expr(&x, guard.X)
	var iface *Interface
	if x.mode != invalidMode {
		var ok bool
		iface, ok = under(x.typ).(*Interface)
		if !ok {
			c.errorf(guard.X.Pos(), "%s is not an interface", &x)
			x.mode = invalidMode
		}
	}

	var lhsVars []*Var
	hasDefault := false
	for _, cl := range s.Body.List {
		cc := cl.(*ast.CaseClause)
		if cc.List == nil {
			if hasDefault {
				c.errorf(cc.Pos(), "multiple defaults in switch")
			}
			hasDefault = true
		}
		var single Type
		for _, e := range cc.List {
			var T Type
			if id, ok := unparen(e).(*ast.Ident); ok && id.Name == "nil" {
				if _, obj := c.env.scope.LookupParent("nil"); obj == Object(universeNil) {
					c.info.Uses[id] = universeNil
					c.info.Types[e] = TypeAndValue{Type: Typ[UntypedNil]}
					T = Typ[UntypedNil]
				}
			}
			if T == nil {
				T = c.typ(e)
				if isValid(T) && x.mode != invalidMode {
					c.checkAssertable(e.Pos(), &x, T, iface, "impossible type switch case")
				}
			}
			single = T
		}

		c.openScope()
		if lhs != nil {
			vt := x.typ
			if len(cc.List) == 1 && single != nil && single != Type(Typ[UntypedNil]) && isValid(single) {
				vt = single
			}
			if x.mode == invalidMode || vt == nil {
				vt = Typ[Invalid]
			}
			v := &Var{object: c.newObject(lhs)}
			v.typ = vt
			c.env.scope.Insert(v)
			c.info.Implicits[cc] = v
			lhsVars = append(lhsVars, v)
		}
		c.stmtList(cc.Body, ctx|breakOk|inTypeSwitch)
		c.closeScope()
	}

	if lhs != nil {
		used := false
		for _, v := range lhsVars {
			used = used || v.used
		}
		if !used {
			c.errorf(lhs.Pos(), "declared and not used: %s", lhs.Name)
		}
	}
}

func (c *Checker) selectStmt(s *ast.SelectStmt, ctx stmtContext) {
	hasDefault := false
	for _, cl := range s.Body.List {
		cc := cl.(*ast.CommClause)
		valid := false
		var rhs ast.Expr
		switch comm := cc.Comm.(type) {
		case nil:
			if hasDefault {
				c.errorf(cc.Pos(), "multiple defaults in select")
			}
			hasDefault = true
			valid = true
		case *ast.SendStmt:
			valid = true
		case *ast.AssignStmt:
			if len(comm.Rhs) == 1 {
				rhs = comm.Rhs[0]
			}
		case *ast.ExprStmt:
			rhs = comm.X
		}
		if rhs != nil {
			if u, ok := unparen(rhs).(*ast.UnaryExpr); ok && u.Op == token.ARROW {
				valid = true
			}
		}
		if !valid {
			c.errorf(cc.Pos(), "select case must be receive, send or assign recv")
			continue
		}
		c.openScope()
		if cc.Comm != nil {
			c.stmt(cc.Comm, 0)
		}
		c.stmtList(cc.Body, ctx|breakOk)
		c.closeScope()
	}
}

func (c *Checker) rangeStmt(s *ast.RangeStmt, ctx stmtContext) {
	c.openScope()
	defer c.closeScope()

	var x operand
	c.expr(&x, s.X)

	var keyT, valT Type
	reported := false
	if x.mode != invalidMode {
		switch u := under(x.typ).(type) {
		case *Basic:
			switch {
			case isString(u):
				keyT, valT = Typ[Int], Typ[Int32]
				if isUntyped(x.typ) {
					c.convertUntyped(&x, Typ[String])
				}
			case isInteger(u):
				if isUntyped(x.typ) {
					c.convertUntyped(&x, Typ[Int])
				}
				keyT = x.typ
			}
		case *Array:
			keyT, valT = Typ[Int], u.elem
		case *Pointer:
			if a, ok := under(u.elem).(*Array); ok {
				keyT, valT = Typ[Int], a.elem
			}
		case *Slice:
			keyT, valT = Typ[Int], u.elem
		case *Map:
			keyT, valT = u.key, u.elem
		case *Chan:
			if u.dir == SendOnly {
				c.errorf(s.X.Pos(), "cannot range over %s: receive from send-only channel", &x)
				reported = true
			} else {
				keyT = u.elem
			}
		}
		if keyT == nil && !reported {
			c.errorf(s.X.Pos(), "cannot range over %s", &x)
		}
	}

	lhs := [2]ast.Expr{s.Key, s.Value}
	rhs := [2]Type{keyT, valT}
	valid := x.mode != invalidMode && keyT != nil

	switch s.Tok {
	case token.DEFINE:
		var vars []*Var
		var idents []*ast.Ident
		for i, e := range lhs {
			if e == nil {
				continue
			}
			ident, ok := e.(*ast.Ident)
			if !ok {
				c.errorf(e.Pos(), "cannot declare non-name %s in range", ast.ExprString(e))
				continue
			}
			t := rhs[i]
			if t == nil {
				t = Typ[Invalid]
				if valid && i == 1 {
					c.errorf(e.Pos(), "range over %s permits only one iteration variable", &x)
				}
			}
			v := c.newLocalVar(ident, t)
			vars = append(vars, v)
			idents = append(idents, ident)
		}
		for i, v := range vars {
			c.declare(c.env.scope, idents[i], v)
		}
	case token.ASSIGN:
		for i, e := range lhs {
			if e == nil {
				continue
			}
			if rhs[i] == nil {
				if valid && i == 1 {
					c.errorf(e.Pos(), "range over %s permits only one iteration variable", &x)
				}
				c.lhsVar(e)
				continue
			}
			v := operand{mode: value, typ: rhs[i], expr: e}
			c.assignVar(e, &v)
		}
	}

	c.stmt(s.Body, ctx|breakOk|continueOk)
}

func isChan(t Type) bool {
	_, ok := under(t).(*Chan)
	return ok
}

// ---------------------------------------------------------------------------
// Terminating statements

func (c *Checker) terminatingList(list []ast.Stmt) bool {
	i := len(list) - 1
	for i >= 0 {
		if _, empty := list[i].(*ast.EmptyStmt); !empty {
			break
		}
		i--
	}
	return i >= 0 && c.terminating(list[i], "")
}

func (c *Checker) terminating(s ast.Stmt, label string) bool {
	switch s := s.(type) {
	case *ast.ReturnStmt:
		return true
	case *ast.BranchStmt:
		return s.Tok == token.GOTO || s.Tok == token.FALLTHROUGH
	case *ast.ExprStmt:
		if call, ok := unparen(s.X).(*ast.CallExpr); ok {
			if id, ok := unparen(call.Fun).(*ast.Ident); ok {
				if b, ok := c.info.Uses[id].(*Builtin); ok && b.ID == _Panic {
					return true
				}
			}
		}
	case *ast.BlockStmt:
		return c.terminatingList(s.List)
	case *ast.IfStmt:
		return s.Else != nil && c.terminating(s.Body, "") && c.terminating(s.Else, "")
	case *ast.SwitchStmt:
		return c.terminatingSwitch(s.Body, label)
	case *ast.TypeSwitchStmt:
		return c.terminatingSwitch(s.Body, label)
	case *ast.SelectStmt:
		for _, cl := range s.Body.List {
			cc := cl.(*ast.CommClause)
			if !c.terminatingList(cc.Body) || hasBreakList(cc.Body, label, true) {
				return false
			}
		}
		return true
	case *ast.ForStmt:
		return s.Cond == nil && !hasBreak(s.Body, label, true)
	case *ast.LabeledStmt:
		return c.terminating(s.Stmt, s.Label.Name)
	}
	return false
}

func (c *Checker) terminatingSwitch(body *ast.BlockStmt, label string) bool {
	hasDefault := false
	for _, cl := range body.List {
		cc := cl.(*ast.CaseClause)
		if cc.List == nil {
			hasDefault = true
		}
		if !c.terminatingList(cc.Body) || hasBreakList(cc.Body, label, true) {
			return false
		}
	}
	return hasDefault
}

// hasBreak reports whether s contains a break that refers to the enclosing
// statement: a labeled break with the given label, or (if implicit) an
// unlabeled break not nested in another breakable statement.
func hasBreak(s ast.Stmt, label string, implicit bool) bool {
	switch s := s.(type) {
	case *ast.BranchStmt:
		if s.Tok == token.BREAK {
			if s.Label == nil {
				return implicit
			}
			return s.Label.Name == label
		}
	case *ast.BlockStmt:
		return hasBreakList(s.List, label, implicit)
	case *ast.IfStmt:
		return hasBreak(s.Body, label, implicit) || s.Else != nil && hasBreak(s.Else, label, implicit)
	case *ast.CaseClause:
		return hasBreakList(s.Body, label, implicit)
	case *ast.CommClause:
		return hasBreakList(s.Body, label, implicit)
	case *ast.SwitchStmt:
		return label != "" && hasBreak(s.Body, label, false)
	case *ast.TypeSwitchStmt:
		return label != "" && hasBreak(s.Body, label, false)
	case *ast.SelectStmt:
		return label != "" && hasBreak(s.Body, label, false)
	case *ast.ForStmt:
		return label != "" && hasBreak(s.Body, label, false)
	case *ast.RangeStmt:
		return label != "" && hasBreak(s.Body, label, false)
	case *ast.LabeledStmt:
		return hasBreak(s.Stmt, label, implicit)
	}
	return false
}

func hasBreakList(list []ast.Stmt, label string, implicit bool) bool {
	for _, s := range list {
		if hasBreak(s, label, implicit) {
			return true
		}
	}
	return false
}
