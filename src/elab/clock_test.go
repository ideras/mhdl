package elab

import (
	"strings"
	"testing"
)

// The clock's wiring: a clock pin takes only the chip's clock, the clock
// feeds only clock pins, and a chip has one clock (E036). An unconnected
// clock pin is E013, with a help that writes the fix.
func TestClockErrors(t *testing.T) {
	counter := "chip Counter { in clock clk; in en; out q[4]; impl { Reg<4> r(clk <- clk, d <- n, we <- en, q -> q); Add<4>(a <- q, b <- 4'd1, cin <- false, sum -> n, cout -> _); } }\n"
	tests := []struct{ name, src, code, msg, help string }{
		{"no clock to connect", "chip A { in d; out q; impl { DFF f(d <- d, q -> q); } }",
			"E013", "pin 'clk' of DFF is not connected", "declare 'in clock clk;' in chip A and connect clk <- clk"},
		{"clock not connected", "chip A { in clock ck; in d; out q; impl { DFF f(d <- d, q -> q); } }",
			"E013", "pin 'clk' of DFF is not connected", "connect the clock of chip A: 'clk <- ck'"},
		{"a data input as the clock", "chip A { in clock clk; in d, en; out q; impl { DFF f(clk <- en, d <- d, q -> q); } }",
			"E036", "'en' is not a clock, so it cannot drive pin 'clk' of DFF", "connect the clock of chip A: 'clk <- clk'"},
		{"a constant as the clock", "chip A { in d; out q; impl { DFF f(clk <- true, d <- d, q -> q); } }",
			"E036", "'true' is not a clock, so it cannot drive pin 'clk' of DFF", "declare 'in clock clk;' in chip A"},
		{"a gated clock", "chip A { in clock clk; in d, en; out q; impl { And(a <- clk, b <- en, y -> g); DFF f(clk <- g, d <- d, q -> q); } }",
			"E036", "the clock 'clk' drives pin 'a' of And, a data input", "to slow a circuit down, use an enable"},
		{"the clock in an expression", "chip A { in clock clk; in en; out y; impl { y <- clk & en; } }",
			"E036", "the clock 'clk' cannot be used as data", "the clock feeds only clock pins, as in 'clk <- clk'"},
		{"the clock on a wire", "chip A { in clock clk; out y; impl { wire c <- clk; y <- c; } }",
			"E036", "the clock 'clk' cannot be used as data", ""},
		{"the clock to an out port", "chip A { in clock clk; out y; impl { y <- clk; } }",
			"E036", "the clock 'clk' cannot be used as data", ""},
		{"the clock as a selector", "chip A { in clock clk; in a, b; out y; impl { y <- select clk { 1: a, 0: b }; } }",
			"E036", "the clock 'clk' cannot be used as data", ""},
		{"a user chip's clock from data", counter + "chip T { in clock clk; in en; out q[4]; impl { Counter c(clk <- en, en <- en, q -> q); } }",
			"E036", "'en' is not a clock, so it cannot drive pin 'clk' of Counter", ""},
		{"a user chip's clock not connected", counter + "chip T { in en; out q[4]; impl { Counter c(en <- en, q -> q); } }",
			"E013", "pin 'clk' of Counter is not connected", "declare 'in clock clk;' in chip T and connect clk <- clk"},
		{"the clock to a data input of a user chip", counter + "chip T { in clock clk; out q[4]; impl { Counter c(clk <- clk, en <- clk, q -> q); } }",
			"E036", "the clock 'clk' drives pin 'en' of Counter, a data input", ""},
		{"two clocks", "chip A { in clock a; in clock b; out y; impl { y <- '0; } }",
			"E036", "chip A has two clocks, 'a' and 'b'", "make 'b' an ordinary input, 'in b;', and use it as an enable"},
		{"driving the clock", "chip A { in clock clk; out y; impl { clk <- '0; y <- '0; } }",
			"E032", "'in' port 'clk' cannot be driven inside the chip", ""},
		{"a clock nothing uses", "chip A { in clock clk; in a; out y; impl { Not(x <- a, y -> y); } }",
			"W001", "the clock 'clk' is never used", "or remove 'in clock clk;' if chip A has none"},
	}
	for _, tt := range tests {
		_, diags := elabSrc(t, tt.src, "")
		var found bool
		for _, d := range diags {
			if d.Code == tt.code && d.Message == tt.msg && strings.Contains(d.Help, tt.help) {
				found = true
			}
		}
		if !found {
			t.Errorf("%s: no %s %q (help %q) in:\n%s", tt.name, tt.code, tt.msg, tt.help, render(diags))
		}
	}
}

// A design wired right: no diagnostics. The clock reaches no node of the
// netlist, but every clock signal, and every clock pin's path, is known.
func TestClockNetlist(t *testing.T) {
	src := `chip Counter { in clock clk; in en; out q[4]; impl {
		Reg<4> r(clk <- clk, d <- n, we <- en, q -> q);
		Add<4>(a <- q, b <- 4'd1, cin <- false, sum -> n, cout -> _);
		probe clk;
	} }
	chip Top { in clock sys; in go; out q[4]; impl { Counter c(clk <- sys, en <- go, q -> q); } }`
	nl, diags := elabSrc(t, src, "Top")
	if len(diags) > 0 {
		t.Fatalf("diagnostics:\n%s", render(diags))
	}
	if name, ok := nl.ClockName(); !ok || name != "sys" {
		t.Errorf("clock = %q, %v", name, ok)
	}
	for _, i := range nl.Inputs {
		if nl.Signals[i].Clock {
			t.Errorf("the clock %s is among the inputs", nl.Signals[i].Path)
		}
	}
	var clocks []string
	for _, s := range nl.Signals {
		if s.Clock {
			clocks = append(clocks, s.Path)
		}
	}
	if got := strings.Join(clocks, " "); got != "top.sys top.c.clk" {
		t.Errorf("clock signals: %s", got)
	}
	for _, n := range nl.Nodes {
		for _, in := range n.Inputs {
			if in.Sig >= 0 && nl.Signals[in.Sig].Clock {
				t.Errorf("node %s reads the clock", n.Path)
			}
		}
	}
	if op, ok := nl.Lookup("top.c.r.clk"); !ok || !nl.Signals[op.Sig].Clock {
		t.Errorf("top.c.r.clk = %+v, %v", op, ok)
	}
	if len(nl.Probes) != 1 || !nl.Signals[nl.Probes[0].Op.Sig].Clock {
		t.Errorf("probes: %+v", nl.Probes)
	}
	// A built-in at the top: its clock pin is the top clock.
	nl, _ = elabSrc(t, "", "Reg<8>")
	if name, ok := nl.ClockName(); !ok || name != "clk" || len(nl.Inputs) != 2 || len(nl.Nodes[0].Inputs) != 2 {
		t.Errorf("Reg<8> at the top: clock %q %v, inputs %v", name, ok, nl.Inputs)
	}
}
