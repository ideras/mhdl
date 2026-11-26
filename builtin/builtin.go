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
// spec's pin order, with inputs and outputs counted separately. Inputs arrive
// masked to their pin widths, and outputs are masked on the way out, so Eval
// never masks. Eval may read only the inputs that are not AtEdge, must write
// every output, and must not change state.
type Component interface {
	Eval(in, out []uint64)
}

// Clocked is implemented by chips whose state changes at the clock edge.
//
// Tick receives every input, already settled, and updates only the chip's
// own state. It has no outputs to write, so no tick can see another tick's
// effect and their order never matters. It reports whether any state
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

// Layout describes a Memory to the tool.
type Layout struct {
	Role   string   // "rom", "ram", "regfile", "reg": what --rom, --ram and --dump-regs pick
	Cell   string   // path label of one cell: "r" gives top.rf.r[8]; "" for a single cell
	Width  int      // bits per cell, 1 to 64
	Depth  int      // number of cells
	Base   uint64   // address of cell 0
	Stride uint64   // addresses per cell: 4 for byte-addressed words, 1 for registers
	Names  []string // optional cell names ("$zero", "$at", ...)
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

// Lookup returns the cell that key names: a cell name such as "$t2", or a
// number read as an address, such as "0x10010000" or "8".
func (l Layout) Lookup(key string) (int, error) {
	for i, n := range l.Names {
		if n == key && i < l.Depth {
			return i, nil
		}
	}
	addr, err := ParseUint(key)
	if err != nil {
		if len(l.Names) > 0 {
			return 0, fmt.Errorf("'%s' is neither a cell name nor an address", key)
		}
		return 0, fmt.Errorf("'%s' is not an address", key)
	}
	i, ok := l.Index(addr)
	if !ok {
		return 0, fmt.Errorf("address %s is outside the memory (0x%x to 0x%x)", key, l.Base, l.Addr(l.Depth-1))
	}
	return i, nil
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
