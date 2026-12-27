package core

import (
	"fmt"
	"math/bits"

	"github.com/ideras/mhdl/builtin"
	"github.com/ideras/mhdl/builtin/state"
	"github.com/ideras/mhdl/diag"
)

// Memories. A ROM is read-only to the circuit (it has no Tick), but the tool
// loads it like any other memory.
var (
	ROM = &builtin.Spec{
		Name:     "ROM",
		Doc:      "rd is the cell at addr; read-only to the circuit, loaded from a file or a test",
		Example:  "ROM<AW = 4, DW = 7, DEPTH = 16> table(addr <- digit, rd -> seg);",
		Params:   memParams,
		Pins:     []builtin.Pin{builtin.In("addr", "AW"), builtin.Out("rd", "DW")},
		Validate: addressable,
		New: func(p builtin.Params, env builtin.Env) (builtin.Component, error) {
			return NewROM(memLayout(p), env)
		},
	}

	RAM = &builtin.Spec{
		Name:    "RAM",
		Doc:     "rd is the cell at addr while re is 1, else 0; a write lands at the edge when we is 1",
		Example: "RAM<AW = 4, DW = 8, DEPTH = 16> mem(clk <- clk, addr <- addr, re <- true, wd <- wd, we <- we, rd -> rd);",
		Params:  memParams,
		Pins: []builtin.Pin{
			builtin.Clock("clk"), builtin.In("addr", "AW"), builtin.In("re", "1"),
			builtin.InEdge("wd", "DW"), builtin.InEdge("we", "1"),
			builtin.Out("rd", "DW"),
		},
		Validate: addressable,
		New: func(p builtin.Params, env builtin.Env) (builtin.Component, error) {
			return NewRAM(memLayout(p), env)
		},
	}
)

var memParams = []builtin.Param{
	builtin.P("AW", 32).Range(1, 64), builtin.P("DW", 32).Range(1, 64),
	builtin.P("DEPTH", 1024).Range(1, 0), builtin.P("BASE", 0), builtin.P("STRIDE", 1).Range(1, 0),
}

func memLayout(p builtin.Params) builtin.Layout {
	return builtin.Layout{Cell: "w", Width: p.Int("DW"), Depth: Cells(p.U64("DEPTH")),
		Base: p.U64("BASE"), Stride: p.U64("STRIDE")}
}

// Cells converts a DEPTH parameter to a Layout.Depth. A depth too large to
// count becomes -1, which every storage budget rejects (E051), so a huge
// DEPTH is an error and not a crash.
func Cells(depth uint64) int {
	if depth > 1<<62 {
		return -1
	}
	return int(depth)
}

// addressable checks that addr can reach every cell: a memory whose last
// cells no address reaches is a mistake in the parameters.
func addressable(p builtin.Params) error {
	last, ok := LastAddr(p.U64("BASE"), p.U64("DEPTH"), p.U64("STRIDE"))
	if !ok {
		return fmt.Errorf("the last cell's address does not fit in 64 bits")
	}
	if aw := p.Int("AW"); !builtin.Fits(last, aw) {
		return fmt.Errorf("the last cell is at address 0x%x, which 'addr' (AW = %s) cannot reach", last, diag.Count(aw, "bit"))
	}
	return nil
}

// LastAddr returns BASE + (DEPTH - 1) * STRIDE, the address of the last
// cell, and false if it does not fit in 64 bits.
func LastAddr(base, depth, stride uint64) (uint64, bool) {
	if depth == 0 {
		return base, true
	}
	hi, lo := bits.Mul64(depth-1, stride)
	sum, carry := bits.Add64(base, lo, 0)
	return sum, hi == 0 && carry == 0
}

// Pin order of a RAM. Inputs: addr, re, wd, we. Output: rd.
const (
	ramAddr = iota
	ramRE
	ramWD
	ramWE
)

type rom struct{ *state.Array } // in: addr      out: rd
type ram struct{ *state.Array } // in: addr, re, wd, we (wd and we sampled at the edge)   out: rd

