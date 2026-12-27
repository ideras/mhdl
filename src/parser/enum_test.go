package parser

import (
	"strings"
	"testing"

	"github.com/ideras/mhdl/ast"
	"github.com/ideras/mhdl/source"
)

// An enum prints as it is read, before the chips, and 'enum' stays a name
// that a signal may have.
func TestEnum(t *testing.T) {
	src := "chip A { in clock clk; in Light a, b; in enum; out Light y; reg Light s; impl { wire Light w <- $Light.Red; y <- w; } }\n" +
		"enum Light[1 + 1] { Green = 0, Red = 2'b10, }"
	f, diags := ParseFile(source.NewFile("t.hdl", []byte(src)))
	if len(diags) > 0 {
		t.Fatal(diags[0].Message)
	}
	print := func(f *ast.File) string {
		var b strings.Builder
		ast.Fprint(&b, f)
		return b.String()
	}
	out := print(f)
	for _, want := range []string{"enum Light[", "    Green = 0,\n    Red = 2'b10\n}\n\nchip A {", "in       Light a, b;", "in       enum;",
		"out      Light y;", "reg      Light s;", "wire Light w <- $Light.Red;"} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in:\n%s", want, out)
		}
	}
	again, diags := ParseFile(source.NewFile("t.hdl", []byte(out)))
	if len(diags) > 0 || print(again) != out {
		t.Errorf("printed again: %v\n%s", diags, print(again))
	}
}

func TestEnumSyntax(t *testing.T) {
	for _, tt := range []struct{ src, msg, help string }{
		{"enum { A = 0 }", "a name after 'enum'", ""},
		{"enum L { A = 0 }", "expected the width of enum 'L', in brackets", "enum L[2]"},
		{"enum L[2] { A, B }", "expected '=' and the value of 'A'", "'A = 0'"},
		{"enum L[2] { A = N }", "expected the value of 'A', found", "a number or a sized literal"},
		{"enum L[2] { A = 0 B = 1 }", "expected ',' or '}'", ""},
		{"enum L[2] { }", "enum 'L' has no values", ""},
		{"ENUM L[2] { A = 0 }", "expected 'chip', 'enum' or 'struct'", "'enum'"},
		{"chip A { in Light a[2]; }", "'a' takes its width from Light", "'Light a'"},
		{"chip A { impl { y <- $Light.; } }", "a value of 'Light' after '$Light.'", ""},
		{"chip A { impl { enum L[2] { A = 0 } } }", "", "top level of a file"},
	} {
		_, diags := ParseFile(source.NewFile("t.hdl", []byte(tt.src)))
		if len(diags) != 1 || !strings.Contains(diags[0].Message, tt.msg) || !strings.Contains(diags[0].Help, tt.help) {
			t.Errorf("%s: %+v; want %q, help %q", tt.src, diags, tt.msg, tt.help)
		}
	}
}
