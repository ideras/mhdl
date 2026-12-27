package parser

import (
	"strings"
	"testing"

	"github.com/ideras/mhdl/source"
)

// A struct prints as it is read, and 'struct' stays a name that a signal may
// have.
func TestStruct(t *testing.T) {
	src := "chip A { in clock clk; in C c; in struct; out y, z; out C d; reg C r; impl { on rising clk { r.a <- c.a; C { _: '0 } -> r; } " +
		"y <- c.in2.b[1] & c.a; z <- c.w[r.w]; d <- select struct { 0: C { a: '1, _: '0, }, 1: c }; C { a: y, _: '1 } -> k.f; probe c.a, d; } }\n" +
		"struct C { a, w[2 + 2], I in2, }"
	f, diags := ParseFile(source.NewFile("t.hdl", []byte(src)))
	if len(diags) > 0 {
		t.Fatal(diags[0].Message)
	}
	out := f.String()
	for _, want := range []string{"struct C {\n    a,\n    w[2+2],\n    I in2\n}\n\nchip A {", "in       struct;", "reg      C r;",
		"r.a <- c.a;", "C { _: '0 } -> r;", "y <- c.in2.b[1] & c.a;", "z <- c.w[r.w];",
		"d <- select struct { 0: C { a: '1, _: '0 }, 1: c };", "C { a: y, _: '1 } -> k.f;", "probe c.a, d;"} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in:\n%s", want, out)
		}
	}
	again, diags := ParseFile(source.NewFile("t.hdl", []byte(out)))
	if len(diags) > 0 || again.String() != out {
		t.Errorf("printing is not stable: %v\n%s", diags, again.String())
	}
}

func TestStructSyntax(t *testing.T) {
	for _, tt := range []struct{ src, msg, help string }{
		{"struct A { }", "struct 'A' has no fields", "struct IfId { pc4[32], inst[32] }"},
		{"struct A { a; b }", "expected ',' or '}' after 'a'", "separated by commas"},
		{"struct A { a[2][3] }", "a field cannot be an array", ""},
		{"struct A { B b[3] }", "'b' takes its width from B", "write 'B b'"},
		{"STRUCT A { a }", "expected 'chip', 'enum' or 'struct'", "'struct'"},
		{"chip A { impl { struct B { a } } }", "expected '(' after 'struct B'", "at the top level of a file"},
		{"chip A { in B b, c[2]; impl { } }", "'c' takes its width from B", "declare 'c' on a line of its own"},
		{"chip A { out y; impl { y <- B { a: '0, b }; } }", "expected ':' and the value of 'b'", "'b: '0'"},
		{"chip A { out y; impl { y <- B { a: '0 b: '1 }; } }", "expected ',' or '}' after the field 'a'", ""},
		{"chip A { out y; impl { y <- a.3; } }", "expected a field after 'a.'", ""},
	} {
		_, diags := ParseFile(source.NewFile("t.hdl", []byte(tt.src)))
		if len(diags) != 1 || diags[0].Code != "E001" || !strings.Contains(diags[0].Message, tt.msg) || !strings.Contains(diags[0].Help, tt.help) {
			t.Errorf("%s: %v; want %q, help %q", tt.src, diags, tt.msg, tt.help)
		}
	}
}
