// Package parser implements a recursive-descent parser for fake-go.
//
// It parses a Go-like language: package/import/const/var/type/func
// declarations, the full statement set (if, for/range, switch, type switch,
// select, go, defer, labels, goto) and Go's expression grammar, including
// generics (type parameter lists, instantiation, union constraints).
//
// The parser recovers from errors: it reports up to maxErrors of them and
// keeps going, producing BadExpr/BadStmt nodes where the input made no sense.
package parser

import (
	"fmt"
	"sort"

	"github.com/xiaobaowan1988/fake-go/ast"
	"github.com/xiaobaowan1988/fake-go/lexer"
	"github.com/xiaobaowan1988/fake-go/token"
)

// Error is a syntax error. Lexical errors are reported with the same type.
type Error = lexer.Error

const maxErrors = 10

type bailout struct{}

// Parser holds the state of one parse. Use ParseFile or ParseExpr.
type Parser struct {
	lex  *lexer.Lexer
	tok  token.Token
	errs []Error

	// exprLev is < 0 while parsing the header of an if/for/switch, where a
	// composite literal like T{} would be ambiguous with the block's brace.
	exprLev int
}

func newParser(src []byte, lineBase int) *Parser {
	p := &Parser{lex: lexer.NewAt(src, lineBase)}
	p.next()
	return p
}

// ParseFile parses a complete source file. The returned file is never nil
// unless the input was hopeless, and may be partial when errs is non-empty.
func ParseFile(src []byte) (f *ast.File, errs []Error) { return ParseFileAt(src, 0) }

// ParseFileAt is ParseFile with line numbers starting at lineBase+1.
func ParseFileAt(src []byte, lineBase int) (f *ast.File, errs []Error) {
	p := newParser(src, lineBase)
	f = &ast.File{}
	defer p.finish(&errs)
	p.parseFile(f)
	return f, nil
}

// ParseExpr parses src as a single expression (or type).
func ParseExpr(src []byte) (x ast.Expr, errs []Error) {
	p := newParser(src, 0)
	defer p.finish(&errs)
	x = p.parseExpr()
	if p.tok.Type == token.SEMICOLON && p.tok.Literal != ";" { // auto-inserted
		p.next()
	}
	if p.tok.Type != token.EOF {
		p.errorAt(p.tok.Pos, "unexpected %s after expression", p.describe())
	}
	return x, nil
}

// finish recovers from a bailout and stores the sorted error list.
func (p *Parser) finish(errs *[]Error) {
	if r := recover(); r != nil {
		if _, ok := r.(bailout); !ok {
			panic(r)
		}
	}
	all := append(append([]Error(nil), p.lex.Errors()...), p.errs...)
	sort.SliceStable(all, func(i, j int) bool {
		a, b := all[i].Pos, all[j].Pos
		return a.Line < b.Line || a.Line == b.Line && a.Col < b.Col
	})
	*errs = all
}

// ---------------------------------------------------------------------------
// Token plumbing and errors

func (p *Parser) next() { p.tok = p.lex.Next() }

// peek returns the token n positions after the current one (n >= 1) without
// consuming anything.
func (p *Parser) peek(n int) token.Token {
	cp := *p.lex
	cp.DropErrors()
	var t token.Token
	for i := 0; i < n; i++ {
		t = cp.Next()
	}
	return t
}

func (p *Parser) errorAt(pos token.Pos, format string, args ...any) {
	if n := len(p.errs); n > 0 && p.errs[n-1].Pos == pos {
		return // one error per position keeps cascades down
	}
	p.errs = append(p.errs, Error{Pos: pos, Msg: fmt.Sprintf(format, args...)})
	if len(p.errs) >= maxErrors {
		panic(bailout{})
	}
}

func (p *Parser) describe() string {
	t := p.tok
	switch {
	case t.Type == token.EOF:
		return "EOF"
	case t.Type == token.SEMICOLON && t.Literal == "\n":
		return "newline"
	case t.Type == token.SEMICOLON && t.Literal == "EOF":
		return "EOF"
	case t.Type == token.IDENT:
		return "identifier " + t.Literal
	case t.Type.IsLiteral():
		return "literal " + t.Literal
	case t.Type.IsKeyword():
		return "keyword " + t.Literal
	}
	return "'" + t.Literal + "'"
}

func (p *Parser) errorExpected(what string) {
	if p.tok.Type == token.ILLEGAL {
		return // the lexer already reported it
	}
	p.errorAt(p.tok.Pos, "expected %s, found %s", what, p.describe())
}

// expect consumes a token of type t. On a mismatch it reports an error and
// does not advance, so that an enclosing construct can resynchronize.
func (p *Parser) expect(t token.Type) token.Pos {
	pos := p.tok.Pos
	if p.tok.Type == t {
		p.next()
	} else {
		p.errorExpected("'" + t.String() + "'")
	}
	return pos
}

// expectSemi consumes the semicolon that ends a declaration or statement. It
// may be omitted before a closing ')' or '}'.
func (p *Parser) expectSemi() {
	switch p.tok.Type {
	case token.RPAREN, token.RBRACE:
	case token.SEMICOLON:
		p.next()
	default:
		p.errorExpected("';' or newline")
		p.syncStmt()
	}
}

// atComma reports whether the current token is a comma. If it is neither a
// comma nor the closing token it reports an error.
func (p *Parser) atComma(context string, follow token.Type) bool {
	if p.tok.Type == token.COMMA {
		return true
	}
	if p.tok.Type != follow {
		p.errorExpected("',' or '" + follow.String() + "' in " + context)
	}
	return false
}

