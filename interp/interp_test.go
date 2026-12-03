package interp_test

import (
	"bytes"
	"fmt"
	"github.com/xiaobaowan1988/fake-go/ast"
	"github.com/xiaobaowan1988/fake-go/lexer"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/xiaobaowan1988/fake-go/interp"
	"github.com/xiaobaowan1988/fake-go/loader"
	"github.com/xiaobaowan1988/fake-go/parser"
	"github.com/xiaobaowan1988/fake-go/types"
)

// run type-checks and runs src, returning stdout, stderr and the exit code.
func run(t *testing.T, src string) (string, string, int) {
	t.Helper()
	return runMode(t, src, false, false)
}

func runMode(t *testing.T, src string, noVM, trace bool) (string, string, int) {
	t.Helper()
	f, perrs := parser.ParseFile([]byte(src))
	if len(perrs) > 0 {
		t.Fatalf("parse error: %v", perrs[0])
	}
	imp := types.NewStubImporter()
	info := types.NewInfo()
	pkg, terrs := types.Check("main", f, &types.Config{Importer: imp}, info)
	if len(terrs) > 0 {
		t.Fatalf("type error: %v", terrs[0])
	}
	var out, errb bytes.Buffer
	in := interp.New(f, pkg, info, imp)
	in.Stdout, in.Stderr = &out, &errb
	in.NoVM, in.TraceVM = noVM, trace
	code := in.Run()
	return out.String(), errb.String(), code
}

// TestGolden runs every testdata/*.fg program and compares its output with
// the .out file, which was produced by the real Go toolchain (the programs
// are valid Go too), and its exit code with the optional .code file.
func TestGolden(t *testing.T) {
	files, _ := filepath.Glob("testdata/*.fg")
	if len(files) == 0 {
		t.Fatal("no testdata")
	}
	for _, file := range files {
		name := strings.TrimSuffix(filepath.Base(file), ".fg")
		t.Run(name, func(t *testing.T) {
			src, _ := os.ReadFile(file)
			want, err := os.ReadFile(strings.TrimSuffix(file, ".fg") + ".out")
			if err != nil {
				t.Fatal(err)
			}
			wantCode := 0
			if b, err := os.ReadFile(strings.TrimSuffix(file, ".fg") + ".code"); err == nil {
				wantCode, _ = strconv.Atoi(strings.TrimSpace(string(b)))
			}
			for _, noVM := range []bool{false, true} {
				mode := map[bool]string{false: "vm", true: "tree"}[noVM]
				got, stderr, code := runMode(t, string(src), noVM, false)
				if got != string(want) {
					t.Errorf("[%s] stdout differs\n--- got ---\n%s\n--- want ---\n%s\nstderr: %s", mode, got, want, stderr)
				}
				if code != wantCode {
					t.Errorf("[%s] exit code = %d, want %d (stderr: %s)", mode, code, wantCode, stderr)
				}
			}
		})
	}
}

func TestRuntimeErrors(t *testing.T) {
	tests := []struct {
		name, body, stderr string
		code               int
	}{
		{"index", "a := []int{1}; i := 3; println(a[i])", "panic: runtime error: index out of range [3] with length 1", 2},
		{"nilmap", "var m map[int]int; m[1] = 1", "panic: assignment to entry in nil map", 2},
		{"div", "a, b := 1, 0; println(a / b)", "panic: runtime error: integer divide by zero", 2},
		{"nilptr", "var p *struct{ X int }; println(p.X)", "invalid memory address or nil pointer dereference", 2},
		{"custom", `panic("boom")`, "panic: boom", 2},
		{"error", `panic(fmt.Errorf("bad %d", 7))`, "panic: bad 7", 2},
		{"assert", `var i any = "s"; _ = i.(int)`, "interface conversion: interface {} is string, not int", 2},
		{"slice", "a := []int{1, 2}; n := 5; _ = a[:n]", "slice bounds out of range [:5] with capacity 2", 2},
		{"exit", "os.Exit(7)", "", 7},
		{"closeclosed", "c := make(chan int); close(c); close(c)", "close of closed channel", 2},
		{"recursion", "var f func(); f = func() { f() }; f()", "stack overflow", 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			src := "package main\nimport (\"fmt\"; \"os\")\nvar _ = fmt.Sprint\nvar _ = os.Exit\nfunc main() {\n" + tt.body + "\n}\n"
			_, stderr, code := run(t, src)
			if code != tt.code {
				t.Errorf("code = %d, want %d", code, tt.code)
			}
			if !strings.Contains(stderr, tt.stderr) {
				t.Errorf("stderr = %q, want it to contain %q", stderr, tt.stderr)
			}
		})
	}
}

