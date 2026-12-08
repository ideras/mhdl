package graph

import (
	"fmt"
	"io"
	"strings"
)

// The colors of the ports are those of `mhdl chips`: in green, out blue,
// the clock yellow. Wires and buses are paler than boxes, whose colors say
// what family of hardware they are.
const (
	inColor    = "#d9f2d9"
	outColor   = "#dbe6fb"
	clockColor = "#fdf1c7"
	wireColor  = "#f1eafa" // a wire: lavender
	busColor   = "#fdeadb" // a concatenation: peach
	dimColor   = "#555555" // a box's chip, a tied pin, a constant
)

var familyColors = [...]string{
	Multiplexer: "#fbc77f", // amber
	Arithmetic:  "#f5a3a3", // salmon
	Logic:       "#9fd9d3", // teal
	Storage:     "#c4b2ee", // purple
	Wiring:      "#d6d6d6", // gray
	Other:       "white",
}

// WriteDOT writes g in the DOT language of Graphviz, left to right: the in
// ports at the left, the out ports at the right, and every box with its
// inputs on its left side and its outputs on its right. A box's color is its
// family, and a construct's box has a dashed border; a legend under the
// title shows the families and the border that the diagram uses. An edge
// that carries more than one bit is drawn thicker, as a bus, and one that
// carries part of a signal says which bits.
func WriteDOT(w io.Writer, g *Graph) error {
	var b strings.Builder
	p := func(format string, args ...any) { fmt.Fprintf(&b, format, args...) }
	p("// %s, drawn by mhdl graph. To see it as a picture: dot -Tsvg FILE.dot -o FILE.svg\n", oneLine(g.Name))
	p("digraph %s {\n", quote(g.Name))
	p("  graph [rankdir=LR, label=<%s>, labelloc=t, fontname=\"Helvetica\", nodesep=0.25, ranksep=0.5];\n", title(g))
	p("  node [fontname=\"Helvetica\", fontsize=11];\n")
	p("  edge [fontname=\"Helvetica\", fontsize=9, arrowsize=0.6];\n")
	var ins, outs []string
	for i, n := range g.Nodes {
		switch n.Kind {
		case In, Clock:
			ins = append(ins, nodeID(i))
		case Out:
			outs = append(outs, nodeID(i))
		}
		p("  %s [%s];\n", nodeID(i), nodeAttrs(n))
	}
	if len(ins) > 0 {
		p("  { rank=source; %s; }\n", strings.Join(ins, "; "))
	}
	if len(outs) > 0 {
		p("  { rank=sink; %s; }\n", strings.Join(outs, "; "))
	}
	for _, e := range g.Edges {
		p("  %s -> %s", endID(e.From, "o", "e"), endID(e.To, "i", "w"))
		var a []string
		if e.Width > 1 {
			a = append(a, "penwidth=2")
		}
		if l := bitsLabel(e); l != "" {
			a = append(a, "label="+quote(l))
		}
		if len(a) > 0 {
			p(" [%s]", strings.Join(a, ", "))
		}
		p(";\n")
	}
	p("}\n")
	_, err := io.WriteString(w, b.String())
	return err
}

// bitsLabel is the label of an edge that carries part of a signal: the
// bits it reads, "[11..2]", and the bits it drives, "→ [3]". It sits in the
// middle of the edge, where the labels of edges that meet at one node do
// not pile up.
func bitsLabel(e Edge) string {
	switch {
	case e.ToBits == "":
		return e.FromBits
	case e.FromBits == "":
		return "→ " + e.ToBits
	}
	return e.FromBits + " → " + e.ToBits
}

// title is the HTML-like label of the graph: the chip's name, and a legend
// of the families of its boxes, with the dashed border of a construct.
func title(g *Graph) string {
	used := map[Family]bool{}
	construct := false
	for _, n := range g.Nodes {
		if n.Kind == Box {
			used[n.Family] = true
			construct = construct || n.Construct
		}
	}
	var cells []string
	for _, f := range Families {
		if used[f] {
			cells = append(cells, fmt.Sprintf(`<td border="1" bgcolor="%s"><font point-size="9">%s</font></td>`, familyColors[f], f))
		}
	}
	if construct {
		cells = append(cells, `<td border="1" style="dashed"><font point-size="9">from an operator, select or reg</font></td>`)
	}
	var b strings.Builder
	fmt.Fprintf(&b, `<table border="0" cellspacing="4" cellpadding="3"><tr><td colspan="%d"><font point-size="14">%s</font></td></tr>`,
		max(len(cells), 1), html(g.Name))
	if len(cells) > 0 {
		b.WriteString("<tr>" + strings.Join(cells, "") + "</tr>")
	}
	b.WriteString("</table>")
	return b.String()
}