// syncStmt skips tokens up to a plausible statement boundary.
func (p *Parser) syncStmt() {
	for {
		switch p.tok.Type {
		case token.BREAK, token.CONST, token.CONTINUE, token.DEFER,
			token.FALLTHROUGH, token.FOR, token.GO, token.GOTO, token.IF,
			token.RETURN, token.SELECT, token.SWITCH, token.TYPE, token.VAR,
			token.RBRACE, token.EOF:
			return
		case token.SEMICOLON:
			p.next()
			return
		}
		p.next()
	}
}

// syncDecl skips tokens up to the next plausible top-level declaration.
func (p *Parser) syncDecl() {
	for {
		switch p.tok.Type {
		case token.FUNC, token.VAR, token.CONST, token.TYPE, token.IMPORT, token.EOF:
			return
		}
		p.next()
	}
}

// ---------------------------------------------------------------------------
// File and declarations

func (p *Parser) parseFile(f *ast.File) {
	f.Package = p.expect(token.PACKAGE)
	f.Name = p.parseIdent()
	p.expectSemi()

	for p.tok.Type == token.IMPORT {
		f.Decls = append(f.Decls, p.parseGenDecl(token.IMPORT, p.parseImportSpec))
	}

	for p.tok.Type != token.EOF {
		start := p.tok.Pos
		switch p.tok.Type {
		case token.CONST, token.VAR:
			f.Decls = append(f.Decls, p.parseGenDecl(p.tok.Type, p.parseValueSpec))
		case token.TYPE:
			f.Decls = append(f.Decls, p.parseGenDecl(token.TYPE, p.parseTypeSpec))
		case token.FUNC:
			f.Decls = append(f.Decls, p.parseFuncDecl())
		case token.IMPORT:
			p.errorAt(p.tok.Pos, "imports must appear before other declarations")
			f.Decls = append(f.Decls, p.parseGenDecl(token.IMPORT, p.parseImportSpec))
		default:
			p.errorAt(p.tok.Pos, "non-declaration statement outside function body")
			p.syncDecl()
		}
		if p.tok.Pos == start {
			p.next()
		}
	}
}

func (p *Parser) parseIdent() *ast.Ident {
	pos, name := p.tok.Pos, "_"
	if p.tok.Type == token.IDENT {
		name = p.tok.Literal
		p.next()
	} else {
		p.errorExpected("identifier")
	}
	return &ast.Ident{NamePos: pos, Name: name}
}

func (p *Parser) parseIdentList() []*ast.Ident {
	list := []*ast.Ident{p.parseIdent()}
	for p.tok.Type == token.COMMA {
		p.next()
		list = append(list, p.parseIdent())
	}
	return list
}

// parseGenDecl parses `keyword spec` or `keyword ( spec; spec; ... )`.
// The spec function receives the spec's index within the group (for iota).
func (p *Parser) parseGenDecl(keyword token.Type, spec func(index int) ast.Spec) *ast.GenDecl {
	d := &ast.GenDecl{TokPos: p.tok.Pos, Tok: keyword}
	p.expect(keyword)
	if p.tok.Type == token.LPAREN {
		d.Lparen = p.tok.Pos
		p.next()
		for i := 0; p.tok.Type != token.RPAREN && p.tok.Type != token.EOF; i++ {
			start := p.tok.Pos
			d.Specs = append(d.Specs, spec(i))
			p.expectSemi()
			if p.tok.Pos == start {
				p.next()
			}
		}
		d.Rparen = p.expect(token.RPAREN)
	} else {
		d.Specs = []ast.Spec{spec(0)}
	}
	p.expectSemi()
	return d
}

func (p *Parser) parseImportSpec(int) ast.Spec {
	s := &ast.ImportSpec{}
	switch p.tok.Type {
	case token.IDENT:
		s.Name = p.parseIdent()
	case token.PERIOD:
		s.Name = &ast.Ident{NamePos: p.tok.Pos, Name: "."}
		p.next()
	}
	if p.tok.Type == token.STRING {
		s.Path = &ast.BasicLit{ValuePos: p.tok.Pos, Kind: token.STRING, Value: p.tok.Literal}
		p.next()
	} else {
		p.errorExpected("import path (a string literal)")
		s.Path = &ast.BasicLit{ValuePos: p.tok.Pos, Kind: token.STRING, Value: `""`}
	}
	return s
}

func (p *Parser) parseValueSpec(index int) ast.Spec {
	s := &ast.ValueSpec{Iota: index}
	s.Names = p.parseIdentList()
	if p.tok.Type != token.ASSIGN && p.tok.Type != token.SEMICOLON && p.tok.Type != token.RPAREN {
		s.Type = p.parseType()
	}
	if p.tok.Type == token.ASSIGN {
		p.next()
		s.Values = p.parseExprList()
	}
	return s
}

func (p *Parser) parseTypeSpec(int) ast.Spec {
	s := &ast.TypeSpec{Name: p.parseIdent()}
	if p.tok.Type == token.LBRACK && p.peek(1).Type == token.IDENT {
		switch p.peek(2).Type {
		case token.IDENT, token.COMMA, token.TILDE, token.LBRACK, token.INTERFACE,
			token.FUNC, token.MAP, token.CHAN, token.STRUCT, token.MUL:
			s.TParams = p.parseTypeParams()
		}
	}
	if p.tok.Type == token.ASSIGN {
		s.Assign = true
		p.next()
	}
	s.Type = p.parseType()
	return s
}

