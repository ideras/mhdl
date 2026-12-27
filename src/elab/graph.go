package elab

import (
	"fmt"
	"strings"

	"github.com/ideras/mhdl/builtin"
	"github.com/ideras/mhdl/graph"
	"github.com/ideras/mhdl/lib/core"
)

// drawing builds the diagram of one chip type, before it is flattened: the
// chips inside are boxes, and a user chip is not opened. A port, a wire and
// the bus of a concatenation are nodes. A register's value, and the result
// of an operator, a select, a run-time index or a read of a register array,
// are the output pin of the box that makes them, so that a construct reads
// as the hardware it becomes.
type drawing struct {
	t    *chipType
	g    *graph.Graph
	node map[*signal]int       // the node of a port, wire or bus
	from map[*signal]graph.End // the box output that is a register's value or a construct's result
	seen map[graph.Edge]bool
}

func draw(t *chipType) *graph.Graph {
	dr := &drawing{t: t, g: &graph.Graph{Name: t.name}, node: map[*signal]int{},
		from: map[*signal]graph.End{}, seen: map[graph.Edge]bool{}}
	bus := map[*signal]bool{} // the hidden signals that copies drive: concatenations
	for _, cp := range t.copies {
		if s := cp.dst.sig; s != nil && s.kind == sigHidden {
			bus[s] = true
		}
	}
	for _, s := range t.ports {
		kind := graph.In
		switch {
		case s.clock:
			kind = graph.Clock
		case s.kind == sigOut:
			kind = graph.Out
		}
		dr.node[s] = dr.g.Add(&graph.Node{Kind: kind, Name: s.name, Width: s.width})
	}
	for _, s := range t.signals {
		switch {
		case s.count > 0, s.strct != nil, s.kind == sigIn, s.kind == sigOut, s.kind == sigReg:
			// An array is its elements, or its box; a struct is its fields; a
			// port is drawn; a register is its box.
		case s.kind == sigHidden && bus[s]:
			dr.node[s] = dr.g.Add(&graph.Node{Kind: graph.Bus, Name: shown(s.name), Width: s.width})
		case s.kind != sigHidden:
			dr.node[s] = dr.g.Add(&graph.Node{Kind: graph.Wire, Name: s.name, Width: s.width})
		}
	}
	boxes := dr.structRegs()
	for i, in := range t.insts {
		if boxes[i].in == nil {
			boxes[i] = placeBox(dr.g.Add(dr.box(in)), in)
		}
		for k, o := range in.outputs {
			if s := o.sig; s != nil && o.lo == 0 && o.width == s.width {
				if _, named := dr.node[s]; !named {
					dr.from[s] = boxes[i].out[k]
				}
			}
		}
	}
	for i, in := range t.insts {
		for k, o := range in.inputs {
			if o.sig != nil {
				from, bits := dr.source(o)
				dr.edge(graph.Edge{From: from, To: boxes[i].in[k], Width: o.width, FromBits: bits})
			}
		}
		for k, o := range in.outputs {
			pin := boxes[i].out[k]
			if o.sig == nil || dr.from[o.sig] == pin {
				continue
			}
			if to, bits, ok := dr.target(o); ok {
				dr.edge(graph.Edge{From: pin, To: to, Width: o.width, ToBits: bits})
			}
		}
	}
	for _, cp := range t.copies {
		to, toBits, ok := dr.target(cp.dst)
		if !ok {
			continue
		}
		if cp.src.sig == nil {
			if dr.g.Nodes[to.Node].Kind == graph.Bus {
				continue // the bus's name shows its constant parts
			}
			c := dr.g.Add(&graph.Node{Kind: graph.Const, Name: constText(cp.src)})
			dr.edge(graph.Edge{From: graph.End{Node: c, Pin: -1}, To: to, Width: cp.src.width, ToBits: toBits})
			continue
		}
		from, fromBits := dr.source(cp.src)
		dr.edge(graph.Edge{From: from, To: to, Width: cp.src.width, FromBits: fromBits, ToBits: toBits})
	}
	return dr.g
}

// place says where the pins of an instance are drawn: its inputs and its
// outputs.
type place struct{ in, out []graph.End }

// placeBox is the place of an instance with a box of its own.
func placeBox(node int, in *inst) place {
	p := place{in: []graph.End{}}
	for k := range in.inputs {
		p.in = append(p.in, graph.End{Node: node, Pin: k})
	}
	for k := range in.outputs {
		p.out = append(p.out, graph.End{Node: node, Pin: k})
	}
	return p
}

