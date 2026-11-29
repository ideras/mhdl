// Package lexer splits Mini-HDL source into tokens.
//
// A problem that makes the rest of the file unreadable, such as an
// unterminated comment, becomes an Illegal token, which the parser reports as
// syntax error E001. A literal that is well formed but does not fit, such as
// 8'd300, becomes a normal token plus an E022 diagnostic, and lexing goes on.
package lexer

import (
	"bytes"
	"fmt"
	"math"
	"math/bits"
	"unicode/utf8"

	"github.com/ideras/mhdl/diag"
	"github.com/ideras/mhdl/source"
)

// Lexer reads tokens from one file.
type Lexer struct {
	file  *source.File
	src   []byte
	off   int
	diags diag.List
}

// New returns a lexer for f.
func New(f *source.File) *Lexer {
	l := &Lexer{file: f, src: f.Src}
	if bytes.HasPrefix(l.src, []byte("\xEF\xBB\xBF")) { // UTF-8 byte order mark
		l.off = 3
	}
	return l
}

// Diagnostics returns the problems found so far that did not stop lexing.
func (l *Lexer) Diagnostics() diag.List { return l.diags }

// Tokenize returns every token of f, ending with EOF. When it meets an
// Illegal token it stops there: the result ends with that token and EOF.
func Tokenize(f *source.File) ([]Token, diag.List) {
	l := New(f)
	var toks []Token
	for {
		t := l.Next()
		toks = append(toks, t)
		if t.Kind == EOF {
			break
		}
		if t.Kind == Illegal {
			end := t.Span.End
			toks = append(toks, Token{Kind: EOF, Span: source.Span{File: f, Start: end, End: end}})
			break
		}
	}
	return toks, l.diags
}

// Next returns the next token.
func (l *Lexer) Next() Token {
	if t, ok := l.skipSpace(); !ok {
		return t
	}
	start := l.off
	if l.off >= len(l.src) {
		return l.token(EOF, start)
	}
	c := l.src[l.off]
	switch {
	case isLetter(c) || c == '_':
		return l.word(start)
	case isDigit(c):
		return l.number(start)
	case c == '\'':
		return l.fill(start)
	case c == '$':
		return l.dollar(start)
	case c >= utf8.RuneSelf:
		r, size := utf8.DecodeRune(l.src[l.off:])
		l.off += size
		if r == utf8.RuneError && size == 1 {
			return l.illegal(start, "the file is not valid UTF-8 here", "")
		}
		return l.illegal(start, fmt.Sprintf("unexpected character '%c'", r),
			"names use only the letters A to Z, digits and '_'")
	}
	return l.punct(start)
}

func (l *Lexer) skipSpace() (Token, bool) {
	for l.off < len(l.src) {
		switch c := l.src[l.off]; {
		case c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f' || c == '\v':
			l.off++
		case c == '/' && l.at(1) == '/':
			for l.off < len(l.src) && l.src[l.off] != '\n' {
				l.off++
			}
		case c == '/' && l.at(1) == '*':
			start := l.off
			end := bytes.Index(l.src[l.off+2:], []byte("*/"))
			if end < 0 {
				l.off = start + 2
				t := l.illegal(start, "unterminated block comment",
					"a block comment ends with '*/', and block comments do not nest")
				l.off = len(l.src)
				return t, false
			}
			l.off += 2 + end + 2
		default:
			return Token{}, true
		}
	}
	return Token{}, true
}

// at returns the byte i positions ahead, or 0 past the end.
func (l *Lexer) at(i int) byte {
	if l.off+i < len(l.src) {
		return l.src[l.off+i]
	}
	return 0
}

func (l *Lexer) token(k Kind, start int) Token {
	return Token{Kind: k, Span: source.Span{File: l.file, Start: start, End: l.off}, Text: string(l.src[start:l.off])}
}

func (l *Lexer) illegal(start int, msg, help string) Token {
	t := l.token(Illegal, start)
	t.Msg, t.Help = msg, help
	return t
}

func (l *Lexer) problem(t Token, format string, args ...any) *diag.Diagnostic {
	d := diag.Errorf("E022", t.Span, format, args...)
	l.diags = append(l.diags, d)
	return d
}

func (l *Lexer) skipWord() {
	for l.off < len(l.src) && isWordChar(l.src[l.off]) {
		l.off++
	}
}

func (l *Lexer) word(start int) Token {
	l.skipWord()
	text := string(l.src[start:l.off])
	if text == "_" {
		return l.token(Discard, start)
	}
	if k, ok := keywords[text]; ok {
		return l.token(k, start)
	}
	return l.token(Ident, start)
}