func (p *Parser) parseFuncDecl() *ast.FuncDecl {
	d := &ast.FuncDecl{}
	pos := p.expect(token.FUNC)
	if p.tok.Type == token.LPAREN {
		d.Recv = p.parseParameters()
		if n := d.Recv.NumFields(); n != 1 {
			p.errorAt(d.Recv.Pos(), "method must have exactly one receiver, found %d", n)
		}
	}
	d.Name = p.parseIdent()
	if p.tok.Type == token.LBRACK {
		d.TParams = p.parseTypeParams()
	}
	d.Type = p.parseSignature(pos)
	if p.tok.Type == token.LBRACE {
		d.Body = p.parseBody()
	}
	p.expectSemi()
	return d
}

// parseTypeParams parses `[T any, K comparable, V ~int | ~string]`.
func (p *Parser) parseTypeParams() *ast.FieldList {
	fl := &ast.FieldList{Opening: p.tok.Pos}
	p.expect(token.LBRACK)
	p.exprLev++
	for p.tok.Type != token.RBRACK && p.tok.Type != token.EOF {
		f := &ast.Field{Names: p.parseIdentList()}
		f.Type = p.parseExpr() // constraint: a type, ~T, or a union
		fl.List = append(fl.List, f)
		if !p.atComma("type parameter list", token.RBRACK) {
			break
		}
		p.next()
	}
	p.exprLev--
	fl.Closing = p.expect(token.RBRACK)
	if len(fl.List) == 0 {
		p.errorAt(fl.Opening, "empty type parameter list")
	}
	return fl
}

// parseBody parses a function body: a block in which composite literals are
// always allowed, whatever the surrounding context.
func (p *Parser) parseBody() *ast.BlockStmt {
	prev := p.exprLev
	p.exprLev = 0
	b := p.parseBlockStmt()
	p.exprLev = prev
	return b
}

// ---------------------------------------------------------------------------
// Types

func isTypeStart(t token.Type) bool {
	switch t {
	case token.IDENT, token.LBRACK, token.STRUCT, token.MUL, token.FUNC,
		token.INTERFACE, token.MAP, token.CHAN, token.LPAREN, token.ARROW:
		return true
	}
	return false
}

func (p *Parser) parseType() ast.Expr {
	if t := p.tryType(); t != nil {
		return t
	}
	p.errorExpected("type")
	return &ast.BadExpr{From: p.tok.Pos}
}

// tryType parses a type if the current token can start one, else returns nil.
func (p *Parser) tryType() ast.Expr {
	pos := p.tok.Pos
	switch p.tok.Type {
	case token.IDENT:
		return p.parseTypeName()
	case token.LBRACK:
		p.next()
		var n ast.Expr // array length; nil for a slice
		switch p.tok.Type {
		case token.RBRACK:
		case token.ELLIPSIS:
			n = &ast.Ellipsis{Ellipsis: p.tok.Pos}
			p.next()
		default:
			p.exprLev++
			n = p.parseExpr()
			p.exprLev--
		}
		p.expect(token.RBRACK)
		return &ast.ArrayType{Lbrack: pos, Len: n, Elt: p.parseType()}
	case token.STRUCT:
		return p.parseStructType()
	case token.INTERFACE:
		return p.parseInterfaceType()
	case token.MUL:
		p.next()
		return &ast.StarExpr{Star: pos, X: p.parseType()}
	case token.FUNC:
		p.next()
		return p.parseSignature(pos)
	case token.MAP:
		p.next()
		p.expect(token.LBRACK)
		key := p.parseType()
		p.expect(token.RBRACK)
		return &ast.MapType{Map: pos, Key: key, Value: p.parseType()}
	case token.CHAN:
		p.next()
		dir := ast.SEND | ast.RECV
		if p.tok.Type == token.ARROW { // chan<- T
			p.next()
			dir = ast.SEND
		}
		return &ast.ChanType{Begin: pos, Dir: dir, Value: p.parseType()}
	case token.ARROW: // <-chan T
		p.next()
		p.expect(token.CHAN)
		return &ast.ChanType{Begin: pos, Dir: ast.RECV, Value: p.parseType()}
	case token.LPAREN:
		p.next()
		t := p.parseType()
		rp := p.expect(token.RPAREN)
		return &ast.ParenExpr{Lparen: pos, X: t, Rparen: rp}
	}
	return nil
}

// parseTypeName parses T or pkg.T.
func (p *Parser) parseTypeName() ast.Expr {
	var x ast.Expr = p.parseIdent()
	if p.tok.Type == token.PERIOD {
		p.next()
		x = &ast.SelectorExpr{X: x, Sel: p.parseIdent()}
	}
	if p.tok.Type == token.LBRACK && p.peek(1).Type != token.RBRACK {
		// Type arguments, Name[A, B]. In a parameter list this may also be
		// `name [N]T`, which parseParameters sorts out.
		lbrack := p.tok.Pos
		p.next()
		p.exprLev++
		args := []ast.Expr{p.parseExpr()}
		for p.tok.Type == token.COMMA {
			p.next()
			if p.tok.Type == token.RBRACK {
				break
			}
			args = append(args, p.parseExpr())
		}
		p.exprLev--
		rbrack := p.expect(token.RBRACK)
		if len(args) == 1 {
			return &ast.IndexExpr{X: x, Lbrack: lbrack, Index: args[0], Rbrack: rbrack}
		}
		return &ast.IndexListExpr{X: x, Lbrack: lbrack, Indices: args, Rbrack: rbrack}
	}
	return x
}

func (p *Parser) parseStructType() *ast.StructType {
	pos := p.expect(token.STRUCT)
	lbrace := p.expect(token.LBRACE)
	var fields []*ast.Field
	for p.tok.Type != token.RBRACE && p.tok.Type != token.EOF {
		start := p.tok.Pos
		if f := p.parseFieldDecl(); f != nil {
			fields = append(fields, f)
		}
		if p.tok.Pos == start {
			p.next()
		}
	}
	rbrace := p.expect(token.RBRACE)
	return &ast.StructType{Struct: pos, Fields: &ast.FieldList{Opening: lbrace, List: fields, Closing: rbrace}}
}