func TestInitOrderAndGlobals(t *testing.T) {
	out, _, code := run(t, `package main
import "fmt"
var a = b + 1
var b = c * 2
var c = f()
var x, y = pair()
func f() int { fmt.Println("f"); return 5 }
func pair() (int, string) { return 1, "y" }
func init() { fmt.Println("init1", a) }
func init() { fmt.Println("init2") }
func main() { fmt.Println(a, b, c, x, y) }
`)
	want := "f\ninit1 11\ninit2\n11 10 5 1 y\n"
	if out != want || code != 0 {
		t.Errorf("got %q (code %d), want %q", out, code, want)
	}
}

// TestVMCompilesEverything makes sure vm.fg is entirely handled by the
// bytecode compiler, so the test above really exercises the VM.
func TestVMCompilesEverything(t *testing.T) {
	for _, name := range []string{"vm.fg", "vmclosure.fg"} {
		src, _ := os.ReadFile("testdata/" + name)
		_, stderr, _ := runMode(t, string(src), false, true)
		if strings.Contains(stderr, "vm: ") {
			t.Errorf("%s: functions fell back to the tree walker:\n%s", name, stderr)
		}
	}
}

func BenchmarkFib(b *testing.B) {
	src := `package main
func fib(n int) int {
	if n < 2 {
		return n
	}
	return fib(n-1) + fib(n-2)
}
func main() { _ = fib(22) }
`
	for _, noVM := range []bool{false, true} {
		name := map[bool]string{false: "vm", true: "tree"}[noVM]
		b.Run(name, func(b *testing.B) {
			for i := 0; i < b.N; i++ {
				f, _ := parser.ParseFile([]byte(src))
				imp := types.NewStubImporter()
				info := types.NewInfo()
				pkg, _ := types.Check("main", f, &types.Config{Importer: imp}, info)
				in := interp.New(f, pkg, info, imp)
				in.NoVM = noVM
				in.Run()
			}
		})
	}
}

// TestMultiPackage runs examples/multi: a main package of two files that
// imports two local packages (one importing the other).
func TestMultiPackage(t *testing.T) {
	for _, noVM := range []bool{false, true} {
		prog, errs := loader.Load("../examples/multi")
		if len(errs) > 0 {
			t.Fatal(errs)
		}
		var out bytes.Buffer
		in := interp.NewProgram(prog.Files, prog.Pkgs, prog.Info, prog.Importer)
		in.Stdout, in.Stderr, in.NoVM = &out, &out, noVM
		if code := in.Run(); code != 0 {
			t.Fatalf("exit code %d: %s", code, out.String())
		}
		want := "rect(12) 13\n43 10 helped\n"
		if out.String() != want {
			t.Errorf("noVM=%v: got %q, want %q", noVM, out.String(), want)
		}
	}
}

