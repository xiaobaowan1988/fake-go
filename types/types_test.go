package types_test

import (
	"os"
	"strings"
	"testing"

	"github.com/xiaobaowan1988/fake-go/ast"
	"github.com/xiaobaowan1988/fake-go/parser"
	"github.com/xiaobaowan1988/fake-go/types"
)

func check(t *testing.T, src string) (*ast.File, *types.Info, []types.Error) {
	t.Helper()
	f, perrs := parser.ParseFile([]byte(src))
	if len(perrs) > 0 {
		t.Fatalf("parse errors: %v", perrs)
	}
	info := types.NewInfo()
	_, errs := types.Check("main", f, &types.Config{Importer: types.NewStubImporter()}, info)
	return f, info, errs
}

func TestOKProgram(t *testing.T) {
	src, err := os.ReadFile("testdata/ok.fg")
	if err != nil {
		t.Fatal(err)
	}
	_, _, errs := check(t, string(src))
	for _, e := range errs {
		t.Errorf("%v", e)
	}
}

func TestExamples(t *testing.T) {
	src, err := os.ReadFile("../examples/hello.fg")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, errs := check(t, string(src)); len(errs) > 0 {
		t.Fatal(errs)
	}
}

// wrap puts statements into a main function.
func wrap(body string) string {
	return "package main\nfunc main() {\n" + body + "\n}\n"
}

func TestErrors(t *testing.T) {
	tests := []struct{ name, src, want string }{
		// declarations
		{"undefined", wrap(`x := y; _ = x`), "undefined: y"},
		{"unused var", wrap(`x := 1`), "declared and not used: x"},
		{"unused var assigned only", wrap("x := 1\nx = 2"), "declared and not used: x"},
		{"unused import", "package main\nimport \"os\"\nfunc main() {}", `"os" imported and not used`},
		{"bad import", "package main\nimport \"nosuch\"\nfunc main() {}", "could not import"},
		{"no main", "package main\nfunc f() {}", "function main is undeclared"},
		{"main with args", "package main\nfunc main(x int) {}", "must have no arguments"},
		{"redeclared", "package main\nvar x int\nvar x string\nfunc main() {}", "x redeclared"},
		{"redeclared local", wrap("x := 1\nvar x int\n_ = x"), "x redeclared"},
		{"redeclared param", "package main\nfunc f(a int) { var a string; _ = a }\nfunc main() {}", "a redeclared"},
		{"no new vars", wrap("x := 1\nx := 2\n_ = x"), "no new variables"},
		{"dup method", "package main\ntype T int\nfunc (T) M() {}\nfunc (T) M() {}\nfunc main() {}", "already declared"},
		{"field and method", "package main\ntype T struct{ M int }\nfunc (T) M() {}\nfunc main() {}", "field and method with the same name M"},
		{"method on undefined", "package main\nfunc (T) M() {}\nfunc main() {}", "undefined: T"},
		{"method on int", "package main\nfunc (int) M() {}\nfunc main() {}", "non-local type"},
		{"recursive type", "package main\ntype T struct{ t T }\nfunc main() {}", "invalid recursive type T"},
		{"recursive type 2", "package main\ntype A B\ntype B A\nfunc main() {}", "invalid recursive type"},
		{"recursive via array", "package main\ntype T [2]T\nfunc main() {}", "invalid recursive type"},
		{"ok recursive ptr", "package main\ntype T struct{ next *T; kids []T; m map[string]T }\nfunc main() {}", ""},
		{"init cycle", "package main\nvar a = b\nvar b = a\nfunc main() {}", "initialization cycle"},
		{"const not constant", "package main\nvar v = 1\nconst c = v\nfunc main() {}", "is not constant"},
		{"missing init", "package main\nconst c int\nfunc main() {}", "missing init expr"},
		{"iota outside", wrap("_ = iota"), "iota outside constant declaration"},
		{"map key", "package main\nvar m map[[]int]string\nfunc main() {}", "invalid map key type"},

		// generics
		{"generic ok", "package main\ntype Num interface{ ~int | float64 }\nfunc Max[T Num](a, b T) T { if a > b { return a }; return b }\nfunc Id[T any](x T) T { return x }\ntype Box[T any] struct{ v T }\nfunc (b *Box[T]) Get() T { return b.v }\ntype Pair[K comparable, V any] struct{ k K; v V }\nfunc main() { var b Box[int]; _ = b.Get() + Max(1, 2); _ = Id[string](\"x\"); _ = Pair[string, int]{} }", ""},
		{"generic infer mismatch", "package main\ntype Num interface{ ~int | float64 }\nfunc Max[T Num](a, b T) T { if a > b { return a }; return b }\nfunc Id[T any](x T) T { return x }\ntype Box[T any] struct{ v T }\nfunc (b *Box[T]) Get() T { return b.v }\ntype Pair[K comparable, V any] struct{ k K; v V }\nfunc main() { _ = Max(1, \"x\") }", "cannot use"},
		{"generic conflict", "package main\ntype Num interface{ ~int | float64 }\nfunc Max[T Num](a, b T) T { if a > b { return a }; return b }\nfunc Id[T any](x T) T { return x }\ntype Box[T any] struct{ v T }\nfunc (b *Box[T]) Get() T { return b.v }\ntype Pair[K comparable, V any] struct{ k K; v V }\nfunc main() { var a int; var b float64; _ = Max(a, b) }", "does not match inferred type int for T"},
		{"generic constraint", "package main\ntype Num interface{ ~int | float64 }\nfunc Max[T Num](a, b T) T { if a > b { return a }; return b }\nfunc Id[T any](x T) T { return x }\ntype Box[T any] struct{ v T }\nfunc (b *Box[T]) Get() T { return b.v }\ntype Pair[K comparable, V any] struct{ k K; v V }\nfunc main() { _ = Max(\"a\", \"b\") }", "string does not satisfy Num"},
		{"generic explicit constraint", "package main\ntype Num interface{ ~int | float64 }\nfunc Max[T Num](a, b T) T { if a > b { return a }; return b }\nfunc Id[T any](x T) T { return x }\ntype Box[T any] struct{ v T }\nfunc (b *Box[T]) Get() T { return b.v }\ntype Pair[K comparable, V any] struct{ k K; v V }\nfunc main() { _ = Box[int]{}; _ = Pair[[]int, int]{} }", "[]int does not satisfy comparable"},
		{"generic cannot infer", "package main\ntype Num interface{ ~int | float64 }\nfunc Max[T Num](a, b T) T { if a > b { return a }; return b }\nfunc Id[T any](x T) T { return x }\ntype Box[T any] struct{ v T }\nfunc (b *Box[T]) Get() T { return b.v }\ntype Pair[K comparable, V any] struct{ k K; v V }\nfunc Zero[T any]() T { var z T; return z }\nfunc main() { _ = Zero() }", "cannot infer T"},
		{"generic type no args", "package main\ntype Num interface{ ~int | float64 }\nfunc Max[T Num](a, b T) T { if a > b { return a }; return b }\nfunc Id[T any](x T) T { return x }\ntype Box[T any] struct{ v T }\nfunc (b *Box[T]) Get() T { return b.v }\ntype Pair[K comparable, V any] struct{ k K; v V }\nfunc main() { var b Box; _ = b }", "cannot use generic type Box without instantiation"},
		{"generic func no inst", "package main\ntype Num interface{ ~int | float64 }\nfunc Max[T Num](a, b T) T { if a > b { return a }; return b }\nfunc Id[T any](x T) T { return x }\ntype Box[T any] struct{ v T }\nfunc (b *Box[T]) Get() T { return b.v }\ntype Pair[K comparable, V any] struct{ k K; v V }\nfunc main() { f := Id; _ = f }", "cannot use generic function Id without instantiation"},
		{"generic wrong arg count", "package main\ntype Num interface{ ~int | float64 }\nfunc Max[T Num](a, b T) T { if a > b { return a }; return b }\nfunc Id[T any](x T) T { return x }\ntype Box[T any] struct{ v T }\nfunc (b *Box[T]) Get() T { return b.v }\ntype Pair[K comparable, V any] struct{ k K; v V }\nfunc main() { var b Box[int, int]; _ = b }", "got 2 type arguments but Box has 1 type parameters"},
		{"generic body error", "package main\nfunc F[T any](x T) T { return x + 1 }\nfunc main() { _ = F(\"a\") }", "mismatched types"},
		{"generic not generic", "package main\nfunc f(x int) {}\nfunc main() { _ = f[int] }", "cannot index"},
		{"generic result", "package main\ntype Num interface{ ~int | float64 }\nfunc Max[T Num](a, b T) T { if a > b { return a }; return b }\nfunc Id[T any](x T) T { return x }\ntype Box[T any] struct{ v T }\nfunc (b *Box[T]) Get() T { return b.v }\ntype Pair[K comparable, V any] struct{ k K; v V }\nfunc main() { var s string = Id(1); _ = s }", "cannot use Id(1) (value of type int) as string value"},

		// assignment and conversion
		{"assign mismatch", wrap(`var x int = "a"; _ = x`), `cannot use "a" (untyped string constant) as int value in variable declaration`},
		{"assign typed mismatch", wrap("var a int\nvar b string\na = b"), "cannot use b (variable of type string) as int value in assignment"},
		{"const overflow", wrap(`var u uint8 = 256; _ = u`), "(overflows)"},
		{"const truncated", wrap(`var i int = 1.5; _ = i`), "(truncated)"},
		{"neg to unsigned", wrap(`var u uint = -1; _ = u`), "(overflows)"},
		{"typed const overflow", "package main\nconst c uint8 = 255 + 1\nfunc main() {}", "(overflows)"},
		{"nil to int", wrap(`var i int = nil; _ = i`), "cannot use nil as int value"},
		{"untyped nil infer", wrap(`x := nil; _ = x`), "use of untyped nil"},
		{"assign count", wrap("var a, b int\na, b = 1"), "assignment mismatch: 2 variables but 1 value"},
		{"assign count call", "package main\nfunc f() (int, int) { return 1, 2 }\nfunc main() { x := f(); _ = x }", "assignment mismatch: 1 variable but f() returns 2 values"},
		{"assign to const", "package main\nconst c = 1\nfunc main() { c = 2 }", "cannot assign to"},
		{"assign to string index", wrap("s := \"a\"\ns[0] = 'b'"), "cannot assign to"},
		{"assign map field", "package main\ntype T struct{ f int }\nfunc main() { m := map[string]T{}; m[\"a\"].f = 1 }", "cannot assign to struct field"},
		{"blank value", wrap("x := _\n_ = x"), "cannot use _ as value"},
		{"convert bad", wrap(`_ = int("a")`), "cannot convert"},
		{"convert ok", wrap("_ = int(1.0)\n_ = string(rune(65))\n_ = float64(3)\n_ = []byte(\"a\")"), ""},
		{"convert trunc const", wrap(`_ = int(1.5)`), "(truncated)"},

		// operators
		{"mismatched", wrap("a := 1\nb := \"s\"\n_ = a + b"), "mismatched types int and string"},
		{"mismatched named", "package main\ntype A int\ntype B int\nfunc main() { var a A; var b B; _ = a + b }", "mismatched types A and B"},
		{"bad op", wrap("a, b := true, false\n_ = a + b"), "operator + not defined"},
		{"mod float", wrap("a := 1.5\n_ = a % 2"), "operator % not defined"},
		{"div zero", wrap("a := 1\n_ = a / 0"), "division by zero"},
		{"div zero const", wrap("_ = 1 / 0"), "division by zero"},
		{"compare slices", wrap("a, b := []int{}, []int{}\n_ = a == b"), "slice cannot be compared"},
		{"compare slice nil", wrap("a := []int{}\n_ = a == nil"), ""},
		{"compare map nil", wrap("a := map[int]int{}\n_ = a != nil"), ""},
		{"compare func nil", wrap("var f func()\n_ = f == nil"), ""},
		{"nil == nil", wrap("_ = nil == nil"), "not defined on nil"},
		{"ordered struct", wrap("type T struct{}\nvar a, b T\n_ = a < b"), "not defined on struct"},
		{"not bool", wrap("a := 1\n_ = !a"), "operator ! not defined"},
		{"shift count", wrap("a := 1\n_ = a << -1"), "invalid shift count"},
		{"shift float", wrap("a := 1.5\n_ = a << 1"), "shifted operand"},
		{"unary minus string", wrap("_ = -\"a\""), "operator - not defined"},
		{"untyped float to int", wrap("var i int\n_ = i + 1.5"), "truncated to int"},
		{"const arith ok", wrap("const a = 1 << 100\nconst b = a >> 98\nvar i int = b\n_ = i"), ""},
		{"const overflow int", wrap("const a = 1 << 100\nvar i int = a\n_ = i"), "(overflows)"},
		{"typed const overflow op", wrap("const a int8 = 100\n_ = a * 2"), "overflows"},

		// calls
		{"call non-func", wrap("x := 1\nx()"), "cannot call non-function"},
		{"too many args", "package main\nfunc f(a int) {}\nfunc main() { f(1, 2) }", "too many arguments in call to f"},
		{"not enough args", "package main\nfunc f(a, b int) {}\nfunc main() { f(1) }", "not enough arguments in call to f"},
		{"wrong arg type", "package main\nfunc f(a int) {}\nfunc main() { f(\"s\") }", "cannot use \"s\" (untyped string constant) as int value in argument to f"},
		{"variadic ok", "package main\nfunc f(a int, r ...string) {}\nfunc main() { f(1); f(1, \"a\", \"b\"); f(1, []string{\"x\"}...) }", ""},
		{"variadic bad", "package main\nfunc f(a int, r ...string) {}\nfunc main() { f(1, 2) }", "cannot use 2"},
		{"dots non variadic", "package main\nfunc f(a []int) {}\nfunc main() { f([]int{}...) }", "non-variadic"},
		{"multi value ctx", "package main\nfunc f() (int, int) { return 1, 2 }\nfunc main() { x := f() + 1; _ = x }", "multiple-value"},
		{"spread call", "package main\nfunc f() (int, int) { return 1, 2 }\nfunc g(a, b int) {}\nfunc main() { g(f()) }", ""},
		{"no value used", "package main\nfunc f() {}\nfunc main() { x := f(); _ = x }", "used as value"},
		{"unused result expr", wrap("x := 1\nx + 1"), "is not used"},
		{"unused conversion", wrap("x := 1\nfloat64(x)"), "is not used"},
		{"unused len", wrap("len(\"a\")"), "is not used"},
		{"builtin not called", wrap("x := len\n_ = x"), "must be called"},
		{"type as expr", wrap("x := int\n_ = x"), "is not an expression"},
		{"defer len", wrap("defer len(\"a\")"), "discards result"},
		{"go conversion", wrap("go int(1)"), "requires function call"},

		// builtins
		{"len bad", wrap("_ = len(1)"), "invalid argument"},
		{"append non-slice", wrap("x := 1\n_ = append(x, 1)"), "is not a slice"},
		{"append wrong elem", wrap("s := []int{}\n_ = append(s, \"a\")"), "cannot use \"a\""},
		{"make bad", wrap("_ = make(int)"), "cannot make"},
		{"make slice no len", wrap("_ = make([]int)"), "expects 2 or 3 arguments"},
		{"make swapped", wrap("_ = make([]int, 5, 2)"), "swapped"},
		{"delete non-map", wrap("s := []int{}\ndelete(s, 1)"), "is not a map"},
		{"close recv", wrap("var c <-chan int\nclose(c)"), "receive-only"},
		{"copy mismatch", wrap("a := []int{}\nb := []string{}\ncopy(a, b)"), "different element types"},
		{"new ok", wrap("p := new(int)\n*p = 1"), ""},
		{"min args", wrap("_ = len()"), "not enough arguments"},

		// selectors, indexing
		{"no field", "package main\ntype T struct{}\nfunc main() { var t T; _ = t.x }", "t.x undefined"},
		{"ptr method on value", "package main\ntype T struct{}\nfunc (*T) M() {}\nfunc main() { T{}.M() }", "cannot call pointer method"},
		{"ptr method addressable", "package main\ntype T struct{}\nfunc (*T) M() {}\nfunc main() { var t T; t.M() }", ""},
		{"unexported name", "package main\nimport \"fmt\"\nfunc main() { fmt.println() }", "undefined: fmt.println"},
		{"unexported field", "package main\nimport \"sync\"\nfunc main() { var m sync.Mutex; _ = m.locked }", "unexported field or method"},
		{"undefined in pkg", "package main\nimport \"fmt\"\nfunc main() { fmt.Nope() }", "undefined: fmt.Nope"},
		{"pkg no selector", "package main\nimport \"fmt\"\nfunc main() { x := fmt; _ = x }", "without selector"},
		{"index non-indexable", wrap("x := 1\n_ = x[0]"), "cannot index"},
		{"index not int", wrap("s := []int{}\n_ = s[\"a\"]"), "must be integer"},
		{"index negative", wrap("s := []int{}\n_ = s[-1]"), "must not be negative"},
		{"index out of range", wrap("a := [3]int{}\n_ = a[5]"), "out of bounds"},
		{"slice string 3", wrap("s := \"abc\"\n_ = s[0:1:2]"), "3-index slice of string"},
		{"slice bad order", wrap("s := []int{}\n_ = s[2:1]"), "invalid slice indices"},
		{"map key type", wrap("m := map[string]int{}\n_ = m[1]"), "map index"},
		{"deref non-ptr", wrap("x := 1\n_ = *x"), "cannot indirect"},
		{"addr of const", wrap("_ = &1"), "cannot take address"},
		{"addr of composite ok", wrap("p := &[]int{1}\n_ = p"), ""},
		{"assert non-iface", wrap("x := 1\n_ = x.(int)"), "is not an interface"},
		{"impossible assert", "package main\ntype I interface{ M() }\ntype T struct{}\nfunc main() { var i I; _ = i.(T) }", "impossible type assertion"},
		{"dot type outside", wrap("var i interface{}\n_ = i.(type)"), "outside type switch"},
		{"recv non-chan", wrap("x := 1\n_ = <-x"), "cannot receive from non-channel"},
		{"recv send-only", wrap("var c chan<- int\n_ = <-c"), "send-only"},
		{"send recv-only", wrap("var c <-chan int\nc <- 1"), "receive-only"},
		{"send wrong type", wrap("c := make(chan int)\nc <- \"a\""), "cannot use \"a\""},

		// composite literals
		{"unknown field", "package main\ntype T struct{ a int }\nfunc main() { _ = T{b: 1} }", "unknown field b"},
		{"dup field", "package main\ntype T struct{ a int }\nfunc main() { _ = T{a: 1, a: 2} }", "duplicate field name"},
		{"too few values", "package main\ntype T struct{ a, b int }\nfunc main() { _ = T{1} }", "too few values"},
		{"too many values", "package main\ntype T struct{ a int }\nfunc main() { _ = T{1, 2} }", "too many values"},
		{"mixture", "package main\ntype T struct{ a, b int }\nfunc main() { _ = T{a: 1, 2} }", "mixture of field:value"},
		{"array oob", wrap("_ = [2]int{1, 2, 3}"), "out of bounds"},
		{"map missing key", wrap("_ = map[string]int{1}"), "missing key"},
		{"map dup key", wrap(`_ = map[string]int{"a": 1, "a": 2}`), "duplicate key"},
		{"lit of non-type", wrap("x := 1\n_ = x{}"), "not a type"},
		{"slice elem type", wrap(`_ = []int{"a"}`), "cannot use"},

		// interfaces
		{"missing method", "package main\ntype I interface{ M() }\ntype T struct{}\nfunc main() { var i I = T{}; _ = i }", "missing method M"},
		{"ptr receiver iface", "package main\ntype I interface{ M() }\ntype T struct{}\nfunc (*T) M() {}\nfunc main() { var i I = T{}; _ = i }", "method M has pointer receiver"},
		{"ptr receiver iface ok", "package main\ntype I interface{ M() }\ntype T struct{}\nfunc (*T) M() {}\nfunc main() { var i I = &T{}; _ = i }", ""},
		{"wrong method sig", "package main\ntype I interface{ M() int }\ntype T struct{}\nfunc (T) M() string { return \"\" }\nfunc main() { var i I = T{}; _ = i }", "wrong type for method M"},
		{"embedded promotes", "package main\ntype I interface{ M() }\ntype B struct{}\nfunc (B) M() {}\ntype T struct{ B }\nfunc main() { var i I = T{}; _ = i }", ""},
		{"embedded ptr promotes", "package main\ntype I interface{ M() }\ntype B struct{}\nfunc (*B) M() {}\ntype T struct{ *B }\nfunc main() { var i I = T{}; _ = i }", ""},
		{"embedded value ptr method", "package main\ntype I interface{ M() }\ntype B struct{}\nfunc (*B) M() {}\ntype T struct{ B }\nfunc main() { var i I = T{}; _ = i }", "pointer receiver"},
		{"iface to iface", "package main\ntype A interface{ M() }\ntype B interface{ M(); N() }\nfunc main() { var b B; var a A = b; _ = a }", ""},
		{"iface to iface bad", "package main\ntype A interface{ M() }\ntype B interface{ M(); N() }\nfunc main() { var a A; var b B = a; _ = b }", "missing method N"},
		{"error iface", "package main\ntype E struct{}\nfunc (E) Error() string { return \"\" }\nfunc main() { var e error = E{}; _ = e }", ""},
		{"ambiguous", "package main\ntype A struct{ x int }\ntype B struct{ x int }\ntype C struct{ A; B }\nfunc main() { var c C; _ = c.x }", "ambiguous selector"},
		{"shadowed promoted ok", "package main\ntype A struct{ x int }\ntype B struct{ A; x string }\nfunc main() { var b B; var s string = b.x; _ = s }", ""},

		// statements
		{"missing return", "package main\nfunc f() int {}\nfunc main() { f() }", "missing return"},
		{"missing return if", "package main\nfunc f(b bool) int { if b { return 1 } }\nfunc main() { f(true) }", "missing return"},
		{"return ok if else", "package main\nfunc f(b bool) int { if b { return 1 } else { return 2 } }\nfunc main() { f(true) }", ""},
		{"return ok for", "package main\nfunc f() int { for {} }\nfunc main() { f() }", ""},
		{"return bad for break", "package main\nfunc f() int { for { break } }\nfunc main() { f() }", "missing return"},
		{"return ok switch", "package main\nfunc f(x int) int { switch x { case 1: return 1; default: return 2 } }\nfunc main() { f(1) }", ""},
		{"return bad switch no default", "package main\nfunc f(x int) int { switch x { case 1: return 1 } }\nfunc main() { f(1) }", "missing return"},
		{"return ok panic", "package main\nfunc f() int { panic(1) }\nfunc main() { f() }", ""},
		{"return ok goto", "package main\nfunc f() int { L: goto L }\nfunc main() { f() }", ""},
		{"too many returns", "package main\nfunc f() { return 1 }\nfunc main() { f() }", "too many return values"},
		{"not enough returns", "package main\nfunc f() (int, int) { return 1 }\nfunc main() { f() }", "not enough return values"},
		{"naked return unnamed", "package main\nfunc f() int { return }\nfunc main() { f() }", "not enough return values"},
		{"return type", "package main\nfunc f() int { return \"a\" }\nfunc main() { f() }", "cannot use \"a\""},
		{"return call spread", "package main\nfunc g() (int, string) { return 1, \"a\" }\nfunc f() (int, string) { return g() }\nfunc main() { f() }", ""},
		{"non-bool if", wrap("if 1 {}"), "non-boolean condition in if"},
		{"non-bool for", wrap("for \"a\" {}"), "non-boolean condition in for"},
		{"break outside", wrap("break"), "break is not in a loop"},
		{"continue outside", wrap("continue"), "continue is not in a loop"},
		{"continue in switch", wrap("switch {\ncase true:\ncontinue\n}"), "continue is not in a loop"},
		{"break in switch ok", wrap("switch {\ncase true:\nbreak\n}"), ""},
		{"undefined label", wrap("goto L"), "label L not defined"},
		{"unused label", wrap("L:\nfor {}\n"), "label L defined and not used"},
		{"dup label", wrap("L:\nfor { break L }\nL:\nfor { break L }"), "already defined"},
		{"break non-loop label", wrap("L:\n{\nbreak L\n}"), "invalid break label"},
		{"continue switch label", wrap("L:\nswitch {\ncase true:\nfor { continue L }\n}"), "invalid continue label"},
		{"fallthrough last", wrap("switch 1 {\ncase 1:\nfallthrough\n}"), "cannot fallthrough final case"},
		{"fallthrough outside", wrap("fallthrough"), "fallthrough statement out of place"},
		{"fallthrough type switch", wrap("var i interface{}\nswitch i.(type) {\ncase int:\nfallthrough\ncase string:\n}"), "cannot fallthrough in type switch"},
		{"dup case", wrap("x := 1\nswitch x {\ncase 1:\ncase 1:\n}"), "duplicate case"},
		{"dup default", wrap("switch {\ndefault:\ndefault:\n}"), "multiple defaults"},
		{"case mismatch", wrap("x := 1\nswitch x {\ncase \"a\":\n}"), "mismatched types"},
		{"type switch unused", wrap("var i interface{}\nswitch v := i.(type) {\ncase int:\n}"), "declared and not used: v"},
		{"type switch used", wrap("var i interface{}\nswitch v := i.(type) {\ncase int:\n_ = v + 1\ncase string:\n_ = v + \"a\"\ndefault:\n_ = v\n}"), ""},
		{"type switch multi type", wrap("var i interface{}\nswitch v := i.(type) {\ncase int, string:\n_ = v + 1\n}"), "mismatched types"},
		{"type switch non-iface", wrap("x := 1\nswitch x.(type) {\n}"), "is not an interface"},
		{"type switch impossible", "package main\ntype I interface{ M() }\ntype T struct{}\nfunc main() { var i I; switch i.(type) { case T: } }", "impossible type switch case"},
		{"select bad case", wrap("select {\ncase 1:\n}"), "select case must be"},
		{"select ok", wrap("c := make(chan int)\nselect {\ncase v, ok := <-c:\n_, _ = v, ok\n}"), ""},
		{"range bad", wrap("for range 1.5 {}"), "cannot range over"},
		{"range two int", wrap("for i, j := range 3 { _, _ = i, j }"), "permits only one iteration variable"},
		{"range chan two", wrap("c := make(chan int)\nfor i, j := range c { _, _ = i, j }"), "permits only one iteration variable"},
		{"range assign", wrap("var k string\nvar v int\nfor k, v = range []int{} {\n}\n_, _ = k, v"), "cannot use k"},
		{"post decl", wrap("for i := 0; i < 1; j := 1 {\n_ = j }"), "cannot declare in post statement"},
		{"incdec string", wrap("s := \"a\"\ns++"), "non-numeric"},
		{"incdec const", "package main\nconst c = 1\nfunc main() { c++ }", "cannot assign"},
		{"op assign mismatch", wrap("a := 1\na += \"s\""), "mismatched types"},
		{"func lit closure", wrap("x := 1\nf := func() int { x++; return x }\n_ = f()"), ""},
		{"closure own undefined", wrap("f := func() { f() }\n_ = f"), "undefined: f"},
		{"local type", wrap("type T struct{ a int }\nt := T{1}\n_ = t.a"), ""},
		{"local recursive type", wrap("type N struct{ next *N }\nvar n N\n_ = n.next"), ""},
		{"local const iota", wrap("const (\na = iota\nb\n)\nvar _ [b + 1]int\n_ = a"), ""},
		{"array len not const", wrap("n := 3\nvar _ [n]int"), "must be constant"},
		{"array len neg", wrap("var _ [-1]int"), "invalid array length"},
		{"shadowing", wrap("x := 1\n{\nx := 2\n_ = x\n}\n_ = x"), ""},
		{"if scope", wrap("if x := 1; x > 0 {\n}\n_ = x"), "undefined: x"},
		{"struct dup field", "package main\ntype T struct{ a int; a string }\nfunc main() {}", "a redeclared"},
		{"iface dup method", "package main\ntype I interface{ M(); M() }\nfunc main() {}", "duplicate method M"},
		{"variadic not last", "package main\nfunc f(a ...int, b int) {}\nfunc main() {}", "can only use ... with final parameter"},
		{"missing body", "package main\nfunc f()\nfunc main() {}", "missing function body"},
		{"init ok", "package main\nfunc init() {}\nfunc init() {}\nfunc main() {}", ""},
		{"init args", "package main\nfunc init(x int) {}\nfunc main() {}", "must have no arguments"},
		{"unused local in closure", wrap("f := func() { y := 1 }\nf()"), "declared and not used: y"},
		{"used only in closure", wrap("y := 1\nf := func() { _ = y }\nf()"), ""},
		{"alias", "package main\ntype A = int\nfunc main() { var a A = 1; var i int = a; _ = i }", ""},
		{"defined not alias", "package main\ntype A int\nfunc main() { var a A = 1; var i int = a; _ = i }", "cannot use a (variable of type A) as int value"},
		{"unnamed assignable", "package main\ntype A []int\nfunc main() { var a A = []int{1}; var s []int = a; _ = s }", ""},
		{"chan direction conv", wrap("c := make(chan int)\nvar s chan<- int = c\nvar r <-chan int = c\n_, _ = s, r"), ""},
		{"chan direction bad", wrap("var s chan<- int\nvar c chan int = s\n_ = c"), "cannot use s"},
		{"func compare", wrap("f := func() {}\ng := func() {}\n_ = f == g"), "func cannot be compared"},
		{"struct compare ok", wrap("type P struct{ x, y int }\n_ = P{1, 2} == P{1, 2}"), ""},
		{"struct compare bad", wrap("type P struct{ s []int }\n_ = P{} == P{}"), "cannot be compared"},
		{"string iter", wrap("for i, r := range \"héllo\" {\nvar _ int = i\nvar _ rune = r\n}"), ""},
		{"byte rune alias", wrap("var b byte = 1\nvar u uint8 = b\nvar r rune = 1\nvar i int32 = r\n_, _ = u, i"), ""},
		{"any", wrap("var a any = 1\nvar i interface{} = a\n_ = i"), ""},
		{"print builtins", wrap("print(1, \"a\")\nprintln(1.5, true)"), ""},
		{"recover", wrap("defer func() { if r := recover(); r != nil { println(r) } }()"), ""},
		{"const typed arith", wrap("const a float64 = 1\nconst b = a / 2\nvar f float64 = b\n_ = f"), ""},
		{"rune arith", wrap("var r rune = 'a' + 1\nvar s string = string(r)\n_ = s"), ""},
		{"untyped bool", wrap("type B bool\nvar b B = 1 < 2\n_ = b"), ""},
		{"compare result assign", wrap("a, b := 1, 2\nvar x bool = a < b\n_ = x"), ""},
		{"method value", "package main\ntype T struct{}\nfunc (T) M(a int) string { return \"\" }\nfunc main() { var t T; f := t.M; var s string = f(1); _ = s }", ""},
		{"method expr unsupported", "package main\ntype T struct{}\nfunc (T) M() {}\nfunc main() { f := T.M; _ = f }", "method expressions are not supported"},
		{"generics unsupported", "package main\nvar x = f[int]\nfunc f() {}\nfunc main() {}", "cannot index"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, _, errs := check(t, tt.src)
			if tt.want == "" {
				for _, e := range errs {
					t.Errorf("unexpected error: %v", e)
				}
				return
			}
			for _, e := range errs {
				if strings.Contains(e.Msg, tt.want) {
					return
				}
			}
			t.Errorf("want an error containing %q, got %v", tt.want, errs)
		})
	}
}

