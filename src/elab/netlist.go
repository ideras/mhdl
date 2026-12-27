package elab

import (
	"slices"
	"strings"

	"github.com/ideras/mhdl/builtin"
	"github.com/ideras/mhdl/source"
)

// Signal is one signal of a flat design.
type Signal struct {
	Path   string // "top.fa[3].cout"
	Name   string // the path below the top chip: "fa[3].cout"
	Width  int
	Enum   *Enum // what names its values: the enum it is declared with, or nil
	Hidden bool  // the bus of a concatenation, which has no name in the source
	Clock  bool  // a clock: the top chip's, or the clock port of a chip inside
}

// Operand is a range of bits of a signal (Sig >= 0) or a constant (Sig < 0).
// For an output, Sig < 0 means the pin is not connected.
type Operand struct {
	Sig   int
	Lo    int
	Width int
	Const uint64
}

// Node is a built-in chip, or a copy of bits from one signal to another: a
// connection across a chip boundary, an assignment, or a part of a
// concatenation. A copy has a nil Spec, one input and one output.
type Node struct {
	Path    string // a built-in: its instance path, "top.alu"; a copy: the chip that holds it
	Spec    *builtin.Spec
	Params  builtin.Params
	Pins    []Pin       // a built-in: every pin, in the order of Spec.Pins; nil for a copy
	Inputs  []Operand   // what Eval and Tick take: the inputs in pin order, without the clock
	Outputs []Operand   // what Eval gives, in pin order
	Span    source.Span // the statement that made the node
	Hidden  bool        // made by an operator or a select: its pins have no paths
	trail   []step      // the instance statements from the top chip down to this node
}

// Pin is a pin of a built-in chip in the design: its declaration, and what
// it is connected to.
type Pin struct {
	*builtin.Pin
	Op Operand
}

// Discarded reports whether the pin is an output connected to _, whose value
// is never stored.
func (p Pin) Discarded() bool { return p.Dir == builtin.DirOut && p.Op.Sig < 0 }

// connect gives a built-in node its pins. ops is what each pin of its chip
// is connected to, in the order of Spec.Pins.
func (n *Node) connect(ops []Operand) {
	for i, op := range ops {
		p := Pin{&n.Spec.Pins[i], op}
		n.Pins = append(n.Pins, p)
		switch {
		case p.Clock: // nothing reads it during a cycle
		case p.Dir == builtin.DirIn:
			n.Inputs = append(n.Inputs, op)
		default:
			n.Outputs = append(n.Outputs, op)
		}
	}
}

// settlesFrom returns the operands that the outputs of the node depend on
// within a cycle: its inputs, without those sampled at the edge.
func (n *Node) settlesFrom() []Operand {
	if n.Spec == nil {
		return n.Inputs
	}
	var ops []Operand
	for _, p := range n.Pins {
		if p.Dir == builtin.DirIn && !p.Clock && !p.AtEdge {
			ops = append(ops, p.Op)
		}
	}
	return ops
}

type step struct {
	label string
	span  source.Span
}

// Probe is a signal marked with probe in the source.
type Probe struct {
	Name string // below the top chip: "fa[3].c"
	Op   Operand
}

// MemStmt is an init or names statement of the design, for one memory.
// sim.Build applies every names statement, then every init, in netlist
// order: a chip's statements come after those of the chips inside it, so an
// enclosing chip's init wins, cell by cell.
type MemStmt struct {
	Names   bool        // names; otherwise init
	Path    string      // the memory: "top.cpu.rf"
	Target  string      // the memory as the statement names it: "rf", "cpu.rf", "fa[2]"
	Chip    string      // the chip that holds the statement: "Cpu"
	At      source.Span // the target in the statement
	Entries []MemEntry
}

// Netlist is a flattened design: signals, and built-in chips and copies
// between them.
type Netlist struct {
	Top     string // as asked for: "RippleAdder<8>"
	Signals []Signal
	Inputs  []int // the top chip's in ports, in declaration order, without the clock
	Outputs []int // the top chip's out ports
	Clock   int   // the top chip's clock, which the tool drives, or -1
	Probes  []Probe
	Nodes   []*Node   // in evaluation order: every node after the nodes it reads
	Mems    []MemStmt // init and names, inner chips first
	paths   map[string]int
	structs map[string][]string // the paths of the fields of each struct signal, by its path
	pins    map[string]Pin      // of the built-ins that are not hidden, by path
}