// structRegs draws each register of a struct as one box, though it has a Reg
// for each field: a pin for each field, and one enable when the fields share
// it. It returns the places of those Regs, by instance.
func (dr *drawing) structRegs() []place {
	places := make([]place, len(dr.t.insts))
	parts := map[*signal][]int{} // the Regs of each struct register
	var order []*signal
	for i, in := range dr.t.insts {
		if !dr.isReg(in) || in.outputs[0].sig.fieldOf == nil {
			continue
		}
		s := in.outputs[0].sig.root()
		if parts[s] == nil {
			order = append(order, s)
		}
		parts[s] = append(parts[s], i)
	}
	for _, s := range order {
		first := dr.t.insts[parts[s][0]]
		shared := true
		for _, i := range parts[s] {
			shared = shared && dr.t.insts[i].inputs[1] == first.inputs[1]
		}
		n := &graph.Node{Kind: graph.Box, Name: s.name, Chip: "Reg, " + s.strct.Name, Construct: true, Family: graph.Storage}
		if first.clock.sig != nil {
			n.Clock = first.clock.sig.name
		}
		node := dr.g.Add(n)
		input := func(o operand, name string) graph.End {
			pin := graph.Pin{Text: name, Tied: o.sig == nil}
			if pin.Tied {
				pin.Text += " <- " + constText(o)
			}
			n.Inputs = append(n.Inputs, pin)
			return graph.End{Node: node, Pin: len(n.Inputs) - 1}
		}
		for k, i := range parts[s] {
			in := dr.t.insts[i]
			field := strings.TrimPrefix(in.label, s.name+".")
			p := place{in: []graph.End{input(in.inputs[0], field)}}
			if !shared {
				p.in = append(p.in, input(in.inputs[1], field+" we"))
			}
			n.Outputs = append(n.Outputs, graph.Pin{Text: field})
			p.out = []graph.End{{Node: node, Pin: k}}
			places[i] = p
		}
		if shared {
			we := input(first.inputs[1], "we")
			for _, i := range parts[s] {
				places[i].in = append(places[i].in, we)
			}
		}
	}
	return places
}

// box makes the node of an instance, with its pins in the order of its
// inputs and outputs. A pin that a constant drives shows the constant.
func (dr *drawing) box(in *inst) *graph.Node {
	n := &graph.Node{Kind: graph.Box, Name: shown(in.label), Chip: chipText(in),
		Construct: in.hidden || dr.isReg(in)}
	if in.spec != nil { // a user chip is graph.Other, whatever its name
		n.Family = families[in.spec.Name]
	}
	var ins, outs []string
	if in.spec != nil {
		for _, p := range in.spec.Pins {
			switch {
			case p.Clock:
			case p.Dir == builtin.DirIn:
				ins = append(ins, p.Name)
			default:
				outs = append(outs, p.Name)
			}
		}
	} else {
		for _, p := range in.child.ports {
			switch {
			case p.clock:
			case p.kind == sigIn:
				ins = append(ins, p.name)
			default:
				outs = append(outs, p.name)
			}
		}
	}
	if in.pins != nil {
		ins = in.pins // a select's labels, which show a constant arm already
	}
	for k, o := range in.inputs {
		pin := graph.Pin{Text: ins[k], Tied: o.sig == nil}
		if pin.Tied && in.pins == nil {
			pin.Text += " <- " + constText(o)
		}
		n.Inputs = append(n.Inputs, pin)
	}
	for k := range in.outputs {
		n.Outputs = append(n.Outputs, graph.Pin{Text: outs[k]})
	}
	if in.clock.sig != nil {
		n.Clock = in.clock.sig.name
	}
	return n
}

// families says what kind of hardware each built-in chip is, by name, for
// the colors of a diagram: the chips of the core and mips libraries (a test
// checks that none is left out), and the chips that constructs become. A
// chip of another library is graph.Other until it is named here.
var families = map[string]graph.Family{
	"Nand": graph.Logic, "Not": graph.Logic, "And": graph.Logic, "Or": graph.Logic, "Xor": graph.Logic, "Nor": graph.Logic,
	"AndReduce": graph.Logic, "OrReduce": graph.Logic, "Decoder": graph.Logic,
	"Add": graph.Arithmetic, "Eq": graph.Arithmetic, "Lt": graph.Arithmetic, "ALU": graph.Arithmetic,
	"Mux": graph.Multiplexer, "Mux4": graph.Multiplexer, "select": graph.Multiplexer, "index": graph.Multiplexer,
	"DFF": graph.Storage, "Reg": graph.Storage, "ROM": graph.Storage, "RAM": graph.Storage, "register array": graph.Storage,
	"RegFile": graph.Storage, "InstrMem": graph.Storage, "DataMem": graph.Storage,
	"SignExt": graph.Wiring, "ZeroExt": graph.Wiring, "ShiftL": graph.Wiring,
}

