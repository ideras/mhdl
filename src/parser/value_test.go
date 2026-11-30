package parser

import (
	"strings"
	"testing"

	"github.com/ideras/mhdl/ast"
	"github.com/ideras/mhdl/diag"
)

// Operators, select and unsized literals, written untidily, and their
// canonical form, which parses back to the same text.
func TestValueCanonicalForm(t *testing.T) {
	src := `chip Ops {
  in a[8], b[8], s[2], c;
  out y[8], z;
  impl {
    y <- ~a&~b;
    z <- (a==b) | (a<'d3);
    y <- a+'h1-b;
    (a & b) -> y;
    (select c {1:a,0:b}) -> y;
    y <- select s { 0, 1 : a, 2: select c { 1: b, _: '0 }, _: 8'hFF, };
    y <- select {c, s[0]} { 2'b00: a, $K: b, _: a ^ b };
    Mux<8>(a <- a + b, b <- (a), sel <- a >= b, y -> y);
    wire w[8] <- {a[3..0], 4'h0} + 'b1, v <- ~(a | b);
    y <- {${K} + a, b};
  }
}
`
	want := `chip Ops {
    in  a[8], b[8], s[2], c;
    out y[8], z;
    impl {
        y <- ~a & ~b;
        z <- (a == b) | (a < 'd3);
        y <- a + 'h1 - b;
        (a & b) -> y;
        (select c { 1: a, 0: b }) -> y;
        y <- select s { 0, 1: a, 2: select c { 1: b, _: '0 }, _: 8'hFF };
        y <- select {c, s[0]} { 2'b00: a, $K: b, _: a ^ b };
        Mux<8>(a <- a + b, b <- (a), sel <- a >= b, y -> y);
        wire w[8] <- {a[3..0], 4'h0} + 'b1, v <- ~(a | b);
        y <- {${K} + a, b};
    }
}
`
	f, diags := parse(t, src)
	if len(diags) > 0 {
		t.Fatalf("diagnostics: %v", diags)
	}
	if got := f.String(); got != want {
		t.Fatalf("canonical form:\n%s\nwant:\n%s", got, want)
	}
	f2, diags := parse(t, want)
	if len(diags) > 0 || f2.String() != want {
		t.Errorf("the canonical form does not parse back to itself: %v\n%s", diags, f2.String())
	}
}

// group prints a value with a pair of brackets around every operation, so
// that a test sees how the parser grouped it.
func group(v ast.Value) string {
	switch v := v.(type) {
	case *ast.Operation:
		return "[" + group(v.X) + " " + v.Op.String() + " " + group(v.Y) + "]"
	case *ast.Not:
		return "~" + group(v.X)
	case *ast.ParenValue:
		return "(" + group(v.X) + ")"
	}
	return ast.ValueString(v)
}

func TestValuePrecedence(t *testing.T) {
	tests := []struct{ src, want string }{
		{"a + b - c", "[[a + b] - c]"},
		{"a + b == c", "[[a + b] == c]"},
		{"a < b == c", "[[a < b] == c]"},
		{"a == b != c", "[[a == b] != c]"},
		{"a & b & c", "[[a & b] & c]"},
		{"a | b | c", "[[a | b] | c]"},
		{"~a & b", "[~a & b]"},
		{"~(a & b)", "~([a & b])"},
		{"(a == b) & c", "[([a == b]) & c]"},
		{"(a & b) | c", "[([a & b]) | c]"},
		{"a - (b - c)", "[a - ([b - c])]"},
		{"~~a", "~~a"},
	}
	for _, tt := range tests {
		f, diags := parse(t, "chip A { impl { y <- "+tt.src+"; } }")
		if len(diags) > 0 {
			t.Errorf("%s: %v", tt.src, diags)
			continue
		}
		v := f.Chips[0].Body[0].(*ast.AssignStmt).Source
		if got := group(v); got != tt.want {
			t.Errorf("%s = %s, want %s", tt.src, got, tt.want)
		}
	}
}