func (p *Parser) parseFieldDecl() *ast.Field {
	f := &ast.Field{}
	switch p.tok.Type {
	case token.IDENT:
		name := p.parseIdent()
		switch p.tok.Type {
		case token.PERIOD: // embedded pkg.T
			p.next()
			f.Type = &ast.SelectorExpr{X: name, Sel: p.parseIdent()}
		case token.STRING, token.SEMICOLON, token.RBRACE: // embedded T
			f.Type = name
		default: // a, b T
			f.Names = []*ast.Ident{name}
			for p.tok.Type == token.COMMA {
				p.next()
				f.Names = append(f.Names, p.parseIdent())
			}
			f.Type = p.parseType()
		}
	case token.MUL: // embedded *T
		pos := p.tok.Pos
		p.next()
		f.Type = &ast.StarExpr{Star: pos, X: p.parseTypeName()}
	default:
		p.errorExpected("field name or embedded type")
		p.expectSemi()
		return nil
	}
	if p.tok.Type == token.STRING {
		f.Tag = &ast.BasicLit{ValuePos: p.tok.Pos, Kind: token.STRING, Value: p.tok.Literal}
		p.next()
	}
	p.expectSemi()
	return f
}

func (p *Parser) parseInterfaceType() *ast.InterfaceType {
	pos := p.expect(token.INTERFACE)
	lbrace := p.expect(token.LBRACE)
	var methods []*ast.Field
	for p.tok.Type != token.RBRACE && p.tok.Type != token.EOF {
		start := p.tok.Pos
		if p.tok.Type == token.IDENT && p.peek(1).Type == token.LPAREN { // method
			name := p.parseIdent()
			methods = append(methods, &ast.Field{
				Names: []*ast.Ident{name},
				Type:  p.parseSignature(name.Pos()),
			})
		} else if p.tok.Type == token.IDENT || p.tok.Type == token.TILDE || isTypeStart(p.tok.Type) {
			// embedded interface or type-set element: T, pkg.T, G[int], ~int | string
			p.exprLev++
			t := p.parseExpr()
			p.exprLev--
			methods = append(methods, &ast.Field{Type: t})
		} else {
			p.errorExpected("method or embedded interface")
		}
		p.expectSemi()
		if p.tok.Pos == start {
			p.next()
		}
	}
	rbrace := p.expect(token.RBRACE)
	return &ast.InterfaceType{Interface: pos, Methods: &ast.FieldList{Opening: lbrace, List: methods, Closing: rbrace}}
}

// parseSignature parses `(params) results`; pos is the position recorded as
// the FuncType's start.
func (p *Parser) parseSignature(pos token.Pos) *ast.FuncType {
	t := &ast.FuncType{Func: pos}
	t.Params = p.parseParameters()
	switch {
	case p.tok.Type == token.LPAREN:
		t.Results = p.parseParameters()
	case isTypeStart(p.tok.Type):
		t.Results = &ast.FieldList{List: []*ast.Field{{Type: p.parseType()}}}
	}
	return t
}

// parseParameters parses a parenthesized parameter list. Entries are either
// all types (`int, string`) or all `names type` groups (`a, b int, c string`),
// which cannot be told apart until the first type follows a name.
func (p *Parser) parseParameters() *ast.FieldList {
	fl := &ast.FieldList{Opening: p.tok.Pos}
	p.expect(token.LPAREN)

	type entry struct{ first, typ ast.Expr }
	var entries []entry
	named := 0
	for p.tok.Type != token.RPAREN && p.tok.Type != token.EOF {
		e := entry{first: p.parseParamType()}
		if p.tok.Type != token.COMMA && p.tok.Type != token.RPAREN {
			e.typ = p.parseParamType() // first was a name
			if ix, ok := e.first.(*ast.IndexExpr); ok {
				if id, ok := ix.X.(*ast.Ident); ok { // `name [N]T`, not `Name[N]`
					e.first = id
					e.typ = &ast.ArrayType{Lbrack: ix.Lbrack, Len: ix.Index, Elt: e.typ}
				}
			}
			named++
		}
		entries = append(entries, e)
		if !p.atComma("parameter list", token.RPAREN) {
			break
		}
		p.next()
	}
	fl.Closing = p.expect(token.RPAREN)

	if named == 0 {
		for _, e := range entries {
			fl.List = append(fl.List, &ast.Field{Type: e.first})
		}
		return fl
	}
	var pending []*ast.Ident
	for _, e := range entries {
		id, ok := e.first.(*ast.Ident)
		if !ok {
			p.errorAt(e.first.Pos(), "expected parameter name")
			id = &ast.Ident{NamePos: e.first.Pos(), Name: "_"}
		}
		pending = append(pending, id)
		if e.typ != nil {
			fl.List = append(fl.List, &ast.Field{Names: pending, Type: e.typ})
			pending = nil
		}
	}
	if len(pending) > 0 {
		p.errorAt(pending[0].Pos(), "mixed named and unnamed parameters")
		for _, id := range pending {
			fl.List = append(fl.List, &ast.Field{Type: id})
		}
	}
	return fl
}

func (p *Parser) parseParamType() ast.Expr {
	if p.tok.Type == token.ELLIPSIS {
		pos := p.tok.Pos
		p.next()
		return &ast.Ellipsis{Ellipsis: pos, Elt: p.parseType()}
	}
	return p.parseType()
}

// ---------------------------------------------------------------------------
// Expressions

