package lexer

import (
	"strings"
	"testing"

	"github.com/xiaobaowan1988/fake-go/token"
)

type tl struct {
	typ token.Type
	lit string
}

func scan(t *testing.T, src string) ([]tl, []Error) {
	t.Helper()
	toks, errs := Tokenize([]byte(src))
	var out []tl
	for _, tok := range toks {
		if tok.Type == token.EOF {
			break
		}
		out = append(out, tl{tok.Type, tok.Literal})
	}
	return out, errs
}

func TestTokens(t *testing.T) {
	tests := []struct {
		name string
		src  string
		want []tl
	}{
		{"hello", "package main\n\nfunc main() {\n\tprintln(\"hi\")\n}\n", []tl{
			{token.PACKAGE, "package"}, {token.IDENT, "main"}, {token.SEMICOLON, "\n"},
			{token.FUNC, "func"}, {token.IDENT, "main"}, {token.LPAREN, "("}, {token.RPAREN, ")"}, {token.LBRACE, "{"},
			{token.IDENT, "println"}, {token.LPAREN, "("}, {token.STRING, `"hi"`}, {token.RPAREN, ")"}, {token.SEMICOLON, "\n"},
			{token.RBRACE, "}"}, {token.SEMICOLON, "\n"},
		}},
		{"operators", "+ - * / % & | ^ << >> &^ += -= *= /= %= &= |= ^= <<= >>= &^= && || <- ++ -- == < > = ! ~ != <= >= := ... ( ) [ ] { } , . ; :",
			[]tl{
				{token.ADD, "+"}, {token.SUB, "-"}, {token.MUL, "*"}, {token.QUO, "/"}, {token.REM, "%"},
				{token.AND, "&"}, {token.OR, "|"}, {token.XOR, "^"}, {token.SHL, "<<"}, {token.SHR, ">>"}, {token.AND_NOT, "&^"},
				{token.ADD_ASSIGN, "+="}, {token.SUB_ASSIGN, "-="}, {token.MUL_ASSIGN, "*="}, {token.QUO_ASSIGN, "/="},
				{token.REM_ASSIGN, "%="}, {token.AND_ASSIGN, "&="}, {token.OR_ASSIGN, "|="}, {token.XOR_ASSIGN, "^="},
				{token.SHL_ASSIGN, "<<="}, {token.SHR_ASSIGN, ">>="}, {token.AND_NOT_ASSIGN, "&^="},
				{token.LAND, "&&"}, {token.LOR, "||"}, {token.ARROW, "<-"}, {token.INC, "++"}, {token.DEC, "--"},
				{token.EQL, "=="}, {token.LSS, "<"}, {token.GTR, ">"}, {token.ASSIGN, "="}, {token.NOT, "!"}, {token.TILDE, "~"},
				{token.NEQ, "!="}, {token.LEQ, "<="}, {token.GEQ, ">="}, {token.DEFINE, ":="}, {token.ELLIPSIS, "..."},
				{token.LPAREN, "("}, {token.RPAREN, ")"}, {token.LBRACK, "["}, {token.RBRACK, "]"},
				{token.LBRACE, "{"}, {token.RBRACE, "}"}, {token.COMMA, ","}, {token.PERIOD, "."},
				{token.SEMICOLON, ";"}, {token.COLON, ":"},
			}},
		{"numbers", "0 42 1_000 0x1F 0b101 0o17 3.14 .5 1e9 2.5E-3 7.",
			[]tl{
				{token.INT, "0"}, {token.INT, "42"}, {token.INT, "1_000"}, {token.INT, "0x1F"}, {token.INT, "0b101"},
				{token.INT, "0o17"}, {token.FLOAT, "3.14"}, {token.FLOAT, ".5"}, {token.FLOAT, "1e9"},
				{token.FLOAT, "2.5E-3"}, {token.FLOAT, "7."}, {token.SEMICOLON, "EOF"},
			}},
		{"strings", "\"a\\n\\\"b\" `raw\nline` 'x' '\\n' '世' \"héllo\"",
			[]tl{
				{token.STRING, `"a\n\"b"`}, {token.STRING, "`raw\nline`"}, {token.CHAR, "'x'"},
				{token.CHAR, `'\n'`}, {token.CHAR, "'世'"}, {token.STRING, `"héllo"`}, {token.SEMICOLON, "EOF"},
			}},
		{"keywords", "for range go chan select defer fallthrough forx",
			[]tl{
				{token.FOR, "for"}, {token.RANGE, "range"}, {token.GO, "go"}, {token.CHAN, "chan"},
				{token.SELECT, "select"}, {token.DEFER, "defer"}, {token.FALLTHROUGH, "fallthrough"},
				{token.IDENT, "forx"}, {token.SEMICOLON, "EOF"},
			}},
		{"unicode ident", "变量 := _x1", []tl{
			{token.IDENT, "变量"}, {token.DEFINE, ":="}, {token.IDENT, "_x1"}, {token.SEMICOLON, "EOF"},
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, errs := scan(t, tt.src)
			if len(errs) > 0 {
				t.Fatalf("unexpected errors: %v", errs)
			}
			if len(got) != len(tt.want) {
				t.Fatalf("got %d tokens, want %d\ngot:  %v\nwant: %v", len(got), len(tt.want), got, tt.want)
			}
			for i := range got {
				if got[i] != tt.want[i] {
					t.Errorf("token %d: got %v %q, want %v %q", i, got[i].typ, got[i].lit, tt.want[i].typ, tt.want[i].lit)
				}
			}
		})
	}
}