func (l *Lexer) number(start int) Token {
	l.skipWord()
	text := string(l.src[start:l.off])
	if l.at(0) == '\'' {
		return l.sized(start, text)
	}
	base, digits, name := uint64(10), text, "decimal"
	if len(text) > 1 && text[0] == '0' && (text[1] == 'x' || text[1] == 'X') {
		base, digits, name = 16, text[2:], "hex"
	} else if len(text) > 1 && text[0] == '0' && (text[1] == 'b' || text[1] == 'B') {
		base, digits, name = 2, text[2:], "binary"
	}
	v, bad, p := parseDigits(digits, base)
	switch p {
	case noDigits:
		return l.illegal(start, fmt.Sprintf("'%s' has no digits after its prefix", text), "")
	case badDigit:
		help := ""
		if base == 10 && isLetter(bad) {
			help = "a name cannot start with a digit"
		}
		return l.illegal(start, fmt.Sprintf("invalid digit '%c' in %s literal '%s'", bad, name, text), help)
	}
	t := l.token(Int, start)
	t.Value = v
	if p == overflow {
		l.problem(t, "'%s' does not fit in 64 bits", text)
	}
	return t
}

// sized reads a sized literal such as 8'hFF. widthText is what came before
// the quote.
func (l *Lexer) sized(start int, widthText string) Token {
	l.off++ // the quote
	restStart := l.off
	l.skipWord()
	rest := string(l.src[restStart:l.off])
	text := string(l.src[start:l.off])

	for i := 0; i < len(widthText); i++ {
		if !isDigit(widthText[i]) {
			return l.illegal(start, fmt.Sprintf("the width of '%s' must be a decimal number", text),
				"a sized literal is written <width>'<base><digits>, such as 8'hFF")
		}
	}
	if rest == "" {
		return l.illegal(start, fmt.Sprintf("'%s' needs a base and digits after the quote", text),
			"write, for example, 8'd0, 8'hFF or 8'b0")
	}
	var base uint64
	var name string
	switch rest[0] {
	case 'd', 'D':
		base, name = 10, "decimal"
	case 'h', 'H':
		base, name = 16, "hex"
	case 'b', 'B':
		base, name = 2, "binary"
	default:
		return l.illegal(start, fmt.Sprintf("unknown base '%c' in '%s'", rest[0], text),
			"use d (decimal), h (hex) or b (binary), as in 8'd255, 8'hFF or 8'b11111111")
	}
	v, bad, p := parseDigits(rest[1:], base)
	switch p {
	case noDigits:
		return l.illegal(start, fmt.Sprintf("'%s' has no digits after its base", text), "")
	case badDigit:
		return l.illegal(start, fmt.Sprintf("invalid digit '%c' in %s literal '%s'", bad, name, text), "")
	}
	width, _, wp := parseDigits(widthText, 10)
	t := l.token(Sized, start)
	t.Value = v
	switch {
	case wp == overflow || width < 1 || width > 64:
		l.problem(t, "'%s' is %s bits wide, but a signal has 1 to 64 bits", text, widthText)
	case p == overflow || (width < 64 && v>>width != 0):
		t.Width = int(width)
		d := l.problem(t, "'%s' does not fit in %d bits", text, width)
		if p != overflow {
			need := 64 - bits.LeadingZeros64(v)
			d.WithHelp("%d bits hold 0 to %d; %s needs %d bits, as in %d'%s", width, uint64(1)<<width-1, rest[1:], need, need, rest)
		}
	default:
		t.Width = int(width)
	}
	return t
}

type numProblem int

const (
	numOK numProblem = iota
	noDigits
	badDigit
	overflow
)

// parseDigits reads digits in base, ignoring '_'. A bad digit wins over an
// overflow, because it makes the literal unreadable.
func parseDigits(s string, base uint64) (v uint64, bad byte, p numProblem) {
	seen, over := false, false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == '_' {
			continue
		}
		d := digitValue(c)
		if d >= base {
			return 0, c, badDigit
		}
		seen = true
		if v > (math.MaxUint64-d)/base {
			over = true
			continue
		}
		v = v*base + d
	}
	switch {
	case !seen:
		return 0, 0, noDigits
	case over:
		return 0, 0, overflow
	}
	return v, 0, numOK
}

func digitValue(c byte) uint64 {
	switch {
	case isDigit(c):
		return uint64(c - '0')
	case c >= 'a' && c <= 'f':
		return uint64(c-'a') + 10
	case c >= 'A' && c <= 'F':
		return uint64(c-'A') + 10
	}
	return 99
}