func (p *Parser) parseExprList() []ast.Expr {
	list := []ast.Expr{p.parseExpr()}
	for p.tok.Type == token.COMMA {
		p.next()
		list = append(list, p.parseExpr())
	}
	return list
}

func (p *Parser) parseExpr() ast.Expr { return p.parseBinaryExpr(1) }

func (p *Parser) parseBinaryExpr(prec1 int) ast.Expr {
	x := p.parseUnaryExpr()
	for {
		prec := p.tok.Type.Precedence()
		if prec < prec1 {
			return x
		}
		op, pos := p.tok.Type, p.tok.Pos
		p.next()
		y := p.parseBinaryExpr(prec + 1) // left-associative
		x = &ast.BinaryExpr{X: x, OpPos: pos, Op: op, Y: y}
	}
}

func (p *Parser) parseUnaryExpr() ast.Expr {
	pos := p.tok.Pos
	switch p.tok.Type {
	case token.ADD, token.SUB, token.NOT, token.XOR, token.AND, token.TILDE:
		op := p.tok.Type
		p.next()
		return &ast.UnaryExpr{OpPos: pos, Op: op, X: p.parseUnaryExpr()}
	case token.ARROW:
		p.next()
		if p.tok.Type == token.CHAN { // <-chan T is a type, not a receive
			p.next()
			t := &ast.ChanType{Begin: pos, Dir: ast.RECV, Value: p.parseType()}
			return p.parsePrimarySuffix(t)
		}
		return &ast.UnaryExpr{OpPos: pos, Op: token.ARROW, X: p.parseUnaryExpr()}
	case token.MUL:
		p.next()
		return &ast.StarExpr{Star: pos, X: p.parseUnaryExpr()}
	}
	return p.parsePrimaryExpr()
}

func (p *Parser) parsePrimaryExpr() ast.Expr {
	return p.parsePrimarySuffix(p.parseOperand())
}

// parsePrimarySuffix parses selectors, indexes, slices, type assertions,
// calls and composite literals following operand x.
func (p *Parser) parsePrimarySuffix(x ast.Expr) ast.Expr {
	for {
		switch p.tok.Type {
		case token.PERIOD:
			p.next()
			switch p.tok.Type {
			case token.IDENT:
				x = &ast.SelectorExpr{X: x, Sel: p.parseIdent()}
			case token.LPAREN:
				lp := p.tok.Pos
				p.next()
				var t ast.Expr // nil means x.(type)
				if p.tok.Type == token.TYPE {
					p.next()
				} else {
					t = p.parseType()
				}
				p.expect(token.RPAREN)
				x = &ast.TypeAssertExpr{X: x, Lparen: lp, Type: t}
			default:
				p.errorExpected("selector or type assertion")
				return x
			}
		case token.LBRACK:
			x = p.parseIndexOrSlice(x)
		case token.LPAREN:
			x = p.parseCall(x)
		case token.LBRACE:
			if !p.isLiteralType(x) || (p.exprLev < 0 && isTypeName(x)) {
				return x
			}
			x = p.parseLiteralValue(x)
		default:
			return x
		}
	}
}

func isTypeName(x ast.Expr) bool {
	switch t := x.(type) {
	case *ast.BadExpr, *ast.Ident, *ast.SelectorExpr:
		return true
	case *ast.IndexExpr:
		return isTypeName(t.X)
	case *ast.IndexListExpr:
		return isTypeName(t.X)
	}
	return false
}

// isLiteralType reports whether x can be the type of a composite literal.
func (p *Parser) isLiteralType(x ast.Expr) bool {
	switch t := x.(type) {
	case *ast.BadExpr, *ast.Ident, *ast.ArrayType, *ast.StructType, *ast.MapType:
		return true
	case *ast.SelectorExpr:
		_, ok := t.X.(*ast.Ident)
		return ok
	case *ast.IndexExpr:
		return p.isLiteralType(t.X)
	case *ast.IndexListExpr:
		return p.isLiteralType(t.X)
	}
	return false
}

func (p *Parser) parseIndexOrSlice(x ast.Expr) ast.Expr {
	lbrack := p.expect(token.LBRACK)
	p.exprLev++
	var idx [3]ast.Expr
	ncolons := 0
	if p.tok.Type != token.COLON {
		idx[0] = p.parseExpr()
		if p.tok.Type == token.COMMA { // instantiation with several type arguments
			list := []ast.Expr{idx[0]}
			for p.tok.Type == token.COMMA {
				p.next()
				if p.tok.Type == token.RBRACK {
					break
				}
				list = append(list, p.parseExpr())
			}
			p.exprLev--
			rbrack := p.expect(token.RBRACK)
			return &ast.IndexListExpr{X: x, Lbrack: lbrack, Indices: list, Rbrack: rbrack}
		}
	}
	for p.tok.Type == token.COLON && ncolons < 2 {
		ncolons++
		p.next()
		if p.tok.Type != token.COLON && p.tok.Type != token.RBRACK && p.tok.Type != token.EOF {
			idx[ncolons] = p.parseExpr()
		}
	}
	p.exprLev--
	rbrack := p.expect(token.RBRACK)

	if ncolons == 0 {
		return &ast.IndexExpr{X: x, Lbrack: lbrack, Index: idx[0], Rbrack: rbrack}
	}
	s := &ast.SliceExpr{X: x, Lbrack: lbrack, Low: idx[0], High: idx[1], Rbrack: rbrack}
	if ncolons == 2 {
		s.Slice3, s.Max = true, idx[2]
		if idx[1] == nil {
			p.errorAt(lbrack, "middle index required in 3-index slice")
		}
		if idx[2] == nil {
			p.errorAt(rbrack, "final index required in 3-index slice")
		}
	}
	return s
}

