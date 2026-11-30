package elab

import (
	"strings"
	"testing"

	"github.com/ideras/mhdl/ast"
	"github.com/ideras/mhdl/builtin"
	"github.com/ideras/mhdl/diag"
	"github.com/ideras/mhdl/lib/core"
	"github.com/ideras/mhdl/parser"
	"github.com/ideras/mhdl/source"
)

// elabSrc checks src: with top, that chip; otherwise every chip whose
// generics all have defaults.
func elabSrc(t *testing.T, src, top string, allow ...string) (*Netlist, diag.List) {
	t.Helper()
	f, pd := parser.ParseFile(source.NewFile("t.hdl", []byte(src)))
	if pd.HasErrors() {
		t.Fatalf("syntax error: %v", pd)
	}
	opts := Options{Libraries: []*builtin.Library{core.Library}}
	if allow != nil {
		opts.Allow = allow
	}
	d := New([]*ast.File{f}, opts)
	var nl *Netlist
	if top == "" {
		for _, tp := range d.DefaultTops() {
			d.Netlist(tp)
		}
	} else {
		var err error
		if nl, err = d.Netlist(top); err != nil {
			t.Fatal(err)
		}
	}
	return nl, append(pd, d.Diagnostics()...)
}

func TestErrors(t *testing.T) {
	tests := []struct {
		name, src, code, msg, help string
	}{
		{"unknown chip", "chip A { in a; out y; impl { Nnad(a <- a, b <- a, y -> y); } }",
			"E010", "no chip named 'Nnad'; did you mean 'Nand'?", ""},
		{"unknown pin", "chip A { in a; out y; impl { Nand(a <- a, b <- a, c <- a, y -> y); } }",
			"E011", "chip Nand has no pin 'c'", "its pins are a, b and y"},
		{"unknown pin, near", "chip A { in a; out y; impl { Mux(a <- a, b <- a, sell <- a, y -> y); } }",
			"E011", "chip Mux has no pin 'sell'", "did you mean 'sel'?"},
		{"input with ->", "chip A { in a; out y; impl { Not(x -> a, y -> y); } }",
			"E012", "pin 'x' of Not is an input; use '<-'", ""},
		{"output with <-", "chip A { in a; out y; impl { Not(x <- a, y <- y); } }",
			"E012", "pin 'y' of Not is an output; use '->'", ""},
		{"input not connected", "chip A { in a; out y; impl { Mux<1>(a <- a, b <- a, y -> y); } }",
			"E013", "pin 'sel' of Mux<1> is not connected", ""},
		{"pin twice", "chip A { in a; out y; impl { Nand(a <- a, a <- a, b <- a, y -> y); } }",
			"E014", "pin 'a' of Nand is connected twice", ""},
		{"width of signal", "chip A { in a[4]; out y[8]; impl { Not<8>(x <- a, y -> y); } }",
			"E020", "width mismatch on pin 'x' of Not<8>: expected 8 bits, got 4 (signal 'a')", "SignExt<4, 8>"},
		{"width of slice", "chip A { in a[8]; out y[4]; impl { Not<4>(x <- a, y -> y); } }",
			"E020", "expected 4 bits, got 8 (signal 'a')", "'a[3..0]'"},
		{"width of literal", "chip A { out y[8]; impl { Not<8>(x <- 4'hF, y -> y); } }",
			"E020", "expected 8 bits, got 4 (literal '4'hF')", "8'd15"},
		{"width of output", "chip A { in a[8]; out y[4]; impl { Not<8>(x <- a, y -> y); } }",
			"E020", "width mismatch on pin 'y' of Not<8>: expected 8 bits, got 4 (signal 'y')", ""},
		{"width of assignment", "chip A { in a[8]; out y[4]; impl { y <- a; } }",
			"E020", "width mismatch on the assignment to 'y': expected 4 bits, got 8 (signal 'a')", ""},
		{"no width to infer", "chip A<N = 3> { out y; impl { $N -> lim; y <- lim[0]; } }",
			"E020", "cannot tell the width of 'lim'", "${NAME:N}"},
		{"bit out of range", "chip A { in a; out y; impl { y <- a[3]; } }",
			"E021", "'a[3]' used but 'a' has 1 bit", ""},
		{"slice low..high", "chip A { in a[8]; out y[4]; impl { y <- a[0..3]; } }",
			"E021", "'a[0..3]' is written low..high; write 'a[3..0]'", ""},
		{"value too big", "chip A { out y[2]; impl { const V = 4; y <- $V; } }",
			"E022", "'$V' is 4, which does not fit in 2 bits", ""},
		{"bare const", "chip A { out y[2]; impl { const V = 1; y <- V; } }",
			"E023", "'V' is a const, not a signal", "'$V'"},
		{"bare loop variable", "chip A { out y[2]; impl { for i = 0 .. 1 { y[i] <- i; } } }",
			"E023", "'i' is a loop variable, not a signal", ""},
		{"two drivers", "chip A { in a; out y; impl { Not n1(x <- a, y -> y); Not n2(x <- a, y -> y); } }",
			"E030", "bit 0 of 'y' has two drivers: 'n1.y' and 'n2.y'", ""},
		{"never driven", "chip A { in a; out y; impl { } }",
			"E031", "'y' is never driven", "'y -> y'"},
		{"bits never driven", "chip A { in a; out y[8]; impl { y[7..4] <- '0; y[0] <- a; } }",
			"E031", "bits 3..1 of 'y' are never driven", ""},
		{"bit never driven", "chip A { in a; out y[2]; impl { y[1] <- a; } }",
			"E031", "bit 0 of 'y' is never driven", ""},
		{"unknown name", "chip A { in a; out y; impl { y <- q; } }",
			"E032", "unknown name 'q'", ""},
		{"unknown name, near", "chip A { in alpha; out y; impl { y <- alpah; } }",
			"E032", "unknown name 'alpah'", "did you mean 'alpha'?"},
		{"driving an in port", "chip A { in a; out y; impl { a <- '0; y <- a; } }",
			"E032", "'in' port 'a' cannot be driven inside the chip", ""},
		{"slice of an undeclared name", "chip A { in a; out y; impl { Not(x <- a, y -> t[0]); y <- a; } }",
			"E032", "unknown name 't'", "'wire t[1];'"},
		{"unknown bus driven bit by bit", "chip A { in a[4]; out y[4]; impl { c[3] <- a[3]; y <- c; } }",
			"E032", "unknown name 'c'", "'wire c[4];'"},
		{"unknown bus driven bit by bit in a loop", "chip Inv<N = 4> { in a[N]; out y[N]; impl { for i = 0 .. N-1 { Not n[i](x <- a[i], y -> c[i]); } y <- c; } }",
			"E032", "unknown name 'c'", "'wire c[N];'"},
		{"unknown bus, a carry chain that also reads c[i-1]", "chip R<N = 4> { in a[N], cin; out y[N]; impl { for i = 0 .. N-1 { if (i == 0) { Xor x[i](a <- a[i], b <- cin, y -> c[i]); } else { Xor x[i](a <- a[i], b <- c[i-1], y -> c[i]); } } y <- c; } }",
			"E032", "unknown name 'c'", "'wire c[N];'"},
		{"unknown bus, a loop bound with a const", "chip A { in a[4]; out y[4]; impl { const W = 4; for i = 0 .. W-1 { c[i] <- a[i]; } y <- c; } }",
			"E032", "unknown name 'c'", "'wire c[W];'"},
		{"unknown bus, a loop bound plus one", "chip A<N = 3> { in a[N+1]; out y[N+1]; impl { for i = 0 .. N { c[i] <- a[i]; } y <- c; } }",
			"E032", "unknown name 'c'", "'wire c[N+1];'"},
		{"unknown bus, a loop bound that is a number", "chip A { in a[4]; out y[4]; impl { for i = 0 .. 3 { c[i] <- a[i]; } y <- c; } }",
			"E032", "unknown name 'c'", "'wire c[4];'"},
		{"unknown bus, an index that is not the loop variable", "chip A<N = 4> { in a[N]; out y[N]; impl { c[0] <- a[0]; for i = 0 .. N-2 { c[i+1] <- a[i+1]; } y <- c; } }",
			"E032", "unknown name 'c'", "'wire c[4];'"},
		{"unknown bus, two loops with different bounds", "chip A<N = 4, M = 4> { in a[N]; out y[N]; impl { for i = 0 .. N-1 { c[i] <- a[i]; } for i = 0 .. M-1 { y[i] <- c[i]; } } }",
			"E032", "unknown name 'c'", "'wire c[4];'"},
		{"unknown bus, a bound with an outer loop's variable", "chip A { in a[4]; out y[4]; impl { for j = 3 .. 3 { for i = 0 .. j { c[i] <- a[i]; } } y <- c; } }",
			"E032", "unknown name 'c'", "'wire c[4];'"},
		{"unknown bus, a loop that skips the high bits", "chip A<N = 4> { in a[N]; out y[N]; impl { for i = 0 .. N-1 { if (i < 2) { c[i] <- a[i]; } } y <- a; } }",
			"E032", "unknown name 'c'", "'wire c[2];'"},
		{"unknown name in a width", "chip A { in a[W]; out y; impl { y <- '0; } }",
			"E032", "unknown name 'W'", ""},
		{"declared twice", "chip A { in a; out y; impl { wire a; y <- a; } }",
			"E033", "'a' is already declared at line 1", ""},
		{"label in a loop", "chip A { in a; out y; impl { for i = 0 .. 1 { Not n(x <- a, y -> _); } y <- a; } }",
			"E033", "instance 'n' is already declared at line 1", "n[i]"},
		{"label and signal", "chip A { in a; out y; impl { Not y(x <- a, y -> y); } }",
			"E033", "'y' names both an instance and a signal", ""},
		{"const and signal", "chip A { in a; out y; impl { const a = 1; y <- a; } }",
			"E033", "'a' is already declared as a signal", ""},
		{"chip twice", "chip A { out y; impl { y <- '0; } } chip A { out y; impl { y <- '0; } }",
			"E034", "chip 'A' is already defined at line 1", ""},
		{"missing parameter", "chip B<N> { out y; impl { y <- '0; } } chip A { out y; impl { B(y -> y); } }",
			"E050", "chip B needs a value for 'N'", ""},
		{"unknown parameter", "chip A { in a; out y; impl { Mux<W = 1>(a <- a, b <- a, sel <- a, y -> y); } }",
			"E050", "chip Mux has no parameter 'W'", ""},
		{"too many arguments", "chip A { in a; out y; impl { Not<1, 2>(x <- a, y -> y); } }",
			"E050", "chip Not takes 1 generic argument, got 2", ""},
		{"parameter given twice", "chip A { in a; out y; impl { Not<1, N = 1>(x <- a, y -> y); } }",
			"E050", "parameter 'N' of chip Not is given twice", ""},
		{"out of range", "chip A { in a[7]; out y; impl { Decoder<7>(x <- a, y -> _); y <- '0; } }",
			"E050", "Decoder: 'K' must be from 1 to 6, got 7", ""},
		{"validate", "chip A { in a[32]; out y[16]; impl { SignExt<32, 16>(x <- a, y -> y); } }",
			"E050", "SignExt: 'IN' (32) must not be larger than 'OUT' (16)", ""},
		{"same parameters", "chip R { in a; out y; impl { R r(a <- a, y -> y); } }",
			"E051", "chip R instantiates itself with the same parameters", ""},
		{"too deep", "chip D<N = 0> { in a; out y; impl { D<N + 1> d(a <- a, y -> y); } }",
			"E051", "chips are nested more than 64 deep", ""},
		{"long loop", "chip A { in a; out y; impl { for i = 0 .. 100000 { } y <- a; } }",
			"E051", "this loop runs 100001 times; the limit is 100,000", ""},
		{"zero width", "chip A { out y; impl { wire w[0]; y <- '0; } }",
			"E052", "the width of 'w' is 0, but a signal has 1 to 64 bits", ""},
		{"wide", "chip A { out y; impl { wire w[65]; y <- '0; } }",
			"E052", "the width of 'w' is 65, but a signal has 1 to 64 bits", ""},
		{"division by zero", "chip A<N = 4> { out y[N / (N - 4)]; impl { y <- '0; } }",
			"E052", "division by zero in 'N / (N - 4)'", ""},
		{"part without a width", "chip A { in a[3]; out y[4]; impl { y <- {'1, a}; } }",
			"E020", "''1' has no width of its own, so it cannot be part of '{'1, a}'", "1'h1"},
		{"fill part of a concatenation, with the gap it must fill", "chip A { in a[5]; out y[8]; impl { y <- {'0, a}; } }",
			"E020", "''0' has no width of its own, so it cannot be part of '{'0, a}'", "use a sized literal, such as 3'h0"},
		{"unsized part of a concatenation, with the gap it must fill", "chip A { in a[5]; out y[8]; impl { y <- {'d1, a}; } }",
			"E020", "''d1' has no width of its own", "use a sized literal, such as 3'd1"},
		{"fill part of a concatenation with no width to fill", "chip A { in a[5]; out y; impl { wire w <- {'0, a}; y <- w[0]; } }",
			"E020", "''0' has no width of its own", "use a sized literal with the width this part needs, such as 4'h0 for 4 bits"},
		{"unsized part of a concatenation with no width to fill", "chip A { in a[5]; out y; impl { wire w <- {'d300, a}; y <- w[0]; } }",
			"E020", "''d300' has no width of its own", "such as 9'd300 for 9 bits"},
		{"value part with no width to fill, too large for 8 bits", "chip A<K = 300> { in a[3]; out y; impl { wire w <- {$K, a}; y <- w[0]; } }",
			"E020", "'$K' has no width of its own", "such as ${K:9}"},
		{"value part without a width", "chip A<K = 1> { in a[3]; out y[4]; impl { y <- {$K, a}; } }",
			"E020", "'$K' has no width of its own", "${K:1}"},
		{"braced value part without a width", "chip A<K = 1> { in a[3]; out y[4]; impl { y <- {${K}, a}; } }",
			"E020", "'${K}' has no width of its own", "such as ${K:1}"},
		{"braced value part with no width to fill", "chip A<K = 1> { in a[3]; out y; impl { wire w <- {${K}, a}; y <- w[0]; } }",
			"E020", "'${K}' has no width of its own", "such as ${K:8}"},
		{"unsized part too large for the gap", "chip A { in a[5]; out y[8]; impl { y <- {'d9, a}; } }",
			"E020", "''d9' has no width of its own", "9 needs 4 bits, but the other parts leave room for 3"},
		{"value part too large for the gap", "chip A<K = 5> { in a[3]; out y[4]; impl { y <- {$K, a}; } }",
			"E020", "'$K' has no width of its own", "5 needs 3 bits, but the other parts leave room for 1"},
		{"fill part next to a part that failed", "chip A { in a[5]; out y[8]; impl { y <- {'0, x}; } }",
			"E020", "''0' has no width of its own", "use a sized literal with the width this part needs"},
		{"one bit expected", "chip A { in a[4]; out y; impl { y <- a; } }",
			"E020", "width mismatch on the assignment to 'y': expected 1 bit, got 4 (signal 'a')", "use one of its bits, such as 'a[0]'"},
		{"too large for one bit", "chip A { in a; out y; impl { y <- 'd2; } }",
			"E022", "''d2' is 2, which does not fit in 1 bit", "1 bit holds 0 to 1; 2 needs 2 bits"},
		{"concatenation width", "chip A { in a[3]; out y[8]; impl { y <- {a, a}; } }",
			"E020", "width mismatch on the assignment to 'y': expected 8 bits, got 6 ('{a, a}')", ""},
		{"repetition count 0", "chip A<N = 0> { in a; out y; impl { y <- {$N{a}}; } }",
			"E052", "the repetition count '$N' is 0", ""},
		{"too wide", "chip A<N = 33> { in a[2]; out y; impl { Not<66>(x <- {$N{a}}, y -> _); y <- a[0]; } }",
			"E050", "Not: 'N' must be from 1 to 64, got 66", ""},
		{"repetition too wide", "chip A<N = 33> { in a[2]; out y; impl { wire w <- {$N{a}}; y <- w[0]; } }",
			"E052", "'{$N{a}}' is 66 bits wide, but a signal has 1 to 64 bits", ""},
		{"unknown count", "chip A { in a; out y; impl { y <- {$M{a}}; } }",
			"E032", "unknown name 'M'", ""},
		{"wire initializer width", "chip A { in a[3]; out y; impl { wire w[4] <- a; y <- w[0]; } }",
			"E020", "width mismatch on the assignment to 'w': expected 4 bits, got 3 (signal 'a')", ""},
		{"wire initializer declared twice", "chip A { in a; out y; impl { wire y <- a; } }",
			"E033", "'y' is already declared at line 1", ""},
		{"no width to infer from a wire initializer", "chip A { out y; impl { wire w <- '1; y <- w; } }",
			"E020", "cannot tell the width of 'w'", ""},
		{"loop", "chip A { out y; impl { Not a(x <- y, y -> p); Not b(x <- p, y -> y); } }",
			"E040", "combinational loop: a -> b -> a", "register"},
		{"self loop", "chip A { out y; impl { Not inv(x <- y, y -> y); } }",
			"E040", "combinational loop: inv -> inv", ""},
		{"assignment loop", "chip A { out y; impl { wire p; p <- y; Not n(x <- p, y -> y); } }",
			"E040", "combinational loop: p -> n -> p", ""},
		{"loop through a chip's ports",
			"chip Buf { in a; out y; impl { y <- a; } } chip A { out y; impl { Buf b(a <- s, y -> s); y <- s; } }",
			"E040", "combinational loop: b -> b", ""},
		{"loop inside a chip",
			"chip L { in a; out y; impl { Not g1(x <- y, y -> p); Not g2(x <- p, y -> y); } } chip A { out y; impl { L l(a <- '0, y -> y); } }",
			"E040", "combinational loop: g1 -> g2 -> g1", ""},
	}
	for _, tt := range tests {
		_, diags := elabSrc(t, tt.src, "")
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
		if !strings.Contains(found.Message, tt.msg) || !strings.Contains(found.Help, tt.help) {
			t.Errorf("%s:\n got  %s (help %q)\n want %q (help containing %q)", tt.name, found.Message, found.Help, tt.msg, tt.help)
		}
	}
}

