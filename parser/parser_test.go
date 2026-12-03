package parser

import (
	"math/rand"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/xiaobaowan1988/fake-go/ast"
)

func TestExprPrecedence(t *testing.T) {
	tests := []struct{ src, want string }{
		{"a + b * c", "(a + (b * c))"},
		{"a * b + c", "((a * b) + c)"},
		{"a - b - c", "((a - b) - c)"}, // left associative
		{"a || b && c", "(a || (b && c))"},
		{"a && b || c", "((a && b) || c)"},
		{"a == b && c != d", "((a == b) && (c != d))"},
		{"a < b == c > d", "(((a < b) == c) > d)"}, // all comparisons share one level
		{"a + b << c", "(a + (b << c))"},
		{"a | b ^ c & d", "((a | b) ^ (c & d))"},
		{"a &^ b * c", "((a &^ b) * c)"},
		{"-a * b", "(-a * b)"},
		{"!a && b", "(!a && b)"},
		{"*p + 1", "(*p + 1)"},
		{"&a.b", "&a.b"},
		{"<-ch + 1", "(<-ch + 1)"},
		{"(a + b) * c", "(((a + b)) * c)"},
		{"^x", "^x"},
		{"f(a, b)(c)", "f(a, b)(c)"},
		{"a.b.c", "a.b.c"},
		{"a[i][j]", "a[i][j]"},
		{"a[1:2]", "a[1:2]"},
		{"a[:]", "a[:]"},
		{"a[:n]", "a[:n]"},
		{"a[1:2:3]", "a[1:2:3]"},
		{"x.(T)", "x.(T)"},
		{"x.(*pkg.T)", "x.(*pkg.T)"},
		{"f(xs...)", "f(xs...)"},
		{"[]int{1, 2}", "[]int{1, 2}"},
		{"map[string]int{\"a\": 1}", "map[string]int{\"a\": 1}"},
		{"[...]int{1}", "[...]int{1}"},
		{"[3]int{}", "[3]int{}"},
		{"&T{X: 1}", "&T{X: 1}"},
		{"pkg.T{1}", "pkg.T{1}"},
		{"[]T{{1}, {2}}", "[]T{{1}, {2}}"},
		{"[]byte(s)", "[]byte(s)"},
		{"(*T)(nil)", "(*T)(nil)"},
		{"func(a, b int) int { return a }", "func(a, b int) int {...}"},
		{"func(int, string) (bool, error)", "func(int, string) (bool, error)"},
		{"func(xs ...int)", "func(xs ...int)"},
		{"chan int", "chan int"},
		{"chan<- int", "chan<- int"},
		{"<-chan int", "<-chan int"},
		{"make(chan<- []int, 3)", "make(chan<- []int, 3)"},
		{"struct{ a, b int; c string }", "struct{a, b int; c string}"},
		{"interface{ Read(p []byte) (int, error); fmt.Stringer }", "interface{Read(p []byte) (int, error); fmt.Stringer}"},
		{"map[string]map[int]*T", "map[string]map[int]*T"},
	}
	for _, tt := range tests {
		x, errs := ParseExpr([]byte(tt.src))
		if len(errs) > 0 {
			t.Errorf("%q: unexpected errors %v", tt.src, errs)
			continue
		}
		if got := ast.ExprString(x); got != tt.want {
			t.Errorf("%q:\n got  %s\n want %s", tt.src, got, tt.want)
		}
	}
}

func parseBody(t *testing.T, body string) []ast.Stmt {
	t.Helper()
	f, errs := ParseFile([]byte("package p\nfunc f() {\n" + body + "\n}\n"))
	if len(errs) > 0 {
		t.Fatalf("errors parsing %q: %v", body, errs)
	}
	return f.Decls[0].(*ast.FuncDecl).Body.List
}

