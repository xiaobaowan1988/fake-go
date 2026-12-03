// Package ast defines the syntax tree produced by the parser.
//
// The design follows go/ast: types and expressions share the Expr interface,
// because Go's grammar lets them appear in the same places (conversions,
// make(T), composite literals). Every node records only its starting position.
package ast

import "github.com/xiaobaowan1988/fake-go/token"

// Node is implemented by every tree node.
type Node interface {
	Pos() token.Pos
}

type (
	// Expr is an expression or a type.
	Expr interface {
		Node
		exprNode()
	}
	// Stmt is a statement.
	Stmt interface {
		Node
		stmtNode()
	}
	// Decl is a top-level or statement-level declaration.
	Decl interface {
		Node
		declNode()
	}
	// Spec is one specification inside a GenDecl.
	Spec interface {
		Node
		specNode()
	}
)

// ---------------------------------------------------------------------------
// Fields

// Field is a parameter, result, struct field or interface method.
//
//	parameters:  a, b int      Names=[a b]  Type=int
//	unnamed:     int           Names=nil    Type=int
//	embedded:    pkg.T         Names=nil    Type=pkg.T
//	method:      Read(p []byte) (int, error)   Names=[Read]  Type=*FuncType
type Field struct {
	Names []*Ident
	Type  Expr
	Tag   *BasicLit // struct field tag, or nil
}

func (f *Field) Pos() token.Pos {
	if len(f.Names) > 0 {
		return f.Names[0].Pos()
	}
	if f.Type != nil {
		return f.Type.Pos()
	}
	return token.Pos{}
}

// FieldList is a parenthesized or braced list of fields. Opening and Closing
// are zero for an unparenthesized single result type.
type FieldList struct {
	Opening token.Pos
	List    []*Field
	Closing token.Pos
}

func (f *FieldList) Pos() token.Pos {
	if f.Opening.Line > 0 {
		return f.Opening
	}
	if len(f.List) > 0 {
		return f.List[0].Pos()
	}
	return token.Pos{}
}

// NumFields returns the number of parameters/fields (a, b int counts as 2).
func (f *FieldList) NumFields() int {
	if f == nil {
		return 0
	}
	n := 0
	for _, g := range f.List {
		if len(g.Names) == 0 {
			n++
		} else {
			n += len(g.Names)
		}
	}
	return n
}

// ---------------------------------------------------------------------------
// Expressions and types

// ChanDir is the direction of a channel type (a bit set).
type ChanDir int

const (
	SEND ChanDir = 1 << iota
	RECV
)

func (d ChanDir) String() string {
	switch d {
	case SEND:
		return "SEND"
	case RECV:
		return "RECV"
	case SEND | RECV:
		return "BOTH"
	}
	return "?"
}

type (
	// BadExpr stands in for an expression that failed to parse.
	BadExpr struct{ From token.Pos }

	Ident struct {
		NamePos token.Pos
		Name    string
	}

	// BasicLit is an INT, FLOAT, CHAR or STRING literal; Value is the raw text.
	BasicLit struct {
		ValuePos token.Pos
		Kind     token.Type
		Value    string
	}

	// Ellipsis is "...T" in a parameter list, or "..." in "[...]T".
	Ellipsis struct {
		Ellipsis token.Pos
		Elt      Expr // nil for [...]T
	}

	FuncLit struct {
		Type *FuncType
		Body *BlockStmt
	}

	// CompositeLit is T{...}; Type is nil for elided inner literals.
	CompositeLit struct {
		Type   Expr
		Lbrace token.Pos
		Elts   []Expr
		Rbrace token.Pos
	}

	ParenExpr struct {
		Lparen token.Pos
		X      Expr
		Rparen token.Pos
	}

	SelectorExpr struct {
		X   Expr
		Sel *Ident
	}

	IndexExpr struct {
		X      Expr
		Lbrack token.Pos
		Index  Expr
		Rbrack token.Pos
	}

	// IndexListExpr is an instantiation with several type arguments:
	// F[int, string] or Pair[K, V].
	IndexListExpr struct {
		X       Expr
		Lbrack  token.Pos
		Indices []Expr
		Rbrack  token.Pos
	}

	// SliceExpr is x[lo:hi] or x[lo:hi:max]; absent operands are nil.
	SliceExpr struct {
		X      Expr
		Lbrack token.Pos
		Low    Expr
		High   Expr
		Max    Expr
		Slice3 bool
		Rbrack token.Pos
	}

	// TypeAssertExpr is x.(T); Type is nil for x.(type) in a type switch.
	TypeAssertExpr struct {
		X      Expr
		Lparen token.Pos
		Type   Expr
	}

	CallExpr struct {
		Fun      Expr
		Lparen   token.Pos
		Args     []Expr
		Ellipsis bool // f(xs...)
		Rparen   token.Pos
	}

	// StarExpr is *x: a dereference, or a pointer type.
	StarExpr struct {
		Star token.Pos
		X    Expr
	}

	// UnaryExpr is +x -x !x ^x &x <-x.
	UnaryExpr struct {
		OpPos token.Pos
		Op    token.Type
		X     Expr
	}

	BinaryExpr struct {
		X     Expr
		OpPos token.Pos
		Op    token.Type
		Y     Expr
	}

	// KeyValueExpr is key: value inside a composite literal.
	KeyValueExpr struct {
		Key   Expr
		Colon token.Pos
		Value Expr
	}
)