func TestValueSyntaxErrors(t *testing.T) {
	tests := []struct{ src, msg, help string }{
		// &, | and ^ need parentheses next to each other, comparisons and arithmetic.
		{"chip A { impl { y <- a & b ¦== c; } }", "'&' and '==' need parentheses here", "add parentheses: (a & b) == c, or a & (b == c)"},
		{"chip A { impl { y <- a == b ¦& c; } }", "'==' and '&' need parentheses here", "add parentheses: (a == b) & c, or a == (b & c)"},
		{"chip A { impl { y <- a & b ¦| c; } }", "'&' and '|' need parentheses here", "(a & b) | c, or a & (b | c)"},
		{"chip A { impl { y <- a | b ¦^ c; } }", "'|' and '^' need parentheses here", "(a | b) ^ c"},
		// ... and so does an operand that is itself a mixed operation: what
		// the help suggests must need no more parentheses.
		{"chip A { impl { y <- a & b ¦| c & d; } }", "'&' and '|' need parentheses here",
			"add parentheses: (a & b) | (c & d), or a & (b | (c & d))"},
		{"chip A { impl { y <- a | b & c ¦^ d; } }", "'&' and '^' need parentheses here",
			"add parentheses: (b & c) ^ d, or b & (c ^ d)"},
		{"chip A { impl { y <- a == b + c ¦| d; } }", "'==' and '|' need parentheses here",
			"add parentheses: (a == b + c) | d, or a == ((b + c) | d)"},
		{"chip A { impl { y <- a | b + c ¦== d; } }", "'|' and '==' need parentheses here",
			"add parentheses: (a | (b + c)) == d, or a | (b + c == d)"},
		{"chip A { impl { y <- a + b ¦& c; } }", "'+' and '&' need parentheses here", "(a + b) & c"},
		{"chip A { impl { y <- a & b ¦+ c; } }", "'&' and '+' need parentheses here", "(a & b) + c, or a & (b + c)"},
		// Compile-time operators that signals do not have.
		{"chip A { impl { y <- a ¦<< 1; } }", "'<<' is not an operator on signals", "{a[6..0], 1'b0}"},
		{"chip A { impl { y <- a ¦>> 2; } }", "'>>' is not an operator on signals", "concatenation"},
		{"chip A { impl { y <- a ¦* b; } }", "'*' is not an operator on signals", "~ & | ^ + -"},
		{"chip A { impl { y <- a ¦&& b; } }", "'&&' is for compile-time expressions", "write '&'"},
		{"chip A { impl { y <- a ¦|| b; } }", "'||' is for compile-time expressions", "write '|'"},
		// ... and the operators on signals inside compile-time expressions.
		{"chip A { in a[N ¦& 1]; impl { } }", "'&' is an operator on signals", "write '&&'"},
		{"chip A { in a[N ¦| 1]; impl { } }", "'|' is an operator on signals", "write '||'"},
		{"chip A { in a[N ¦^ 1]; impl { } }", "'^' is an operator on signals; compile-time expressions have no '^'", ""},
		{"chip A { in a[¦~N]; impl { } }", "'~' is an operator on signals; compile-time expressions have no '~'", "== 0"},
		{"chip A { in a[¦'d4]; impl { } }", "''d4' is a signal value, not a compile-time number", "plain integers"},
		// An expression before '->' needs parentheses.
		{"chip A { impl { ¦a & b -> y; } }", "an expression before '->' goes in parentheses", "write (a & b) -> signal, or the signal first: signal <- a & b"},
		{"chip A { impl { ¦~a -> y; } }", "an expression before '->' goes in parentheses", "(~a) -> signal"},
		{"chip A { impl { ¦select c { 1: a, 0: b } -> y; } }", "an expression before '->' goes in parentheses", "(select c { 1: a, 0: b }) -> signal"},
		{"chip A { impl { ¦8'd1 + a -> y; } }", "an expression before '->' goes in parentheses", ""},
		{"chip A { impl { x[3] ¦& b -> y; } }", "expected '<-' or '->' after 'x[3]', found '&'", "(x[3] & ...) -> y"},
		{"chip A { impl { a < b¦ -> y; } }", "expected '>' to close the generic arguments of 'a'", "(a < b) -> y"},
		// select.
		{"chip A { impl { y <- select ¦; } }", "expected a selector after 'select', found ';'", "select (a == b)"},
		{"chip A { impl { y <- select a¦ + b { 0: x }; } }", "expected '{' after 'select a'", "select (a ...)"},
		{"chip A { impl { y <- select a { ¦GREEN: x }; } }", "expected a label, found 'GREEN'", "$GREEN"},
		{"chip A { impl { y <- select a { ¦'d2: x }; } }", "''d2' cannot be a label", "the number alone, 2"},
		{"chip A { impl { y <- select a { ¦'0: x }; } }", "expected a label, found ''0'", "'_' for any other value"},
		{"chip A { impl { y <- select a { 0¦ x }; } }", "expected ':' after the label '0'", ""},
		{"chip A { impl { y <- select a { $N¦ - 1: x }; } }", "expected ':' after the label '$N'", "const LAST = N - 1;"},
		{"chip A { impl { y <- select a { 0: x¦ 1: y }; } }", "expected ',' or '}' after the arm '0: x'", ""},
		{"chip A { impl { y <- select a { ¦}; } }", "'select a' has no arms", "{ 0: a, 1: b }"},
	}
	for _, tt := range tests {
		at := strings.Index(tt.src, "¦")
		src := strings.Replace(tt.src, "¦", "", 1)
		_, diags := parse(t, src)
		var errs diag.List
		for _, d := range diags {
			if d.Code == "E001" {
				errs = append(errs, d)
			}
		}
		if len(errs) != 1 {
			t.Errorf("%s\n  got %d syntax errors: %v", src, len(errs), diags)
			continue
		}
		d := errs[0]
		if d.Message != tt.msg {
			t.Errorf("%s\n  message %q\n     want %q", src, d.Message, tt.msg)
		}
		if !strings.Contains(d.Help, tt.help) {
			t.Errorf("%s\n  help %q, want it to contain %q", src, d.Help, tt.help)
		}
		if d.Span.Start != at {
			t.Errorf("%s\n  caret at offset %d (%s), want %d", src, d.Span.Start, d.Span, at)
		}
	}
}

