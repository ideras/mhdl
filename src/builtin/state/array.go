// Package state holds the cells of built-in chips that keep data.
package state

import (
	"fmt"

	"github.com/ideras/mhdl/builtin"
)

// Array holds a chip's cells. Embedding *Array gives a chip Layout, Peek,
// Poke and SetNames, so it is a builtin.Loadable and a builtin.Nameable with
// no more code. Read and Write (by
// cell) and ReadAddr and WriteAddr (by address) are the circuit's access, for
// Eval and Tick: they check the range, apply --strict and report changes.
type Array struct {
	layout builtin.Layout
	env    builtin.Env
	cells  []uint64
	mask   uint64
}

// New returns an array with every cell set to init (masked to the cell
// width). It first reserves the cells from the environment's budget, so a
// huge depth is an error and not a crash.
func New(l builtin.Layout, env builtin.Env, init uint64) (*Array, error) {
	if err := env.Reserve(l.Depth); err != nil {
		return nil, err
	}
	if l.Depth < 1 {
		return nil, fmt.Errorf("a memory needs at least one cell")
	}
	a := &Array{layout: l, env: env, cells: make([]uint64, l.Depth), mask: builtin.Mask(l.Width)}
	for i := range a.cells {
		a.cells[i] = init & a.mask
	}
	return a, nil
}

// Layout describes the array (builtin.Memory).
func (a *Array) Layout() builtin.Layout { return a.layout }

// SetNames gives the cells their names, from the design (builtin.Nameable).
func (a *Array) SetNames(names []string) { a.layout.Names = names }

// Peek reads cell i from outside the circuit. The caller checks i.
func (a *Array) Peek(i int) uint64 { return a.cells[i] }

// Poke sets cell i from outside the circuit. The caller checks i.
func (a *Array) Poke(i int, v uint64) { a.cells[i] = v & a.mask }

// Read returns cell i. Outside the array it is 0, or a fault under --strict.
func (a *Array) Read(i uint64) uint64 {
	if i >= uint64(len(a.cells)) {
		a.fault("read of cell %d is outside %s (cells 0 to %d)", i, a.env.Path(), len(a.cells)-1)
		return 0
	}
	return a.cells[i]
}

// Write sets cell i and reports whether its value changed. Outside the
// array the write is ignored, or a fault under --strict.
func (a *Array) Write(i, v uint64) (changed bool) {
	if i >= uint64(len(a.cells)) {
		a.fault("write of cell %d is outside %s (cells 0 to %d)", i, a.env.Path(), len(a.cells)-1)
		return false
	}
	return a.set(int(i), v)
}

// ReadAddr reads the cell at an address. A memory with a STRIDE ignores the
// low bits of the address (the byte within a word).
func (a *Array) ReadAddr(addr uint64) uint64 {
	i, ok := a.layout.Index(addr)
	if !ok {
		a.outside("read", addr)
		return 0
	}
	return a.cells[i]
}

// WriteAddr writes the cell at an address and reports whether it changed.
func (a *Array) WriteAddr(addr, v uint64) (changed bool) {
	i, ok := a.layout.Index(addr)
	if !ok {
		a.outside("write", addr)
		return false
	}
	return a.set(i, v)
}

func (a *Array) set(i int, v uint64) bool {
	prev := a.cells[i]
	if v &= a.mask; v == prev {
		return false
	}
	a.cells[i] = v
	a.env.Wrote(i, prev, v)
	return true
}

func (a *Array) outside(op string, addr uint64) {
	l := a.layout
	a.fault("%s at address %s is outside %s (%s)", op, l.FormatAddr(addr), a.env.Path(), l.Bounds())
}

func (a *Array) fault(format string, args ...any) {
	if a.env.Strict() {
		a.env.Fault(format, args...)
	}
}