// --- recorded information ---------------------------------------------------

func exprType(t *testing.T, info *types.Info, f *ast.File, src string) types.TypeAndValue {
	t.Helper()
	var found ast.Expr
	ast.Inspect(f, func(n ast.Node) bool {
		if e, ok := n.(ast.Expr); ok && found == nil && ast.ExprString(e) == src {
			if _, recorded := info.Types[e]; recorded { // skip defining identifiers
				found = e
			}
		}
		return found == nil
	})
	if found == nil {
		t.Fatalf("expression %q not found", src)
	}
	tv, ok := info.Types[found]
	if !ok {
		t.Fatalf("no type recorded for %q", src)
	}
	return tv
}

func TestRecordedTypes(t *testing.T) {
	f, info, errs := check(t, `package main
type P struct{ X int }
func (p *P) Get() int { return p.X }
func main() {
	a := 1 + 2
	b := 2.5 * 2
	var c float64 = 1 + 2
	d := []int{1, 2}
	p := &P{X: 1}
	e := p.Get()
	f := len(d)
	g := 'x'
	h := "s" + "t"
	i := 1 < 2
	_, _, _, _, _, _, _, _, _, _ = a, b, c, d, p, e, f, g, h, i
}
`)
	if len(errs) > 0 {
		t.Fatal(errs)
	}
	tests := []struct {
		expr, typ string
		constant  string
	}{
		{"(1 + 2)", "int", "3"},
		{"(2.5 * 2)", "float64", "5"},
		{"d", "[]int", ""},
		{"p", "*P", ""},
		{"p.Get()", "int", ""},
		{"len(d)", "int", ""},
		{"'x'", "int32", "120"},
		{`("s" + "t")`, "string", `"st"`},
		{"(1 < 2)", "bool", "true"},
		{"p.X", "int", ""},
	}
	// "1 + 2" occurs twice; the first one (in `a := 1 + 2`) is found first.
	for _, tt := range tests {
		tv := exprType(t, info, f, tt.expr)
		if got := tv.Type.String(); got != tt.typ {
			t.Errorf("%s: type %s, want %s", tt.expr, got, tt.typ)
		}
		got := ""
		if tv.Value != nil {
			got = tv.Value.ExactString()
		}
		if got != tt.constant {
			t.Errorf("%s: value %q, want %q", tt.expr, got, tt.constant)
		}
	}
}

