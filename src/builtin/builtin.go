// Package builtin defines how a built-in chip is written in Go.
//
// A built-in is a Spec (its name, generics and pins) plus a Go value that
// implements a few small interfaces. The simulator checks once, when it
// builds a design, which interfaces each chip implements:
//
//   - Component: every chip. Eval computes the outputs.
//   - Clocked: state that changes at the clock edge. Tick updates it.
//   - Memory: state the tool can read, as an array of cells.
//   - Loadable: a Memory the tool can also write (load files, --set).
//   - Nameable: a Memory whose cells take names from the design (names).
//
// See "Mini-HDL Component Model" in docs/ for the design.
package builtin

import (
	"fmt"
	"strconv"
	"strings"
)

// Component is implemented by every built-in chip.
//
// Eval computes the outputs for the current cycle. in and out follow the
// spec's pin order, with inputs and outputs counted separately and the clock
// pin left out. Inputs arrive
// masked to their pin widths, and outputs are masked on the way out, so Eval
// never masks. Eval may read only the inputs that are not AtEdge, must write
// every output, and must not change state.
type Component interface {
	Eval(in, out []uint64)
}

// Clocked is implemented by chips whose state changes at the clock edge.
// Such a chip declares a clock pin (builtin.Clock), and only such a chip does.
//
// Tick receives every input but the clock, already settled, and updates
// only the chip's own state. It has no outputs to write, so no tick can see
// another tick's effect and their order never matters. It reports whether any state
// changed, which is how the simulator finds the end-of-program fixed point.
type Clocked interface {
	Tick(in []uint64) (changed bool)
}

// Memory is implemented by chips whose state is an array of cells:
// memories, register files, and registers (one cell). Peek reads a cell from
// outside the circuit, with no clock and no pins.
type Memory interface {
	Layout() Layout
	Peek(i int) uint64
}

// Loadable memories can also be set from outside the circuit. A Poke is not
// a circuit write: it is not logged and does not count as a change.
type Loadable interface {
	Memory
	Poke(i int, v uint64)
}

// Put pokes v into cell i and reports whether the cell took it. A hardwired
// cell, such as register 0 of a MIPS register file, ignores a Poke, so any
// other value than the one it holds is a mistake to report. v must fit the
// cell.
func Put(m Loadable, i int, v uint64) bool {
	m.Poke(i, v)
	return m.Peek(i) == v
}

// Nameable memories take the names of their cells from the design, from a
// names statement. No built-in has names of its own.
type Nameable interface {
	Memory
	SetNames(names []string) // one per cell; "" for a cell with no name
}

// Layout describes a Memory to the tool.
type Layout struct {
	Cell   string   // path label of one cell: "r" gives top.rf.r[8]; "" for a single cell, or for cells named by the memory's own path (see CellPrefix)
	Width  int      // bits per cell, 1 to 64
	Depth  int      // number of cells
	Base   uint64   // address of cell 0
	Stride uint64   // addresses per cell: 4 for byte-addressed words, 1 for registers
	Names  []string // the cell names a names statement gives ("$zero", "$at", ...); "" for none
}

// CellPrefix returns what a cell's path starts with, before "[KEY]", for
// the memory at path: path.Cell for a memory with a cell label (top.rf.r for
// a RegFile at top.rf), or the path itself for one without, such as a
// register array at top.rf.r.
func (l Layout) CellPrefix(path string) string {
	if l.Cell == "" {
		return path
	}
	return path + "." + l.Cell
}

// CellLabel returns the label of the cells of the memory at path, as dumps
// write them before "[i]": Cell, or the last part of the path.
func (l Layout) CellLabel(path string) string {
	if l.Cell != "" {
		return l.Cell
	}
	return path[strings.LastIndex(path, ".")+1:]
}

// Addr returns the address of cell i.
func (l Layout) Addr(i int) uint64 { return l.Base + uint64(i)*l.stride() }

// Index returns the cell at address addr, and false when addr is outside
// the memory.
func (l Layout) Index(addr uint64) (int, bool) {
	if addr < l.Base {
		return 0, false
	}
	i := (addr - l.Base) / l.stride()
	if i >= uint64(l.Depth) {
		return 0, false
	}
	return int(i), true
}

func (l Layout) stride() uint64 {
	if l.Stride == 0 {
		return 1
	}
	return l.Stride
}

// Indexed reports whether the addresses of the memory are its cell numbers
// (BASE 0, STRIDE 1), as in a register file.
func (l Layout) Indexed() bool { return l.Base == 0 && l.stride() == 1 }

// FormatAddr writes an address the way the tool prints it: in hex, or in
// decimal for a memory whose addresses are its cell numbers.
func (l Layout) FormatAddr(addr uint64) string {
	if l.Indexed() {
		return strconv.FormatUint(addr, 10)
	}
	return fmt.Sprintf("0x%08x", addr)
}

