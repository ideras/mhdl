package elab

import (
	"strings"
	"testing"
)

// The rules of arrays and run-time indexes.
func TestArrayErrors(t *testing.T) {
	head := "chip A { in clock clk; in a[8], ra[3], wide[4], one, we; out y[8], b, x[8]; reg r[8][8]; impl { wire q[8][8]; for i = 0 .. 7 { q[i] <- a; } "
	tail := " on rising clk { r[ra] <- a; } x <- r[0]; } }"
	tests := []struct {
		name, src, code, msg, help string
		allow                      []string
	}{
		{"index width", head + "y <- q[wide]; b <- q[0][0];" + tail,
			"E020", "the index 'wide' has 4 bits, but 'q' has 8 elements: it needs 3", "as in 'wide[2..0]'", nil},
		{"index of one bit", head + "y <- q[one]; b <- q[0][0];" + tail,
			"E020", "the index 'one' has 1 bit, but 'q' has 8 elements: it needs 3", "8 elements take an index of 3 bits", nil},
		{"index wider than one bit", "chip A { in a[8], ra[3]; out y[8]; impl { wire p[2][8]; p[0] <- a; p[1] <- a; y <- p[ra]; } }",
			"E020", "the index 'ra' has 3 bits, but 'p' has 2 elements: it needs 1", "use 1 bit of it, as in 'ra[0]'", nil},
		{"outside", head + "y <- q[8]; b <- q[0][0];" + tail,
			"E021", "'q' has 8 elements, so q[8] is outside it", "its elements are q[0] to q[7]", nil},
		{"a bit outside an element", head + "y <- q[0]; b <- q[1][8];" + tail,
			"E021", "'q[1][8]' used but 'q[1]' has 8 bits", "the bits of 'q[1]' are 7..0", nil},
		{"a whole array", head + "y <- q; b <- q[0][0];" + tail,
			"E020", "'q' is an array of 8 elements, not a signal", "q[0] to q[7]", nil},
		{"a slice of an array", head + "y <- q[7..0]; b <- q[0][0];" + tail,
			"E021", "'q' is an array of 8 elements, so 'q[7..0]' takes no slice of it", "q[0][7..4]", nil},
		{"two indexes on a bus", head + "y <- q[0]; b <- a[1][0];" + tail,
			"E021", "'a' is not an array, so 'a[1][0]' takes one index", "a bus of 8 bits", nil},
		{"a run-time target", head + "q[ra] <- a; y <- q[0]; b <- one;" + tail,
			"E032", "'q[ra]' picks at run time, so it cannot be driven", "each with a select", nil},
		{"a run-time bit target", head + "y[ra] <- one; b <- q[0][0];" + tail,
			"E032", "'y[ra]' picks at run time, so it cannot be driven", "", nil},
		{"a bare integer next to a signal", head + "y <- q[ra + 1]; b <- q[0][0];" + tail,
			"E023", "'1' is a bare integer, not a signal", "write 'd1", nil},
		{"a constant without $", "chip A { in ra[3]; out y; impl { const K = 1; wire q[8]; q <- '0; y <- q[ra - K]; } }",
			"E023", "'K' is a const, not a signal", "use '$K'", nil},
		{"one bit", head + "y <- q[0]; b <- one[ra];" + tail,
			"E021", "'one' is a single bit, so 'one[ra]' picks nothing", "without an index", nil},
		{"not allowed", head + "y <- q[ra]; b <- q[0][0];" + tail,
			"E060", "the run-time index 'q[ra]' is a Mux, which is not allowed in this exercise", "", []string{"Reg", "RAM"}},
		{"a register array not allowed", head + "y <- q[0]; b <- q[0][0];" + tail,
			"E060", "register array 'r' is a RAM, which is not allowed in this exercise", "", []string{"Mux"}},
		// The write's value is not allowed either, so the write port is never
		// made; the array is still written, so it is a RAM.
		{"a register array written with a construct not allowed", head + "y <- q[0]; b <- q[0][0]; on rising clk { r[ra] <- select we { 1: a, 0: r[ra] }; } x <- r[0]; } }",
			"E060", "register array 'r' is a RAM, which is not allowed in this exercise", "", []string{"Reg"}},
		{"a register array written outside a block, not allowed", head + "y <- q[0]; b <- q[0][0]; x <- r[1]; r[0] <- a; } }",
			"E060", "register array 'r' is a RAM, which is not allowed in this exercise", "", []string{"Reg"}},
		{"a register array nothing writes, not allowed", "chip A { in ra[3]; out y[8]; reg r[8][8]; impl { y <- r[ra]; } }",
			"E060", "register array 'r' is a ROM, which is not allowed in this exercise", "", []string{"Reg"}},
		{"an array written outside a block", head + "y <- q[0]; b <- q[0][0]; x <- r[1]; r[0] <- a; } }",
			"E037", "'r' is a register array: write it in an 'on rising clk' block", "one cell per cycle", nil},
		{"two writes", head + "y <- q[0]; b <- q[0][0]; on rising clk { r[0] <- a; }" + tail,
			"E037", "'r' is written twice, but a register array has one write port", "separate 'reg' lines", nil},
		{"a part of a cell", "chip A { in clock clk; in a[8], ra[3]; out y[8]; reg r[8][8]; impl { on rising clk { r[ra][3..0] <- a[3..0]; } y <- r[0]; } }",
			"E037", "a clock block writes a whole cell of 'r', not 'r[ra][3..0]'", "concatenation", nil},
		{"a whole array in a block", "chip A { in clock clk; in a[8]; out y[8]; reg r[8][8]; impl { on rising clk { r <- a; } y <- r[0]; } }",
			"E037", "'r' is a register array: a clock block writes one cell of it", "r[INDEX] <- ...;", nil},
		{"an array of no elements", "chip A { out y; impl { wire q[0][8]; y <- '0; } }",
			"E052", "'q' has 0 elements, but an array has at least one", "", nil},
		{"a huge wire array", "chip A { out y; impl { wire q[100000][8]; y <- '0; } }",
			"E052", "'q' has 100000 elements, but a wire array has at most 65,536", "reg q[100000][8];", nil},
		{"reg parameters by position", "chip A { out y; reg<4> r[4][8]; impl { y <- r[0][0]; } }",
			"E050", "the parameters of 'reg' are given by name", "BASE = 0x00400000", nil},
		{"an unknown reg parameter", "chip A { out y; reg<STRDE = 4> r[4][8]; impl { y <- r[0][0]; } }",
			"E050", "'reg' has no parameter 'STRDE'", "did you mean 'STRIDE'?", nil},
		{"reg parameters on a register", "chip A { in clock clk; out y; reg<BASE = 4> r; impl { on rising clk { r <- y; } y <- r; } }",
			"E050", "'r' is one register, so it takes no BASE or STRIDE", "", nil},
		{"a wire array never driven", "chip A { in ra[2]; out y[8]; impl { wire q[4][8]; y <- q[ra]; } }",
			"E031", "wire array 'q' is never driven", "q[0] <- ...;", nil},
		{"a wire array never used", "chip A { out y; impl { wire q[4][8]; y <- '0; } }",
			"W001", "wire array 'q' is never used", "", nil},
		{"a register array never read", "chip A { in clock clk; in a[8]; out y; reg r[4][8]; impl { on rising clk { r[0] <- a; } y <- '0; } }",
			"W001", "register array 'r' is never read", "", nil},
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
	// One mistake, one message.
	_, diags := elabSrc(t, head+"y <- q[wide]; b <- q[0][0];"+tail, "")
	if got := codes(diags); got != "E020" {
		t.Errorf("diagnostics %q, want one E020:\n%s", got, render(diags))
	}
}

// A wire array is its elements; a run-time index is a hidden index chip; a
// register array is one hidden memory with a read port for each index,
// shared by the reads that use it, and the write port of its one statement.
func TestArrayNetlist(t *testing.T) {
	src := `chip A { in clock clk; in a[8], ra[3], wa[3], we; out y[8], z[8], w[8], v; reg r[8][8]; reg<BASE = 0x40, STRIDE = 4> rom[4][8]; impl {
		wire q[8][8];
		for i = 0 .. 7 { q[i] <- a; }
		y <- q[ra];
		v <- a[ra];
		on rising clk { r[wa] <- select we { 1: a, 0: r[wa] }; }
		z <- r[ra] ^ r[ra];
		w <- r[2] & rom[ra[1..0]];
	} }`
	nl, diags := elabSrc(t, src, "A")
	if len(diags) > 0 {
		t.Fatalf("diagnostics:\n%s", render(diags))
	}
	for i := range 8 {
		if _, ok := nl.Lookup("top.q[" + string(rune('0'+i)) + "]"); !ok {
			t.Errorf("no signal top.q[%d]", i)
		}
	}
	if _, ok := nl.Lookup("top.q"); ok {
		t.Errorf("the array itself is a signal")
	}
	counts := map[string]int{}
	var mem, rom *Node
	for _, n := range nl.Nodes {
		if n.Spec == nil {
			continue
		}
		counts[n.Spec.Name]++
		switch n.Path {
		case "top.r":
			mem = n
		case "top.rom":
			rom = n
		}
	}
	if counts["index"] != 2 {
		t.Errorf("index chips: %v, want two (q[ra] and a[ra])", counts)
	}
	if mem == nil || !mem.Hidden || clockOf(mem).Sig < 0 || len(mem.Outputs) != 2 || len(mem.Inputs) != 2+3 {
		t.Fatalf("top.r: %+v", mem)
	}
	if mem.Params["DEPTH"] != 8 || mem.Params["S"] != 3 || mem.Params["W"] != 8 {
		t.Errorf("top.r params %v", mem.Params)
	}
	if we := mem.Inputs[4]; we.Sig < 0 {
		t.Errorf("the write enable of top.r is %+v, want the select's", we)
	}
	if a := mem.Inputs[1]; a.Sig >= 0 || a.Const != 2 || a.Width != 3 {
		t.Errorf("the read port of r[2] has address %+v", a)
	}
	if rom == nil || clockOf(rom).Sig >= 0 || len(rom.Inputs) != 1 || rom.Params["BASE"] != 0x40 || rom.Params["STRIDE"] != 4 {
		t.Errorf("top.rom: %+v", rom)
	}
}