func TestStatements(t *testing.T) {
	tests := []struct {
		src  string
		want string // type name of the first statement, e.g. "*ast.IfStmt"
	}{
		{"x := 1", "*ast.AssignStmt"},
		{"x, y = y, x", "*ast.AssignStmt"},
		{"x += 1", "*ast.AssignStmt"},
		{"x++", "*ast.IncDecStmt"},
		{"ch <- 1", "*ast.SendStmt"},
		{"<-ch", "*ast.ExprStmt"},
		{"f()", "*ast.ExprStmt"},
		{"go f()", "*ast.GoStmt"},
		{"defer f()", "*ast.DeferStmt"},
		{"return", "*ast.ReturnStmt"},
		{"return 1, 2", "*ast.ReturnStmt"},
		{"break", "*ast.BranchStmt"},
		{"goto L", "*ast.BranchStmt"},
		{"L: x++", "*ast.LabeledStmt"},
		{"if x {}", "*ast.IfStmt"},
		{"if x := f(); x {} else {}", "*ast.IfStmt"},
		{"for {}", "*ast.ForStmt"},
		{"for x {}", "*ast.ForStmt"},
		{"for i := 0; i < 3; i++ {}", "*ast.ForStmt"},
		{"for range x {}", "*ast.RangeStmt"},
		{"for i := range x {}", "*ast.RangeStmt"},
		{"for i, v := range x {}", "*ast.RangeStmt"},
		{"for i = range x {}", "*ast.RangeStmt"},
		{"switch {}", "*ast.SwitchStmt"},
		{"switch x { case 1: }", "*ast.SwitchStmt"},
		{"switch x := f(); x {}", "*ast.SwitchStmt"},
		{"switch x.(type) {}", "*ast.TypeSwitchStmt"},
		{"switch v := x.(type) { case int: }", "*ast.TypeSwitchStmt"},
		{"switch y := 1; v := x.(type) {}", "*ast.TypeSwitchStmt"},
		{"select {}", "*ast.SelectStmt"},
		{"{ x++ }", "*ast.BlockStmt"},
		{"var x int", "*ast.DeclStmt"},
		{"const c = 1", "*ast.DeclStmt"},
		{"type T int", "*ast.DeclStmt"},
		{";", "*ast.EmptyStmt"},
	}
	for _, tt := range tests {
		stmts := parseBody(t, tt.src)
		if len(stmts) == 0 {
			t.Errorf("%q: no statements", tt.src)
			continue
		}
		if got := typeName(stmts[0]); got != tt.want {
			t.Errorf("%q: got %s, want %s", tt.src, got, tt.want)
		}
	}
}

func typeName(n ast.Node) string {
	s := strings.TrimPrefix(strings.Replace(ast.Dump(n), "\n", " ", -1), "")
	return "*ast." + strings.SplitN(s, " ", 2)[0]
}

func TestCompositeLitInControlClause(t *testing.T) {
	// T{} directly in a header would be ambiguous with the block; it must be
	// parenthesized. Literal types that cannot be confused ([]int{...}) and
	// anything inside parens/brackets/calls are fine.
	ok := []string{
		"for _, x := range []int{1, 2} {}",
		"if (T{}) == y {}",
		"if f(T{1}) {}",
		"if a[T{1}] {}",
		"switch (T{}) {}",
		"for _, x := range map[string]int{\"a\": 1} {}",
	}
	for _, s := range ok {
		parseBody(t, s)
	}
}

func TestIfCondIsNotLiteral(t *testing.T) {
	// `if x == y {` must treat { as the block, not a composite literal of y.
	stmts := parseBody(t, "if x == y { z() }")
	ifs := stmts[0].(*ast.IfStmt)
	if got := ast.ExprString(ifs.Cond); got != "(x == y)" {
		t.Errorf("cond = %s", got)
	}
	if len(ifs.Body.List) != 1 {
		t.Errorf("body has %d statements, want 1", len(ifs.Body.List))
	}
}