// Bounds describes the addresses of the memory: "0x10010000 to 0x10010ffc",
// or "0 to 31".
func (l Layout) Bounds() string {
	return l.FormatAddr(l.Base) + " to " + l.FormatAddr(l.Addr(l.Depth-1))
}

// CellIndex returns the cell at address addr. Unlike Index, it is an error
// for addr to fall between two cells, because a file or a test that names
// such an address is almost always wrong.
func (l Layout) CellIndex(addr uint64) (int, error) {
	i, ok := l.Index(addr)
	if !ok {
		return 0, fmt.Errorf("address %s is outside the memory (%s)", l.FormatAddr(addr), l.Bounds())
	}
	if (addr-l.Base)%l.stride() != 0 {
		return 0, fmt.Errorf("address %s is not the address of a cell: cells are %d apart, from %s",
			l.FormatAddr(addr), l.stride(), l.FormatAddr(l.Base))
	}
	return i, nil
}

// Lookup returns the cell that key names: a cell name such as "$t2", or a
// number read as an address, such as "0x10010000" or "8".
func (l Layout) Lookup(key string) (int, error) {
	if i, ok := l.Named(key); ok {
		return i, nil
	}
	addr, err := ParseUint(key)
	if err != nil {
		if l.HasNames() {
			return 0, fmt.Errorf("'%s' is neither a cell name nor an address", key)
		}
		return 0, fmt.Errorf("no cell is named '%s': the cells of this memory have no names "+
			"(name them in the design with a 'names' statement, or use a cell number)", key)
	}
	return l.CellIndex(addr)
}

// Key returns the key of cell i, which Lookup reads back as i: its name, or
// its address when it has none.
func (l Layout) Key(i int) string {
	if name := l.Name(i); name != "" {
		return name
	}
	return l.FormatAddr(l.Addr(i))
}

// Name returns the name of cell i, or "" when it has none.
func (l Layout) Name(i int) string {
	if i < len(l.Names) {
		return l.Names[i]
	}
	return ""
}

// Named returns the cell that has the name, if one has it.
func (l Layout) Named(name string) (int, bool) {
	for i, n := range l.Names {
		if n == name && n != "" && i < l.Depth {
			return i, true
		}
	}
	return 0, false
}

// HasNames reports whether any cell has a name.
func (l Layout) HasNames() bool {
	for _, n := range l.Names {
		if n != "" {
			return true
		}
	}
	return false
}

// ParseUint reads a number the way the tool takes it on the command line
// and in test specs: decimal, hex (0x) or binary (0b), with optional '_'
// separators.
func ParseUint(s string) (uint64, error) {
	t := strings.ReplaceAll(s, "_", "")
	base := 10
	switch {
	case len(t) > 2 && (t[:2] == "0x" || t[:2] == "0X"):
		base, t = 16, t[2:]
	case len(t) > 2 && (t[:2] == "0b" || t[:2] == "0B"):
		base, t = 2, t[2:]
	}
	v, err := strconv.ParseUint(t, base, 64)
	if err != nil {
		return 0, fmt.Errorf("'%s' is not a number", s)
	}
	return v, nil
}

// Env is what the simulator gives a chip when it builds it. Most chips never
// call it directly, because state.Array does.
type Env interface {
	Path() string                     // hierarchical name, such as "top.dmem"
	Strict() bool                     // --strict: an out-of-range access is a fault
	Reserve(cells int) error          // storage budget, so a huge DEPTH is E051, not a crash
	Fault(format string, args ...any) // runtime error: the run stops with exit code 3
	Wrote(i int, prev, next uint64)   // a circuit write changed cell i
}

// Mask returns a mask of the low width bits.
func Mask(width int) uint64 {
	if width >= 64 {
		return ^uint64(0)
	}
	return 1<<width - 1
}

// Fits reports whether v fits in width bits.
func Fits(v uint64, width int) bool { return v&^Mask(width) == 0 }

// Literal is a value that a flag or a test spec gives: a number, or the name
// of a value of an enum, which means something only for a signal declared
// with that enum.
type Literal struct {
	N    uint64
	Name string // "" for a number
}

// Number is the literal of a number.
func Number(n uint64) Literal { return Literal{N: n} }

// ParseLiteral reads a number, as ParseUint does, or a name.
func ParseLiteral(s string) (Literal, error) {
	n, err := ParseUint(s)
	if err == nil {
		return Number(n), nil
	}
	for i, r := range s {
		letter := r == '_' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z'
		if !letter && (i == 0 || r < '0' || r > '9') {
			return Literal{}, err
		}
	}
	if s == "" {
		return Literal{}, err
	}
	return Literal{Name: s}, nil
}
