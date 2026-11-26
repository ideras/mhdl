// Package state holds the cells of built-in chips that keep data.
package state

import "github.com/ideras/mhdl/builtin"

// Array holds a chip's cells. Embedding *Array gives a chip Layout, Peek and
// Poke, so it is a builtin.Loadable with no more code. Read and Write are the
// circuit's access, for Eval and Tick: they check the range, apply --strict
// and report changes.
type Array struct {
	layout builtin.Layout
	env    builtin.Env
	cells  []uint64
	mask   uint64
}

// New returns an array with every cell set to init (masked to the cell
// width). It first reserves the cells from the environment's budget.
func New(l builtin.Layout, env builtin.Env, init uint64) (*Array, error) {
	if err := env.Reserve(l.Depth); err != nil {
		return nil, err
	}
	a := &Array{layout: l, env: env, cells: make([]uint64, l.Depth), mask: builtin.Mask(l.Width)}
	for i := range a.cells {
		a.cells[i] = init & a.mask
	}
	return a, nil
}

// Layout describes the array (builtin.Memory).
func (a *Array) Layout() builtin.Layout { return a.layout }

// Peek reads cell i from outside the circuit. The caller checks i.
func (a *Array) Peek(i int) uint64 { return a.cells[i] }

// Poke sets cell i from outside the circuit. The caller checks i.
func (a *Array) Poke(i int, v uint64) { a.cells[i] = v & a.mask }

// Read returns cell i. Outside the array it is 0, or a fault under --strict.
func (a *Array) Read(i uint64) uint64 {
	if i >= uint64(len(a.cells)) {
		a.outside("read", i)
		return 0
	}
	return a.cells[i]
}

// Write sets cell i and reports whether its value changed. Outside the
// array the write is ignored, or a fault under --strict.
func (a *Array) Write(i, v uint64) (changed bool) {
	if i >= uint64(len(a.cells)) {
		a.outside("write", i)
		return false
	}
	prev := a.cells[i]
	if v &= a.mask; v == prev {
		return false
	}
	a.cells[i] = v
	a.env.Wrote(int(i), prev, v)
	return true
}

// ReadAddr reads the cell at an address.
func (a *Array) ReadAddr(addr uint64) uint64 { return a.Read(a.index(addr)) }

// WriteAddr writes the cell at an address.
func (a *Array) WriteAddr(addr, v uint64) bool { return a.Write(a.index(addr), v) }

// index maps an address to a cell. An address below Base wraps around to a
// huge index, so it is out of range like an address past the end.
func (a *Array) index(addr uint64) uint64 {
	stride := a.layout.Stride
	if stride == 0 {
		stride = 1
	}
	return (addr - a.layout.Base) / stride
}

func (a *Array) outside(op string, i uint64) {
	if a.env.Strict() {
		a.env.Fault("%s at 0x%08x is outside %s", op, a.layout.Addr(int(i)), a.env.Path())
	}
}
