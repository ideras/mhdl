package ast_test

import (
	"testing"

	"github.com/ideras/mhdl/ast"
	"github.com/ideras/mhdl/parser"
	"github.com/ideras/mhdl/source"
)

func TestDoc(t *testing.T) {
	src := `// The file's own comment, kept apart by a blank line.

// A half adder: adds two bits. It has no carry in.
//
//   sum = a xor b
chip HalfAdder {
    in  a, b;     // the bits
    out sum;      // a xor b
    out carry; impl { And c(a <- a, b <- b, y -> carry); Xor x(a <- a, b <- b, y -> sum); }
}
// Not a doc: a blank line follows.

chip Bare { out y; impl { y <- '0; } }
`
	f, diags := parser.ParseFile(source.NewFile("d.hdl", []byte(src)))
	if len(diags) > 0 {
		t.Fatal(diags)
	}
	ha, bare := f.Chips[0], f.Chips[1]
	if want := "A half adder: adds two bits. It has no carry in.\n\n  sum = a xor b"; ha.Doc() != want {
		t.Errorf("Doc = %q; want %q", ha.Doc(), want)
	}
	if bare.Doc() != "" {
		t.Errorf("Bare has a doc: %q", bare.Doc())
	}
	for i, want := range []string{"the bits", "a xor b", ""} {
		if got := ha.Ports[i].Doc(); got != want {
			t.Errorf("port %d: Doc = %q; want %q", i, got, want)
		}
	}
	syn := map[string]string{
		ha.Doc():                      "A half adder: adds two bits.",
		"One line, no period":         "One line, no period",
		"Two lines\nof one sentence.": "Two lines of one sentence.",
		"First.\n\nSecond paragraph.": "First.",
		"Uses 3.5 volts. Then more.":  "Uses 3.5 volts.",
	}
	for doc, want := range syn {
		if got := ast.Synopsis(doc); got != want {
			t.Errorf("Synopsis(%q) = %q; want %q", doc, got, want)
		}
	}
}