// fill reads what starts with a quote: a fill literal ('0, '1) or an
// unsized literal ('d1, 'h3F, 'b101).
func (l *Lexer) fill(start int) Token {
	l.off++ // the quote
	if c := l.at(0); (c == '0' || c == '1') && !isWordChar(l.at(1)) {
		l.off++
		t := l.token(Fill, start)
		t.Value = uint64(c - '0')
		return t
	}
	l.skipWord()
	rest := string(l.src[start+1 : l.off])
	text := string(l.src[start:l.off])
	var base uint64
	var name string
	if rest != "" {
		switch rest[0] {
		case 'd', 'D':
			base, name = 10, "decimal"
		case 'h', 'H':
			base, name = 16, "hex"
		case 'b', 'B':
			base, name = 2, "binary"
		}
	}
	if base == 0 {
		help := "a quote starts '0 and '1, which fill every bit, an unsized literal such as 'd4, or follows the width of a sized literal such as 8'd4"
		if rest != "" && (rest[0] == '0' || rest[0] == '1') {
			help = fmt.Sprintf("'0 and '1 fill every bit; for the number %s, write 'd%s", rest, rest)
		}
		return l.illegal(start, "expected '0, '1 or a base after the quote", help)
	}
	v, bad, p := parseDigits(rest[1:], base)
	switch p {
	case noDigits:
		return l.illegal(start, fmt.Sprintf("'%s' has no digits after its base", text), "write, for example, 'd1, 'hFF or 'b101")
	case badDigit:
		return l.illegal(start, fmt.Sprintf("invalid digit '%c' in %s literal '%s'", bad, name, text), "")
	}
	t := l.token(Unsized, start)
	t.Value = v
	if p == overflow {
		l.problem(t, "'%s' does not fit in 64 bits", text)
	}
	return t
}

func (l *Lexer) dollar(start int) Token {
	l.off++ // the dollar sign
	switch c := l.at(0); {
	case c == '{':
		l.off++
		return l.token(DollarLBrace, start)
	case isLetter(c) || c == '_':
		l.skipWord()
		if l.off-start == 2 && c == '_' {
			return l.illegal(start, "'_' is not a name", "")
		}
		return l.token(DollarName, start)
	}
	return l.illegal(start, "expected a name or '{' after '$'",
		"write $LIMIT, ${LIMIT} or ${LIMIT:N}, with no space after '$'")
}

func (l *Lexer) punct(start int) Token {
	c := l.src[l.off]
	l.off++
	pick := func(next byte, long, short Kind) Token {
		if l.at(0) == next {
			l.off++
			return l.token(long, start)
		}
		return l.token(short, start)
	}
	switch c {
	case '<':
		switch l.at(0) {
		case '-':
			l.off++
			return l.token(LArrow, start)
		case '<':
			l.off++
			return l.token(Shl, start)
		}
		return pick('=', Le, Lt)
	case '>':
		if l.at(0) == '>' {
			l.off++
			return l.token(Shr, start)
		}
		return pick('=', Ge, Gt)
	case '-':
		return pick('>', RArrow, Minus)
	case '=':
		return pick('=', EqEq, Assign)
	case '.':
		if l.at(0) == '.' {
			l.off++
			return l.token(DotDot, start)
		}
		return l.token(Dot, start) // the parser allows it only in a path: init cpu.rf
	case '!':
		if l.at(0) == '=' {
			l.off++
			return l.token(NotEq, start)
		}
		return l.illegal(start, "unexpected '!'", "the NOT of a signal is '~'; compile-time expressions have no '!', so compare with '== 0'")
	case '&':
		return pick('&', AndAnd, Amp)
	case '|':
		return pick('|', OrOr, Pipe)
	case '^':
		return l.token(Caret, start)
	case '~':
		return l.token(Tilde, start)
	case '+':
		return l.token(Plus, start)
	case '*':
		return l.token(Star, start)
	case '/':
		return l.token(Slash, start)
	case '%':
		return l.token(Percent, start)
	case '[':
		return l.token(LBrack, start)
	case ']':
		return l.token(RBrack, start)
	case '(':
		return l.token(LParen, start)
	case ')':
		return l.token(RParen, start)
	case '{':
		return l.token(LBrace, start)
	case '}':
		return l.token(RBrace, start)
	case ',':
		return l.token(Comma, start)
	case ';':
		return l.token(Semi, start)
	case ':':
		return l.token(Colon, start)
	case '#':
		return l.illegal(start, "unexpected '#'", "comments start with '//'")
	case '"':
		return l.str(start)
	}
	return l.illegal(start, fmt.Sprintf("unexpected character '%c'", c), "")
}

// str reads a string: one line, no escapes. The parser allows it only as a
// cell name, in init and names.
func (l *Lexer) str(start int) Token {
	for l.off < len(l.src) && l.src[l.off] != '"' && l.src[l.off] != '\n' {
		l.off++
	}
	if l.off >= len(l.src) || l.src[l.off] != '"' {
		l.off = start + 1
		return l.illegal(start, "unterminated string", "a string ends with '\"' on the same line")
	}
	l.off++
	if !utf8.Valid(l.src[start:l.off]) {
		return l.illegal(start, "the file is not valid UTF-8 here", "")
	}
	return l.token(String, start)
}

func isLetter(c byte) bool   { return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' }
func isDigit(c byte) bool    { return c >= '0' && c <= '9' }
func isWordChar(c byte) bool { return isLetter(c) || isDigit(c) || c == '_' }
