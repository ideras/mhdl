// Package core is the library of generic built-in chips: gates, selection,
// arithmetic, registers and memories. It knows nothing about any instruction
// set. It also holds the register-file and ALU engines, which ISA libraries
// such as mips configure and register.
package core

import (
	"fmt"
	"math/bits"

	"github.com/ideras/mhdl/builtin"
	"github.com/ideras/mhdl/builtin/state"
	"github.com/ideras/mhdl/diag"
)

// Library holds every chip of the core library.
var Library = builtin.NewLibrary("core",
	Nand, Not, And, Or, Xor, Nor,
	AndReduce, OrReduce, Eq, Lt, Mux, Mux4, Decoder,
	Add, SignExt, ZeroExt, ShiftL,
	DFF, Reg, ROM, RAM,
)

// stateless returns a New function for a chip with no state.
func stateless(f builtin.Func) func(builtin.Params, builtin.Env) (builtin.Component, error) {
	return func(builtin.Params, builtin.Env) (builtin.Component, error) { return f, nil }
}

var width = builtin.P("N", 1).Range(1, 64)

func bitwise(name, doc, example string, f func(a, b uint64) uint64) *builtin.Spec {
	return &builtin.Spec{
		Name:    name,
		Doc:     doc,
		Example: example,
		Params:  []builtin.Param{width},
		Pins:    []builtin.Pin{builtin.In("a", "N"), builtin.In("b", "N"), builtin.Out("y", "N")},
		New:     stateless(func(in, out []uint64) { out[0] = f(in[0], in[1]) }),
	}
}

// Gates. The simulator masks every output to its width, so ^ needs no mask.
var (
	Nand = bitwise("Nand", "bitwise y = ~(a & b)", "Nand n(a <- a, b <- b, y -> y);", func(a, b uint64) uint64 { return ^(a & b) })
	And  = bitwise("And", "bitwise y = a & b", "And takeBr(a <- branch, b <- zero, y -> take);", func(a, b uint64) uint64 { return a & b })
	Or   = bitwise("Or", "bitwise y = a | b", "Or o(a <- c1, b <- c2, y -> cout);", func(a, b uint64) uint64 { return a | b })
	Xor  = bitwise("Xor", "bitwise y = a ^ b", "Xor x(a <- a, b <- b, y -> sum);", func(a, b uint64) uint64 { return a ^ b })
	Nor  = bitwise("Nor", "bitwise y = ~(a | b)", "Nor<4> bNor(a <- a, b <- b, y -> norB);", func(a, b uint64) uint64 { return ^(a | b) })

	Not = &builtin.Spec{
		Name:    "Not",
		Doc:     "bitwise y = ~x",
		Example: "Not stop(x <- done, y -> en);",
		Params:  []builtin.Param{width},
		Pins:    []builtin.Pin{builtin.In("x", "N"), builtin.Out("y", "N")},
		New:     stateless(func(in, out []uint64) { out[0] = ^in[0] }),
	}
)

