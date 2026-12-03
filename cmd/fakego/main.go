// Command fakego is the fake-go toolchain entry point.
package main

import (
	"fmt"
	"io"
	"os"

	"github.com/xiaobaowan1988/fake-go/ast"
	"github.com/xiaobaowan1988/fake-go/interp"
	"github.com/xiaobaowan1988/fake-go/lexer"
	"github.com/xiaobaowan1988/fake-go/loader"
	"github.com/xiaobaowan1988/fake-go/parser"
	"github.com/xiaobaowan1988/fake-go/types"
)

const usage = `usage: fakego <command> [file]

commands:
  lex <file>    print the token stream of a source file ("-" reads stdin)
  parse <file>  print the syntax tree of a source file ("-" reads stdin)
  check <file|dir>  type-check a source file or package ("-" reads stdin)
  gc            walk through the garbage collector demos (package gc)
  run <file|dir> [args...]  type-check and run a program (a directory is one package)
`

func main() {
	if len(os.Args) < 2 {
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	switch os.Args[1] {
	case "gc":
		os.Exit(runGC())
	case "run":
		if len(os.Args) < 3 {
			fmt.Fprint(os.Stderr, usage)
			os.Exit(2)
		}
		os.Exit(runRun(os.Args[2], os.Args[3:]))
	case "lex", "parse", "check":
		if len(os.Args) != 3 {
			fmt.Fprint(os.Stderr, usage)
			os.Exit(2)
		}
		switch os.Args[1] {
		case "lex":
			os.Exit(runLex(os.Args[2]))
		case "parse":
			os.Exit(runParse(os.Args[2]))
		}
		os.Exit(runCheck(os.Args[2]))
	default:
		fmt.Fprintf(os.Stderr, "fakego: unknown command %q\n\n%s", os.Args[1], usage)
		os.Exit(2)
	}
}

func readSource(path string) ([]byte, error) {
	if path == "-" {
		return io.ReadAll(os.Stdin)
	}
	return os.ReadFile(path)
}

func runParse(path string) int {
	src, err := readSource(path)
	if err != nil {
		fmt.Fprintln(os.Stderr, "fakego:", err)
		return 1
	}
	f, errs := parser.ParseFile(src)
	if len(errs) == 0 {
		fmt.Println(ast.Dump(f))
		return 0
	}
	for _, e := range errs {
		fmt.Fprintf(os.Stderr, "%s:%v\n", path, e)
	}
	return 1
}

func runCheck(path string) int {
	if path == "-" {
		return runCheckStdin()
	}
	if _, errs := loader.Load(path); len(errs) > 0 {
		for _, e := range errs {
			fmt.Fprintln(os.Stderr, e)
		}
		return 1
	}
	return 0
}

func runCheckStdin() int {
	src, err := readSource("-")
	if err != nil {
		fmt.Fprintln(os.Stderr, "fakego:", err)
		return 1
	}
	f, perrs := parser.ParseFile(src)
	for _, e := range perrs {
		fmt.Fprintf(os.Stderr, "-:%v\n", e)
	}
	if len(perrs) > 0 {
		return 1
	}
	_, terrs := types.Check("main", f, &types.Config{Importer: types.NewStubImporter()}, nil)
	for _, e := range terrs {
		fmt.Fprintf(os.Stderr, "-:%v\n", e)
	}
	if len(terrs) > 0 {
		return 1
	}
	return 0
}

func runLex(path string) int {
	src, err := readSource(path)
	if err != nil {
		fmt.Fprintln(os.Stderr, "fakego:", err)
		return 1
	}
	toks, errs := lexer.Tokenize(src)
	for _, t := range toks {
		fmt.Printf("%-8s %-12s %q\n", t.Pos, t.Type, t.Literal)
	}
	for _, e := range errs {
		fmt.Fprintf(os.Stderr, "%s:%v\n", path, e)
	}
	if len(errs) > 0 {
		return 1
	}
	return 0
}

func runRun(path string, args []string) int {
	prog, errs := loader.Load(path)
	if len(errs) > 0 {
		for _, e := range errs {
			fmt.Fprintln(os.Stderr, e)
		}
		return 1
	}
	in := interp.NewProgram(prog.Files, prog.Pkgs, prog.Info, prog.Importer)
	in.Args = args
	in.NoVM = os.Getenv("FAKEGO_NOVM") != ""
	in.TraceVM = os.Getenv("FAKEGO_TRACEVM") != ""
	return in.Run()
}
