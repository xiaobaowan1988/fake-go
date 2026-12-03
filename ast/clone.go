package ast

// Clone functions make deep copies of syntax trees. Every node (and every
// Ident in particular) of the copy is fresh, so the type checker can record
// separate information for each instantiation of a generic declaration.
//
// The code is written out by hand rather than with reflection so that it also
// runs under the fake-go interpreter itself.

// CloneExpr returns a deep copy of x (nil stays nil).
func CloneExpr(x Expr) Expr {
	switch n := x.(type) {
	case nil:
		return nil
	case *BadExpr:
		c := *n
		return &c
	case *Ident:
		return CloneIdent(n)
	case *BasicLit:
		c := *n
		return &c
	case *Ellipsis:
		return &Ellipsis{Ellipsis: n.Ellipsis, Elt: CloneExpr(n.Elt)}
	case *FuncLit:
		return &FuncLit{Type: CloneFuncType(n.Type), Body: CloneBlock(n.Body)}
	case *CompositeLit:
		return &CompositeLit{Type: CloneExpr(n.Type), Lbrace: n.Lbrace, Elts: CloneExprs(n.Elts), Rbrace: n.Rbrace}
	case *ParenExpr:
		return &ParenExpr{Lparen: n.Lparen, X: CloneExpr(n.X), Rparen: n.Rparen}
	case *SelectorExpr:
		return &SelectorExpr{X: CloneExpr(n.X), Sel: CloneIdent(n.Sel)}
	case *IndexExpr:
		return &IndexExpr{X: CloneExpr(n.X), Lbrack: n.Lbrack, Index: CloneExpr(n.Index), Rbrack: n.Rbrack}
	case *IndexListExpr:
		return &IndexListExpr{X: CloneExpr(n.X), Lbrack: n.Lbrack, Indices: CloneExprs(n.Indices), Rbrack: n.Rbrack}
	case *SliceExpr:
		return &SliceExpr{X: CloneExpr(n.X), Lbrack: n.Lbrack, Low: CloneExpr(n.Low), High: CloneExpr(n.High),
			Max: CloneExpr(n.Max), Slice3: n.Slice3, Rbrack: n.Rbrack}
	case *TypeAssertExpr:
		return &TypeAssertExpr{X: CloneExpr(n.X), Lparen: n.Lparen, Type: CloneExpr(n.Type)}
	case *CallExpr:
		return &CallExpr{Fun: CloneExpr(n.Fun), Lparen: n.Lparen, Args: CloneExprs(n.Args),
			Ellipsis: n.Ellipsis, Rparen: n.Rparen}
	case *StarExpr:
		return &StarExpr{Star: n.Star, X: CloneExpr(n.X)}
	case *UnaryExpr:
		return &UnaryExpr{OpPos: n.OpPos, Op: n.Op, X: CloneExpr(n.X)}
	case *BinaryExpr:
		return &BinaryExpr{X: CloneExpr(n.X), OpPos: n.OpPos, Op: n.Op, Y: CloneExpr(n.Y)}
	case *KeyValueExpr:
		return &KeyValueExpr{Key: CloneExpr(n.Key), Colon: n.Colon, Value: CloneExpr(n.Value)}
	case *ArrayType:
		return &ArrayType{Lbrack: n.Lbrack, Len: CloneExpr(n.Len), Elt: CloneExpr(n.Elt)}
	case *StructType:
		return &StructType{Struct: n.Struct, Fields: CloneFieldList(n.Fields)}
	case *FuncType:
		return CloneFuncType(n)
	case *InterfaceType:
		return &InterfaceType{Interface: n.Interface, Methods: CloneFieldList(n.Methods)}
	case *MapType:
		return &MapType{Map: n.Map, Key: CloneExpr(n.Key), Value: CloneExpr(n.Value)}
	case *ChanType:
		return &ChanType{Begin: n.Begin, Dir: n.Dir, Value: CloneExpr(n.Value)}
	}
	panic("ast.CloneExpr: unknown expression node")
}

func CloneExprs(list []Expr) []Expr {
	if list == nil {
		return nil
	}
	out := make([]Expr, len(list))
	for i, x := range list {
		out[i] = CloneExpr(x)
	}
	return out
}

func CloneIdent(id *Ident) *Ident {
	if id == nil {
		return nil
	}
	c := *id
	return &c
}

func cloneIdents(list []*Ident) []*Ident {
	if list == nil {
		return nil
	}
	out := make([]*Ident, len(list))
	for i, id := range list {
		out[i] = CloneIdent(id)
	}
	return out
}

func CloneFieldList(fl *FieldList) *FieldList {
	if fl == nil {
		return nil
	}
	c := &FieldList{Opening: fl.Opening, Closing: fl.Closing}
	if fl.List != nil {
		c.List = make([]*Field, len(fl.List))
		for i, f := range fl.List {
			nf := &Field{Names: cloneIdents(f.Names), Type: CloneExpr(f.Type)}
			if f.Tag != nil {
				t := *f.Tag
				nf.Tag = &t
			}
			c.List[i] = nf
		}
	}
	return c
}

func CloneFuncType(t *FuncType) *FuncType {
	if t == nil {
		return nil
	}
	return &FuncType{Func: t.Func, Params: CloneFieldList(t.Params), Results: CloneFieldList(t.Results)}
}

func CloneBlock(b *BlockStmt) *BlockStmt {
	if b == nil {
		return nil
	}
	return &BlockStmt{Lbrace: b.Lbrace, List: CloneStmts(b.List), Rbrace: b.Rbrace}
}

