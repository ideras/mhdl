package core

import (
	"fmt"

	"github.com/ideras/mhdl/builtin"
	"github.com/ideras/mhdl/builtin/state"
)

// The chips of arrays. The elaborator makes one for each use, so they are in
// no library and a design cannot name them: a run-time index (q[ra], x[sel])
// becomes an index chip, and a register array (reg r[32][32];) a memory with
// a read port for each read.

// IndexSpec is the chip of a run-time index: i picks one of the n values
// e0, e1, ... (the elements of a wire array, or the bits of a bus). An index
// past the last value reads 0, and under --strict it stops the run. what,
// name and noun write that message: "days[day]: the index is 7, but days
// has 7 elements".
func IndexSpec(n int, what, name, noun string) *builtin.Spec {
	pins := []builtin.Pin{builtin.In("i", "S")}
	for k := range n {
		pins = append(pins, builtin.In(fmt.Sprintf("e%d", k), "W"))
	}
	pins = append(pins, builtin.Out("y", "W"))
	return &builtin.Spec{
		Name:   "index",
		Doc:    "the multiplexer of a run-time index",
		Params: []builtin.Param{builtin.Req("S").Range(1, 64), builtin.Req("W").Range(1, 64)},
		Pins:   pins,
		New: func(_ builtin.Params, env builtin.Env) (builtin.Component, error) {
			return &indexChip{n: uint64(n), what: what, name: name, noun: noun, env: env}, nil
		},
	}
}

type indexChip struct {
	n                uint64
	what, name, noun string
	env              builtin.Env
}

func (x *indexChip) Eval(in, out []uint64) {
	if i := in[0]; i < x.n {
		out[0] = in[1+i]
		return
	}
	out[0] = 0
	if x.env.Strict() {
		x.env.Fault("%s: the index is %d, but %s has %d %s", x.what, in[0], x.name, x.n, x.noun)
	}
}

// ArraySpec is the memory of a register array: DEPTH cells of W bits, with
// reads combinational read ports, a0 to give d0 and so on, and, when the
// array is written, a write port at the edge (wa, wd, we) and a clock. An
// array that nothing writes is a ROM, with no clock. BASE and STRIDE give
// the cells their addresses for the tool; the circuit reads and writes cell
// numbers. Its cells are named by the memory's own path: top.rf.r[5].
func ArraySpec(reads int, written bool) *builtin.Spec {
	var pins []builtin.Pin
	if written {
		pins = append(pins, builtin.Clock("clk"))
	}
	for k := range reads {
		pins = append(pins, builtin.In(fmt.Sprintf("a%d", k), "S"))
	}
	if written {
		pins = append(pins, builtin.InEdge("wa", "S"), builtin.InEdge("wd", "W"), builtin.InEdge("we", "1"))
	}
	for k := range reads {
		pins = append(pins, builtin.Out(fmt.Sprintf("d%d", k), "W"))
	}
	return &builtin.Spec{
		Name: "register array",
		Doc:  "the memory of a register array",
		Params: []builtin.Param{builtin.Req("S").Range(1, 64), builtin.Req("W").Range(1, 64), builtin.Req("DEPTH").Range(1, 0),
			builtin.P("BASE", 0), builtin.P("STRIDE", 1).Range(1, 0)},
		Pins: pins,
		New: func(p builtin.Params, env builtin.Env) (builtin.Component, error) {
			l := builtin.Layout{Width: p.Int("W"), Depth: Cells(p.U64("DEPTH")), Base: p.U64("BASE"), Stride: p.U64("STRIDE")}
			a, err := state.New(l, env, 0)
			if err != nil {
				return nil, err
			}
			rom := &arrayROM{Array: a, reads: reads}
			if written {
				return &arrayRAM{rom}, nil
			}
			return rom, nil
		},
	}
}

// arrayROM reads: in holds the read addresses, out the cells they read.
type arrayROM struct {
	*state.Array
	reads int
}

func (m *arrayROM) Eval(in, out []uint64) {
	for k := range m.reads {
		out[k] = m.Read(in[k])
	}
}

// arrayRAM also writes, at the edge: its inputs end with wa, wd and we.
type arrayRAM struct{ *arrayROM }

func (m *arrayRAM) Tick(in []uint64) bool {
	if in[m.reads+2] == 0 {
		return false
	}
	return m.Write(in[m.reads], in[m.reads+1])
}