func TestRangeShapes(t *testing.T) {
	r := parseBody(t, "for k, v := range m {}")[0].(*ast.RangeStmt)
	if ast.ExprString(r.Key) != "k" || ast.ExprString(r.Value) != "v" || ast.ExprString(r.X) != "m" || r.Tok.String() != ":=" {
		t.Errorf("bad range: %s", ast.Dump(r))
	}
	r = parseBody(t, "for range m {}")[0].(*ast.RangeStmt)
	if r.Key != nil || r.Value != nil || r.Tok.String() == ":=" {
		t.Errorf("bad bare range: %s", ast.Dump(r))
	}
}

func TestForClauses(t *testing.T) {
	f := parseBody(t, "for i := 0; i < n; i++ {}")[0].(*ast.ForStmt)
	if f.Init == nil || f.Cond == nil || f.Post == nil {
		t.Errorf("3-clause for lost a part: %s", ast.Dump(f))
	}
	f = parseBody(t, "for ; ; {}")[0].(*ast.ForStmt)
	if f.Init != nil || f.Cond != nil || f.Post != nil {
		t.Errorf("empty for has parts: %s", ast.Dump(f))
	}
	f = parseBody(t, "for cond {}")[0].(*ast.ForStmt)
	if f.Init != nil || f.Cond == nil || f.Post != nil {
		t.Errorf("while-style for wrong: %s", ast.Dump(f))
	}
}

func TestParamGrouping(t *testing.T) {
	f, errs := ParseFile([]byte("package p\nfunc f(a, b int, c string, d ...float64) (x, y int, err error)\nfunc g(int, string)\nfunc h() (int, error)\n"))
	if len(errs) > 0 {
		t.Fatal(errs)
	}
	f0 := f.Decls[0].(*ast.FuncDecl).Type
	if n := f0.Params.NumFields(); n != 4 {
		t.Errorf("f params = %d, want 4", n)
	}
	if len(f0.Params.List) != 3 || len(f0.Params.List[0].Names) != 2 {
		t.Errorf("f param groups wrong: %s", ast.Dump(f0.Params))
	}
	if n := f0.Results.NumFields(); n != 3 {
		t.Errorf("f results = %d, want 3", n)
	}
	g := f.Decls[1].(*ast.FuncDecl).Type
	if g.Params.NumFields() != 2 || len(g.Params.List[0].Names) != 0 {
		t.Errorf("g params should be unnamed: %s", ast.Dump(g.Params))
	}
	h := f.Decls[2].(*ast.FuncDecl).Type
	if h.Results.NumFields() != 2 {
		t.Errorf("h results = %d, want 2", h.Results.NumFields())
	}
}

func TestMethodReceiver(t *testing.T) {
	f, errs := ParseFile([]byte("package p\nfunc (p *Point) M() {}\nfunc (Point) N() {}\n"))
	if len(errs) > 0 {
		t.Fatal(errs)
	}
	m := f.Decls[0].(*ast.FuncDecl)
	if m.Recv == nil || m.Name.Name != "M" || ast.ExprString(m.Recv.List[0].Type) != "*Point" {
		t.Errorf("bad method: %s", ast.Dump(m))
	}
	if n := f.Decls[1].(*ast.FuncDecl); n.Recv == nil || len(n.Recv.List[0].Names) != 0 {
		t.Errorf("unnamed receiver wrong: %s", ast.Dump(n))
	}
}

func TestConstIota(t *testing.T) {
	f, errs := ParseFile([]byte("package p\nconst (\nA = iota\nB\nC\n)\n"))
	if len(errs) > 0 {
		t.Fatal(errs)
	}
	d := f.Decls[0].(*ast.GenDecl)
	for i, s := range d.Specs {
		if s.(*ast.ValueSpec).Iota != i {
			t.Errorf("spec %d has Iota %d", i, s.(*ast.ValueSpec).Iota)
		}
	}
	if len(d.Specs[1].(*ast.ValueSpec).Values) != 0 {
		t.Error("implicit repetition should have no values")
	}
}

