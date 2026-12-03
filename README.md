# fake-go

A from-scratch re-invention of Go, written in Go. See the roadmap below.

## Layout

```
token/        token types, keywords, positions
lexer/        source text -> tokens (with automatic semicolon insertion)
cmd/fakego/   command-line entry point
examples/     sample .fg programs
```

## Try it

```
go test ./...
go run ./cmd/fakego lex examples/hello.fg
```

## Roadmap

- [x] 1a. Lexer
- [ ] 1b. AST + recursive-descent parser
- [ ] 2. Type checker
- [ ] 3. Tree-walking interpreter
- [ ] 4. Interfaces and method sets
- [ ] 5. Goroutines, channels, select
- [ ] 6. Bytecode VM / codegen
- [ ] 7. Garbage collector
- [ ] 8. Standard library and toolchain
- [ ] 9. Self-hosting