func (p *Parser) parseCall(fun ast.Expr) ast.Expr {
	c := &ast.CallExpr{Fun: fun, Lparen: p.tok.Pos}
	p.expect(token.LPAREN)
	p.exprLev++
	for p.tok.Type != token.RPAREN && p.tok.Type != token.EOF {
		c.Args = append(c.Args, p.parseExpr()) // types parse as expressions too
		if p.tok.Type == token.ELLIPSIS {
			c.Ellipsis = true
			p.next()
		}
		if !p.atComma("argument list", token.RPAREN) {
			break
		}
		p.next()
	}
	p.exprLev--
	c.Rparen = p.expect(token.RPAREN)
	return c
}

func (p *Parser) parseOperand() ast.Expr {
	pos := p.tok.Pos
	switch p.tok.Type {
	case token.IDENT:
		return p.parseIdent()
	case token.INT, token.FLOAT, token.CHAR, token.STRING:
		lit := &ast.BasicLit{ValuePos: pos, Kind: p.tok.Type, Value: p.tok.Literal}
		p.next()
		return lit
	case token.LPAREN:
		p.next()
		p.exprLev++
		x := p.parseExpr() // a parenthesized type parses as an expression too
		p.exprLev--
		rp := p.expect(token.RPAREN)
		return &ast.ParenExpr{Lparen: pos, X: x, Rparen: rp}
	case token.FUNC:
		p.next()
		t := p.parseSignature(pos)
		if p.tok.Type == token.LBRACE {
			return &ast.FuncLit{Type: t, Body: p.parseBody()}
		}
		return t
	case token.LBRACK, token.STRUCT, token.MAP, token.CHAN, token.INTERFACE:
		return p.tryType()
	}
	p.errorExpected("expression")
	return &ast.BadExpr{From: pos}
}

func (p *Parser) parseLiteralValue(typ ast.Expr) ast.Expr {
	lit := &ast.CompositeLit{Type: typ, Lbrace: p.tok.Pos}
	p.expect(token.LBRACE)
	p.exprLev++
	for p.tok.Type != token.RBRACE && p.tok.Type != token.EOF {
		lit.Elts = append(lit.Elts, p.parseElement())
		if !p.atComma("composite literal", token.RBRACE) {
			break
		}
		p.next()
	}
	p.exprLev--
	lit.Rbrace = p.expect(token.RBRACE)
	return lit
}

func (p *Parser) parseElement() ast.Expr {
	x := p.parseElementValue()
	if p.tok.Type == token.COLON {
		colon := p.tok.Pos
		p.next()
		return &ast.KeyValueExpr{Key: x, Colon: colon, Value: p.parseElementValue()}
	}
	return x
}

func (p *Parser) parseElementValue() ast.Expr {
	if p.tok.Type == token.LBRACE {
		return p.parseLiteralValue(nil) // elided type
	}
	return p.parseExpr()
}

// ---------------------------------------------------------------------------
// Statements

func (p *Parser) parseBlockStmt() *ast.BlockStmt {
	b := &ast.BlockStmt{Lbrace: p.tok.Pos}
	p.expect(token.LBRACE)
	b.List = p.parseStmtList()
	b.Rbrace = p.expect(token.RBRACE)
	return b
}

func (p *Parser) parseStmtList() []ast.Stmt {
	var list []ast.Stmt
	for p.tok.Type != token.RBRACE && p.tok.Type != token.EOF &&
		p.tok.Type != token.CASE && p.tok.Type != token.DEFAULT {
		start := p.tok.Pos
		list = append(list, p.parseStmt())
		if p.tok.Pos == start {
			p.next() // guarantee progress
		}
	}
	return list
}

func (p *Parser) parseStmt() ast.Stmt {
	pos := p.tok.Pos
	switch p.tok.Type {
	case token.CONST:
		return &ast.DeclStmt{Decl: p.parseGenDecl(token.CONST, p.parseValueSpec)}
	case token.VAR:
		return &ast.DeclStmt{Decl: p.parseGenDecl(token.VAR, p.parseValueSpec)}
	case token.TYPE:
		return &ast.DeclStmt{Decl: p.parseGenDecl(token.TYPE, p.parseTypeSpec)}
	case token.IDENT, token.INT, token.FLOAT, token.CHAR, token.STRING, token.FUNC,
		token.LPAREN, token.LBRACK, token.STRUCT, token.MAP, token.CHAN, token.INTERFACE,
		token.ADD, token.SUB, token.MUL, token.AND, token.XOR, token.NOT, token.ARROW:
		s, _ := p.parseSimpleStmt(modeLabelOk)
		if _, labeled := s.(*ast.LabeledStmt); !labeled {
			p.expectSemi() // a labeled statement already consumed its own
		}
		return s
	case token.GO:
		p.next()
		call := p.parseCallForGoDefer("go")
		p.expectSemi()
		return &ast.GoStmt{Go: pos, Call: call}
	case token.DEFER:
		p.next()
		call := p.parseCallForGoDefer("defer")
		p.expectSemi()
		return &ast.DeferStmt{Defer: pos, Call: call}
	case token.RETURN:
		p.next()
		s := &ast.ReturnStmt{Return: pos}
		if p.tok.Type != token.SEMICOLON && p.tok.Type != token.RBRACE {
			s.Results = p.parseExprList()
		}
		p.expectSemi()
		return s
	case token.BREAK, token.CONTINUE, token.GOTO, token.FALLTHROUGH:
		s := &ast.BranchStmt{TokPos: pos, Tok: p.tok.Type}
		p.next()
		if s.Tok != token.FALLTHROUGH && p.tok.Type == token.IDENT {
			s.Label = p.parseIdent()
		} else if s.Tok == token.GOTO {
			p.errorExpected("label name")
		}
		p.expectSemi()
		return s
	case token.LBRACE:
		b := p.parseBlockStmt()
		p.expectSemi()
		return b
	case token.IF:
		return p.parseIfStmt()
	case token.SWITCH:
		return p.parseSwitchStmt()
	case token.SELECT:
		return p.parseSelectStmt()
	case token.FOR:
		return p.parseForStmt()
	case token.SEMICOLON:
		p.next()
		return &ast.EmptyStmt{Semicolon: pos}
	case token.RBRACE: // a label directly before '}'
		return &ast.EmptyStmt{Semicolon: pos}
	}
	p.errorExpected("statement")
	p.syncStmt()
	return &ast.BadStmt{From: pos}
}