// Type expressions.
type (
	// ArrayType is [N]T, or []T when Len is nil; Len is *Ellipsis for [...]T.
	ArrayType struct {
		Lbrack token.Pos
		Len    Expr
		Elt    Expr
	}

	StructType struct {
		Struct token.Pos
		Fields *FieldList
	}

	// FuncType is a function signature. For a func literal or declaration
	// Func is the position of the keyword; for an interface method it is the
	// position of the method name.
	FuncType struct {
		Func    token.Pos
		Params  *FieldList
		Results *FieldList // nil if none
	}

	InterfaceType struct {
		Interface token.Pos
		Methods   *FieldList // methods and embedded interfaces
	}

	MapType struct {
		Map   token.Pos
		Key   Expr
		Value Expr
	}

	ChanType struct {
		Begin token.Pos
		Dir   ChanDir
		Value Expr
	}
)

func (x *BadExpr) Pos() token.Pos  { return x.From }
func (x *Ident) Pos() token.Pos    { return x.NamePos }
func (x *BasicLit) Pos() token.Pos { return x.ValuePos }
func (x *Ellipsis) Pos() token.Pos { return x.Ellipsis }
func (x *FuncLit) Pos() token.Pos  { return x.Type.Pos() }
func (x *CompositeLit) Pos() token.Pos {
	if x.Type != nil {
		return x.Type.Pos()
	}
	return x.Lbrace
}
func (x *ParenExpr) Pos() token.Pos      { return x.Lparen }
func (x *SelectorExpr) Pos() token.Pos   { return x.X.Pos() }
func (x *IndexExpr) Pos() token.Pos      { return x.X.Pos() }
func (x *IndexListExpr) Pos() token.Pos  { return x.X.Pos() }
func (x *SliceExpr) Pos() token.Pos      { return x.X.Pos() }
func (x *TypeAssertExpr) Pos() token.Pos { return x.X.Pos() }
func (x *CallExpr) Pos() token.Pos       { return x.Fun.Pos() }
func (x *StarExpr) Pos() token.Pos       { return x.Star }
func (x *UnaryExpr) Pos() token.Pos      { return x.OpPos }
func (x *BinaryExpr) Pos() token.Pos     { return x.X.Pos() }
func (x *KeyValueExpr) Pos() token.Pos   { return x.Key.Pos() }
func (x *ArrayType) Pos() token.Pos      { return x.Lbrack }
func (x *StructType) Pos() token.Pos     { return x.Struct }
func (x *FuncType) Pos() token.Pos       { return x.Func }
func (x *InterfaceType) Pos() token.Pos  { return x.Interface }
func (x *MapType) Pos() token.Pos        { return x.Map }
func (x *ChanType) Pos() token.Pos       { return x.Begin }

func (*BadExpr) exprNode()        {}
func (*Ident) exprNode()          {}
func (*IndexListExpr) exprNode()  {}
func (*BasicLit) exprNode()       {}
func (*Ellipsis) exprNode()       {}
func (*FuncLit) exprNode()        {}
func (*CompositeLit) exprNode()   {}
func (*ParenExpr) exprNode()      {}
func (*SelectorExpr) exprNode()   {}
func (*IndexExpr) exprNode()      {}
func (*SliceExpr) exprNode()      {}
func (*TypeAssertExpr) exprNode() {}
func (*CallExpr) exprNode()       {}
func (*StarExpr) exprNode()       {}
func (*UnaryExpr) exprNode()      {}
func (*BinaryExpr) exprNode()     {}
func (*KeyValueExpr) exprNode()   {}
func (*ArrayType) exprNode()      {}
func (*StructType) exprNode()     {}
func (*FuncType) exprNode()       {}
func (*InterfaceType) exprNode()  {}
func (*MapType) exprNode()        {}
func (*ChanType) exprNode()       {}