func TestTypeSwitchShape(t *testing.T) {
	ts := parseBody(t, "switch v := x.(type) { case int, string: default: }")[0].(*ast.TypeSwitchStmt)
	if len(ts.Body.List) != 2 {
		t.Fatalf("clauses = %d", len(ts.Body.List))
	}
	c0 := ts.Body.List[0].(*ast.CaseClause)
	if len(c0.List) != 2 {
		t.Errorf("case has %d types", len(c0.List))
	}
	if c1 := ts.Body.List[1].(*ast.CaseClause); c1.List != nil {
		t.Error("default clause should have nil List")
	}
}

func TestSelectShape(t *testing.T) {
	sel := parseBody(t, "select { case v := <-a: case b <- 1: case <-c: default: }")[0].(*ast.SelectStmt)
	want := []string{"*ast.AssignStmt", "*ast.SendStmt", "*ast.ExprStmt", ""}
	for i, c := range sel.Body.List {
		cc := c.(*ast.CommClause)
		got := ""
		if cc.Comm != nil {
			got = typeName(cc.Comm)
		}
		if got != want[i] {
			t.Errorf("clause %d: comm = %q, want %q", i, got, want[i])
		}
	}
}

func TestAllConstructsFile(t *testing.T) {
	src, err := os.ReadFile("testdata/all.fg")
	if err != nil {
		t.Fatal(err)
	}
	f, errs := ParseFile(src)
	for _, e := range errs {
		t.Errorf("%v", e)
	}
	if f.Name.Name != "main" {
		t.Errorf("package = %q", f.Name.Name)
	}
	// Every node kind the grammar can produce should show up in this file.
	seen := map[string]bool{}
	ast.Inspect(f, func(n ast.Node) bool {
		seen[typeName(n)] = true
		return true
	})
	for _, k := range []string{
		"CompositeLit", "FuncLit", "SliceExpr", "TypeAssertExpr", "KeyValueExpr",
		"StructType", "InterfaceType", "MapType", "ChanType", "ArrayType", "Ellipsis",
		"IfStmt", "ForStmt", "RangeStmt", "SwitchStmt", "TypeSwitchStmt", "SelectStmt",
		"GoStmt", "DeferStmt", "LabeledStmt", "BranchStmt", "SendStmt", "IncDecStmt",
		"DeclStmt", "EmptyStmt", "BlockStmt", "ReturnStmt", "StarExpr", "UnaryExpr",
		"ImportSpec", "TypeSpec", "ValueSpec",
	} {
		if !seen["*ast."+k] {
			t.Errorf("all.fg never produced a %s", k)
		}
	}
}

func TestExamples(t *testing.T) {
	src, err := os.ReadFile("../examples/hello.fg")
	if err != nil {
		t.Fatal(err)
	}
	f, errs := ParseFile(src)
	if len(errs) > 0 {
		t.Fatal(errs)
	}
	if len(f.Decls) != 2 {
		t.Errorf("decls = %d, want 2", len(f.Decls))
	}
}

func TestPositions(t *testing.T) {
	f, _ := ParseFile([]byte("package p\n\nfunc f() {\n\tx := 1 + 2\n}\n"))
	as := f.Decls[0].(*ast.FuncDecl).Body.List[0].(*ast.AssignStmt)
	if p := as.Pos(); p.Line != 4 || p.Col != 2 {
		t.Errorf("assign at %v, want 4:2", p)
	}
	if p := as.Rhs[0].Pos(); p.Line != 4 || p.Col != 7 {
		t.Errorf("rhs at %v, want 4:7", p)
	}
	if p := f.Decls[0].Pos(); p.Line != 3 || p.Col != 1 {
		t.Errorf("func at %v, want 3:1", p)
	}
}

