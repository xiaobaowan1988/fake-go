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
- [x] 1b. AST + recursive-descent parser
- [x] 2. Type checker (see notes below)
- [x] 3. Tree-walking interpreter
- [ ] 4. Interfaces and method sets
- [x] 5. Goroutines, channels, select, sync, virtual-clock time.Sleep
- [x] 6. Bytecode VM (hybrid: compiled functions + tree-walker fallback)
- [x] 7. Garbage collector (standalone teaching demo, package `gc`, `fakego gc`)
- [x] 8. Multi-file / multi-package programs (`loader`) and a larger stdlib subset
- [x] 9. Self-hosting: the whole toolchain (lexer, parser, checker, loader, interpreter, bytecode VM) runs on itself
- [x] 10. Generics: type parameters, constraints, inference, generic types and methods (by instantiation)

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

Not supported yet: method expressions (`T.Method`), dot imports,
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

Known gaps (by design, for later stages): arguments of deferred *built-in* calls
are evaluated late; map iteration is insertion ordered rather than random.

### Generics (stage 10)

Generics are implemented by *instantiation* (monomorphization) in the checker:
a generic function or type is kept as syntax; every distinct list of type
arguments gets a clone of the declaration (`ast.Clone*`) that is type-checked
as an ordinary declaration with the type-parameter names bound to the type
arguments. `Info.Instances` lists the instantiated functions and methods and
`Info.Insts` maps `F`, `pkg.F` or `F[T]` expressions to their instance, so the
interpreter and the bytecode VM only ever run concrete code and needed almost
no change.

Supported: type parameter lists on functions and types, constraints with
unions, `~T`, `comparable`, `any` and method sets, generic structs/slices/
maps/named types with methods (including recursive ones like `Tree[T]`),
explicit and partial instantiation, argument-based inference (untyped
constants default, `S ~[]E` core types give `E`), constraint checking, and
`cmp`, `slices`, `maps` stubs with natives that receive the type arguments.

Differences from Go: the body of a generic function is only checked when it
is instantiated and then against the concrete type arguments (so operations the
constraint does not allow are accepted); inference from assignment context
and generic aliases are not supported; `maps.Keys`/`slices.Sorted` need
range-over-func and are missing.

### Garbage collector demo (stage 7)

The interpreter lets Go's own collector manage memory, so package `gc` is a
self-contained simulation for learning: a fixed-size heap of objects with
pointer fields and roots, with (1) stop-the-world mark-sweep, (2) incremental
tri-color marking with a Dijkstra insertion write barrier (a test shows a live
object being lost without the barrier), allocate-black, and root re-scanning,
and (3) Cheney's copying collector on raw word memory with forwarding
addresses. Tests check safety against an independent reachability oracle under
a randomized mutator. Run `go run ./cmd/fakego gc` for a narrated walk-through.

### Concurrency (stage 5)

Goroutines are real Go goroutines, but a baton (`interp/sched.go`) lets only
one run at a time and hands it over only when the running one blocks or exits.
There is no preemption, so interpreter state needs no locks, runs are
deterministic, and deadlock detection is exact: nothing runnable and nothing
sleeping means `fatal error: all goroutines are asleep - deadlock!`. Channels
(buffered/unbuffered, close, `range`, nil channels), `select` (with `default`
and send cases; the first ready case wins instead of a random one), `sync`
(`Mutex`, `RWMutex`, `WaitGroup`, `Once`), `runtime.Gosched` and `time.Sleep`
work. `time.Sleep` uses a virtual clock that jumps ahead when all goroutines
are idle, so sleeping programs run instantly. A panic in any goroutine ends the
program with exit code 2, like Go.

### Bytecode VM (stage 6)

`interp/vm_compile.go` compiles the body of every top-level function and
method into code for a stack machine (`interp/vm_run.go`): locals are numbered
slots, `int` arithmetic and comparisons have dedicated opcodes, control flow is
jumps, and assignment targets with operands (`a[i]`, `p.f`, `*p`) go through a
`loc` value. Calls, method dispatch, conversions, formatting, natives and the
scheduler are shared with the tree walker.

Variables captured by function literals (or whose address is taken) live in
heap cells held in their slot, and a closure receives the cells it uses as free
variables; `for` loop variables get a fresh cell per iteration. `defer`,
`recover`, `go`, channels, `select`, type switches, method values, labeled
`break`/`continue` and `fallthrough` are compiled too, reusing the tree
walker's panic, frame and scheduler machinery.

It is still a *hybrid*: the compiler gives up on a few corner
cases such as deferring a built-in other than `close`), and that function keeps
running in the tree walker. Compiled and interpreted functions call each other
freely, so every program works. fib(27) + a 2M-iteration loop: 1.24s -> 0.23s.
`FAKEGO_NOVM=1` turns the VM off, `FAKEGO_TRACEVM=1` lists the functions that
fell back. All golden tests run in both modes (`go test ./interp`), and
`vm.fg` / `vmclosure.fg` must compile completely.