// NewROM returns a ROM with the layout l, every cell 0. Its one input is the
// address and its one output the cell there. Libraries use it for presets
// such as InstrMem.
func NewROM(l builtin.Layout, env builtin.Env) (builtin.Component, error) {
	a, err := state.New(l, env, 0)
	if err != nil {
		return nil, err
	}
	return &rom{a}, nil
}

// NewRAM returns a RAM with the layout l, every cell 0. Its inputs are addr,
// re, wd and we, in that order, and its output is rd.
func NewRAM(l builtin.Layout, env builtin.Env) (builtin.Component, error) {
	a, err := state.New(l, env, 0)
	if err != nil {
		return nil, err
	}
	return &ram{a}, nil
}

func (m *rom) Eval(in, out []uint64) { out[0] = m.ReadAddr(in[0]) }

// Eval reads only while re is 1, so under --strict only a read the circuit
// asks for can fault, and a forgotten read enable shows up as a 0.
func (m *ram) Eval(in, out []uint64) {
	out[0] = 0
	if in[ramRE] != 0 {
		out[0] = m.ReadAddr(in[ramAddr])
	}
}

func (m *ram) Tick(in []uint64) bool {
	if in[ramWE] == 0 {
		return false
	}
	return m.WriteAddr(in[ramAddr], in[ramWD])
}

// RegFileOptions configure the register-file engine for an instruction set.
// The engine is generic, but only ISA libraries register it as a chip: its
// port shape and the register 0 rule are choices of the instruction set.
type RegFileOptions struct {
	ZeroR0 bool // register 0 always reads 0 and ignores writes (MIPS, RISC-V)
}

// Pin order of a register file. Inputs: ra1, ra2, wa, wd, we. Outputs: rd1, rd2.
const (
	rfRA1 = iota
	rfRA2
	rfWA
	rfWD
	rfWE
)

type regFile struct {
	*state.Array
	zeroR0 bool
}

// NewRegFile returns a register file of nregs registers of n bits, with two
// combinational read ports and one write port that lands at the edge. Its
// memory has the cell label r. A read or write of a register
// past nregs (only possible when nregs is not a power of two) is a fault
// under --strict.
func NewRegFile(n, nregs int, opt RegFileOptions, env builtin.Env) (builtin.Component, error) {
	l := builtin.Layout{Cell: "r", Width: n, Depth: nregs, Stride: 1}
	a, err := state.New(l, env, 0)
	if err != nil {
		return nil, err
	}
	return &regFile{Array: a, zeroR0: opt.ZeroR0}, nil
}

func (r *regFile) Eval(in, out []uint64) {
	out[0] = r.Read(in[rfRA1]) // reads are combinational
	out[1] = r.Read(in[rfRA2])
}

func (r *regFile) Tick(in []uint64) bool {
	if in[rfWE] == 0 || (r.zeroR0 && in[rfWA] == 0) {
		return false
	}
	return r.Write(in[rfWA], in[rfWD]) // lands at the edge: this cycle's reads saw the old value
}

// Poke keeps register 0 at zero even when a file or a test tries to set it;
// builtin.Put tells the caller that the value was not taken.
func (r *regFile) Poke(i int, v uint64) {
	if r.zeroR0 && i == 0 {
		return
	}
	r.Array.Poke(i, v)
}

// ALUOp computes y for one operation code. a and b arrive masked to n bits,
// and the engine masks the result, so an op never masks.
type ALUOp func(a, b, shamt uint64, n int) uint64

// NewALU returns the ALU engine for n-bit operands and an op table: the
// encoding is the only part that belongs to an instruction set. Its inputs
// are a, b, shamt and op, in that order; its outputs are y and zero, which is
// 1 when y is 0. An op with no entry in the table gives y = 0.
func NewALU(n int, ops map[uint64]ALUOp) builtin.Component {
	mask := builtin.Mask(n)
	return builtin.Func(func(in, out []uint64) {
		var y uint64
		if f := ops[in[3]]; f != nil {
			y = f(in[0], in[1], in[2], n) & mask
		}
		out[0], out[1] = y, b2u(y == 0)
	})
}

// Signed returns x, an n-bit value, as a signed number.
func Signed(x uint64, n int) int64 {
	shift := 64 - n
	return int64(x<<shift) >> shift
}
