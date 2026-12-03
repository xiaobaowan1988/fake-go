# fake-go

A from-scratch re-invention of Go, written in Go. See the roadmap below.

## Layout

```
token/        token types, keywords, positions
lexer/        source text -> tokens (with automatic semicolon insertion)
ast/          syntax tree nodes, Inspect, Dump, ExprString
parser/       recursive-descent parser with error recovery
types/        type checker: types, scopes, constants, method sets, stub stdlib
cmd/fakego/   command-line entry point
examples/     sample .fg programs
```

## Try it

```
go test ./...
go run ./cmd/fakego lex examples/hello.fg
go run ./cmd/fakego parse examples/hello.fg
go run ./cmd/fakego check examples/hello.fg
```

## Roadmap

- [x] 1a. Lexer
- [x] 1b. AST + recursive-descent parser (generics not yet supported)
- [x] 2. Type checker (no generics; see types/doc notes below)
- [ ] 3. Tree-walking interpreter
- [ ] 4. Interfaces and method sets
- [ ] 5. Goroutines, channels, select
- [ ] 6. Bytecode VM / codegen
- [ ] 7. Garbage collector
- [ ] 8. Standard library and toolchain
- [ ] 9. Self-hosting

## Type checker notes

`types.Check` annotates the tree through `types.Info`: the type (and constant
value) of every expression, the object every identifier defines or uses,
field/method selections with their embedding path, and the implicit variable
of each type-switch clause. The interpreter in the next stage builds on that.

Supported: constants with arbitrary precision and `iota`, untyped-constant
conversion, structs with embedding and promotion, methods and method sets,
structural interfaces, closures, labels, `goto`, type switches, `select`,
terminating-statement analysis ("missing return"), unused variables, imports
and labels.

Not supported yet: generics, method expressions (`T.Method`), dot imports,
init-order analysis of package-level variables, `unsafe`, complex numbers.
Untyped constants shifted by a non-constant count become `int` instead of
taking the type of their context.

Imports resolve through an `Importer`. `types.NewStubImporter()` provides
`fmt`, `errors`, `math`, `strings`, `os`, `sort` and `sync`, declared as
body-less fake-go source in `types/stub.go`; the runtime will supply their
implementations later.