## Programs, packages and the standard library (stage 8)

`fakego run` and `fakego check` accept a `.fg` file or a directory. A directory
is one package: all its `.fg` files (except `*_test.fg`) are merged into a
single checked package. Imports below the module path declared in the nearest
`go.mod` load the matching sub-directory as another package (dependencies are
checked first, import cycles are reported, unexported names are inaccessible);
everything else comes from the built-in stub library. All packages share one
`types.Info`, and `interp.NewProgram` initializes their globals and `init`
functions in dependency order. See `examples/multi`. Each file of a package is
parsed with its own line range (`parser.ParseFileAt`), so positions in the
merged package identify the file and errors are reported as `file:line:col`.

The stub library (declared in `types/stub.go`, implemented by natives in
`interp/native*.go`) now covers `fmt` (including `Fprint*`), `errors`, `io`,
`bufio` (Scanner with lines/words/runes or a custom split function, Reader.ReadString, Writer), `os`
(Stdin/Stdout/Stderr, ReadFile, WriteFile, Getenv, Exit), `strings`
(+ Reader, Builder), `strconv`, `math`, `sort` (including `sort.Sort` over any
`sort.Interface`), `sync`, `time` (Now/Since/Sub on the virtual clock),
`unicode` and `unicode/utf8`. `testdata/stdlib.fg` is checked against real Go.

## Self-hosting (stage 9, in progress)

`selfhost/` holds the compiler front end written in fake-go itself: `token`,
`lexer`, `ast` and `parser` are the Go packages copied almost verbatim (only the
import paths change) and run under the interpreter. `selfhost/lexmain` and
`selfhost/parsemain` are drivers that print exactly what `fakego lex` and
`fakego parse` print:

    fakego run selfhost/parsemain examples/fizzbuzz.fg

`TestSelfHostedLexer` and `TestSelfHostedParser` run them over the test
programs and the toolchain's own Go sources and require byte-identical token
streams, syntax trees and error messages. The only non-fake-go piece is
`ast.Dump`: the language has no reflection, so it is declared without a body
(allowed by the loader, like assembly stubs in Go) and implemented natively in
`interp/native_dump.go`, walking interpreter values by their static types.
Getting here also fixed a real interpreter bug (`append(nilSlice)`).

### Self-hosted type checker and loader

`selfhost/types` is the type checker and `selfhost/loader` the package loader,
also copied from Go; `selfhost/checkmain` checks one file and
`selfhost/fakego check <file|dir>` is the whole `fakego check` command in
fake-go. `TestSelfHostedChecker` requires byte-identical diagnostics with the
Go checker on 219 programs (the checker's own error table, test programs,
examples), and `TestSelfCheck` is the milestone: the fake-go toolchain, running
on the fake-go interpreter, loads and type-checks **its own source tree**
(about 8,000 lines across token, lexer, ast, parser, types, loader and main)
in about a second.

To make that possible the stub library gained `go/constant`, `go/token`
(constants are opaque values backed by Go's `go/constant`, see
`interp/native_const.go`), `path/filepath`, `os.ReadDir/Stat` and
`strconv.Unquote`, and `ast.Inspect` is a native like `ast.Dump`.
`selfhost/sync.sh` regenerates the copies from the Go sources. Self-hosting also
found a VM bug: a fresh aggregate variable defined in a loop reused the previous
iteration's object, so `&v` pointers aliased (`testdata/aggloop.fg`).

### Self-hosted interpreter

`selfhost/interp` is the interpreter itself (tree walker, bytecode compiler and
VM, scheduler, natives) copied from `interp/`, and `selfhost/fakego` now has
`check` and `run`:

    fakego run selfhost/fakego run examples/fizzbuzz.fg

runs fizzbuzz on the interpreter written in fake-go, which runs on the Go
interpreter. `TestSelfHostedInterpreter` runs all golden programs that way
(goroutines, deadlock detection, panics and exit codes, the bytecode VM
included) and `TestSelfHostedFixedPoint` goes one level deeper (the self-hosted
toolchain running the self-hosted toolchain). Each level costs roughly 20-50x
(fizzbuzz two levels deep takes about a minute).

To get there the interpreter's own source had to stay within the language: it
no longer uses the built-in `min`, and the stub library gained `strings.Map`,
`unicode.ToTitle`, `sort.Search`, `strconv.QuoteRune/FormatUint`.
The only parts that are not plain copies are `ast.Dump`/`ast.Inspect` and
`go/constant`, which the Go host provides natively (no reflection, no big
numbers in this language). Run `selfhost/sync.sh` after changing a mirrored Go
package.