// FullPath returns a path from the top chip: a path without the "top."
// prefix is read below the top chip.
func FullPath(path string) string {
	if path == "top" || strings.HasPrefix(path, "top.") {
		return path
	}
	return "top." + path
}

// Lookup returns the operand that path names: a signal ("top.fa[3].cout")
// or a pin of a built-in instance ("top.alu.y"). A path without the "top."
// prefix is read below the top chip.
func (n *Netlist) Lookup(path string) (Operand, bool) {
	path = FullPath(path)
	if i, ok := n.paths[path]; ok {
		return Operand{Sig: i, Width: n.Signals[i].Width}, true
	}
	p, ok := n.pins[path]
	return p.Op, ok
}

// Pin returns the pin of a built-in instance that path names.
func (n *Netlist) Pin(path string) (Pin, bool) {
	p, ok := n.pins[FullPath(path)]
	return p, ok
}

// addBuiltin adds a built-in node, with its pins connected to ops.
func (n *Netlist) addBuiltin(node *Node, ops []Operand) {
	node.connect(ops)
	n.Nodes = append(n.Nodes, node)
	if !node.Hidden {
		for _, p := range node.Pins {
			n.pins[node.Path+"."+p.Name] = p
		}
	}
}

func newNetlist(top string) *Netlist {
	return &Netlist{Top: top, Clock: -1, paths: map[string]int{}, structs: map[string][]string{}, pins: map[string]Pin{}}
}

// ClockName returns the name of the top chip's clock, if it has one.
func (n *Netlist) ClockName() (string, bool) {
	if n.Clock < 0 {
		return "", false
	}
	return n.Signals[n.Clock].Name, true
}

func (n *Netlist) addSignal(path string, width int) int {
	i := len(n.Signals)
	n.Signals = append(n.Signals, Signal{Path: path, Name: strings.TrimPrefix(path, "top."), Width: width})
	n.paths[path] = i
	return i
}

// builtinNetlist is the netlist of a built-in chip used as the top chip.
// Its memory, if it has one, is "top" itself.
func builtinNetlist(top string, spec *builtin.Spec, params builtin.Params, widths []int, at source.Span) *Netlist {
	nl := newNetlist(top)
	var ops []Operand
	for i, pin := range spec.Pins {
		sig := nl.addSignal("top."+pin.Name, widths[i])
		ops = append(ops, Operand{Sig: sig, Width: widths[i]})
		switch {
		case pin.Clock:
			nl.Signals[sig].Clock = true
			nl.Clock = sig
		case pin.Dir == builtin.DirIn:
			nl.Inputs = append(nl.Inputs, sig)
		default:
			nl.Outputs = append(nl.Outputs, sig)
		}
	}
	nl.addBuiltin(&Node{Path: "top", Spec: spec, Params: params, Span: at, trail: []step{{"top", at}}}, ops)
	return nl
}

type flattener struct {
	nl    *Netlist
	count int
}

// flatten turns a chip type into a netlist, or returns nil after reporting
// an instance limit or a combinational loop.
func (d *Design) flatten(top *chipType) *Netlist {
	f := &flattener{nl: newNetlist(top.name)}
	sigs := f.chip(top, "top", nil)
	if sigs == nil {
		d.errorf("E051", top.chip.Name.At, "more than %s instances", thousands(MaxInstances)).
			WithHelp("check the bounds of the for loops, and that an 'if' stops any recursion")
		return nil
	}
	for _, p := range top.ports {
		switch {
		case p.clock:
			f.nl.Clock = sigs[p]
		case p.kind == sigIn:
			f.nl.Inputs = append(f.nl.Inputs, sigs[p])
		default:
			f.nl.Outputs = append(f.nl.Outputs, sigs[p])
		}
	}
	order, cycles := schedule(f.nl)
	for _, cyc := range cycles {
		d.reportLoop(cyc)
	}
	if len(cycles) > 0 {
		return nil
	}
	f.nl.Nodes = order
	return f.nl
}