func TestSelectionsAndObjects(t *testing.T) {
	f, info, errs := check(t, `package main
type B struct{ ID int }
func (b *B) Set(i int) { b.ID = i }
type D struct{ B }
func main() {
	var d D
	d.Set(1)
	_ = d.ID
}
`)
	if len(errs) > 0 {
		t.Fatal(errs)
	}
	var sels []*types.Selection
	ast.Inspect(f, func(n ast.Node) bool {
		if se, ok := n.(*ast.SelectorExpr); ok {
			if s := info.Selections[se]; s != nil {
				sels = append(sels, s)
			}
		}
		return true
	})
	var kinds []string
	for _, s := range sels {
		k := "field"
		if s.Kind == types.MethodVal {
			k = "method"
		}
		kinds = append(kinds, k+":"+s.Obj.Name())
	}
	got := strings.Join(kinds, " ")
	// b.ID (in Set), d.Set, d.ID
	if got != "field:ID method:Set field:ID" {
		t.Errorf("selections = %q", got)
	}
	// d.ID goes through the embedded field B: index path [0 0].
	last := sels[len(sels)-1]
	if len(last.Index) != 2 || last.Index[0] != 0 || last.Index[1] != 0 {
		t.Errorf("d.ID index path = %v, want [0 0]", last.Index)
	}

	// Every identifier (except the package clause) is either defined or used.
	ast.Inspect(f, func(n ast.Node) bool {
		if id, ok := n.(*ast.Ident); ok && id.Name != "_" && id != f.Name {
			if info.Defs[id] == nil && info.Uses[id] == nil {
				t.Errorf("identifier %s at %v has no object", id.Name, id.Pos())
			}
		}
		return true
	})
}