// ---------------------------------------------------------------------------
// Statements

type (
	// BadStmt stands in for a statement that failed to parse.
	BadStmt struct{ From token.Pos }

	DeclStmt struct{ Decl *GenDecl }

	EmptyStmt struct{ Semicolon token.Pos }

	LabeledStmt struct {
		Label *Ident
		Colon token.Pos
		Stmt  Stmt
	}

	ExprStmt struct{ X Expr }

	SendStmt struct {
		Chan  Expr
		Arrow token.Pos
		Value Expr
	}

	// IncDecStmt is x++ or x--.
	IncDecStmt struct {
		X      Expr
		TokPos token.Pos
		Tok    token.Type // INC or DEC
	}

	// AssignStmt is an assignment (=, op=) or a short variable declaration (:=).
	AssignStmt struct {
		Lhs    []Expr
		TokPos token.Pos
		Tok    token.Type
		Rhs    []Expr
	}

	GoStmt struct {
		Go   token.Pos
		Call *CallExpr
	}

	DeferStmt struct {
		Defer token.Pos
		Call  *CallExpr
	}

	ReturnStmt struct {
		Return  token.Pos
		Results []Expr
	}

	// BranchStmt is break, continue, goto or fallthrough.
	BranchStmt struct {
		TokPos token.Pos
		Tok    token.Type
		Label  *Ident // nil if absent
	}

	BlockStmt struct {
		Lbrace token.Pos
		List   []Stmt
		Rbrace token.Pos
	}

	IfStmt struct {
		If   token.Pos
		Init Stmt // nil if absent
		Cond Expr
		Body *BlockStmt
		Else Stmt // nil, *IfStmt or *BlockStmt
	}

	// CaseClause is a case (or default, when List is nil) of a switch.
	CaseClause struct {
		Case  token.Pos
		List  []Expr
		Colon token.Pos
		Body  []Stmt
	}

	// SwitchStmt is an expression switch; Body holds *CaseClause statements.
	SwitchStmt struct {
		Switch token.Pos
		Init   Stmt // nil if absent
		Tag    Expr // nil if absent
		Body   *BlockStmt
	}

	// TypeSwitchStmt is switch [init;] [v :=] x.(type) { ... }.
	// Assign is an ExprStmt (x.(type)) or an AssignStmt (v := x.(type)).
	TypeSwitchStmt struct {
		Switch token.Pos
		Init   Stmt
		Assign Stmt
		Body   *BlockStmt
	}

	// CommClause is a case (or default, when Comm is nil) of a select.
	CommClause struct {
		Case  token.Pos
		Comm  Stmt // SendStmt, ExprStmt (receive) or AssignStmt (receive); nil for default
		Colon token.Pos
		Body  []Stmt
	}

	SelectStmt struct {
		Select token.Pos
		Body   *BlockStmt // holds *CommClause statements
	}

	// ForStmt covers `for {}`, `for cond {}` and `for init; cond; post {}`.
	ForStmt struct {
		For  token.Pos
		Init Stmt
		Cond Expr
		Post Stmt
		Body *BlockStmt
	}

	// RangeStmt is for [key[, value] (:= | =)] range x { ... }. Tok is ILLEGAL
	// when there are no iteration variables.
	RangeStmt struct {
		For   token.Pos
		Key   Expr
		Value Expr
		Tok   token.Type // DEFINE, ASSIGN or ILLEGAL
		X     Expr
		Body  *BlockStmt
	}
)

