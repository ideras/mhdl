package elab

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/ideras/mhdl/ast"
	"github.com/ideras/mhdl/builtin"
	"github.com/ideras/mhdl/graph"
	"github.com/ideras/mhdl/lib/core"
	"github.com/ideras/mhdl/lib/mips"
	"github.com/ideras/mhdl/parser"
	"github.com/ideras/mhdl/source"
)

// graphSrc draws the chip top of src.
func graphSrc(t *testing.T, src, top string) (*graph.Graph, *Design, error) {
	t.Helper()
	f, pd := parser.ParseFile(source.NewFile("t.hdl", []byte(src)))
	if pd.HasErrors() {
		t.Fatalf("syntax error: %v", pd)
	}
	d := New([]*ast.File{f}, Options{Libraries: []*builtin.Library{core.Library}})
	g, err := d.Graph(top)
	return g, d, err
}

// describe writes a graph one line per node and edge, as the tests compare
// them: "in a[4]", "box h1: HalfAdder (a, b | sum, carry)", "a -> h1.a",
// "c -> cout [3]". A construct's box is "construct", and its clock "▷ clk".
func describe(g *graph.Graph) []string {
	var lines []string
	kinds := map[graph.Kind]string{graph.In: "in", graph.Out: "out", graph.Clock: "clock", graph.Wire: "wire",
		graph.Bus: "bus", graph.Const: "const"}
	for _, n := range g.Nodes {
		if n.Kind != graph.Box {
			name := n.Name
			if n.Width > 1 && n.Kind != graph.Bus {
				name += fmt.Sprintf("[%d]", n.Width)
			}
			lines = append(lines, kinds[n.Kind]+" "+name)
			continue
		}
		var ins, outs []string
		for _, p := range n.Inputs {
			ins = append(ins, p.Text)
		}
		for _, p := range n.Outputs {
			outs = append(outs, p.Text)
		}
		kind := "box"
		if n.Construct {
			kind = "construct"
		}
		line := fmt.Sprintf("%s %s: %s (%s | %s)", kind, n.Name, n.Chip, strings.Join(ins, ", "), strings.Join(outs, ", "))
		if n.Clock != "" {
			line += " ▷ " + n.Clock
		}
		lines = append(lines, line)
	}
	end := func(e graph.End, out bool) string {
		n := g.Nodes[e.Node]
		switch {
		case e.Pin < 0:
			return n.Name
		case out:
			return n.Name + "." + n.Outputs[e.Pin].Text
		}
		return n.Name + "." + n.Inputs[e.Pin].Text
	}
	for _, e := range g.Edges {
		line := end(e.From, true) + " -> " + end(e.To, false)
		if e.FromBits != "" {
			line += " " + e.FromBits
		}
		if e.ToBits != "" {
			line += " → " + e.ToBits
		}
		lines = append(lines, line)
	}
	return lines
}