func nodeID(i int) string { return fmt.Sprintf("n%d", i) }

// endID writes an end of an edge: the node, or the port of its pin (kind i
// or o) on the side the edge meets it.
func endID(e End, kind, side string) string {
	if e.Pin < 0 {
		return nodeID(e.Node)
	}
	return fmt.Sprintf("%s:%s%d:%s", nodeID(e.Node), kind, e.Pin, side)
}

func nodeAttrs(n *Node) string {
	switch n.Kind {
	case In:
		return port(n, inColor)
	case Out:
		return port(n, outColor)
	case Clock:
		return port(n, clockColor)
	case Wire: // a dotted ellipse, apart from a concatenation's dashed box
		return fmt.Sprintf("shape=ellipse, style=\"dotted,filled\", fillcolor=%q, margin=\"0.04,0.02\", height=0.3, label=%s",
			wireColor, quote(sized(n)))
	case Bus:
		return fmt.Sprintf("shape=box, style=\"rounded,dashed,filled\", fillcolor=%q, fontsize=10, label=%s", busColor, quote(n.Name))
	case Const:
		return fmt.Sprintf("shape=plaintext, fontcolor=%q, label=%s", dimColor, quote(n.Name))
	}
	return "shape=none, margin=0, label=<" + boxTable(n) + ">"
}

func port(n *Node, color string) string {
	return fmt.Sprintf("shape=cds, style=filled, fillcolor=%q, label=%s", color, quote(sized(n)))
}

// sized writes a port or wire as its declaration does: "a[8]", or "a" for
// one bit. An element of a wire array, "q[3]", is written as its name, since
// "q[3][8]" would read as a bit of it.
func sized(n *Node) string {
	if n.Width > 1 && !strings.HasSuffix(n.Name, "]") {
		return fmt.Sprintf("%s[%d]", n.Name, n.Width)
	}
	return n.Name
}

// boxTable is the HTML-like label of a box: a column of input pins, the
// box's name and chip, and a column of output pins, in the color of its
// family; a construct's box has a dashed border. The clock is a row under
// the inputs, marked ▷ as on a schematic, and no edge reaches it.
func boxTable(n *Node) string {
	var b strings.Builder
	style := ""
	if n.Construct {
		style = ` style="dashed"`
	}
	fmt.Fprintf(&b, `<table border="1"%s cellborder="0" cellspacing="0" cellpadding="0" bgcolor="%s"><tr>`, style, familyColors[n.Family])
	if len(n.Inputs) > 0 || n.Clock != "" {
		b.WriteString(`<td><table border="0" cellborder="1" cellspacing="0" cellpadding="3">`)
		for i, pin := range n.Inputs {
			fmt.Fprintf(&b, `<tr><td port="i%d" align="left">%s</td></tr>`, i, pinText(pin))
		}
		if n.Clock != "" {
			fmt.Fprintf(&b, `<tr><td align="left">▷ %s</td></tr>`, html(n.Clock))
		}
		b.WriteString(`</table></td>`)
	}
	fmt.Fprintf(&b, `<td cellpadding="5"><b>%s</b>`, html(n.Name))
	if n.Chip != "" {
		fmt.Fprintf(&b, `<br/><font point-size="9" color="%s">%s</font>`, dimColor, html(n.Chip))
	}
	b.WriteString(`</td>`)
	if len(n.Outputs) > 0 {
		b.WriteString(`<td><table border="0" cellborder="1" cellspacing="0" cellpadding="3">`)
		for i, pin := range n.Outputs {
			fmt.Fprintf(&b, `<tr><td port="o%d" align="right">%s</td></tr>`, i, pinText(pin))
		}
		b.WriteString(`</table></td>`)
	}
	b.WriteString(`</tr></table>`)
	return b.String()
}

func pinText(p Pin) string {
	if p.Tied {
		return fmt.Sprintf(`<font color="%s">%s</font>`, dimColor, html(p.Text))
	}
	return html(p.Text)
}

// html escapes text for an HTML-like label.
func html(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;").Replace(oneLine(s))
}

// quote writes a DOT string. A backslash is escaped, since \n, \l and \N
// mean something in a label.
func quote(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(oneLine(s)) + `"`
}

// oneLine joins the lines of a text, which a source expression may have, and
// collapses its runs of spaces.
func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }
