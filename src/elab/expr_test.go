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
			"E020", "''d1' has no width of its own, so it cannot be part of '{'d1, b}'", "4'd1", nil},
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

// A bare integer used as a signal is E023, whose help writes the literal
// with the width it needs: the other operand's, or what it connects to's.
// One mistake, one message.
func TestBareIntegers(t *testing.T) {
	const ports = "in clock clk; in a[8], n[4], s[2], c, x[8]; out y[8], y4[4], z;"
	chip := func(body string) string { return "chip A { " + ports + " impl { " + body + " } }" }
	tests := []struct {
		name, src string
		helps     []string // one E023 for each, in order
		others    string   // the codes of the other errors
	}{
		{"an operand of 8 bits", chip("y <- a + 1; y4 <- n; z <- c;"),
			[]string{"write 'd1, which takes the width of 'a', or 8'd1"}, ""},
		{"an operand of 4 bits", chip("y4 <- n + 1; y <- a; z <- c;"),
			[]string{"write 'd1, which takes the width of 'n', or 4'd1"}, ""},
		{"a comparison", chip("z <- 2 == s; y <- a; y4 <- n;"),
			[]string{"write 'd2, which takes the width of 's', or 2'd2"}, ""},
		{"too big for the operand", chip("y4 <- n + 300; y <- a; z <- c;"),
			[]string{"300 needs 9 bits, but 'n' has 4"}, ""},
		{"both operands", chip("y <- 1 + 2; y4 <- n; z <- c;"),
			[]string{"write 'd1, which takes the width of what it connects to, or 8'd1",
				"write 'd2, which takes the width of what it connects to, or 8'd2"}, ""},
		{"~ of a bare integer", chip("y4 <- ~1; y <- a; z <- c;"),
			[]string{"write 'd1, which takes the width of what it connects to, or 4'd1"}, ""},
		{"a pin", chip("Mux<8> m(a <- 0, b <- x, sel <- c, y -> y); y4 <- n; z <- c;"),
			[]string{"write 'd0, which takes the width of what it connects to, or 8'd0"}, ""},
		{"an arm of select", chip("y <- select c { 1: 5, 0: x }; y4 <- n; z <- c;"),
			[]string{"write 'd5, which takes the width of what it connects to, or 8'd5"}, ""},
		{"a part of a concatenation", chip("y <- {1, x[6..0]}; y4 <- n; z <- c;"),
			[]string{"write a sized literal, such as 1'd1"}, ""},
		{"a wire with no width", chip("t <- 5; y <- a; y4 <- n; z <- c;"),
			[]string{"write a sized literal, such as 3'd5"}, ""},
		{"a selector", chip("y <- select (1) { 1: a, 0: x }; y4 <- n; z <- c;"),
			[]string{"write a sized literal, such as 1'd1"}, ""},
		{"in a connection with another error", chip("Not g(q <- 1, y -> z); y <- a; y4 <- n;"),
			[]string{"write a sized literal, such as 1'd1"}, "E011"},
		// A constant on a clock pin is E036 alone.
		{"a clock pin", chip("Reg<8> r(clk <- 1, d <- a, we <- c, q -> y); y4 <- n; z <- c;"),
			nil, "E036"},
	}
	for _, tt := range tests {
		_, diags := elabSrc(t, tt.src, "")
		var helps, others []string
		for _, d := range diags {
			switch {
			case d.Code == "E023":
				helps = append(helps, d.Help)
			case strings.HasPrefix(d.Code, "E"):
				others = append(others, d.Code)
			}
		}
		if strings.Join(helps, "|") != strings.Join(tt.helps, "|") || strings.Join(others, " ") != tt.others {
			t.Errorf("%s: E023 helps %q and others %q, want %q and %q:\n%s", tt.name, helps, others, tt.helps, tt.others, render(diags))
		}
		for _, d := range diags {
			if d.Code == "E023" && !strings.HasSuffix(d.Message, "is a bare integer, not a signal") {
				t.Errorf("%s: message %q", tt.name, d.Message)
			}
		}
	}
}

// Under --allow, every construct that is not allowed is reported, the ones
// inside another one too, each at its own operator.
func TestEveryConstructNotAllowed(t *testing.T) {
	tests := []struct {
		name, src string
		allow     []string
		want      []string // the E060 messages, in order
	}{
		{"inside an operator", "chip A { in a, b, c; out y; impl { y <- (a & b) | c; } }", []string{"Nand"},
			[]string{"'|' is an Or, which is not allowed in this exercise", "'&' is an And, which is not allowed in this exercise"}},
		{"inside a select", "chip A { in clock clk; in en; out count[4]; reg value[4]; impl { on rising clk { value <- select en { 1: value + 'd1, 0: value }; } count <- value; } }",
			[]string{"Reg"},
			[]string{"'select' is a Mux, which is not allowed in this exercise", "'+' is an Add, which is not allowed in this exercise"}},
		{"in two arms", "chip A { in a[4], b[4], s; out y[4]; impl { y <- select s { 1: a & b, 0: ~a }; } }", []string{"Mux"},
			[]string{"'&' is an And, which is not allowed in this exercise", "'~' is a Not, which is not allowed in this exercise"}},
		{"under ~", "chip A { in a, b; out y; impl { y <- ~(a ^ b); } }", []string{"Nand"},
			[]string{"'~' is a Not, which is not allowed in this exercise", "'^' is a Xor, which is not allowed in this exercise"}},
		{"in a comparison", "chip A { in a[4], b[4]; out y; impl { y <- (a + b) == a; } }", []string{"Nand"},
			[]string{"'==' is an Eq, which is not allowed in this exercise", "'+' is an Add, which is not allowed in this exercise"}},
	}
	for _, tt := range tests {
		_, diags := elabSrc(t, tt.src, "", tt.allow...)
		var got []string
		for _, d := range diags {
			if d.Code == "E060" {
				got = append(got, d.Message)
			}
		}
		if strings.Join(got, "|") != strings.Join(tt.want, "|") || len(got) != len(diags) {
			t.Errorf("%s: E060 %q, want %q:\n%s", tt.name, got, tt.want, render(diags))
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