// chip adds the signals and nodes of t at path, and returns its signals'
// indexes. It returns nil when the design has too many instances.
func (f *flattener) chip(t *chipType, path string, trail []step) map[*signal]int {
	nl := f.nl
	sigs := map[*signal]int{}
	for _, s := range t.signals {
		if s.count > 0 {
			continue // an array: its elements are the signals, or its memory the cells
		}
		if s.strct != nil { // its fields are the signals
			for _, l := range s.leaves() {
				nl.structs[path+"."+s.name] = append(nl.structs[path+"."+s.name], path+"."+l.name)
			}
			continue
		}
		sigs[s] = nl.addSignal(path+"."+s.name, s.width)
		nl.Signals[sigs[s]].Hidden = s.kind == sigHidden
		nl.Signals[sigs[s]].Clock = s.clock
		nl.Signals[sigs[s]].Enum = s.enum
	}
	op := func(o operand) Operand {
		if o.sig == nil {
			return Operand{Sig: -1, Width: o.width, Const: o.value}
		}
		return Operand{Sig: sigs[o.sig], Lo: o.lo, Width: o.width}
	}
	for _, in := range t.insts {
		f.count++
		if f.count > MaxInstances {
			return nil
		}
		ipath := path + "." + in.label
		here := append(slices.Clone(trail), step{in.label, in.at})
		var ops []Operand
		for _, o := range in.operands() {
			ops = append(ops, op(o))
		}
		if in.spec != nil {
			nl.addBuiltin(&Node{Path: ipath, Spec: in.spec, Params: in.params, Span: in.at, Hidden: in.hidden, trail: here}, ops)
			continue
		}
		child := f.chip(in.child, ipath, here)
		if child == nil {
			return nil
		}
		// The ports of a user chip are signals of their own, joined to the
		// parent's signals by copies. The clock is not copied: nothing reads
		// it during a cycle.
		for i, p := range in.child.ports {
			port := Operand{Sig: child[p], Width: p.width}
			from, to := ops[i], port
			if p.kind != sigIn {
				from, to = port, ops[i]
			}
			if p.clock || to.Sig < 0 { // an output connected to _ goes nowhere
				continue
			}
			nl.Nodes = append(nl.Nodes, &Node{Path: path, Inputs: []Operand{from}, Outputs: []Operand{to}, Span: in.at, trail: here})
		}
	}
	for _, cp := range t.copies {
		nl.Nodes = append(nl.Nodes, &Node{Path: path, Inputs: []Operand{op(cp.src)}, Outputs: []Operand{op(cp.dst)},
			Span: cp.span, trail: append(slices.Clone(trail), step{cp.name, cp.span})})
	}
	for _, pr := range t.probes {
		nl.Probes = append(nl.Probes, Probe{Name: strings.TrimPrefix(path+"."+pr.text, "top."), Op: op(pr.op)})
	}
	for _, m := range t.mems {
		target := strings.Join(m.target, ".")
		nl.Mems = append(nl.Mems, MemStmt{Names: m.stmt.Names, Path: path + "." + target, Target: target,
			Chip: t.chip.Name.Name, At: m.stmt.TargetSpan(), Entries: m.entries})
	}
	return sigs
}

// schedule orders the nodes so that each one comes after the nodes that
// write the bits it reads combinationally. Inputs sampled at the edge add no
// ordering. It returns the order, or the cycles that prevent one.
func schedule(nl *Netlist) ([]*Node, [][]*Node) {
	nodes := nl.Nodes
	type writer struct{ node, lo, width int }
	writers := make([][]writer, len(nl.Signals))
	for i, n := range nodes {
		for _, o := range n.Outputs {
			if o.Sig >= 0 {
				writers[o.Sig] = append(writers[o.Sig], writer{i, o.Lo, o.Width})
			}
		}
	}
	adj := make([][]int, len(nodes))
	for i, n := range nodes {
		for _, o := range n.settlesFrom() {
			if o.Sig < 0 {
				continue
			}
			for _, w := range writers[o.Sig] {
				if w.lo < o.Lo+o.Width && o.Lo < w.lo+w.width {
					adj[w.node] = append(adj[w.node], i)
				}
			}
		}
	}

	var cycles [][]*Node
	for _, comp := range sccs(adj) {
		if len(comp) == 1 && !slices.Contains(adj[comp[0]], comp[0]) {
			continue
		}
		var cyc []*Node
		for _, i := range shortestCycle(adj, comp) {
			cyc = append(cyc, nodes[i])
		}
		cycles = append(cycles, cyc)
	}
	if len(cycles) > 0 {
		return nil, cycles
	}

	// Kahn's algorithm, taking ready nodes in their original order.
	indeg := make([]int, len(nodes))
	for _, outs := range adj {
		for _, j := range outs {
			indeg[j]++
		}
	}
	var queue []int
	for i := range nodes {
		if indeg[i] == 0 {
			queue = append(queue, i)
		}
	}
	order := make([]*Node, 0, len(nodes))
	for len(queue) > 0 {
		i := queue[0]
		queue = queue[1:]
		order = append(order, nodes[i])
		for _, j := range adj[i] {
			if indeg[j]--; indeg[j] == 0 {
				queue = append(queue, j)
			}
		}
	}
	return order, nil
}

