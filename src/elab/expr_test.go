package elab

import (
	"strings"
	"testing"

	"github.com/ideras/mhdl/ast"
	"github.com/ideras/mhdl/builtin"
	"github.com/ideras/mhdl/diag"
	"github.com/ideras/mhdl/parser"
	"github.com/ideras/mhdl/source"
)

func TestExprErrors(t *testing.T) {
	const ports = "in a[8], b[4], s[2], c; out y[8], z;"
	chip := func(body string) string { return "chip A { " + ports + " impl { " + body + " } }" }
	tests := []struct {
		name, src, code, msg, help string
		allow                      []string
	}{
		{"operand widths", chip("y <- a + b; z <- c;"),
			"E020", "operands of '+' have 8 and 4 bits", "extend 'b', as in {4'd0, b}, or take a slice of 'a'", nil},
		{"no width at all", chip("wire t <- 'd1 + 'd2; y <- a; z <- t;"),
			"E020", "cannot tell the width of ''d1 + 'd2'", "8'd1 instead of 'd1", nil},
		{"comparison with no width", chip("z <- 'd1 == 'd2; y <- a;"),
			"E020", "cannot tell the width of the operands of '=='", "8'd1 instead of 'd1", nil},
		{"comparison into a bus", chip("y <- a == a; z <- c;"),
			"E020", "width mismatch on the assignment to 'y': expected 8 bits, got 1 ('a == a')", "a comparison gives 1 bit", nil},
		{"unsized does not fit", chip("y <- a + 'd300; z <- c;"),
			"E022", "''d300' is 300, which does not fit in 8 bits", "300 needs 9 bits", nil},
		{"unsized in a concatenation", chip("y <- {'d1, b}; z <- c;"),
			"E020", "''d1' has no width of its own, so it cannot be part of '{'d1, b}'", "8'd1", nil},
		{"select not covered", chip("y <- select s { 0: a, 1: a }; z <- c;"),
			"E024", "select on 's' does not cover 2 and 3", "add a '_:' arm", nil},
		{"select not covered, many", "chip A { in s[8]; out y; impl { y <- select s { 3: '1 }; } }",
			"E024", "select on 's' does not cover 0, 1, 2, 4 and 251 more", "", nil},
		{"label twice", chip("y <- select s { 1: a, 0x1: a, _: '0 }; z <- c;"),
			"E035", "label 0x1 is given twice, also as 1", "keep one arm for each label", nil},
		{"'_' twice", chip("y <- select s { 1: a, _: a, _: '0 }; z <- c;"),
			"E035", "'_' is given twice", "", nil},
		{"unreachable '_'", chip("y <- select c { 1: a, 0: a, _: '0 }; z <- c;"),
			"W004", "every value of 'c' has an arm, so '_' is never taken", "remove it", nil},
		{"label too big", chip("y <- select s { 4: a, _: '0 }; z <- c;"),
			"E022", "label '4' does not fit in the 2 bits of 's'", "2 bits hold 0 to 3", nil},
		{"sized label width", chip("y <- select s { 3'd1: a, _: '0 }; z <- c;"),
			"E020", "label '3'd1' has 3 bits, but the selector 's' has 2", "as a number, 1", nil},
		{"arms widths", chip("y <- select c { 1: a, 0: b }; z <- c;"),
			"E020", "the arms of 'select c { … }' have 8 and 4 bits ('a' and 'b')", "the width of the result", nil},
		{"selector without width", chip("y <- select ('d1) { 1: a, _: a }; z <- c;"),
			"E020", "cannot tell the width of the selector ''d1'", "", nil},
		{"unknown name in an operand", chip("y <- a & q; z <- c;"),
			"E032", "unknown name 'q'", "", nil},
		{"bare parameter as an operand", "chip A<N = 4> { in a[8]; out y[8]; impl { y <- a + N; } }",
			"E023", "'N' is a parameter, not a signal", "use '$N'", nil},
		{"'1 as a number", chip("y <- a + '1; z <- c;"),
			"W005", "'1 is all ones here (0xff), not the number 1", "write 'd1", nil},
		{"loop through an operator", "chip A { in a[8]; out y[8]; impl { wire t[8] <- a + t; y <- t; } }",
			"E040", "combinational loop: t -> a + t -> t", "", nil},
		// --allow counts a construct as the chips it stands for.
		{"& not allowed", chip("y <- a & a; z <- c;"),
			"E060", "'&' is an And, which is not allowed in this exercise", "allowed here are: Nand", []string{"Nand"}},
		{"- needs Not", chip("y <- a - a; z <- c;"),
			"E060", "'-' uses a Not, which is not allowed in this exercise", "", []string{"Add"}},
		{"<= needs Lt and Not", chip("z <- a <= a; y <- a;"),
			"E060", "'<=' uses an Lt and a Not, which are not allowed in this exercise", "", []string{"Nand"}},
		{"~ not allowed", chip("y <- ~a; z <- c;"),
			"E060", "'~' is a Not, which is not allowed in this exercise", "", []string{"Nand"}},
		{"select is a Mux", chip("y <- select c { 1: a, 0: a }; z <- c;"),
			"E060", "'select' is a Mux, which is not allowed in this exercise", "", []string{"Nand"}},
	}
	for _, tt := range tests {
		_, diags := elabSrc(t, tt.src, "", tt.allow...)
		var found *diag.Diagnostic
		for _, d := range diags {
			if d.Code == tt.code {
				found = d
				break
			}
		}
		if found == nil {
			t.Errorf("%s: no %s in:\n%s", tt.name, tt.code, render(diags))
			continue
		}
		if found.Message != tt.msg || !strings.Contains(found.Help, tt.help) {
			t.Errorf("%s:\n got  %s (help %q)\n want %s (help containing %q)", tt.name, found.Message, found.Help, tt.msg, tt.help)
		}
	}
}