func TestGraphStructural(t *testing.T) {
	src := `
chip HalfAdder { in a, b; out sum, carry; impl {
    Xor x(a <- a, b <- b, y -> sum);
    And c(a <- a, b <- b, y -> carry);
} }
chip FullAdder { in a, b, cin; out sum, cout; impl {
    HalfAdder h1(a <- a, b <- b, sum -> s1, carry -> c1);
    HalfAdder h2(a <- s1, b <- cin, sum -> sum, carry -> c2);
    Or o(a <- c1, b <- c2, y -> cout);
} }
chip Adder2 { in a[2], b[2]; out sum[2], cout; impl {
    wire c[2];
    FullAdder fa[0](a <- a[0], b <- b[0], cin <- false, sum -> sum[0], cout -> c[0]);
    FullAdder fa[1](a <- a[1], b <- b[1], cin <- c[0], sum -> sum[1], cout -> c[1]);
    cout <- c[1];
} }`
	g, _, err := graphSrc(t, src, "FullAdder")
	if err != nil || g == nil {
		t.Fatalf("FullAdder: %v", err)
	}
	want := []string{
		"in a", "in b", "in cin", "out sum", "out cout", "wire s1", "wire c1", "wire c2",
		"box h1: HalfAdder (a, b | sum, carry)",
		"box h2: HalfAdder (a, b | sum, carry)",
		"box o: Or<1> (a, b | y)",
		"a -> h1.a", "b -> h1.b", "h1.sum -> s1", "h1.carry -> c1",
		"s1 -> h2.a", "cin -> h2.b", "h2.sum -> sum", "h2.carry -> c2",
		"c1 -> o.a", "c2 -> o.b", "o.y -> cout",
	}
	if got := describe(g); !slices.Equal(got, want) {
		t.Errorf("FullAdder:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	g, _, err = graphSrc(t, src, "Adder2")
	if err != nil || g == nil {
		t.Fatalf("Adder2: %v", err)
	}
	got := describe(g)
	for _, line := range []string{
		"wire c[2]",
		"box fa[0]: FullAdder (a, b, cin <- false | sum, cout)", // a constant shows as written
		"a -> fa[0].a [0]", "a -> fa[1].a [1]", // the bits a pin reads
		"fa[0].sum -> sum → [0]", "fa[1].cout -> c → [1]", // and the bits an output drives
		"c -> fa[1].cin [0]", "c -> cout [1]",
	} {
		if !slices.Contains(got, line) {
			t.Errorf("Adder2: no %q in\n%s", line, strings.Join(got, "\n"))
		}
	}
}

func TestGraphBehavioral(t *testing.T) {
	src := `
chip Count {
    in clock clk;
    in rst, en;
    out q[4], top2[2], ext[8];
    reg n[4];
    impl {
        wire next[4] <- n + 'd1;
        on rising clk {
            n <- select {rst, en} { 2'b10, 2'b11: '0, 2'b01: next, _: n };
        }
        q <- n;
        top2 <- n[3..2];
        ext <- {{4{n[3]}}, n};
        wire five[4] <- 4'd5;
        wire same <- n == five;
        wire again <- n == five;
    }
}`
	g, _, err := graphSrc(t, src, "Count")
	if err != nil || g == nil {
		t.Fatalf("Count: %v", err)
	}
	got := describe(g)
	for _, line := range []string{
		"clock clk", "in rst", "in en", "out q[4]",
		// A register is the box of its Reg, with the clock as a marker.
		"construct n: Reg<4> (d, we | q) ▷ clk",
		// An operator is the box of its chip, named after it, with the
		// carry in that the tool ties.
		"construct n + 'd1: Add<4> (a, b <- 'd1, cin <- 1'b0 | sum, cout)",
		"n.q -> n + 'd1.a", "n + 'd1.sum -> next",
		// The hold arm of the register becomes its enable: a select whose
		// pins are the labels, with a constant arm's value.
		"construct select {rst, en} { … }: Mux, 3 inputs (sel, 2'b10, 2'b11: 1'b1, 2'b01: 1'b1, _: 1'b0 | y)",
		"construct select {rst, en} { … }: Mux, 2 inputs (sel, 2'b10, 2'b11, _: '0, 2'b01 | y)",
		"next -> select {rst, en} { … }.2'b01",
		"select {rst, en} { … }.y -> n.we", "select {rst, en} { … }.y -> n.d",
		// A concatenation is a bus, and a repetition one edge.
		"bus {rst, en}", "rst -> {rst, en}", "en -> {rst, en}", "{rst, en} -> select {rst, en} { … }.sel",
		"bus {4{n[3]}}", "n.q -> {4{n[3]}} [3]", "{4{n[3]}} -> {{4{n[3]}}, n}", "n.q -> {{4{n[3]}}, n}",
		"{{4{n[3]}}, n} -> ext",
		// A slice of a register, and a constant that drives a wire.
		"n.q -> q", "n.q -> top2 [3..2]",
		"const 4'd5", "4'd5 -> five",
		// Two equal expressions are two boxes, with one name.
		"construct n == five: Eq<4> (a, b | y)",
	} {
		if !slices.Contains(got, line) {
			t.Errorf("no %q in\n%s", line, strings.Join(got, "\n"))
		}
	}
	if n := strings.Count(strings.Join(got, "\n"), "construct n == five:"); n != 2 {
		t.Errorf("%d boxes for 'n == five', want 2", n)
	}
	if n := strings.Count(strings.Join(got, "\n"), "n.q -> {4{n[3]}} [3]"); n != 1 {
		t.Errorf("%d edges from n[3] to the repetition, want 1", n)
	}
	for _, line := range got {
		if strings.HasPrefix(line, "wire ") && strings.Contains(line, "+") || strings.HasPrefix(line, "wire n") && line != "wire next[4]" {
			t.Errorf("a construct's result or a register is a wire: %q", line)
		}
	}
}

func TestGraphArrays(t *testing.T) {
	src := `
chip Mem {
    in clock clk;
    in ra[2], wa[2], wd[8], we;
    out rd[8], first[8], pick[8];
    reg r[4][8];
    reg<BASE = 0x100> rom[4][8];
    impl {
        init rom { 1, 2, 3, 4 }
        on rising clk {
            r[wa] <- select we { 1: wd, 0: r[wa] };
        }
        rd <- r[ra];
        first <- rom[0];
        wire q[4][8];
        q[0] <- wd; q[1] <- 8'd1; q[2] <- 8'd2; q[3] <- 8'd3;
        pick <- q[ra];
    }
}`
	g, _, err := graphSrc(t, src, "Mem")
	if err != nil || g == nil {
		t.Fatalf("Mem: %v", err)
	}
	got := describe(g)
	for _, line := range []string{
		// A register array is the box of its memory, a read port its
		// output: no wire stands between.
		"construct r: RAM, 4 × 8 bits (a0, wa, wd, we | d0) ▷ clk",
		"ra -> r.a0", "wa -> r.wa", "wd -> r.wd", "r.d0 -> rd",
		// The hold arm, 0: r[wa], makes the write enable.
		"construct select we { … }: Mux<1> (0: 1'b0, 1: 1'b1, sel | y)", "select we { … }.y -> r.we",
		"construct rom: ROM, 4 × 8 bits (a0 <- 2'd0 | d0)", "rom.d0 -> first",
		// The elements of a wire array are wires, and a run-time index is a
		// multiplexer.
		"wire q[0][8]", "wd -> q[0]", "8'd1 -> q[1]",
		"construct q[ra]: Mux, 4 inputs (i, e0, e1, e2, e3 | y)", "q[0] -> q[ra].e0", "q[ra].y -> pick",
	} {
		if !slices.Contains(got, line) {
			t.Errorf("no %q in\n%s", line, strings.Join(got, "\n"))
		}
	}
}

// Each box has the family of the hardware it is: a construct the family of
// the chip it becomes, an instance that of its built-in chip, and a user chip
// Other, even with a built-in's name.
func TestGraphFamilies(t *testing.T) {
	src := `
chip Not { in x; out y; impl { Nand n(a <- x, b <- x, y -> y); } }
chip F {
    in clock clk;
    in a[4], b[4], s;
    out y[4], z, w[8];
    reg r[4];
    reg m[2][4];
    impl {
        on rising clk { r <- a + b; m[s] <- a; }
        y <- select s { 1: r, 0: m[s] };
        z <- (a == b) & s;
        Not inv(x <- s, y -> _);
        SignExt<4, 8> ext(x <- a, y -> w);
        Decoder<1> dec(x <- s, y -> _);
    }
}`
	g, _, err := graphSrc(t, src, "F")
	if err != nil || g == nil {
		t.Fatalf("F: %v", err)
	}
	want := map[string]graph.Family{
		"a + b": graph.Arithmetic, "r": graph.Storage, "m": graph.Storage, "select s { … }": graph.Multiplexer,
		"a == b": graph.Arithmetic, "(a == b) & s": graph.Logic, "inv": graph.Other, "ext": graph.Wiring, "dec": graph.Logic,
	}
	seen := 0
	for _, n := range g.Nodes {
		if n.Kind != graph.Box {
			continue
		}
		f, ok := want[n.Name]
		if !ok {
			t.Errorf("unexpected box %q", n.Name)
			continue
		}
		seen++
		if n.Family != f {
			t.Errorf("%s (%s) is %v, want %v", n.Name, n.Chip, n.Family, f)
		}
	}
	if seen != len(want) {
		t.Errorf("%d boxes, want %d", seen, len(want))
	}
	// Every chip of the libraries the tool ships has a family, so that a new
	// chip is not white by mistake.
	for _, lib := range []*builtin.Library{core.Library, mips.Library} {
		for _, spec := range lib.Specs {
			if _, ok := families[spec.Name]; !ok {
				t.Errorf("chip %s of the %s library has no family in families", spec.Name, lib.Name)
			}
		}
	}
}

// A combinational loop is not an error in a diagram, which is how to find
// it; the netlist reports it.
func TestGraphLoop(t *testing.T) {
	src := `chip L { in a; out y; impl { And g(a <- a, b <- y, y -> y); } }`
	g, d, err := graphSrc(t, src, "L")
	if err != nil || g == nil || d.HasErrors() {
		t.Fatalf("L: %v %v", err, d.Diagnostics())
	}
	if got := describe(g); !slices.Contains(got, "y -> g.b") || !slices.Contains(got, "g.y -> y") {
		t.Errorf("the loop is not drawn:\n%s", strings.Join(got, "\n"))
	}
	if nl, _ := d.Netlist("L"); nl != nil || !d.HasErrors() || d.Diagnostics()[0].Code != "E040" {
		t.Errorf("the netlist reports no loop: %v", d.Diagnostics())
	}
}

func TestGraphTopErrors(t *testing.T) {
	src := `chip Adder<N> { in a[N]; out y[N]; impl { y <- a; } }
chip Bad { in a; out y; impl { Nand(a <- a, b <- nope, y -> y); } }`
	for _, tc := range []struct{ top, err string }{
		{"Add", "'Add' is a built-in chip, whose behavior is written in Go: it has no circuit to draw; 'mhdl chips Add' lists its pins"},
		{"Adr", "no chip named 'Adr'; did you mean 'Add'?"},
		{"Adder<", "bad top chip 'Adder<'"},
	} {
		g, _, err := graphSrc(t, src, tc.top)
		if g != nil || err == nil || !strings.Contains(err.Error(), tc.err) {
			t.Errorf("%s: %v, want %q", tc.top, err, tc.err)
		}
	}
	for _, tc := range []struct{ top, code string }{{"Adder", "E050"}, {"Bad", "E032"}} {
		g, d, err := graphSrc(t, src, tc.top)
		if g != nil || err != nil || !d.HasErrors() || d.Diagnostics()[0].Code != tc.code {
			t.Errorf("%s: %v %v, want %s", tc.top, err, d.Diagnostics(), tc.code)
		}
	}
	if g, _, err := graphSrc(t, src, "Adder<4>"); g == nil || err != nil || g.Name != "Adder<4>" {
		t.Errorf("Adder<4>: %v", err)
	}
}