func (p *Parser) parseCallForGoDefer(what string) *ast.CallExpr {
	x := p.parseExpr()
	if call, ok := x.(*ast.CallExpr); ok {
		return call
	}
	p.errorAt(x.Pos(), "expression in %s must be a function call", what)
	return &ast.CallExpr{Fun: x, Lparen: x.Pos(), Rparen: x.Pos()}
}

type simpleMode int

const (
	modeBasic simpleMode = iota
	modeLabelOk
	modeRange
)

// rangeClause is the `lhs := range x` header of a for statement.
type rangeClause struct {
	lhs    []ast.Expr
	tok    token.Type
	tokPos token.Pos
	x      ast.Expr
}

func isAssignOp(t token.Type) bool {
	switch t {
	case token.ASSIGN, token.DEFINE, token.ADD_ASSIGN, token.SUB_ASSIGN,
		token.MUL_ASSIGN, token.QUO_ASSIGN, token.REM_ASSIGN, token.AND_ASSIGN,
		token.OR_ASSIGN, token.XOR_ASSIGN, token.SHL_ASSIGN, token.SHR_ASSIGN,
		token.AND_NOT_ASSIGN:
		return true
	}
	return false
}

// parseSimpleStmt parses an expression statement, send, inc/dec, assignment,
// short variable declaration, or (in modeLabelOk) a labeled statement. In
// modeRange it may instead return a range clause.
func (p *Parser) parseSimpleStmt(mode simpleMode) (ast.Stmt, *rangeClause) {
	lhs := p.parseExprList()

	if isAssignOp(p.tok.Type) {
		tok, tokPos := p.tok.Type, p.tok.Pos
		p.next()
		if mode == modeRange && p.tok.Type == token.RANGE && (tok == token.DEFINE || tok == token.ASSIGN) {
			p.next()
			return nil, &rangeClause{lhs: lhs, tok: tok, tokPos: tokPos, x: p.parseExpr()}
		}
		rhs := p.parseExprList()
		if tok != token.ASSIGN && tok != token.DEFINE && (len(lhs) > 1 || len(rhs) > 1) {
			p.errorAt(tokPos, "assignment operation %s requires single-valued expressions", tok)
		}
		return &ast.AssignStmt{Lhs: lhs, TokPos: tokPos, Tok: tok, Rhs: rhs}, nil
	}

	if len(lhs) > 1 {
		p.errorExpected("':=', '=' or other assignment operator")
		return &ast.ExprStmt{X: lhs[0]}, nil
	}
	x := lhs[0]

	switch p.tok.Type {
	case token.COLON:
		if label, ok := x.(*ast.Ident); ok && mode == modeLabelOk {
			colon := p.tok.Pos
			p.next()
			var s ast.Stmt = &ast.EmptyStmt{Semicolon: p.tok.Pos}
			if p.tok.Type != token.RBRACE {
				s = p.parseStmt()
			}
			return &ast.LabeledStmt{Label: label, Colon: colon, Stmt: s}, nil
		}
	case token.ARROW:
		arrow := p.tok.Pos
		p.next()
		return &ast.SendStmt{Chan: x, Arrow: arrow, Value: p.parseExpr()}, nil
	case token.INC, token.DEC:
		s := &ast.IncDecStmt{X: x, TokPos: p.tok.Pos, Tok: p.tok.Type}
		p.next()
		return s, nil
	}
	return &ast.ExprStmt{X: x}, nil
}

// condExpr extracts the expression from a statement used as a condition.
func (p *Parser) condExpr(s ast.Stmt, what string) ast.Expr {
	if s == nil {
		return nil
	}
	if es, ok := s.(*ast.ExprStmt); ok {
		return es.X
	}
	p.errorAt(s.Pos(), "expected %s, found a statement", what)
	return &ast.BadExpr{From: s.Pos()}
}

func (p *Parser) parseIfStmt() *ast.IfStmt {
	s := &ast.IfStmt{If: p.expect(token.IF)}
	s.Init, s.Cond = p.parseIfHeader()
	s.Body = p.parseBlockStmt()
	if p.tok.Type == token.ELSE {
		p.next()
		switch p.tok.Type {
		case token.IF:
			s.Else = p.parseIfStmt() // consumes the trailing semicolon
		case token.LBRACE:
			s.Else = p.parseBlockStmt()
			p.expectSemi()
		default:
			p.errorAt(p.tok.Pos, "else must be followed by if or a statement block")
			p.syncStmt()
		}
	} else {
		p.expectSemi()
	}
	return s
}

