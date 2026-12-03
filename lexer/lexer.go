// Package lexer turns fake-go source text into tokens.
//
// It follows Go's rule for automatic semicolon insertion: when a line's final
// token is an identifier, a literal, one of the keywords break, continue,
// fallthrough or return, or one of ++ -- ) ] }, a semicolon is inserted after
// it.
package lexer

import (
	"fmt"
	"unicode"
	"unicode/utf8"

	"github.com/xiaobaowan1988/fake-go/token"
)

const eof = -1

// Error is a lexical error with its position.
type Error struct {
	Pos token.Pos
	Msg string
}

func (e Error) Error() string { return fmt.Sprintf("%s: %s", e.Pos, e.Msg) }

// Lexer scans source text. Create one with New.
type Lexer struct {
	src    []byte
	offset int  // byte offset of ch
	next   int  // byte offset after ch
	ch     rune // current character, or eof
	width  int  // byte width of ch
	line   int  // line of ch (1-based)
	col    int  // column of ch (1-based, bytes)

	insertSemi bool
	errs       []Error
}

// New returns a Lexer for src.
func New(src []byte) *Lexer { return NewAt(src, 0) }

// NewAt is New with line numbers starting at lineBase+1. The loader gives
// each file of a package its own line range so that positions in the merged
// package identify the file.
func NewAt(src []byte, lineBase int) *Lexer {
	l := &Lexer{src: src, line: lineBase + 1, col: 1}
	l.advance()
	return l
}

// Errors returns the lexical errors found so far.
func (l *Lexer) Errors() []Error { return l.errs }

// DropErrors forgets the errors found so far. The parser calls it on a copy
// of the lexer when peeking ahead.
func (l *Lexer) DropErrors() { l.errs = nil }

// Tokenize scans all of src and returns every token up to and including EOF,
// together with any lexical errors.
func Tokenize(src []byte) ([]token.Token, []Error) {
	l := New(src)
	var toks []token.Token
	for {
		t := l.Next()
		toks = append(toks, t)
		if t.Type == token.EOF {
			return toks, l.errs
		}
	}
}

func (l *Lexer) advance() {
	if l.ch == '\n' {
		l.line++
		l.col = 1
	} else {
		l.col += l.width
	}
	l.offset = l.next
	if l.offset >= len(l.src) {
		l.ch, l.width = eof, 0
		return
	}
	r, w := rune(l.src[l.offset]), 1
	if r >= utf8.RuneSelf {
		r, w = utf8.DecodeRune(l.src[l.offset:])
		if r == utf8.RuneError && w == 1 {
			l.errorAt(l.pos(), "invalid UTF-8 encoding")
		}
	}
	l.ch, l.width = r, w
	l.next = l.offset + w
}

// peek returns the byte n bytes after the current character's start
// (n=1 is the byte right after a 1-byte ch), or 0 at end of input.
func (l *Lexer) peek(n int) byte {
	if i := l.offset + n; i < len(l.src) {
		return l.src[i]
	}
	return 0
}

func (l *Lexer) pos() token.Pos { return token.Pos{Line: l.line, Col: l.col} }

func (l *Lexer) errorAt(p token.Pos, format string, args ...any) {
	l.errs = append(l.errs, Error{Pos: p, Msg: fmt.Sprintf(format, args...)})
}