// isReg reports whether in is the Reg of a register, "reg pc[32];".
func (dr *drawing) isReg(in *inst) bool {
	s := dr.t.byName[in.label]
	return in.spec == core.Reg && s != nil && s.kind == sigReg && len(in.outputs) > 0 && in.outputs[0].sig == s
}

// source returns where a read of o starts: a node, or the box output that
// makes o's signal; and the bits it reads, when not all of them.
func (dr *drawing) source(o operand) (graph.End, string) {
	if e, ok := dr.from[o.sig]; ok {
		return e, bitsText(o)
	}
	n, ok := dr.node[o.sig]
	if !ok { // a signal with no node and no box: drawn as a wire
		n = dr.g.Add(&graph.Node{Kind: graph.Wire, Name: shown(o.sig.name), Width: o.sig.width})
		dr.node[o.sig] = n
	}
	return graph.End{Node: n, Pin: -1}, bitsText(o)
}

// target returns the node that a write of o reaches, and the bits it
// drives, when not all of them. ok is false when the signal is the box
// output that drives it, a register's value or a construct's result.
func (dr *drawing) target(o operand) (to graph.End, bits string, ok bool) {
	n, ok := dr.node[o.sig]
	if !ok {
		return graph.End{}, "", false
	}
	if dr.g.Nodes[n].Kind != graph.Bus { // a bus's name says where each part goes
		bits = bitsText(o)
	}
	return graph.End{Node: n, Pin: -1}, bits, true
}

// edge adds an edge once: the parts of a repetition, {16{x[15]}}, are one
// edge.
func (dr *drawing) edge(e graph.Edge) {
	if !dr.seen[e] {
		dr.seen[e] = true
		dr.g.Edges = append(dr.g.Edges, e)
	}
}

// bitsText writes the bits of a signal that o is, "[11..2]" or "[3]", or ""
// when o is all of it.
func bitsText(o operand) string {
	switch {
	case o.lo == 0 && o.width == o.sig.width:
		return ""
	case o.width == 1:
		return fmt.Sprintf("[%d]", o.lo)
	}
	return fmt.Sprintf("[%d..%d]", o.lo+o.width-1, o.lo)
}

// constText writes a constant as the source does, or, for one the tool
// makes (a register's enable, an adder's carry in), as a sized literal.
func constText(o operand) string {
	switch {
	case o.text != "":
		return o.text
	case o.width == 1:
		return fmt.Sprintf("1'b%d", o.value)
	case o.value < 10:
		return fmt.Sprintf("%d'd%d", o.width, o.value)
	}
	return fmt.Sprintf("%d'h%X", o.width, o.value)
}

// shown is the name of a hidden signal as the source writes it, without the
// "#2" that tells two equal expressions apart.
func shown(name string) string {
	i := strings.LastIndexByte(name, '#')
	if i <= 0 || i == len(name)-1 || strings.Trim(name[i+1:], "0123456789") != "" {
		return name
	}
	return name[:i]
}

// chipText says what chip a box is: a user chip type, "RippleAdder<8>"; a
// library chip with its parameters, without the defaults at the end but the
// first, "Add<32>", "Reg<8>"; or what a construct becomes when the chip has no
// name a design can use: a multiplexer, or the memory of a register array.
func chipText(in *inst) string {
	if in.child != nil {
		return in.child.name
	}
	spec, p := in.spec, in.params
	if in.hidden {
		switch spec.Name {
		case "select", "index": // --allow counts both as a Mux
			return fmt.Sprintf("Mux, %d inputs", len(in.inputs)-1)
		case "register array":
			kind := "ROM" // nothing writes it, so it has no clock
			for _, pin := range spec.Pins {
				if pin.Clock {
					kind = "RAM"
				}
			}
			return fmt.Sprintf("%s, %d × %d bits", kind, p["DEPTH"], p["W"])
		}
	}
	n := len(spec.Params) // the first is kept, which is mostly the width: "Add<32>", not "Add"
	for n > 1 && !spec.Params[n-1].Required && p[spec.Params[n-1].Name] == spec.Params[n-1].Default {
		n--
	}
	if n == 0 {
		return spec.Name
	}
	var vs []string
	for _, prm := range spec.Params[:n] {
		v := p[prm.Name]
		if v < 4096 {
			vs = append(vs, fmt.Sprint(v))
		} else {
			vs = append(vs, fmt.Sprintf("0x%X", v))
		}
	}
	return spec.Name + "<" + strings.Join(vs, ", ") + ">"
}