func (p *Parser) parseIfHeader() (init ast.Stmt, cond ast.Expr) {
	if p.tok.Type == token.LBRACE {
		p.errorAt(p.tok.Pos, "missing condition in if statement")
		return nil, &ast.BadExpr{From: p.tok.Pos}
	}
	prev := p.exprLev
	p.exprLev = -1
	var condStmt ast.Stmt
	if p.tok.Type != token.SEMICOLON {
		init, _ = p.parseSimpleStmt(modeBasic)
	}
	if p.tok.Type == token.SEMICOLON {
		p.next()
		if p.tok.Type != token.LBRACE {
			condStmt, _ = p.parseSimpleStmt(modeBasic)
		}
	} else {
		condStmt, init = init, nil
	}
	p.exprLev = prev

	if condStmt == nil {
		p.errorAt(p.tok.Pos, "missing condition in if statement")
		return init, &ast.BadExpr{From: p.tok.Pos}
	}
	return init, p.condExpr(condStmt, "boolean expression")
}

func isTypeSwitchGuard(s ast.Stmt) bool {
	isGuard := func(x ast.Expr) bool {
		ta, ok := x.(*ast.TypeAssertExpr)
		return ok && ta.Type == nil
	}
	switch s := s.(type) {
	case *ast.ExprStmt:
		return isGuard(s.X)
	case *ast.AssignStmt:
		return s.Tok == token.DEFINE && len(s.Lhs) == 1 && len(s.Rhs) == 1 && isGuard(s.Rhs[0])
	}
	return false
}

func (p *Parser) parseSwitchStmt() ast.Stmt {
	pos := p.expect(token.SWITCH)
	prev := p.exprLev
	p.exprLev = -1
	var s1, s2 ast.Stmt
	if p.tok.Type != token.LBRACE {
		if p.tok.Type != token.SEMICOLON {
			s2, _ = p.parseSimpleStmt(modeBasic)
		}
		if p.tok.Type == token.SEMICOLON {
			p.next()
			s1, s2 = s2, nil
			if p.tok.Type != token.LBRACE {
				s2, _ = p.parseSimpleStmt(modeBasic)
			}
		}
	}
	p.exprLev = prev

	body := &ast.BlockStmt{Lbrace: p.tok.Pos}
	p.expect(token.LBRACE)
	for p.tok.Type == token.CASE || p.tok.Type == token.DEFAULT {
		body.List = append(body.List, p.parseCaseClause())
	}
	body.Rbrace = p.expect(token.RBRACE)
	p.expectSemi()

	if isTypeSwitchGuard(s2) {
		return &ast.TypeSwitchStmt{Switch: pos, Init: s1, Assign: s2, Body: body}
	}
	return &ast.SwitchStmt{Switch: pos, Init: s1, Tag: p.condExpr(s2, "switch expression"), Body: body}
}

func (p *Parser) parseCaseClause() *ast.CaseClause {
	c := &ast.CaseClause{Case: p.tok.Pos}
	if p.tok.Type == token.CASE {
		p.next()
		c.List = p.parseExprList() // in a type switch these are types
	} else {
		p.expect(token.DEFAULT)
	}
	c.Colon = p.expect(token.COLON)
	c.Body = p.parseStmtList()
	return c
}

func (p *Parser) parseSelectStmt() ast.Stmt {
	s := &ast.SelectStmt{Select: p.expect(token.SELECT)}
	body := &ast.BlockStmt{Lbrace: p.tok.Pos}
	p.expect(token.LBRACE)
	for p.tok.Type == token.CASE || p.tok.Type == token.DEFAULT {
		c := &ast.CommClause{Case: p.tok.Pos}
		if p.tok.Type == token.CASE {
			p.next()
			c.Comm, _ = p.parseSimpleStmt(modeBasic)
		} else {
			p.next()
		}
		c.Colon = p.expect(token.COLON)
		c.Body = p.parseStmtList()
		body.List = append(body.List, c)
	}
	body.Rbrace = p.expect(token.RBRACE)
	p.expectSemi()
	s.Body = body
	return s
}

func (p *Parser) parseForStmt() ast.Stmt {
	pos := p.expect(token.FOR)
	prev := p.exprLev
	p.exprLev = -1

	var s1, s2, s3 ast.Stmt
	var rng *rangeClause
	if p.tok.Type != token.LBRACE {
		if p.tok.Type != token.SEMICOLON {
			if p.tok.Type == token.RANGE { // for range x
				p.next()
				rng = &rangeClause{x: p.parseExpr()}
			} else {
				s2, rng = p.parseSimpleStmt(modeRange)
			}
		}
		if rng == nil && p.tok.Type == token.SEMICOLON {
			p.next()
			s1, s2 = s2, nil
			if p.tok.Type != token.SEMICOLON {
				if p.tok.Type == token.LBRACE {
					p.errorAt(p.tok.Pos, "expected for loop condition")
				} else {
					s2, _ = p.parseSimpleStmt(modeBasic)
				}
			}
			if p.tok.Type == token.SEMICOLON {
				p.next()
			} else {
				p.errorExpected("';'")
			}
			if p.tok.Type != token.LBRACE {
				s3, _ = p.parseSimpleStmt(modeBasic)
			}
		}
	}
	p.exprLev = prev

	body := p.parseBlockStmt()
	p.expectSemi()

	if rng != nil {
		r := &ast.RangeStmt{For: pos, Tok: rng.tok, X: rng.x, Body: body}
		if len(rng.lhs) > 2 {
			p.errorAt(rng.lhs[2].Pos(), "range clause permits at most two iteration variables")
		}
		if len(rng.lhs) > 0 {
			r.Key = rng.lhs[0]
		}
		if len(rng.lhs) > 1 {
			r.Value = rng.lhs[1]
		}
		return r
	}
	return &ast.ForStmt{For: pos, Init: s1, Cond: p.condExpr(s2, "loop condition"), Post: s3, Body: body}
}