// Next returns the next token. After the input is exhausted it keeps
// returning EOF.
func (l *Lexer) Next() token.Token {
	// Skip whitespace and comments; a newline (or a comment that spans one)
	// produces a semicolon if one is pending.
skip:
	for {
		switch l.ch {
		case ' ', '\t', '\r':
			l.advance()
		case '\n':
			if l.insertSemi {
				return l.autoSemi("\n")
			}
			l.advance()
		case '/':
			switch l.peek(1) {
			case '/':
				for l.ch != '\n' && l.ch != eof {
					l.advance()
				}
			case '*':
				p := l.pos()
				hadNewline, ok := l.skipBlockComment()
				if !ok {
					l.errorAt(p, "comment not terminated")
					return token.Token{Type: token.ILLEGAL, Literal: "/*", Pos: p}
				}
				if hadNewline && l.insertSemi {
					l.insertSemi = false
					return token.Token{Type: token.SEMICOLON, Literal: "\n", Pos: p}
				}
			default:
				break skip
			}
		default:
			break skip
		}
	}

	if l.ch == eof {
		if l.insertSemi {
			return l.autoSemi("EOF")
		}
		return token.Token{Type: token.EOF, Pos: l.pos()}
	}

	start, p := l.offset, l.pos()
	var typ token.Type
	insertSemi := false

	switch ch := l.ch; {
	case isLetter(ch):
		l.scanIdent()
		typ = token.Lookup(string(l.src[start:l.offset]))
		switch typ {
		case token.IDENT, token.BREAK, token.CONTINUE, token.FALLTHROUGH, token.RETURN:
			insertSemi = true
		}
	case isDigit(ch) || (ch == '.' && isDigit(rune(l.peek(1)))):
		typ = l.scanNumber(p)
		insertSemi = true // even a malformed literal ends its line
	default:
		l.advance() // consume ch
		switch ch {
		case '"':
			typ = l.scanString(p)
			insertSemi = true // even a malformed literal ends its line
		case '`':
			typ = l.scanRawString(p)
			insertSemi = true // even a malformed literal ends its line
		case '\'':
			typ = l.scanChar(p)
			insertSemi = true // even a malformed literal ends its line
		case '(':
			typ = token.LPAREN
		case ')':
			typ, insertSemi = token.RPAREN, true
		case '[':
			typ = token.LBRACK
		case ']':
			typ, insertSemi = token.RBRACK, true
		case '{':
			typ = token.LBRACE
		case '}':
			typ, insertSemi = token.RBRACE, true
		case ',':
			typ = token.COMMA
		case ';':
			typ = token.SEMICOLON
		case '~':
			typ = token.TILDE
		case '.':
			typ = token.PERIOD
			if l.ch == '.' && l.peek(1) == '.' {
				l.advance()
				l.advance()
				typ = token.ELLIPSIS
			}
		case ':':
			typ = l.switch2(token.COLON, '=', token.DEFINE)
		case '=':
			typ = l.switch2(token.ASSIGN, '=', token.EQL)
		case '!':
			typ = l.switch2(token.NOT, '=', token.NEQ)
		case '*':
			typ = l.switch2(token.MUL, '=', token.MUL_ASSIGN)
		case '/':
			typ = l.switch2(token.QUO, '=', token.QUO_ASSIGN)
		case '%':
			typ = l.switch2(token.REM, '=', token.REM_ASSIGN)
		case '^':
			typ = l.switch2(token.XOR, '=', token.XOR_ASSIGN)
		case '+':
			typ = l.switch3(token.ADD, '=', token.ADD_ASSIGN, '+', token.INC)
			insertSemi = typ == token.INC
		case '-':
			typ = l.switch3(token.SUB, '=', token.SUB_ASSIGN, '-', token.DEC)
			insertSemi = typ == token.DEC
		case '|':
			typ = l.switch3(token.OR, '=', token.OR_ASSIGN, '|', token.LOR)
		case '&':
			if l.ch == '^' {
				l.advance()
				typ = l.switch2(token.AND_NOT, '=', token.AND_NOT_ASSIGN)
			} else {
				typ = l.switch3(token.AND, '=', token.AND_ASSIGN, '&', token.LAND)
			}
		case '<':
			if l.ch == '<' {
				l.advance()
				typ = l.switch2(token.SHL, '=', token.SHL_ASSIGN)
			} else {
				typ = l.switch3(token.LSS, '=', token.LEQ, '-', token.ARROW)
			}
		case '>':
			if l.ch == '>' {
				l.advance()
				typ = l.switch2(token.SHR, '=', token.SHR_ASSIGN)
			} else {
				typ = l.switch2(token.GTR, '=', token.GEQ)
			}
		default:
			if ch != eof {
				l.errorAt(p, "invalid character %q", ch)
			}
			typ = token.ILLEGAL
		}
	}

	l.insertSemi = insertSemi
	return token.Token{Type: typ, Literal: string(l.src[start:l.offset]), Pos: p}
}

func (l *Lexer) autoSemi(lit string) token.Token {
	l.insertSemi = false
	p := l.pos()
	if lit == "\n" {
		l.advance() // consume the newline
	}
	return token.Token{Type: token.SEMICOLON, Literal: lit, Pos: p}
}

// switch2 is called after the first character of an operator was consumed.
func (l *Lexer) switch2(a token.Type, c rune, b token.Type) token.Type {
	if l.ch == c {
		l.advance()
		return b
	}
	return a
}

func (l *Lexer) switch3(a token.Type, c1 rune, b1 token.Type, c2 rune, b2 token.Type) token.Type {
	switch l.ch {
	case c1:
		l.advance()
		return b1
	case c2:
		l.advance()
		return b2
	}
	return a
}

// skipBlockComment skips a /* */ comment starting at the current '/'.
func (l *Lexer) skipBlockComment() (hadNewline, terminated bool) {
	l.advance() // '/'
	l.advance() // '*'
	for l.ch != eof {
		if l.ch == '\n' {
			hadNewline = true
		}
		if l.ch == '*' && l.peek(1) == '/' {
			l.advance()
			l.advance()
			return hadNewline, true
		}
		l.advance()
	}
	return hadNewline, false
}

func (l *Lexer) scanIdent() {
	for isLetter(l.ch) || isDigit(l.ch) {
		l.advance()
	}
}