func TestSemicolonInsertion(t *testing.T) {
	tests := []struct{ src, want string }{
		{"a\nb", "IDENT ; IDENT ;"},
		{"return\n", "return ;"},
		{"x++\ny--\n", "IDENT ++ ; IDENT -- ;"},
		{"f(a)\n", "IDENT ( IDENT ) ;"},
		{"a[0]\n", "IDENT [ INT ] ;"},
		{"}\n", "} ;"},
		{"1 +\n2\n", "INT + INT ;"},            // no semicolon after an operator
		{"f(\na,\n)\n", "IDENT ( IDENT , ) ;"}, // none after ( or ,
		{"a // c\nb", "IDENT ; IDENT ;"},
		{"a /* x */ b", "IDENT IDENT ;"},
		{"a /* x\ny */ b", "IDENT ; IDENT ;"},
		{"\"s\"\n", "STRING ;"},
		{"break\ncontinue\n", "break ; continue ;"},
		{"if\n", "if"},               // keywords like if get no semicolon
		{"a;\nb", "IDENT ; IDENT ;"}, // explicit ';' resets insertion
		{"a // c", "IDENT ;"},        // line comment then EOF
	}
	for _, tt := range tests {
		got, errs := scan(t, tt.src)
		if len(errs) > 0 {
			t.Errorf("%q: errors %v", tt.src, errs)
			continue
		}
		var parts []string
		for _, x := range got {
			parts = append(parts, x.typ.String())
		}
		if s := strings.Join(parts, " "); s != tt.want {
			t.Errorf("%q: got %q, want %q", tt.src, s, tt.want)
		}
	}
}

func TestPositions(t *testing.T) {
	toks, _ := Tokenize([]byte("ab := 1\n  cd"))
	want := []struct {
		typ  token.Type
		line int
		col  int
	}{
		{token.IDENT, 1, 1}, {token.DEFINE, 1, 4}, {token.INT, 1, 7}, {token.SEMICOLON, 1, 8},
		{token.IDENT, 2, 3}, {token.SEMICOLON, 2, 5}, {token.EOF, 2, 5},
	}
	if len(toks) != len(want) {
		t.Fatalf("got %d tokens: %v", len(toks), toks)
	}
	for i, w := range want {
		g := toks[i]
		if g.Type != w.typ || g.Pos.Line != w.line || g.Pos.Col != w.col {
			t.Errorf("token %d: got %v at %v, want %v at %d:%d", i, g.Type, g.Pos, w.typ, w.line, w.col)
		}
	}
}

func TestErrors(t *testing.T) {
	tests := []struct{ src, msg string }{
		{`"abc`, "string literal not terminated"},
		{"\"abc\ndef\"", "string literal not terminated"},
		{"`abc", "raw string literal not terminated"},
		{"'ab'", "invalid character literal"},
		{"''", "invalid character literal"},
		{"'a", "character literal not terminated"},
		{`"\q"`, "unknown escape sequence"},
		{`"\xZZ"`, "invalid escape sequence"},
		{"/* abc", "comment not terminated"},
		{"0x", "no digits after base prefix"},
		{"1e", "exponent has no digits"},
		{"12abc", "invalid character"},
		{"@", "invalid character '@'"},
	}
	for _, tt := range tests {
		_, errs := scan(t, tt.src)
		if len(errs) == 0 {
			t.Errorf("%q: expected an error containing %q", tt.src, tt.msg)
			continue
		}
		if !strings.Contains(errs[0].Msg, tt.msg) {
			t.Errorf("%q: got error %q, want it to contain %q", tt.src, errs[0].Msg, tt.msg)
		}
	}
}

func TestEOFRepeats(t *testing.T) {
	l := New(nil)
	for i := 0; i < 3; i++ {
		if tok := l.Next(); tok.Type != token.EOF {
			t.Fatalf("call %d: got %v, want EOF", i, tok.Type)
		}
	}
}