func CloneStmts(list []Stmt) []Stmt {
	if list == nil {
		return nil
	}
	out := make([]Stmt, len(list))
	for i, s := range list {
		out[i] = CloneStmt(s)
	}
	return out
}

func cloneCall(c *CallExpr) *CallExpr {
	if c == nil {
		return nil
	}
	return CloneExpr(c).(*CallExpr)
}

// CloneStmt returns a deep copy of s (nil stays nil).
func CloneStmt(s Stmt) Stmt {
	switch n := s.(type) {
	case nil:
		return nil
	case *BadStmt:
		c := *n
		return &c
	case *DeclStmt:
		return &DeclStmt{Decl: CloneGenDecl(n.Decl)}
	case *EmptyStmt:
		c := *n
		return &c
	case *LabeledStmt:
		return &LabeledStmt{Label: CloneIdent(n.Label), Colon: n.Colon, Stmt: CloneStmt(n.Stmt)}
	case *ExprStmt:
		return &ExprStmt{X: CloneExpr(n.X)}
	case *SendStmt:
		return &SendStmt{Chan: CloneExpr(n.Chan), Arrow: n.Arrow, Value: CloneExpr(n.Value)}
	case *IncDecStmt:
		return &IncDecStmt{X: CloneExpr(n.X), TokPos: n.TokPos, Tok: n.Tok}
	case *AssignStmt:
		return &AssignStmt{Lhs: CloneExprs(n.Lhs), TokPos: n.TokPos, Tok: n.Tok, Rhs: CloneExprs(n.Rhs)}
	case *GoStmt:
		return &GoStmt{Go: n.Go, Call: cloneCall(n.Call)}
	case *DeferStmt:
		return &DeferStmt{Defer: n.Defer, Call: cloneCall(n.Call)}
	case *ReturnStmt:
		return &ReturnStmt{Return: n.Return, Results: CloneExprs(n.Results)}
	case *BranchStmt:
		return &BranchStmt{TokPos: n.TokPos, Tok: n.Tok, Label: CloneIdent(n.Label)}
	case *BlockStmt:
		return CloneBlock(n)
	case *IfStmt:
		return &IfStmt{If: n.If, Init: CloneStmt(n.Init), Cond: CloneExpr(n.Cond),
			Body: CloneBlock(n.Body), Else: CloneStmt(n.Else)}
	case *CaseClause:
		return &CaseClause{Case: n.Case, List: CloneExprs(n.List), Colon: n.Colon, Body: CloneStmts(n.Body)}
	case *SwitchStmt:
		return &SwitchStmt{Switch: n.Switch, Init: CloneStmt(n.Init), Tag: CloneExpr(n.Tag), Body: CloneBlock(n.Body)}
	case *TypeSwitchStmt:
		return &TypeSwitchStmt{Switch: n.Switch, Init: CloneStmt(n.Init), Assign: CloneStmt(n.Assign), Body: CloneBlock(n.Body)}
	case *CommClause:
		return &CommClause{Case: n.Case, Comm: CloneStmt(n.Comm), Colon: n.Colon, Body: CloneStmts(n.Body)}
	case *SelectStmt:
		return &SelectStmt{Select: n.Select, Body: CloneBlock(n.Body)}
	case *ForStmt:
		return &ForStmt{For: n.For, Init: CloneStmt(n.Init), Cond: CloneExpr(n.Cond),
			Post: CloneStmt(n.Post), Body: CloneBlock(n.Body)}
	case *RangeStmt:
		return &RangeStmt{For: n.For, Key: CloneExpr(n.Key), Value: CloneExpr(n.Value),
			Tok: n.Tok, X: CloneExpr(n.X), Body: CloneBlock(n.Body)}
	}
	panic("ast.CloneStmt: unknown statement node")
}

func CloneGenDecl(d *GenDecl) *GenDecl {
	if d == nil {
		return nil
	}
	c := &GenDecl{TokPos: d.TokPos, Tok: d.Tok, Lparen: d.Lparen, Rparen: d.Rparen}
	if d.Specs != nil {
		c.Specs = make([]Spec, len(d.Specs))
		for i, sp := range d.Specs {
			c.Specs[i] = CloneSpec(sp)
		}
	}
	return c
}

func CloneSpec(s Spec) Spec {
	switch n := s.(type) {
	case *ImportSpec:
		c := &ImportSpec{Name: CloneIdent(n.Name)}
		if n.Path != nil {
			p := *n.Path
			c.Path = &p
		}
		return c
	case *ValueSpec:
		return &ValueSpec{Names: cloneIdents(n.Names), Type: CloneExpr(n.Type), Values: CloneExprs(n.Values), Iota: n.Iota}
	case *TypeSpec:
		return &TypeSpec{Name: CloneIdent(n.Name), TParams: CloneFieldList(n.TParams), Assign: n.Assign, Type: CloneExpr(n.Type)}
	}
	panic("ast.CloneSpec: unknown spec node")
}

// CloneFuncDecl returns a deep copy of d.
func CloneFuncDecl(d *FuncDecl) *FuncDecl {
	if d == nil {
		return nil
	}
	return &FuncDecl{Recv: CloneFieldList(d.Recv), Name: CloneIdent(d.Name), TParams: CloneFieldList(d.TParams),
		Type: CloneFuncType(d.Type), Body: CloneBlock(d.Body)}
}
