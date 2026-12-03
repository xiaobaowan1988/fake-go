// Command fakego is the fake-go toolchain entry point.
package main

import (
	"fmt"
	"io"
	"os"

	"github.com/xiaobaowan1988/fake-go/ast"
	"github.com/xiaobaowan1988/fake-go/interp"
	"github.com/xiaobaowan1988/fake-go/lexer"
	"github.com/xiaobaowan1988/fake-go/parser"
	"github.com/xiaobaowan1988/fake-go/types"
)

const usage = `usage: fakego <command> [file]

commands:
  lex <file>    print the token stream of a source file ("-" reads stdin)
  parse <file>  print the syntax tree of a source file ("-" reads stdin)
  check <file>  type-check a source file ("-" reads stdin)
  run <file> [args...]  type-check and run a program
`

func main() {
	if len(os.Args) < 2 {
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	switch os.Args[1] {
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
	src, err := readSource(path)
	if err != nil {
		fmt.Fprintln(os.Stderr, "fakego:", err)
		return 1
	}
	f, perrs := parser.ParseFile(src)
	for _, e := range perrs {
		fmt.Fprintf(os.Stderr, "%s:%v\n", path, e)
	}
	if len(perrs) > 0 {
		return 1
	}
	_, terrs := types.Check("main", f, &types.Config{Importer: types.NewStubImporter()}, nil)
	for _, e := range terrs {
		fmt.Fprintf(os.Stderr, "%s:%v\n", path, e)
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
	src, err := readSource(path)
	if err != nil {
		fmt.Fprintln(os.Stderr, "fakego:", err)
		return 1
	}
	f, perrs := parser.ParseFile(src)
	for _, e := range perrs {
		fmt.Fprintf(os.Stderr, "%s:%v\n", path, e)
	}
	if len(perrs) > 0 {
		return 1
	}
	imp := types.NewStubImporter()
	info := types.NewInfo()
	pkg, terrs := types.Check("main", f, &types.Config{Importer: imp}, info)
	for _, e := range terrs {
		fmt.Fprintf(os.Stderr, "%s:%v\n", path, e)
	}
	if len(terrs) > 0 {
		return 1
	}
	in := interp.New(f, pkg, info, imp)
	in.Args = args
	in.NoVM = os.Getenv("FAKEGO_NOVM") != ""
	in.TraceVM = os.Getenv("FAKEGO_TRACEVM") != ""
	return in.Run()
}