// Expressions that are right: no diagnostics, and widths come from the
// operands or from what the expression drives.
func TestExprWidths(t *testing.T) {
	src := `chip A<K = 3> { in a[8], b[8], s[2], c; out y[8], z, w[8], v[8]; impl {
		wire t <- a & b;          // 8 bits, from the operands
		wire eq <- a == b;        // 1 bit
		y <- select eq { 1: t, 0: ~t };
		z <- (a < b) | c;
		w <- ~'0 ^ a;             // '0 takes the width of a
		v <- select s { 0: 'd1, $K: ${K:8}, _: a + 'd1 };
	} }`
	if _, diags := elabSrc(t, src, ""); len(diags) > 0 {
		t.Errorf("diagnostics:\n%s", render(diags))
	}
}

// Constructs use the core library's chips whatever --lib says, and a user
// chip named like one of them does not change them.
func TestConstructsUseTheCoreChips(t *testing.T) {
	src := `chip And { in a, b; out y; impl { y <- '0; } }
	chip T { in a[4], b[4], s; out y[4]; impl { y <- select s { 1: a & b, 0: a + b }; } }`
	f, _ := parser.ParseFile(source.NewFile("t.hdl", []byte(src)))
	d := New([]*ast.File{f}, Options{Libraries: []*builtin.Library{}}) // no library at all
	nl, err := d.Netlist("T")
	if err != nil || nl == nil {
		t.Fatalf("%v\n%s", err, render(d.Diagnostics()))
	}
	if codes(d.Diagnostics()) != "" {
		t.Errorf("diagnostics:\n%s", render(d.Diagnostics()))
	}
	var chips []string
	for _, n := range nl.Nodes {
		if n.Spec != nil {
			chips = append(chips, n.Spec.Name)
			if !n.Hidden {
				t.Errorf("node %s of %s is not hidden", n.Path, n.Spec.Name)
			}
		}
	}
	if got := strings.Join(chips, " "); !strings.Contains(got, "And") || !strings.Contains(got, "Add") || !strings.Contains(got, "Mux") {
		t.Errorf("chips = %s, want the core And, Add and a Mux", got)
	}
}