func TestErrors(t *testing.T) {
	tests := []struct{ src, msg string }{
		{"package p\nfunc f() { x := }", "expected expression"},
		{"package p\nfunc f() { if x }", "expected"},
		{"package p\nfunc f() { if { } }", "missing condition"},
		{"package p\nfunc f() { for i := 0; i < 3 { } }", "expected"},
		{"package p\nfunc f() { go x }", "must be a function call"},
		{"package p\nfunc f() { defer x }", "must be a function call"},
		{"package p\nfunc f() { f(1 2) }", "expected ',' or ')'"},
		{"package p\nfunc f() { x := []int{1 2} }", "expected ',' or '}'"},
		{"package p\nfunc f(a int, b) {}", "mixed named and unnamed"},
		{"package p\nfunc f() { a[1::] }", "middle index required"},
		{"package p\nfunc f() { a[1:2:] }", "final index required"},
		{"package p\nfunc f() { goto }", "label"},
		{"package p\nfunc f() { x, y++ }", "expected"},
		{"package p\nfunc f() { a, b += 1, 2 }", "single-valued"},
		{"package p\nfunc f() { for a, b, c := range x {} }", "at most two"},
		{"package p\nfunc f() { if x {} else y }", "else must be followed"},
		{"package p\nx := 1", "non-declaration statement"},
		{"package p\nfunc (a, b T) m() {}", "exactly one receiver"},
		{"package p\nvar x = 1\nimport \"os\"", "imports must appear"},
		{"package p\nfunc f() {", "expected '}'"},
		{"package p\nfunc f() { \"unterminated }", "string literal not terminated"},
		{"func f() {}", "expected 'package'"},
	}
	for _, tt := range tests {
		_, errs := ParseFile([]byte(tt.src))
		if len(errs) == 0 {
			t.Errorf("%q: expected an error containing %q, got none", tt.src, tt.msg)
			continue
		}
		found := false
		for _, e := range errs {
			if strings.Contains(e.Msg, tt.msg) {
				found = true
			}
		}
		if !found {
			t.Errorf("%q: no error contains %q; got %v", tt.src, tt.msg, errs)
		}
	}
}

func TestRecovery(t *testing.T) {
	// A bad statement must not hide the statements and functions after it.
	src := "package p\nfunc f() {\n\tx := \n\ty := 2\n}\nfunc g() { return }\n"
	f, errs := ParseFile([]byte(src))
	if len(errs) == 0 {
		t.Fatal("expected an error")
	}
	if len(f.Decls) != 2 {
		t.Errorf("decls = %d, want 2 (recovery lost g)", len(f.Decls))
	}
	if len(errs) > 2 {
		t.Errorf("error cascade: %v", errs)
	}
}

func TestErrorsSortedAndLexerIncluded(t *testing.T) {
	_, errs := ParseFile([]byte("package p\nfunc f() {\n\tx := 'ab'\n\ty := )\n}\n"))
	if len(errs) < 2 {
		t.Fatalf("want lexer and parser errors, got %v", errs)
	}
	for i := 1; i < len(errs); i++ {
		if errs[i].Pos.Line < errs[i-1].Pos.Line {
			t.Errorf("errors not sorted: %v", errs)
		}
	}
}

func TestBailout(t *testing.T) {
	var b strings.Builder
	b.WriteString("package p\nfunc f() {\n")
	for i := 0; i < 50; i++ {
		b.WriteString("\tx := )\n")
	}
	b.WriteString("}\n")
	_, errs := ParseFile([]byte(b.String()))
	if len(errs) > maxErrors {
		t.Errorf("reported %d errors, cap is %d", len(errs), maxErrors)
	}
}

func FuzzParse(f *testing.F) {
	for _, p := range []string{"testdata/all.fg", "../examples/hello.fg"} {
		if src, err := os.ReadFile(p); err == nil {
			f.Add(src)
		}
	}
	f.Add([]byte("package p\nfunc f() { for i := range x { if a { b } else { c } } }"))
	f.Add([]byte("package p\ntype T struct { a, b int; *C }"))
	f.Fuzz(func(t *testing.T, src []byte) {
		// Must terminate without panicking, whatever the input.
		ParseFile(src)
	})
}

