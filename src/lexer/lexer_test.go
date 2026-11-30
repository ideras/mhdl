package lexer

import (
	"strings"
	"testing"

	"github.com/ideras/mhdl/source"
)

func lex(t *testing.T, src string) ([]Token, []string) {
	t.Helper()
	toks, diags := Tokenize(source.NewFile("t.hdl", []byte(src)))
	var msgs []string
	for _, d := range diags {
		msgs = append(msgs, d.Code+" "+d.Message)
	}
	return toks, msgs
}

func kinds(toks []Token) string {
	var parts []string
	for _, t := range toks {
		parts = append(parts, t.Kind.String())
	}
	return strings.Join(parts, " ")
}

func TestTokens(t *testing.T) {
	tests := []struct{ src, want string }{
		{"chip Not { in a; out y; impl { } }",
			"'chip' name '{' 'in' name ';' 'out' name ';' 'impl' '{' '}' '}' end of file"},
		{"a <- b, y -> _", "name '<-' name ',' name '->' '_' end of file"},
		{"x[7..4] for i = 0 .. N-1", "name '[' integer '..' integer ']' 'for' name '=' integer '..' name '-' integer end of file"},
		{"<< >> <= >= < > == != && || + - * / % : =",
			"'<<' '>>' '<=' '>=' '<' '>' '==' '!=' '&&' '||' '+' '-' '*' '/' '%' ':' '=' end of file"},
		{"$LIMIT ${LIMIT:N} ${X}", "compile-time value '${' name ':' name '}' '${' name '}' end of file"},
		{"'0 '1 32'd4 true false", "fill literal fill literal sized literal 'true' 'false' end of file"},
		{"// line comment\n/* block\n comment */ wire", "'wire' end of file"},
		{"_x x_ _", "name name '_' end of file"},
		{"\xEF\xBB\xBFchip", "'chip' end of file"},
		{"a<-b", "name '<-' name end of file"}, // longest match, no spaces needed
		{"~a & b | c ^ d && e || f", "'~' name '&' name '|' name '^' name '&&' name '||' name end of file"},
		{"'d1 'h3F 'b101 'D9 '0 '1", "unsized literal unsized literal unsized literal unsized literal fill literal fill literal end of file"},
		{"select", "'select' end of file"},
		// The parser allows strings and '.' only in init and names.
		{`"$gp": 0x10, "a b"`, "string ':' integer ',' string end of file"},
		{"cpu.rf fa[2].rom", "name '.' name name '[' integer ']' '.' name end of file"},
	}
	for _, tt := range tests {
		toks, msgs := lex(t, tt.src)
		if got := kinds(toks); got != tt.want {
			t.Errorf("%q:\n got  %s\n want %s", tt.src, got, tt.want)
		}
		if len(msgs) > 0 {
			t.Errorf("%q: unexpected diagnostics %v", tt.src, msgs)
		}
	}
}

func TestLiteralValues(t *testing.T) {
	tests := []struct {
		src   string
		kind  Kind
		value uint64
		width int
	}{
		{"42", Int, 42, 0},
		{"0x2A", Int, 42, 0},
		{"0b101010", Int, 42, 0},
		{"0x1000_0000", Int, 0x10000000, 0},
		{"18446744073709551615", Int, 1<<64 - 1, 0},
		{"32'd4", Sized, 4, 32},
		{"5'd31", Sized, 31, 5},
		{"8'hFF", Sized, 255, 8},
		{"8'HfF", Sized, 255, 8},
		{"1'b0", Sized, 0, 1},
		{"16'b1010_0101_0000_1111", Sized, 0xA50F, 16},
		{"64'hFFFF_FFFF_FFFF_FFFF", Sized, 1<<64 - 1, 64},
		{"'1", Fill, 1, 0},
		{"'0", Fill, 0, 0},
		{"'d1", Unsized, 1, 0},
		{"'h3F", Unsized, 0x3F, 0},
		{"'b1010_0101", Unsized, 0xA5, 0},
		{"'hFFFF_FFFF_FFFF_FFFF", Unsized, 1<<64 - 1, 0},
	}
	for _, tt := range tests {
		toks, msgs := lex(t, tt.src)
		tok := toks[0]
		if tok.Kind != tt.kind || tok.Value != tt.value || tok.Width != tt.width || len(msgs) > 0 {
			t.Errorf("%q = %s value %d width %d %v; want %s value %d width %d",
				tt.src, tok.Kind, tok.Value, tok.Width, msgs, tt.kind, tt.value, tt.width)
		}
	}
}