func TestAllowAndWarnings(t *testing.T) {
	_, diags := elabSrc(t, "chip A { in a; out y; impl { Not(x <- a, y -> y); } }", "", "Nand")
	if codes(diags) != "E060" || !strings.Contains(diags[0].Help, "allowed here are: Nand") {
		t.Errorf("allow:\n%s", render(diags))
	}
	src := `chip A { in a[2]; out y; impl {
		wire hi <- a[1], lo <- a[0];
		Not n(x <- hi, y -> spare);
		y <- hi;
	} }`
	_, diags = elabSrc(t, src, "")
	got := render(diags)
	if codes(diags) != "W001 W001" || !strings.Contains(got, "wire 'lo' is never used") ||
		!strings.Contains(got, "'spare' is never used") {
		t.Errorf("warnings:\n%s", got)
	}
	// A chip that replaces a built-in is used instead of it.
	_, diags = elabSrc(t, "chip Not { in a; out y; impl { Nand(a <- a, b <- a, y -> y); } } chip A { in a; out y; impl { Not(a <- a, y -> y); } }", "A")
	if codes(diags) != "W003" {
		t.Errorf("shadowing:\n%s", render(diags))
	}
}

// The same problem reached from several tops is reported once.
func TestDiagnosticsAreNotRepeated(t *testing.T) {
	src := `chip L { in a; out y; impl { Not g1(x <- y, y -> p); Not g2(x <- p, y -> y); } }
	chip T1 { out y; impl { L l(a <- '0, y -> y); } }
	chip T2 { out y; impl { L l1(a <- '0, y -> t); L l2(a <- t, y -> y); } }
	chip W<N = 8> { out y[N]; impl { wire unused; y <- '0; } }
	chip T3 { out y; impl { W<8> w1(y -> _); W<4> w2(y -> _); y <- '0; } }`
	_, diags := elabSrc(t, src, "")
	if codes(diags) != "E040 W001" {
		t.Errorf("got:\n%s", render(diags))
	}
}