func (s *BadStmt) Pos() token.Pos        { return s.From }
func (s *DeclStmt) Pos() token.Pos       { return s.Decl.Pos() }
func (s *EmptyStmt) Pos() token.Pos      { return s.Semicolon }
func (s *LabeledStmt) Pos() token.Pos    { return s.Label.Pos() }
func (s *ExprStmt) Pos() token.Pos       { return s.X.Pos() }
func (s *SendStmt) Pos() token.Pos       { return s.Chan.Pos() }
func (s *IncDecStmt) Pos() token.Pos     { return s.X.Pos() }
func (s *AssignStmt) Pos() token.Pos     { return s.Lhs[0].Pos() }
func (s *GoStmt) Pos() token.Pos         { return s.Go }
func (s *DeferStmt) Pos() token.Pos      { return s.Defer }
func (s *ReturnStmt) Pos() token.Pos     { return s.Return }
func (s *BranchStmt) Pos() token.Pos     { return s.TokPos }
func (s *BlockStmt) Pos() token.Pos      { return s.Lbrace }
func (s *IfStmt) Pos() token.Pos         { return s.If }
func (s *CaseClause) Pos() token.Pos     { return s.Case }
func (s *SwitchStmt) Pos() token.Pos     { return s.Switch }
func (s *TypeSwitchStmt) Pos() token.Pos { return s.Switch }
func (s *CommClause) Pos() token.Pos     { return s.Case }
func (s *SelectStmt) Pos() token.Pos     { return s.Select }
func (s *ForStmt) Pos() token.Pos        { return s.For }
func (s *RangeStmt) Pos() token.Pos      { return s.For }

func (*BadStmt) stmtNode()        {}
func (*DeclStmt) stmtNode()       {}
func (*EmptyStmt) stmtNode()      {}
func (*LabeledStmt) stmtNode()    {}
func (*ExprStmt) stmtNode()       {}
func (*SendStmt) stmtNode()       {}
func (*IncDecStmt) stmtNode()     {}
func (*AssignStmt) stmtNode()     {}
func (*GoStmt) stmtNode()         {}
func (*DeferStmt) stmtNode()      {}
func (*ReturnStmt) stmtNode()     {}
func (*BranchStmt) stmtNode()     {}
func (*BlockStmt) stmtNode()      {}
func (*IfStmt) stmtNode()         {}
func (*CaseClause) stmtNode()     {}
func (*SwitchStmt) stmtNode()     {}
func (*TypeSwitchStmt) stmtNode() {}
func (*CommClause) stmtNode()     {}
func (*SelectStmt) stmtNode()     {}
func (*ForStmt) stmtNode()        {}
func (*RangeStmt) stmtNode()      {}

// ---------------------------------------------------------------------------
// Declarations

type (
	// ImportSpec is [name] "path". Name is nil, an identifier, or "." / "_".
	ImportSpec struct {
		Name *Ident
		Path *BasicLit
	}

	// ValueSpec is a const or var specification: Names [Type] [= Values].
	// In a const group a spec without Type and Values repeats the previous
	// one (with the next iota); Iota records the spec's index in the group.
	ValueSpec struct {
		Names  []*Ident
		Type   Expr // nil if absent
		Values []Expr
		Iota   int
	}

	// TypeSpec is `Name Type` or, when Assign is true, the alias `Name = Type`.
	TypeSpec struct {
		Name    *Ident
		TParams *FieldList // type parameters of a generic type; nil if none
		Assign  bool
		Type    Expr
	}
)

func (s *ImportSpec) Pos() token.Pos {
	if s.Name != nil {
		return s.Name.Pos()
	}
	return s.Path.Pos()
}
func (s *ValueSpec) Pos() token.Pos { return s.Names[0].Pos() }
func (s *TypeSpec) Pos() token.Pos  { return s.Name.Pos() }

func (*ImportSpec) specNode() {}
func (*ValueSpec) specNode()  {}
func (*TypeSpec) specNode()   {}

type (
	// GenDecl is an import, const, type or var declaration. Lparen is zero
	// for the ungrouped form.
	GenDecl struct {
		TokPos token.Pos
		Tok    token.Type // IMPORT, CONST, TYPE or VAR
		Lparen token.Pos
		Specs  []Spec
		Rparen token.Pos
	}

	// FuncDecl is a function or, when Recv is non-nil, a method. Body is nil
	// for a declaration without a body.
	FuncDecl struct {
		Recv    *FieldList
		Name    *Ident
		TParams *FieldList // type parameters of a generic function; nil if none
		Type    *FuncType
		Body    *BlockStmt
	}
)

func (d *GenDecl) Pos() token.Pos  { return d.TokPos }
func (d *FuncDecl) Pos() token.Pos { return d.Type.Pos() }

func (*GenDecl) declNode()  {}
func (*FuncDecl) declNode() {}

// File is a parsed source file.
type File struct {
	Package token.Pos
	Name    *Ident
	Decls   []Decl
}

func (f *File) Pos() token.Pos { return f.Package }