// Literals that are well formed but do not fit: E022, and lexing goes on.
func TestLiteralsThatDoNotFit(t *testing.T) {
	tests := []struct{ src, want string }{
		{"8'd300 x", "E022 '8'd300' does not fit in 8 bits"},
		{"4'hF0 x", "E022 '4'hF0' does not fit in 4 bits"},
		{"1'd2 x", "E022 '1'd2' does not fit in 1 bit"},
		{"65'd0 x", "E022 '65'd0' is 65 bits wide, but a signal has 1 to 64 bits"},
		{"0'd0 x", "E022 '0'd0' is 0 bits wide, but a signal has 1 to 64 bits"},
		{"18446744073709551616 x", "E022 '18446744073709551616' does not fit in 64 bits"},
		{"'h1_0000_0000_0000_0000 x", "E022 ''h1_0000_0000_0000_0000' does not fit in 64 bits"},
	}
	for _, tt := range tests {
		toks, msgs := lex(t, tt.src)
		if len(msgs) != 1 || msgs[0] != tt.want {
			t.Errorf("%q: diagnostics %v, want [%s]", tt.src, msgs, tt.want)
		}
		if toks[1].Kind != Ident {
			t.Errorf("%q: lexing stopped after the literal", tt.src)
		}
	}
}

// Problems that make the file unreadable: an Illegal token, then EOF.
func TestIllegal(t *testing.T) {
	tests := []struct{ src, msg, help string }{
		{"/* never closed", "unterminated block comment", "do not nest"},
		{"12ab", "invalid digit 'a' in decimal literal '12ab'", "cannot start with a digit"},
		{"0b102", "invalid digit '2' in binary literal '0b102'", ""},
		{"0x", "'0x' has no digits after its prefix", ""},
		{"8'q5", "unknown base 'q' in '8'q5'", "use d (decimal)"},
		{"8'hG", "invalid digit 'G' in hex literal '8'hG'", ""},
		{"8'h", "'8'h' has no digits after its base", ""},
		{"8'", "'8'' needs a base and digits after the quote", ""},
		{"0x8'd1", "the width of '0x8'd1' must be a decimal number", ""},
		{"'q4", "expected '0, '1 or a base after the quote", "an unsized literal such as 'd4"},
		{"'01", "expected '0, '1 or a base after the quote", "for the number 01, write 'd01"},
		{"'(1)", "expected '0, '1 or a base after the quote", ""},
		{"'h", "''h' has no digits after its base", "'hFF"},
		{"'b102", "invalid digit '2' in binary literal ''b102'", ""},
		{"$ LIMIT", "expected a name or '{' after '$'", "no space after '$'"},
		{"$1", "expected a name or '{' after '$'", ""},
		{"$_", "'_' is not a name", ""},
		{"!a", "unexpected '!'", "the NOT of a signal is '~'"},
		{"# comment", "unexpected '#'", "'//'"},
		{"\"$gp\n\"", "unterminated string", "on the same line"},
		{`"$gp`, "unterminated string", "on the same line"},
		{"\"\xff\"", "the file is not valid UTF-8 here", ""},
		{"@", "unexpected character '@'", ""},
		{"señal", "unexpected character 'ñ'", "A to Z"},
		{"a \xff", "the file is not valid UTF-8 here", ""},
	}
	for _, tt := range tests {
		toks, _ := lex(t, tt.src)
		var bad *Token
		for i := range toks {
			if toks[i].Kind == Illegal {
				bad = &toks[i]
				break
			}
		}
		if bad == nil {
			t.Errorf("%q: no Illegal token in %s", tt.src, kinds(toks))
			continue
		}
		if bad.Msg != tt.msg || !strings.Contains(bad.Help, tt.help) {
			t.Errorf("%q: got %q (help %q), want %q (help containing %q)", tt.src, bad.Msg, bad.Help, tt.msg, tt.help)
		}
		if last := toks[len(toks)-1]; last.Kind != EOF || &toks[len(toks)-2] != bad {
			t.Errorf("%q: Illegal token is not followed by EOF: %s", tt.src, kinds(toks))
		}
	}
}

func TestPositions(t *testing.T) {
	src := "chip A {\n\tin  x[8]; // é\n\timpl { }\n}"
	toks, _ := lex(t, src)
	want := map[string]string{"chip": "t.hdl:1:1", "x": "t.hdl:2:6", "8": "t.hdl:2:8", "impl": "t.hdl:3:2", "}": "t.hdl:3:9"}
	for _, tok := range toks {
		if w, ok := want[tok.Text]; ok {
			if got := tok.Span.String(); got != w {
				t.Errorf("%q at %s, want %s", tok.Text, got, w)
			}
			delete(want, tok.Text)
		}
	}
	if len(want) > 0 {
		t.Errorf("tokens not found: %v", want)
	}
	// The unterminated comment's span covers just its opening "/*".
	toks, _ = lex(t, "x /* y")
	if s := toks[1].Span; s.Start != 2 || s.End != 4 {
		t.Errorf("comment span = %d..%d, want 2..4", s.Start, s.End)
	}
}

func TestDescribe(t *testing.T) {
	toks, _ := lex(t, "in Mux ;")
	got := []string{toks[0].Describe(), toks[1].Describe(), toks[2].Describe(), toks[3].Describe()}
	want := []string{"keyword 'in'", "'Mux'", "';'", "end of file"}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("Describe = %q, want %q", got[i], want[i])
		}
	}
}