func TestNetlist(t *testing.T) {
	src := `chip FA { in a, b, c; out s, co; impl {
		Xor x1(a <- a, b <- b, y -> t); Xor x2(a <- t, b <- c, y -> s);
		And a1(a <- a, b <- b, y -> g); And a2(a <- t, b <- c, y -> p); Or o(a <- g, b <- p, y -> co);
	} }
	chip Ripple<N = 4> { in a[N], b[N]; out s[N], co; impl {
		wire c[N];
		for i = 0 .. N-1 {
			if (i == 0) { FA fa[i](a <- a[i], b <- b[i], c <- '0, s -> s[i], co -> c[i]); }
			else { FA fa[i](a <- a[i], b <- b[i], c <- c[i-1], s -> s[i], co -> c[i]); }
		}
		co <- c[N-1];
		probe c;
	} }`
	nl, diags := elabSrc(t, src, "Ripple<4>")
	if nl == nil {
		t.Fatalf("no netlist (the carry chain is not a loop):\n%s", render(diags))
	}
	builtins := 0
	for _, n := range nl.Nodes {
		if n.Spec != nil {
			builtins++
		}
	}
	if builtins != 20 {
		t.Errorf("%d built-in nodes, want 20", builtins)
	}
	for _, path := range []string{"top.a", "s", "top.fa[3].co", "top.fa[2].x1.y", "fa[0].t"} {
		if _, ok := nl.Lookup(path); !ok {
			t.Errorf("Lookup(%q) failed", path)
		}
	}
	if len(nl.Inputs) != 2 || len(nl.Outputs) != 2 || len(nl.Probes) != 1 || nl.Probes[0].Name != "c" {
		t.Errorf("inputs %v outputs %v probes %v", nl.Inputs, nl.Outputs, nl.Probes)
	}
	// Every node comes after the nodes that write the bits it reads.
	pos := map[*Node]int{}
	for i, n := range nl.Nodes {
		pos[n] = i
	}
	for _, n := range nl.Nodes {
		for _, in := range n.Inputs {
			for _, w := range nl.Nodes {
				for _, out := range w.Outputs {
					if in.Sig >= 0 && out.Sig == in.Sig && out.Lo < in.Lo+in.Width && in.Lo < out.Lo+out.Width && pos[w] > pos[n] {
						t.Fatalf("node %s reads %s before %s writes it", n.Path, nl.Signals[in.Sig].Path, w.Path)
					}
				}
			}
		}
	}

	// Unlabeled instances are named after their chip.
	nl, _ = elabSrc(t, "chip A { in a; out y, z; impl { Not(x <- a, y -> y); Not(x <- a, y -> z); } }", "A")
	if _, ok := nl.Lookup("top.Not_1.y"); !ok {
		t.Error("no top.Not_1")
	}

	// A built-in chip can be the top chip.
	nl, diags = elabSrc(t, "", "Add<8>")
	if nl == nil || len(nl.Inputs) != 3 || len(nl.Outputs) != 2 || nl.Nodes[0].Path != "top" {
		t.Errorf("built-in top: %+v %v", nl, diags)
	}
}

func TestTopErrors(t *testing.T) {
	f, _ := parser.ParseFile(source.NewFile("t.hdl", []byte("chip Cpu { out y; impl { y <- '0; } }")))
	d := New([]*ast.File{f}, Options{Libraries: []*builtin.Library{core.Library}})
	for top, msg := range map[string]string{
		"Cpuu":  "no chip named 'Cpuu'; did you mean 'Cpu'?",
		"Cpu<8": "bad top chip 'Cpu<8'",
	} {
		_, err := d.Netlist(top)
		if err == nil || !strings.Contains(err.Error(), msg) {
			t.Errorf("Netlist(%q) = %v, want %q", top, err, msg)
		}
	}
	if _, err := d.Netlist("Cpu<8>"); err != nil || codes(d.Diagnostics()) != "E050" {
		t.Errorf("Cpu<8>: %v %s", err, render(d.Diagnostics()))
	}
}
