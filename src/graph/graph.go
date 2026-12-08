// Package graph holds the diagram of one chip: its ports, the chips inside
// it as boxes with their pins, and the signals between them. The elaborator
// builds a Graph (elab.Design.Graph), and WriteDOT writes it for Graphviz.
// The Graph says what to draw, not how: a writer for another format reads
// the same Graph.
package graph

// Kind is what a node stands for.
type Kind uint8

const (
	In    Kind = iota // an in port of the chip
	Out               // an out port
	Clock             // the chip's clock port
	Wire              // a named signal inside the chip: a wire, or an element of a wire array
	Box               // a chip inside: a built-in or user chip, or what a construct becomes
	Bus               // the bus of a concatenation, which its parts drive
	Const             // a constant that drives a signal
)

// Family is the kind of hardware a box is, which a writer may show, as
// WriteDOT does with colors.
type Family uint8

const (
	Other       Family = iota // a user chip, or a built-in chip of no family below
	Logic                     // gates, reductions and decoders
	Arithmetic                // adders, comparators and ALUs
	Multiplexer               // Mux, Mux4, a select, a run-time index
	Storage                   // registers, register files and memories
	Wiring                    // width changes and constant shifts: wires only
)

// Families are the families in the order a legend lists them.
var Families = []Family{Multiplexer, Arithmetic, Logic, Storage, Wiring, Other}

var familyNames = [...]string{Other: "other chip", Logic: "logic", Arithmetic: "arithmetic, comparison",
	Multiplexer: "multiplexer", Storage: "storage", Wiring: "wiring"}

func (f Family) String() string { return familyNames[f] }

// Node is a port, a signal, a box or a constant.
type Node struct {
	Kind Kind
	// Name is what the node shows: a port's or wire's name ("aluY"), a box's
	// label ("alu", "fa[3]") or the construct it stands for ("pc + 'd4"), a
	// concatenation ("{a, b}"), or a constant as the source writes it.
	Name  string
	Width int // a port, wire or bus
	// A box: the chip it is, "ALU<32>", "FullAdder", "Mux, 6 inputs"; its
	// input and output pins, in order; and the signal that drives its clock
	// pin, if it has one.
	Chip    string
	Inputs  []Pin
	Outputs []Pin
	Clock   string
	// Construct marks a box made by an operator, a select, a run-time index,
	// a register or a register array, rather than by an instance statement.
	Construct bool
	Family    Family // a box: the kind of hardware it is
}

// Pin is a pin of a box. Text is what it shows: its name ("a", "sel"), a
// select's labels ("6'h00", "0x20, 0x21"), and the constant tied to it, if
// any ("b <- 'd4", "6'h00: 9'b100100010").
type Pin struct {
	Text string
	Tied bool // a constant drives it: no edge reaches it
}

// End is one end of an edge: a node, or a pin of a box. An edge leaves a
// box from one of its Outputs and reaches a box at one of its Inputs.
type End struct {
	Node int // the index of the node in Graph.Nodes
	Pin  int // the index of the pin; -1 for a node that is not a box
}

// Edge is a connection: the bits of a signal, from what drives them to what
// reads them.
type Edge struct {
	From, To End
	Width    int    // the bits it carries
	FromBits string // the bits read, when not all of the source: "[11..2]"
	ToBits   string // the bits driven, when not all of the target: "[7..4]"
}

// Graph is the diagram of one chip type.
type Graph struct {
	Name  string // the chip type: "RippleAdder<8>"
	Nodes []*Node
	Edges []Edge
}

// Add appends a node and returns its index.
func (g *Graph) Add(n *Node) int {
	g.Nodes = append(g.Nodes, n)
	return len(g.Nodes) - 1
}