func (l *Lexer) digits(isValid func(rune) bool) int {
	n := 0
	for isValid(l.ch) || l.ch == '_' {
		if l.ch != '_' {
			n++
		}
		l.advance()
	}
	return n
}

func (l *Lexer) scanNumber(p token.Pos) token.Type {
	typ := token.INT
	if l.ch == '0' {
		var valid func(rune) bool
		switch l.peek(1) {
		case 'x', 'X':
			valid = isHexDigit
		case 'b', 'B':
			valid = isDigit
		case 'o', 'O':
			valid = isDigit
		}
		if valid != nil {
			l.advance()
			l.advance()
			if l.digits(valid) == 0 {
				l.errorAt(p, "number has no digits after base prefix")
				return token.ILLEGAL
			}
			return l.checkNumberEnd(p, typ)
		}
	}
	l.digits(isDigit)
	if l.ch == '.' {
		typ = token.FLOAT
		l.advance()
		l.digits(isDigit)
	}
	if l.ch == 'e' || l.ch == 'E' {
		typ = token.FLOAT
		l.advance()
		if l.ch == '+' || l.ch == '-' {
			l.advance()
		}
		if l.digits(isDigit) == 0 {
			l.errorAt(p, "exponent has no digits")
			return token.ILLEGAL
		}
	}
	return l.checkNumberEnd(p, typ)
}

// checkNumberEnd rejects things like "12abc" that glue a letter onto a number.
func (l *Lexer) checkNumberEnd(p token.Pos, typ token.Type) token.Type {
	if isLetter(l.ch) {
		l.errorAt(p, "invalid character %q in number literal", l.ch)
		for isLetter(l.ch) || isDigit(l.ch) {
			l.advance()
		}
		return token.ILLEGAL
	}
	return typ
}

// scanString is called after the opening quote was consumed.
func (l *Lexer) scanString(p token.Pos) token.Type {
	ok := true
	for {
		switch l.ch {
		case '"':
			l.advance()
			return boolType(ok, token.STRING)
		case '\n', eof:
			l.errorAt(p, "string literal not terminated")
			return token.ILLEGAL
		case '\\':
			if !l.scanEscape('"') {
				ok = false
			}
		default:
			l.advance()
		}
	}
}

// scanChar is called after the opening quote was consumed.
func (l *Lexer) scanChar(p token.Pos) token.Type {
	ok, n := true, 0
	for {
		switch l.ch {
		case '\'':
			l.advance()
			if n != 1 && ok {
				l.errorAt(p, "invalid character literal (must contain exactly one character)")
				ok = false
			}
			return boolType(ok, token.CHAR)
		case '\n', eof:
			l.errorAt(p, "character literal not terminated")
			return token.ILLEGAL
		case '\\':
			if !l.scanEscape('\'') {
				ok = false
			}
			n++
		default:
			l.advance()
			n++
		}
	}
}

// scanRawString is called after the opening backquote was consumed.
func (l *Lexer) scanRawString(p token.Pos) token.Type {
	for l.ch != '`' {
		if l.ch == eof {
			l.errorAt(p, "raw string literal not terminated")
			return token.ILLEGAL
		}
		l.advance()
	}
	l.advance()
	return token.STRING
}

// scanEscape consumes a backslash escape sequence; quote is the quote
// character that may be escaped.
func (l *Lexer) scanEscape(quote rune) bool {
	p := l.pos()
	l.advance() // backslash
	var n int
	var valid func(rune) bool
	switch l.ch {
	case 'a', 'b', 'f', 'n', 'r', 't', 'v', '\\', quote:
		l.advance()
		return true
	case '0', '1', '2', '3', '4', '5', '6', '7':
		n, valid = 3, func(r rune) bool { return '0' <= r && r <= '7' }
	case 'x':
		l.advance()
		n, valid = 2, isHexDigit
	case 'u':
		l.advance()
		n, valid = 4, isHexDigit
	case 'U':
		l.advance()
		n, valid = 8, isHexDigit
	case eof:
		return false // the caller reports the unterminated literal
	default:
		l.errorAt(p, "unknown escape sequence")
		l.advance()
		return false
	}
	for ; n > 0; n-- {
		if !valid(l.ch) {
			l.errorAt(p, "invalid escape sequence")
			return false
		}
		l.advance()
	}
	return true
}

func boolType(ok bool, t token.Type) token.Type {
	if ok {
		return t
	}
	return token.ILLEGAL
}

func isLetter(r rune) bool {
	return 'a' <= r && r <= 'z' || 'A' <= r && r <= 'Z' || r == '_' ||
		r >= utf8.RuneSelf && unicode.IsLetter(r)
}

func isDigit(r rune) bool { return '0' <= r && r <= '9' }

func isHexDigit(r rune) bool {
	return isDigit(r) || 'a' <= r && r <= 'f' || 'A' <= r && r <= 'F'
}