// TestRandomTokensTerminate feeds the parser random token soup. Error
// recovery must always make progress: no hangs, no panics.
func TestRandomTokensTerminate(t *testing.T) {
	vocab := strings.Fields(`package import func var const type struct interface map chan
	if else for range switch case default select go defer return break continue goto fallthrough
	x y T 1 2.5 "s" 'c' ( ) [ ] { } , ; : . ... := = += ++ -- <- + - * / & && || == < > ! ^ ~`)
	vocab = append(vocab, "\n", "\n")
	rng := rand.New(rand.NewSource(7))
	for i := 0; i < 30000; i++ {
		var b strings.Builder
		if rng.Intn(2) == 0 {
			b.WriteString("package p\nfunc f() {\n")
		}
		for j, n := 0, rng.Intn(25); j < n; j++ {
			b.WriteString(vocab[rng.Intn(len(vocab))] + " ")
		}
		src := []byte(b.String())
		done := make(chan struct{})
		go func() { ParseFile(src); close(done) }()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Fatalf("parser hung on %q", src)
		}
	}
}

func TestGenericsSyntax(t *testing.T) {
	src := `package p
type Number interface{ ~int | ~int64 | float64 }
type Stack[T any] struct{ items []T }
type Pair[K comparable, V any] struct{ Key K; Val V }
type Arr [5]int
func (s *Stack[T]) Push(x T) {}
func Map[T, U any](xs []T, f func(T) U) []U { return nil }
func g(a [3]int, s Stack[int]) {
	p := Pair[string, int]{"a", 1}
	_ = Map[int, string](nil, nil)
	var q Stack[Pair[int, []string]]
	if x := (Pair[int, int]{1, 2}); x.Key > 0 {
	}
	_ = a[1]
}
`
	f, errs := ParseFile([]byte(src))
	if len(errs) > 0 {
		t.Fatal(errs)
	}
	if n := f.Decls[0].(*ast.GenDecl).Specs[0].(*ast.TypeSpec); n.TParams != nil {
		t.Errorf("Number should not have type params")
	}
	st := f.Decls[1].(*ast.GenDecl).Specs[0].(*ast.TypeSpec)
	if st.TParams == nil || st.TParams.NumFields() != 1 {
		t.Errorf("Stack type params wrong: %s", ast.Dump(st))
	}
	pr := f.Decls[2].(*ast.GenDecl).Specs[0].(*ast.TypeSpec)
	if pr.TParams == nil || pr.TParams.NumFields() != 2 {
		t.Errorf("Pair type params wrong")
	}
	if arr := f.Decls[3].(*ast.GenDecl).Specs[0].(*ast.TypeSpec); arr.TParams != nil {
		t.Errorf("Arr must be an array type, not generic")
	}
	if m := f.Decls[4].(*ast.FuncDecl); ast.ExprString(m.Recv.List[0].Type) != "*Stack[T]" {
		t.Errorf("receiver = %s", ast.ExprString(m.Recv.List[0].Type))
	}
	mp := f.Decls[5].(*ast.FuncDecl)
	if mp.TParams == nil || mp.TParams.NumFields() != 2 {
		t.Errorf("Map type params wrong")
	}
	g := f.Decls[6].(*ast.FuncDecl)
	if _, ok := g.Type.Params.List[0].Type.(*ast.ArrayType); !ok {
		t.Errorf("a [3]int should be an array param: %s", ast.Dump(g.Type.Params))
	}
	if ast.ExprString(g.Type.Params.List[1].Type) != "Stack[int]" {
		t.Errorf("param type = %s", ast.ExprString(g.Type.Params.List[1].Type))
	}
}
