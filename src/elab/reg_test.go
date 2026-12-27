package elab

import (
	"strings"
	"testing"
)

// The rules of registers and clock blocks: E037 for a register written out
// of place, E036 for a block on something that is not the clock, W006 for a
// register nothing writes.
func TestRegErrors(t *testing.T) {
	head := "chip A { in clock clk; in a[4], en; out y[4]; reg r[4]; impl { "
	tests := []struct {
		name, src, code, msg, help string
		allow                      []string
	}{
		{"written outside a block", head + "r <- a; y <- r; } }",
			"E037", "'r' is a register: write it in an 'on rising clk' block", "on rising clk { r <- ...; }", nil},
		{"driven by an instance", head + "Not<4>(x <- a, y -> r); y <- r; } }",
			"E037", "'r' is a register: write it in an 'on rising clk' block", "", nil},
		{"written twice", head + "on rising clk { r <- a; } on rising clk { r <- '0; } y <- r; } }",
			"E037", "'r' is written twice, here and at line 1", "choose between its values with select", nil},
		{"a wire in a block", head + "wire w[4]; on rising clk { r <- a; w <- a; } y <- r | w; } }",
			"E037", "'w' is a wire, and a clock block writes only registers", "reg w[4];", nil},
		{"an out port in a block", head + "on rising clk { r <- a; y <- a; } } }",
			"E037", "'y' is an 'out' port, and a clock block writes only registers", "drive the port from it: 'y <- value;'", nil},
		{"a slice of a register", head + "on rising clk { r[1..0] <- a[1..0]; } y <- r; } }",
			"E037", "a clock block writes a whole register, not 'r[1..0]'", "r <- {...};", nil},
		{"a bit of a register, picked at run time", head + "on rising clk { r[a[1..0]] <- en; } y <- r; } }",
			"E037", "a clock block writes a whole register, not 'r[a[1..0]]'", "r <- {...};", nil},
		{"a run-time index, with the width of the register", head + "on rising clk { r[a[1..0]] <- a; } y <- r; } }",
			"E037", "a clock block writes a whole register, not 'r[a[1..0]]'", "r <- {...};", nil},
		{"an unknown register", head + "on rising clk { q <- a; } y <- r; } }",
			"E032", "unknown name 'q'", "reg q[N];", nil},
		{"a block on a data input", head + "on rising en { r <- a; } y <- r; } }",
			"E036", "on rising en: 'en' is not the clock of chip A", "write 'on rising clk'", nil},
		{"a block in a chip without a clock", "chip A { in a[4]; out y[4]; reg r[4]; impl { on rising clk { r <- a; } y <- r; } }",
			"E036", "on rising clk: chip A has no clock", "declare it, 'in clock clk;'", nil},
		{"a misspelled clock", head + "on rising clck { r <- a; } y <- r; } }",
			"E032", "unknown name 'clck'", "write 'on rising clk'", nil},
		{"never written", head + "y <- r; } }",
			"W006", "register 'r' is never written, so it stays at 0", "on rising clk { r <- ...; }", nil},
		{"never read", head + "on rising clk { r <- a; } y <- a; } }",
			"W001", "register 'r' is never read", "", nil},
		{"widths", head + "on rising clk { r <- en; } y <- r; } }",
			"E020", "width mismatch on the register 'r': expected 4 bits, got 1 (signal 'en')", "", nil},
		{"not allowed", head + "on rising clk { r <- a; } y <- r; } }",
			"E060", "register 'r' is a Reg, which is not allowed in this exercise", "allowed here are: Nand", []string{"Nand"}},
		{"a select that does not cover", head + "on rising clk { r <- select a[1..0] { 0: r, 1: a }; } y <- r; } }",
			"E024", "select on 'a[1..0]' does not cover 2 and 3", "", nil},
	}
	for _, tt := range tests {
		_, diags := elabSrc(t, tt.src, "", tt.allow...)
		found := false
		for _, d := range diags {
			if d.Code == tt.code && d.Message == tt.msg && strings.Contains(d.Help, tt.help) {
				found = true
			}
		}
		if !found {
			t.Errorf("%s: no %s %q (help %q) in:\n%s", tt.name, tt.code, tt.msg, tt.help, render(diags))
		}
	}
	// One mistake, one message: a select that does not cover its values is
	// reported once, though its register has data and an enable.
	_, diags := elabSrc(t, head+"on rising clk { r <- select a[1..0] { 0: r, 1: a }; } y <- r; } }", "")
	if got := codes(diags); got != "E024" {
		t.Errorf("diagnostics %q, want one E024:\n%s", got, render(diags))
	}
}

// A register is a Reg named after it, on the chip's clock. A hold arm is its
// enable, and the data leaves it out: a select with one arm that loads needs
// no multiplexer.
func TestRegNetlist(t *testing.T) {
	src := `chip A { in clock clk; in a[4], en, rst; out y[4], z[4], w[4]; reg hold[4], always[4], never[4], sel[4]; impl {
		on rising clk {
			hold <- select en { 1: hold + 'd1, 0: hold };
			always <- a;
		}
		on rising clk { never <- never; }
		on rising clk { sel <- select {rst, en} { 2'b00: sel, 2'b01: a, _: '0 }; }
		y <- hold; z <- always | never; w <- sel;
	} }`
	nl, diags := elabSrc(t, src, "A")
	if len(diags) > 0 {
		t.Fatalf("diagnostics:\n%s", render(diags))
	}
	regs := map[string]*Node{}
	var chips []string
	for _, n := range nl.Nodes {
		if n.Spec == nil {
			continue
		}
		chips = append(chips, n.Spec.Name)
		if n.Spec.Name == "Reg" {
			regs[n.Path] = n
			if n.Hidden || clockOf(n).Sig < 0 || nl.Signals[clockOf(n).Sig].Path != "top.clk" {
				t.Errorf("%s: hidden %v, clock %+v", n.Path, n.Hidden, clockOf(n))
			}
		}
	}
	if len(regs) != 4 {
		t.Fatalf("Regs: %v (chips %v)", regs, chips)
	}
	weOf := func(p string) Operand { return regs[p].Inputs[1] }
	if we := weOf("top.always"); we.Sig >= 0 || we.Const != 1 {
		t.Errorf("always loads: we = %+v", we)
	}
	if we := weOf("top.never"); we.Sig >= 0 || we.Const != 0 {
		t.Errorf("never <- never: we = %+v", we)
	}
	if we := weOf("top.hold"); we.Sig < 0 {
		t.Errorf("hold: we = %+v, want the select's enable", we)
	}
	// hold's data is hold + 'd1 itself: one Mux (the enable) and no other.
	muxes := strings.Count(strings.Join(chips, " "), "Mux")
	if muxes != 1 {
		t.Errorf("chips %v: want one Mux, the enable of hold", chips)
	}
	if op, ok := nl.Lookup("top.hold"); !ok || regs["top.hold"].Outputs[0].Sig != op.Sig {
		t.Errorf("top.hold is not the output of its Reg")
	}
	if _, ok := nl.Lookup("top.hold.we"); !ok {
		t.Errorf("the pins of a register's Reg have no paths")
	}
}

// clockOf returns what the clock pin of a node is connected to.
func clockOf(n *Node) Operand {
	for _, p := range n.Pins {
		if p.Clock {
			return p.Op
		}
	}
	return Operand{Sig: -1}
}
