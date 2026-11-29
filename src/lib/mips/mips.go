// Package mips is the library of chips for the single-cycle MIPS32 course:
// InstrMem, DataMem, RegFile and ALU. It has no simulation code of its own:
// each chip configures a generic engine of the core library, and the MIPS
// parts are data (register 0 hardwired, the ALU operation codes, the memory
// presets). The register names are not here: a design gives them, with a
// names statement.
package mips

import (
	"fmt"

	"github.com/ideras/mhdl/builtin"
	"github.com/ideras/mhdl/lib/core"
)

// Library holds every chip of the mips library.
var Library = builtin.NewLibrary("mips", InstrMem, DataMem, RegFile, ALU)

// The memories: 32-bit words at byte addresses (STRIDE 4), so the low two
// bits of an address pick no other word.
var (
	InstrMem = &builtin.Spec{
		Name:     "InstrMem",
		Doc:      "instruction memory: 32-bit words at byte addresses; loaded from a program file",
		Example:  "InstrMem<1024, 0x00400000> imem(addr <- pc, instr -> inst);",
		Params:   wordParams,
		Pins:     []builtin.Pin{builtin.In("addr", "32"), builtin.Out("instr", "32")},
		Validate: wordAligned,
		New: func(p builtin.Params, env builtin.Env) (builtin.Component, error) {
			return core.NewROM(wordLayout(p), env)
		},
	}

	DataMem = &builtin.Spec{
		Name:    "DataMem",
		Doc:     "data memory: 32-bit words at byte addresses, read while re is 1, written at the edge when we is 1",
		Example: "DataMem<1024, 0x10010000> dmem(clk <- clk, addr <- aluY, re <- memRead, wd <- rd2, we <- memWrite, rd -> memData);",
		Params:  wordParams,
		Pins: []builtin.Pin{
			builtin.Clock("clk"), builtin.In("addr", "32"), builtin.In("re", "1"),
			builtin.InEdge("wd", "32"), builtin.InEdge("we", "1"),
			builtin.Out("rd", "32"),
		},
		Validate: wordAligned,
		New: func(p builtin.Params, env builtin.Env) (builtin.Component, error) {
			return core.NewRAM(wordLayout(p), env)
		},
	}
)

var wordParams = []builtin.Param{builtin.P("DEPTH", 1024).Range(1, 0), builtin.P("BASE", 0)}

func wordLayout(p builtin.Params) builtin.Layout {
	return builtin.Layout{Cell: "w", Width: 32, Depth: core.Cells(p.U64("DEPTH")), Base: p.U64("BASE"), Stride: 4}
}

func wordAligned(p builtin.Params) error {
	base := p.U64("BASE")
	if base%4 != 0 {
		return fmt.Errorf("'BASE' (0x%x) must be a multiple of 4: words are at byte addresses", base)
	}
	if last, ok := core.LastAddr(base, p.U64("DEPTH"), 4); !ok || !builtin.Fits(last, 32) {
		return fmt.Errorf("%d words from 0x%08x go past the 32-bit address space", p.U64("DEPTH"), base)
	}
	return nil
}

// RegFile is the MIPS register file: register 0 is hardwired to 0. Its
// registers have no names until the design gives them ($zero to $ra).
var RegFile = &builtin.Spec{
	Name:    "RegFile",
	Doc:     "two combinational read ports, one write port at the edge; register 0 is hardwired to 0",
	Example: "RegFile<32, 32> rf(clk <- clk, ra1 <- rs, ra2 <- rt, wa <- wa, wd <- wb, we <- regWrite, rd1 -> rd1, rd2 -> rd2);",
	Params:  []builtin.Param{builtin.P("N", 32).Range(1, 64), builtin.P("NREGS", 32).Range(2, 1024)},
	Pins: []builtin.Pin{
		builtin.Clock("clk"), builtin.In("ra1", "clog2(NREGS)"), builtin.In("ra2", "clog2(NREGS)"),
		builtin.InEdge("wa", "clog2(NREGS)"), builtin.InEdge("wd", "N"), builtin.InEdge("we", "1"),
		builtin.Out("rd1", "N"), builtin.Out("rd2", "N"),
	},
	New: func(p builtin.Params, env builtin.Env) (builtin.Component, error) {
		return core.NewRegFile(p.Int("N"), p.Int("NREGS"), core.RegFileOptions{ZeroR0: true}, env)
	},
}

// ALU is the ALU engine with the course's operation codes (see aluOps).
var ALU = &builtin.Spec{
	Name:    "ALU",
	Doc:     "y = a op b with the course's 4-bit op codes; shifts act on b; zero is 1 when y is 0",
	Example: "ALU<32> alu(a <- rd1, b <- aluB, shamt <- shamt, op <- aluCtl, y -> aluY, zero -> zero);",
	Params:  []builtin.Param{builtin.P("N", 32).Range(2, 64)},
	Pins: []builtin.Pin{
		builtin.In("a", "N"), builtin.In("b", "N"), builtin.In("shamt", "clog2(N)"), builtin.In("op", "4"),
		builtin.Out("y", "N"), builtin.Out("zero", "1"),
	},
	New: func(p builtin.Params, _ builtin.Env) (builtin.Component, error) {
		return core.NewALU(p.Int("N"), aluOps), nil
	},
}

// aluOps is the op table of the language spec. The codes AND, OR, ADD, SUB,
// SLT and NOR are the textbook ALU-control encoding. Every other code gives 0.
var aluOps = map[uint64]core.ALUOp{
	0b0000: func(a, b, _ uint64, _ int) uint64 { return a & b },
	0b0001: func(a, b, _ uint64, _ int) uint64 { return a | b },
	0b0010: func(a, b, _ uint64, _ int) uint64 { return a + b },
	0b0011: func(a, b, _ uint64, _ int) uint64 { return a ^ b },
	0b0100: func(_, b, sh uint64, _ int) uint64 { return b << sh },
	0b0101: func(_, b, sh uint64, _ int) uint64 { return b >> sh },
	0b0110: func(a, b, _ uint64, _ int) uint64 { return a - b },
	0b0111: func(a, b, _ uint64, n int) uint64 { return b2u(core.Signed(a, n) < core.Signed(b, n)) },
	0b1000: func(a, b, _ uint64, _ int) uint64 { return b2u(a < b) },
	0b1001: func(_, b, sh uint64, n int) uint64 { return uint64(core.Signed(b, n) >> sh) },
	0b1100: func(a, b, _ uint64, _ int) uint64 { return ^(a | b) },
}

func b2u(b bool) uint64 {
	if b {
		return 1
	}
	return 0
}
