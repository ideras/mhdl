package graph

import (
	"strings"
	"testing"
)

// A small graph, written whole: the header, the title with the legend of
// the families it uses, the ports in their colors and ranks, a wire, a
// constant, the HTML table of a box with its pins, in its family's color, a
// construct's dashed border, the clock row, and edges between pins with
// their bits.
func TestWriteDOT(t *testing.T) {
	g := &Graph{Name: "Count<4>"}
	g.Add(&Node{Kind: Clock, Name: "clk", Width: 1})
	en := g.Add(&Node{Kind: In, Name: "en", Width: 1})
	q := g.Add(&Node{Kind: Out, Name: "q", Width: 4})
	next := g.Add(&Node{Kind: Wire, Name: "next", Width: 4})
	elem := g.Add(&Node{Kind: Wire, Name: "m[2]", Width: 4})
	bus := g.Add(&Node{Kind: Bus, Name: "{en, q[2..0]}", Width: 4})
	k := g.Add(&Node{Kind: Const, Name: "4'd5"})
	reg := g.Add(&Node{Kind: Box, Name: "n", Chip: "Reg<4>", Construct: true, Family: Storage, Clock: "clk",
		Inputs: []Pin{{Text: "d"}, {Text: "we"}}, Outputs: []Pin{{Text: "q"}}})
	add := g.Add(&Node{Kind: Box, Name: "n + 'd1", Chip: "Add<4>", Construct: true, Family: Arithmetic,
		Inputs: []Pin{{Text: "a"}, {Text: "b <- 'd1", Tied: true}}, Outputs: []Pin{{Text: "sum"}, {Text: "cout"}}})
	g.Edges = []Edge{
		{From: End{reg, 0}, To: End{add, 0}, Width: 4},
		{From: End{add, 0}, To: End{next, -1}, Width: 4},
		{From: End{next, -1}, To: End{reg, 0}, Width: 4},
		{From: End{en, -1}, To: End{reg, 1}, Width: 1},
		{From: End{reg, 0}, To: End{q, -1}, Width: 4},
		{From: End{reg, 0}, To: End{bus, -1}, Width: 3, FromBits: "[2..0]"},
		{From: End{k, -1}, To: End{elem, -1}, Width: 3, ToBits: "[3..1]"},
		{From: End{next, -1}, To: End{elem, -1}, Width: 1, FromBits: "[3]", ToBits: "[0]"},
	}
	var b strings.Builder
	if err := WriteDOT(&b, g); err != nil {
		t.Fatal(err)
	}
	pins := `<td><table border="0" cellborder="1" cellspacing="0" cellpadding="3">`
	want := `// Count<4>, drawn by mhdl graph. To see it as a picture: dot -Tsvg FILE.dot -o FILE.svg
digraph "Count<4>" {
  graph [rankdir=LR, label=<<table border="0" cellspacing="4" cellpadding="3"><tr><td colspan="3"><font point-size="14">Count&lt;4&gt;</font></td></tr>` +
		`<tr><td border="1" bgcolor="#f5a3a3"><font point-size="9">arithmetic, comparison</font></td>` +
		`<td border="1" bgcolor="#c4b2ee"><font point-size="9">storage</font></td>` +
		`<td border="1" style="dashed"><font point-size="9">from an operator, select or reg</font></td></tr></table>>, labelloc=t, fontname="Helvetica", nodesep=0.25, ranksep=0.5];
  node [fontname="Helvetica", fontsize=11];
  edge [fontname="Helvetica", fontsize=9, arrowsize=0.6];
  n0 [shape=cds, style=filled, fillcolor="#fdf1c7", label="clk"];
  n1 [shape=cds, style=filled, fillcolor="#d9f2d9", label="en"];
  n2 [shape=cds, style=filled, fillcolor="#dbe6fb", label="q[4]"];
  n3 [shape=ellipse, style="dotted,filled", fillcolor="#f1eafa", margin="0.04,0.02", height=0.3, label="next[4]"];
  n4 [shape=ellipse, style="dotted,filled", fillcolor="#f1eafa", margin="0.04,0.02", height=0.3, label="m[2]"];
  n5 [shape=box, style="rounded,dashed,filled", fillcolor="#fdeadb", fontsize=10, label="{en, q[2..0]}"];
  n6 [shape=plaintext, fontcolor="#555555", label="4'd5"];
  n7 [shape=none, margin=0, label=<<table border="1" style="dashed" cellborder="0" cellspacing="0" cellpadding="0" bgcolor="#c4b2ee"><tr>` +
		pins + `<tr><td port="i0" align="left">d</td></tr><tr><td port="i1" align="left">we</td></tr><tr><td align="left">▷ clk</td></tr></table></td>` +
		`<td cellpadding="5"><b>n</b><br/><font point-size="9" color="#555555">Reg&lt;4&gt;</font></td>` +
		pins + `<tr><td port="o0" align="right">q</td></tr></table></td></tr></table>>];
  n8 [shape=none, margin=0, label=<<table border="1" style="dashed" cellborder="0" cellspacing="0" cellpadding="0" bgcolor="#f5a3a3"><tr>` +
		pins + `<tr><td port="i0" align="left">a</td></tr><tr><td port="i1" align="left"><font color="#555555">b &lt;- 'd1</font></td></tr></table></td>` +
		`<td cellpadding="5"><b>n + 'd1</b><br/><font point-size="9" color="#555555">Add&lt;4&gt;</font></td>` +
		pins + `<tr><td port="o0" align="right">sum</td></tr><tr><td port="o1" align="right">cout</td></tr></table></td></tr></table>>];
  { rank=source; n0; n1; }
  { rank=sink; n2; }
  n7:o0:e -> n8:i0:w [penwidth=2];
  n8:o0:e -> n3 [penwidth=2];
  n3 -> n7:i0:w [penwidth=2];
  n1 -> n7:i1:w;
  n7:o0:e -> n2 [penwidth=2];
  n7:o0:e -> n5 [penwidth=2, label="[2..0]"];
  n6 -> n4 [penwidth=2, label="→ [3..1]"];
  n3 -> n4 [label="[3] → [0]"];
}
`
	if got := b.String(); got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

// Names from the source reach a DOT string or an HTML-like label escaped,
// and on one line.
func TestEscaping(t *testing.T) {
	for _, tc := range []struct{ in, quoted, html string }{
		{`a"b`, `"a\"b"`, `a&quot;b`},
		{`a\nb`, `"a\\nb"`, `a\nb`},
		{"x <- y & z", `"x <- y & z"`, `x &lt;- y &amp; z`},
		{"select op {\n  0: a,\n  _: b\n}", `"select op { 0: a, _: b }"`, `select op { 0: a, _: b }`},
	} {
		if got := quote(tc.in); got != tc.quoted {
			t.Errorf("quote(%q) = %s, want %s", tc.in, got, tc.quoted)
		}
		if got := html(tc.in); got != tc.html {
			t.Errorf("html(%q) = %s, want %s", tc.in, got, tc.html)
		}
	}
}

// A graph with no box has a title and no legend; one with only instances
// has no construct in its legend.
func TestTitle(t *testing.T) {
	g := &Graph{Name: "Wires"}
	g.Add(&Node{Kind: In, Name: "a", Width: 1})
	if got, want := title(g), `<table border="0" cellspacing="4" cellpadding="3"><tr><td colspan="1"><font point-size="14">Wires</font></td></tr></table>`; got != want {
		t.Errorf("no boxes: %s", got)
	}
	g.Add(&Node{Kind: Box, Name: "h", Chip: "HalfAdder"})
	g.Add(&Node{Kind: Box, Name: "m", Chip: "Mux<1>", Family: Multiplexer})
	got := title(g)
	if !strings.Contains(got, `colspan="2"`) || strings.Index(got, ">multiplexer<") > strings.Index(got, ">other chip<") ||
		strings.Contains(got, "dashed") {
		t.Errorf("a user chip and a Mux: %s", got)
	}
}

// A box with no inputs has no column for them; a box with only a clock has
// the clock row.
func TestBoxColumns(t *testing.T) {
	src := boxTable(&Node{Kind: Box, Name: "k", Outputs: []Pin{{Text: "y"}}})
	if strings.Contains(src, `port="i`) || strings.Count(src, "<table") != 2 {
		t.Errorf("a box with no inputs: %s", src)
	}
	src = boxTable(&Node{Kind: Box, Name: "c", Chip: "Counter", Clock: "clk", Outputs: []Pin{{Text: "count"}}})
	if !strings.Contains(src, `<tr><td align="left">▷ clk</td></tr>`) || strings.Count(src, "<table") != 3 {
		t.Errorf("a box with only a clock: %s", src)
	}
}