func TestTypeIdentity(t *testing.T) {
	f, info, errs := check(t, `package main
type A struct{ x int }
type B struct{ x int }
func main() {
	var a A
	var s1 struct{ x int }
	var s2 struct{ x int }
	var f1 func(int) string
	var f2 func(x int) string
	_, _, _, _, _ = a, s1, s2, f1, f2
}
`)
	if len(errs) > 0 {
		t.Fatal(errs)
	}
	ty := func(name string) types.Type { return exprType(t, info, f, name).Type }
	_ = ty
	var objs = map[string]types.Type{}
	for id, o := range info.Defs {
		if v, ok := o.(*types.Var); ok {
			objs[id.Name] = v.Type()
		}
	}
	if !types.Identical(objs["s1"], objs["s2"]) {
		t.Error("identical struct literals should be identical")
	}
	if types.Identical(objs["a"], objs["s1"]) {
		t.Error("named A and its struct literal must not be identical")
	}
	if !types.Identical(objs["f1"], objs["f2"]) {
		t.Error("parameter names must not affect identity")
	}
}

func TestStubImporter(t *testing.T) {
	im := types.NewStubImporter()
	for _, p := range []string{"fmt", "errors", "math", "strings", "os", "sort", "sync"} {
		pkg, err := im.Import(p)
		if err != nil {
			t.Errorf("import %s: %v", p, err)
			continue
		}
		if pkg.Name != p {
			t.Errorf("package name %q, want %q", pkg.Name, p)
		}
	}
	if _, err := im.Import("nosuch"); err == nil {
		t.Error("expected an error for an unknown package")
	}
	a, _ := im.Import("fmt")
	b, _ := im.Import("fmt")
	if a != b {
		t.Error("imports must be cached")
	}
}

func TestErrorsSortedAndMultiple(t *testing.T) {
	_, _, errs := check(t, "package main\nfunc main() {\n\ta := 1\n\tb := 2\n\tvar c int = \"x\"\n}\n")
	if len(errs) < 3 {
		t.Fatalf("want at least 3 errors, got %v", errs)
	}
	for i := 1; i < len(errs); i++ {
		if errs[i].Pos.Line < errs[i-1].Pos.Line {
			t.Errorf("errors not sorted: %v", errs)
		}
	}
}