// TestSelfHostedLexer runs the lexer written in fake-go (selfhost/) on the
// test programs and checks that it produces the same token stream as the
// Go lexer.
func TestSelfHostedLexer(t *testing.T) {
	files, _ := filepath.Glob("testdata/*.fg")
	bad := filepath.Join(t.TempDir(), "bad.fg")
	os.WriteFile(bad, []byte("package x\nvar s = \"abc\nvar c = 'ab'\n/* open\n0x\n"), 0o644)
	files = append(files, bad, "../selfhost/lexer/lexer.fg")
	prog, errs := loader.Load("../selfhost/lexmain")
	if len(errs) > 0 {
		t.Fatal(errs)
	}
	for _, f := range files {
		src, _ := os.ReadFile(f)
		toks, lerrs := lexer.Tokenize(src)
		var want strings.Builder
		for _, tk := range toks {
			fmt.Fprintf(&want, "%-8s %-12s %q\n", tk.Pos, tk.Type, tk.Literal)
		}
		var out, serr bytes.Buffer
		in := interp.NewProgram(prog.Files, prog.Pkgs, prog.Info, prog.Importer)
		in.Stdout, in.Stderr, in.Args = &out, &serr, []string{f}
		code := in.Run()
		if out.String() != want.String() {
			t.Errorf("%s: token streams differ", f)
		}
		if (code != 0) != (len(lerrs) > 0) || strings.Count(serr.String(), "\n") != len(lerrs) {
			t.Errorf("%s: exit %d, stderr %q, want %d errors", f, code, serr.String(), len(lerrs))
		}
	}
}

// TestSelfHostedParser runs the parser written in fake-go (selfhost/) on the
// test programs and the Go sources of the toolchain and compares the syntax
// trees and error messages with the Go parser.
func TestSelfHostedParser(t *testing.T) {
	files, _ := filepath.Glob("testdata/*.fg")
	more, _ := filepath.Glob("../*/*.go")
	for _, f := range more {
		if !strings.HasSuffix(f, "_test.go") && !strings.Contains(f, "selfhost") {
			files = append(files, f)
		}
	}
	bad := filepath.Join(t.TempDir(), "bad.fg")
	os.WriteFile(bad, []byte("package x\nfunc f( {\nvar = 3\nx := [\n"), 0o644)
	files = append(files, bad, "../selfhost/parser/parser.fg")
	prog, errs := loader.Load("../selfhost/parsemain")
	if len(errs) > 0 {
		t.Fatal(errs)
	}
	for _, f := range files {
		src, _ := os.ReadFile(f)
		tree, perrs := parser.ParseFile(src)
		want := ""
		if len(perrs) == 0 {
			want = ast.Dump(tree) + "\n"
		}
		var out, serr bytes.Buffer
		in := interp.NewProgram(prog.Files, prog.Pkgs, prog.Info, prog.Importer)
		in.Stdout, in.Stderr, in.Args = &out, &serr, []string{f}
		code := in.Run()
		if out.String() != want {
			t.Errorf("%s: syntax trees differ", f)
		}
		if (code != 0) != (len(perrs) > 0) || strings.Count(serr.String(), "\n") != len(perrs) {
			t.Errorf("%s: exit %d, stderr %q, want %d errors", f, code, serr.String(), len(perrs))
		}
	}
}

// TestSelfHostedChecker runs the type checker written in fake-go
// (selfhost/types) on the test programs and a corpus of erroneous programs and
// requires exactly the diagnostics of the Go type checker.
func TestSelfHostedChecker(t *testing.T) {
	files, _ := filepath.Glob("testdata/*.fg")
	more, _ := filepath.Glob("../selfhost/testdata/check/*.fg")
	ex, _ := filepath.Glob("../examples/*.fg")
	files = append(append(files, more...), ex...)
	prog, errs := loader.Load("../selfhost/checkmain")
	if len(errs) > 0 {
		t.Fatal(errs)
	}
	for _, f := range files {
		src, _ := os.ReadFile(f)
		var want strings.Builder
		tree, perrs := parser.ParseFile(src)
		for _, e := range perrs {
			fmt.Fprintf(&want, "%s:%v\n", f, e)
		}
		if len(perrs) == 0 {
			_, terrs := types.Check("main", tree, &types.Config{Importer: types.NewStubImporter()}, nil)
			for _, e := range terrs {
				fmt.Fprintf(&want, "%s:%v\n", f, e)
			}
		}
		var out, serr bytes.Buffer
		in := interp.NewProgram(prog.Files, prog.Pkgs, prog.Info, prog.Importer)
		in.Stdout, in.Stderr, in.Args = &out, &serr, []string{f}
		code := in.Run()
		if serr.String() != want.String() || (code != 0) != (want.Len() > 0) {
			t.Errorf("%s: exit %d\n got: %s\nwant: %s", f, code, serr.String(), want.String())
		}
	}
}