// Reductions, comparison and selection.
var (
	AndReduce = &builtin.Spec{
		Name:    "AndReduce",
		Doc:     "y = 1 when every bit of x is 1",
		Example: "AndReduce<16> allOnes(x <- x, y -> allBits);",
		Params:  []builtin.Param{builtin.Req("N").Range(1, 64)},
		Pins:    []builtin.Pin{builtin.In("x", "N"), builtin.Out("y", "1")},
		New: func(p builtin.Params, _ builtin.Env) (builtin.Component, error) {
			all := builtin.Mask(p.Int("N"))
			return builtin.Func(func(in, out []uint64) { out[0] = b2u(in[0] == all) }), nil
		},
	}

	OrReduce = &builtin.Spec{
		Name:    "OrReduce",
		Doc:     "y = 1 when any bit of x is 1",
		Example: "OrReduce<16> anyOne(x <- x, y -> anyBit);",
		Params:  []builtin.Param{builtin.Req("N").Range(1, 64)},
		Pins:    []builtin.Pin{builtin.In("x", "N"), builtin.Out("y", "1")},
		New:     stateless(func(in, out []uint64) { out[0] = b2u(in[0] != 0) }),
	}

	Eq = &builtin.Spec{
		Name:    "Eq",
		Doc:     "y = 1 when a == b",
		Example: "Eq<8> atLimit(a <- count, b <- limit, y -> done);",
		Params:  []builtin.Param{builtin.Req("N").Range(1, 64)},
		Pins:    []builtin.Pin{builtin.In("a", "N"), builtin.In("b", "N"), builtin.Out("y", "1")},
		New:     stateless(func(in, out []uint64) { out[0] = b2u(in[0] == in[1]) }),
	}

	// Lt compares unsigned numbers, or two's complement numbers when SIGNED
	// is 1: the ALU's slt. The operator < on signals becomes an Lt.
	Lt = &builtin.Spec{
		Name:    "Lt",
		Doc:     "y = 1 when a < b; SIGNED = 1 compares signed numbers",
		Example: "Lt<32, 1> slt(a <- a, b <- b, y -> less);",
		Params:  []builtin.Param{builtin.Req("N").Range(1, 64), builtin.P("SIGNED", 0).Range(0, 1)},
		Pins:    []builtin.Pin{builtin.In("a", "N"), builtin.In("b", "N"), builtin.Out("y", "1")},
		New: func(p builtin.Params, _ builtin.Env) (builtin.Component, error) {
			if p.Int("SIGNED") == 0 {
				return builtin.Func(func(in, out []uint64) { out[0] = b2u(in[0] < in[1]) }), nil
			}
			shift := 64 - p.Int("N") // moves the sign bit to bit 63
			return builtin.Func(func(in, out []uint64) {
				out[0] = b2u(int64(in[0]<<shift) < int64(in[1]<<shift))
			}), nil
		},
	}

	Mux = &builtin.Spec{
		Name:    "Mux",
		Doc:     "y = sel ? b : a",
		Example: "Mux<32> srcB(a <- rd2, b <- imm32, sel <- aluSrc, y -> aluB);",
		Params:  []builtin.Param{width},
		Pins: []builtin.Pin{
			builtin.In("a", "N"), builtin.In("b", "N"), builtin.In("sel", "1"),
			builtin.Out("y", "N"),
		},
		New: stateless(func(in, out []uint64) {
			out[0] = in[0]
			if in[2] != 0 {
				out[0] = in[1]
			}
		}),
	}

	Mux4 = &builtin.Spec{
		Name:    "Mux4",
		Doc:     "y = a, b, c or d for sel = 0, 1, 2 or 3",
		Example: "Mux4<4> pick(a <- 4'b0010, b <- 4'b0110, c <- byFunct, d <- 4'b0000, sel <- aluOp, y -> aluCtl);",
		Params:  []builtin.Param{width},
		Pins: []builtin.Pin{
			builtin.In("a", "N"), builtin.In("b", "N"), builtin.In("c", "N"), builtin.In("d", "N"),
			builtin.In("sel", "2"), builtin.Out("y", "N"),
		},
		New: stateless(func(in, out []uint64) { out[0] = in[in[4]] }),
	}

	Decoder = &builtin.Spec{
		Name:    "Decoder",
		Doc:     "one-hot: bit x of y is 1",
		Example: "Decoder<3> dec(x <- wa, y -> sel);",
		Params:  []builtin.Param{builtin.Req("K").Range(1, 6)},
		Pins:    []builtin.Pin{builtin.In("x", "K"), builtin.Out("y", "1 << K")},
		New:     stateless(func(in, out []uint64) { out[0] = 1 << in[0] }),
	}
)

