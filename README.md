# fake-go

A from-scratch re-invention of Go, written in Go. See the roadmap below.

## Layout

```
token/        token types, keywords, positions
lexer/        source text -> tokens (with automatic semicolon insertion)
ast/          syntax tree nodes, Inspect, Dump, ExprString
parser/       recursive-descent parser with error recovery
types/        type checker: types, scopes, constants, method sets, stub stdlib
interp/       tree-walking interpreter, fmt formatting, native stdlib
cmd/fakego/   command-line entry point
examples/     sample .fg programs
```

## Try it

```
go test ./...
go run ./cmd/fakego lex examples/hello.fg
go run ./cmd/fakego parse examples/hello.fg
go run ./cmd/fakego check examples/hello.fg
go run ./cmd/fakego run examples/fizzbuzz.fg
```

## Roadmap

- [x] 1a. Lexer
- [x] 1b. AST + recursive-descent parser (generics not yet supported)
- [x] 2. Type checker (no generics; see types/doc notes below)
- [x] 3. Tree-walking interpreter (no goroutines/channels yet; see below)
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
`fmt`, `errors`, `math`, `strings`, `strconv`, `os`, `sort`, `sync` and
`runtime`, declared as body-less fake-go source in `types/stub.go`; the
interpreter supplies their implementations (`interp/native.go`).

## Interpreter notes

`fakego run file.fg` parses, type-checks and executes a program. The
interpreter (`interp/`) walks the type-checked tree and relies on
`types.Info` for everything the syntax does not say:

- **Values** are plain Go values: `int64`/`uint64`/`float64`/`string`/`bool`,
  `*StructVal`, `*ArrayVal`, `Slice` (window onto a shared backing array),
  `*MapVal` (insertion ordered), closures, and `*Iface{type, value}` for
  interface values. Integer results are wrapped to the static width
  (`uint8(250)+10 == 4`).
- **Value semantics** of structs and arrays come from copying at every
  assignment, argument, return and composite-literal element (type-directed,
  so pointer fields are shared); a pointer to a struct is the struct object
  itself, other pointers are `*Cell` or `Ref{owner, index}`.
- **Interfaces** are boxed where the checker converts a concrete type to an
  interface, so `%T`, type switches and dynamic dispatch see the dynamic type.
  Method calls look methods up through the same embedding-aware lookup as the
  checker (`types.LookupFieldOrMethod`).
- **Control flow**: `defer`/`panic`/`recover` (with the "recover only in the
  deferred call" rule), runtime panics with Go's messages and exit code 2,
  labeled `break`/`continue`, `goto` within a block, `fallthrough`,
  per-iteration loop variables (Go 1.22), package-level initialisation by
  dependency (lazily forced), `init` functions.
- **fmt** implements the common verbs, flags, width/precision, `%v`/`%+v`/
  `%#v`, `Error()`/`String()` methods, and Go's `%!d(string=x)` error forms.

Testing is differential: `interp/testdata/*.fg` are also valid Go programs, and
their `.out` files were produced by the real Go toolchain, so the interpreter is
compared against Go itself (`go test ./interp`).

Known gaps (by design, for later stages): goroutines, channels and `select`
report "not supported yet" (stage 5); arguments of deferred *built-in* calls
are evaluated late; map iteration is insertion ordered rather than random;
no generics; speed is that of a tree walker (fib(27) takes about a second -
the bytecode VM in stage 6 is the fix).