// A bare integer parses, as an operand or a value, with no error: the
// checker reports it (E023), with the width it needs (TestBareIntegers in
// package elab).
func TestBareOperand(t *testing.T) {
	for _, src := range []string{"y <- count + 1;", "y <- 2 == sel[1..0];", "Mux<8>(a <- 0, b <- x, sel <- s, y -> y);"} {
		if _, diags := parse(t, "chip A { impl { "+src+" } }"); len(diags) != 0 {
			t.Errorf("%s: %v, want no diagnostics", src, diags)
		}
	}
}

// The forms E001's help suggests need no parentheses more themselves: the
// help parenthesizes an operand that is itself a mixed operation.
func TestMixedOperatorFormsParse(t *testing.T) {
	for _, src := range []string{
		"y <- (a & b) | (c & d);", "y <- a & (b | (c & d));",
		"y <- (b & c) ^ d;", "y <- b & (c ^ d);",
		"y <- (a & b) == c;", "y <- a & (b == c);",
		"y <- (a == b + c) | d;", "y <- a == ((b + c) | d);",
		"y <- (a | (b + c)) == d;", "y <- a | (b + c == d);",
	} {
		if _, diags := parse(t, "chip A { in a, b, c, d; out y; impl { "+src+" } }"); len(diags) != 0 {
			t.Errorf("%s: %v, want no diagnostics", src, diags)
		}
	}
}