// Arithmetic and width changes.
var (
	Add = &builtin.Spec{
		Name:    "Add",
		Doc:     "sum = a + b + cin, with the carry out",
		Example: "Add<32> pcInc(a <- pc, b <- 32'd4, cin <- false, sum -> pc4, cout -> _);",
		Params:  []builtin.Param{builtin.P("N", 32).Range(1, 64)},
		Pins: []builtin.Pin{
			builtin.In("a", "N"), builtin.In("b", "N"), builtin.In("cin", "1"),
			builtin.Out("sum", "N"), builtin.Out("cout", "1"),
		},
		New: func(p builtin.Params, _ builtin.Env) (builtin.Component, error) {
			n := p.Int("N")
			return builtin.Func(func(in, out []uint64) {
				s, carry := bits.Add64(in[0], in[1], in[2])
				out[0] = s
				if n < 64 {
					carry = s >> n & 1
				}
				out[1] = carry
			}), nil
		},
	}

	SignExt = &builtin.Spec{
		Name:     "SignExt",
		Doc:      "y = x widened by copying its top bit",
		Example:  "SignExt<16, 32> sx(x <- inst[15..0], y -> imm32);",
		Params:   []builtin.Param{builtin.Req("IN").Range(1, 64), builtin.Req("OUT").Range(1, 64)},
		Pins:     []builtin.Pin{builtin.In("x", "IN"), builtin.Out("y", "OUT")},
		Validate: notNarrower,
		New: func(p builtin.Params, _ builtin.Env) (builtin.Component, error) {
			n := p.Int("IN")
			sign, high := uint64(1)<<(n-1), ^builtin.Mask(n)
			return builtin.Func(func(in, out []uint64) {
				out[0] = in[0]
				if in[0]&sign != 0 {
					out[0] |= high
				}
			}), nil
		},
	}

	ZeroExt = &builtin.Spec{
		Name:     "ZeroExt",
		Doc:      "y = x widened with zeros",
		Example:  "ZeroExt<16, 32> zx(x <- inst[15..0], y -> zimm32);",
		Params:   []builtin.Param{builtin.Req("IN").Range(1, 64), builtin.Req("OUT").Range(1, 64)},
		Pins:     []builtin.Pin{builtin.In("x", "IN"), builtin.Out("y", "OUT")},
		Validate: notNarrower,
		New:      stateless(func(in, out []uint64) { out[0] = in[0] }),
	}

	ShiftL = &builtin.Spec{
		Name:    "ShiftL",
		Doc:     "y = x shifted left by the constant K, with zeros shifted in",
		Example: "ShiftL<32, 2> brShift(x <- imm32, y -> brOff);",
		Params:  []builtin.Param{builtin.P("N", 32).Range(1, 64), builtin.Req("K").Range(0, 63)},
		Pins:    []builtin.Pin{builtin.In("x", "N"), builtin.Out("y", "N")},
		Validate: func(p builtin.Params) error {
			if p.U64("K") >= p.U64("N") {
				return fmt.Errorf("'K' (%d) must be less than 'N' (%d)", p.U64("K"), p.U64("N"))
			}
			return nil
		},
		New: func(p builtin.Params, _ builtin.Env) (builtin.Component, error) {
			k := p.U64("K")
			return builtin.Func(func(in, out []uint64) { out[0] = in[0] << k }), nil
		},
	}
)

func notNarrower(p builtin.Params) error {
	if p.U64("IN") > p.U64("OUT") {
		return fmt.Errorf("'IN' (%d) must not be larger than 'OUT' (%d)", p.U64("IN"), p.U64("OUT"))
	}
	return nil
}

// Registers. Both are one-cell memories, so the tool can set and check them.
var (
	DFF = &builtin.Spec{
		Name:    "DFF",
		Doc:     "q shows the value d had at the last clock edge; starts at 0",
		Example: "DFF ff(clk <- clk, d <- x, q -> q);",
		Params:  []builtin.Param{width},
		Pins:    []builtin.Pin{builtin.Clock("clk"), builtin.InEdge("d", "N"), builtin.Out("q", "N")},
		New: func(p builtin.Params, env builtin.Env) (builtin.Component, error) {
			return newReg(p.Int("N"), 0, false, env)
		},
	}

	Reg = &builtin.Spec{
		Name:    "Reg",
		Doc:     "loads d at the edge when we is 1; starts at INIT",
		Example: "Reg<32, 0x00400000> pcReg(clk <- clk, d <- pcNext, we <- true, q -> pc);",
		Params:  []builtin.Param{builtin.P("N", 32).Range(1, 64), builtin.P("INIT", 0)},
		Pins:    []builtin.Pin{builtin.Clock("clk"), builtin.InEdge("d", "N"), builtin.InEdge("we", "1"), builtin.Out("q", "N")},
		Validate: func(p builtin.Params) error {
			if !builtin.Fits(p.U64("INIT"), p.Int("N")) {
				return fmt.Errorf("'INIT' (0x%x) does not fit in %s", p.U64("INIT"), diag.Count(p.Int("N"), "bit"))
			}
			return nil
		},
		New: func(p builtin.Params, env builtin.Env) (builtin.Component, error) {
			return newReg(p.Int("N"), p.U64("INIT"), true, env)
		},
	}
)

// reg is DFF and Reg. Its inputs are d and, for Reg, we; its output is q.
type reg struct {
	*state.Array
	hasWE bool
}

func newReg(n int, init uint64, hasWE bool, env builtin.Env) (builtin.Component, error) {
	a, err := state.New(builtin.Layout{Width: n, Depth: 1, Stride: 1}, env, init)
	if err != nil {
		return nil, err
	}
	return &reg{Array: a, hasWE: hasWE}, nil
}

func (r *reg) Eval(_, out []uint64) { out[0] = r.Read(0) }

func (r *reg) Tick(in []uint64) bool {
	if r.hasWE && in[1] == 0 {
		return false
	}
	return r.Write(0, in[0])
}

func b2u(b bool) uint64 {
	if b {
		return 1
	}
	return 0
}