// sccs returns the strongly connected components of a graph (Tarjan's
// algorithm, without recursion so that deep designs cannot overflow the
// stack). Each component is sorted.
func sccs(adj [][]int) [][]int {
	n := len(adj)
	index, low := make([]int, n), make([]int, n)
	for i := range index {
		index[i] = -1
	}
	onStack := make([]bool, n)
	var result [][]int
	var nodeStack []int
	next := 0
	type frame struct{ v, edge int }
	for root := range n {
		if index[root] >= 0 {
			continue
		}
		work := []frame{{root, 0}}
		index[root], low[root] = next, next
		next++
		nodeStack = append(nodeStack, root)
		onStack[root] = true
		for len(work) > 0 {
			top := &work[len(work)-1]
			v := top.v
			if top.edge < len(adj[v]) {
				w := adj[v][top.edge]
				top.edge++
				if index[w] < 0 {
					index[w], low[w] = next, next
					next++
					nodeStack = append(nodeStack, w)
					onStack[w] = true
					work = append(work, frame{w, 0})
				} else if onStack[w] {
					low[v] = min(low[v], index[w])
				}
				continue
			}
			work = work[:len(work)-1]
			if len(work) > 0 {
				p := work[len(work)-1].v
				low[p] = min(low[p], low[v])
			}
			if low[v] == index[v] {
				var comp []int
				for {
					w := nodeStack[len(nodeStack)-1]
					nodeStack = nodeStack[:len(nodeStack)-1]
					onStack[w] = false
					comp = append(comp, w)
					if w == v {
						break
					}
				}
				slices.Sort(comp)
				result = append(result, comp)
			}
		}
	}
	return result
}

// shortestCycle returns a shortest cycle through the first node of comp,
// staying inside comp.
func shortestCycle(adj [][]int, comp []int) []int {
	start := comp[0]
	in := map[int]bool{}
	for _, v := range comp {
		in[v] = true
	}
	parent := map[int]int{start: -1}
	queue := []int{start}
	for len(queue) > 0 {
		v := queue[0]
		queue = queue[1:]
		for _, w := range adj[v] {
			if w == start {
				var path []int
				for u := v; u != -1; u = parent[u] {
					path = append(path, u)
				}
				slices.Reverse(path)
				return path
			}
			if _, seen := parent[w]; !seen && in[w] {
				parent[w] = v
				queue = append(queue, w)
			}
		}
	}
	return comp
}

// reportLoop reports a combinational loop in the chip where it lives: the
// deepest chip that holds every node of the loop. The loop is named by the
// instances (or assignments) of that chip it passes through.
func (d *Design) reportLoop(cycle []*Node) {
	common := cycle[0].trail[:len(cycle[0].trail)-1]
	for _, n := range cycle[1:] {
		owner := n.trail[:len(n.trail)-1]
		k := 0
		for k < len(common) && k < len(owner) && common[k].label == owner[k].label {
			k++
		}
		common = common[:k]
	}
	depth := len(common)
	var steps []step
	for _, n := range cycle {
		s := n.trail[depth]
		if len(steps) == 0 || steps[len(steps)-1].label != s.label {
			steps = append(steps, s)
		}
	}
	if len(steps) > 1 && steps[0].label == steps[len(steps)-1].label {
		steps = steps[:len(steps)-1]
	}
	// Start at the statement that comes first in the source.
	first := 0
	for i, s := range steps {
		if s.span.Start < steps[first].span.Start {
			first = i
		}
	}
	steps = append(steps[first:], steps[:first]...)
	var names []string
	for _, s := range steps {
		names = append(names, s.label)
	}
	names = append(names, names[0])
	d.errorf("E040", steps[0].span, "combinational loop: %s", strings.Join(names, " -> ")).
		WithHelp("every loop must pass through a register (Reg or DFF), or through an input that is sampled at the edge")
}