// TestSelfCheck is the self-hosting milestone: the fake-go toolchain, written
// in fake-go (selfhost/fakego), loads and type-checks its own source tree.
func TestSelfCheck(t *testing.T) {
	prog, errs := loader.Load("../selfhost/fakego")
	if len(errs) > 0 {
		t.Fatal(errs)
	}
	var out, serr bytes.Buffer
	in := interp.NewProgram(prog.Files, prog.Pkgs, prog.Info, prog.Importer)
	in.Stdout, in.Stderr, in.Args = &out, &serr, []string{"check", "../selfhost/fakego"}
	if code := in.Run(); code != 0 || serr.Len() > 0 {
		t.Fatalf("exit %d: %s", code, serr.String())
	}
	// and it reports errors like the Go implementation
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "main.fg"), []byte("package main\nfunc main() { x := 1 }\n"), 0o644)
	serr.Reset()
	in = interp.NewProgram(prog.Files, prog.Pkgs, prog.Info, prog.Importer)
	in.Stdout, in.Stderr, in.Args = &out, &serr, []string{"check", dir}
	if code := in.Run(); code != 1 || !strings.Contains(serr.String(), "declared and not used: x") {
		t.Fatalf("exit %d: %q", code, serr.String())
	}
}

// TestSelfHostedInterpreter runs every golden program on the interpreter
// written in fake-go (selfhost/interp, driven by selfhost/fakego), which itself
// runs on the Go interpreter, and requires the recorded output and exit code.
func TestSelfHostedInterpreter(t *testing.T) {
	prog, errs := loader.Load("../selfhost/fakego")
	if len(errs) > 0 {
		t.Fatal(errs)
	}
	files, _ := filepath.Glob("testdata/*.fg")
	for _, file := range files {
		t.Run(filepath.Base(file), func(t *testing.T) {
			want, _ := os.ReadFile(strings.TrimSuffix(file, ".fg") + ".out")
			wantCode := 0
			if b, err := os.ReadFile(strings.TrimSuffix(file, ".fg") + ".code"); err == nil {
				wantCode, _ = strconv.Atoi(strings.TrimSpace(string(b)))
			}
			var out, serr bytes.Buffer
			in := interp.NewProgram(prog.Files, prog.Pkgs, prog.Info, prog.Importer)
			in.Stdout, in.Stderr, in.Args = &out, &serr, []string{"run", file}
			code := in.Run()
			if out.String() != string(want) || code != wantCode {
				t.Errorf("exit %d (want %d)\n--- got ---\n%s\n--- want ---\n%s\nstderr: %s", code, wantCode, out.String(), want, serr.String())
			}
		})
	}
}

// TestSelfHostedFixedPoint goes one level deeper: the self-hosted toolchain
// runs the self-hosted toolchain, which type-checks a program.
func TestSelfHostedFixedPoint(t *testing.T) {
	if testing.Short() {
		t.Skip("slow")
	}
	prog, errs := loader.Load("../selfhost/fakego")
	if len(errs) > 0 {
		t.Fatal(errs)
	}
	var out, serr bytes.Buffer
	in := interp.NewProgram(prog.Files, prog.Pkgs, prog.Info, prog.Importer)
	in.Stdout, in.Stderr = &out, &serr
	in.Args = []string{"run", "../selfhost/fakego", "check", "../examples/fizzbuzz.fg"}
	if code := in.Run(); code != 0 || serr.Len() > 0 {
		t.Fatalf("exit %d: %s", code, serr.String())
	}
}
