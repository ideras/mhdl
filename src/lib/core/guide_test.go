package core_test

// The two chips of docs/guides/adding-a-chip.md, as the guide writes them,
// so that the guide's code compiles and keeps the contracts. If a change to
// the API breaks this file, update the guide too.

import (
	"math/bits"
	"strings"
	"testing"

	"github.com/ideras/mhdl/ast"
	"github.com/ideras/mhdl/builtin"
	"github.com/ideras/mhdl/builtin/state"
	"github.com/ideras/mhdl/builtin/testkit"
	"github.com/ideras/mhdl/elab"
	"github.com/ideras/mhdl/lib/core"
	"github.com/ideras/mhdl/parser"
	"github.com/ideras/mhdl/sim"
	"github.com/ideras/mhdl/source"
)

// PopCount counts the 1 bits of x.
var PopCount = &builtin.Spec{
	Name:    "PopCount",
	Doc:     "y = the number of 1 bits in x",
	Example: "PopCount<8> pc(x <- total, y -> ones);",
	Params:  []builtin.Param{builtin.Req("N").Range(1, 64)},
	Pins: []builtin.Pin{
		builtin.In("x", "N"),
		builtin.Out("y", "clog2(N + 1)"), // enough bits for N
	},
	New: func(builtin.Params, builtin.Env) (builtin.Component, error) {
		return builtin.Func(func(in, out []uint64) {
			out[0] = uint64(bits.OnesCount64(in[0]))
		}), nil
	},
}

// Accumulator adds d to its total at each clock edge where en is 1; clr
// sets the total to 0, whatever en is.
var Accumulator = &builtin.Spec{
	Name:    "Accumulator",
	Doc:     "q = the sum of d at the edges where en is 1; clr sets it to 0",
	Example: "Accumulator<8> acc(clk <- clk, d <- d, en <- en, clr <- clr, q -> total);",
	Params:  []builtin.Param{builtin.P("N", 8).Range(1, 64)},
	Pins: []builtin.Pin{
		builtin.Clock("clk"),
		builtin.InEdge("d", "N"), builtin.InEdge("en", "1"), builtin.InEdge("clr", "1"),
		builtin.Out("q", "N"),
	},
	New: func(p builtin.Params, env builtin.Env) (builtin.Component, error) {
		a, err := state.New(builtin.Layout{Width: p.Int("N"), Depth: 1}, env, 0)
		if err != nil {
			return nil, err
		}
		return &accumulator{a}, nil
	},
}

type accumulator struct{ *state.Array }

// Eval shows the total. It reads no input: d, en and clr are sampled at the
// edge.
func (a *accumulator) Eval(_, out []uint64) { out[0] = a.Read(0) }

// Tick takes the inputs without the clock: d, en, clr.
func (a *accumulator) Tick(in []uint64) bool {
	d, en, clr := in[0], in[1], in[2]
	switch {
	case clr == 1:
		return a.Write(0, 0)
	case en == 1:
		return a.Write(0, a.Read(0)+d) // Write keeps the low N bits
	}
	return false
}

// Library is the guide's library.
var Library = builtin.NewLibrary("guide", PopCount, Accumulator)

func TestGuideContracts(t *testing.T) { testkit.Check(t, Library) }

// The guide's chips in a design, through the elaborator and the simulator.
func TestGuideChips(t *testing.T) {
	src := `chip Sum {
    in clock clk;
    in       d[8], en, clr;
    out      total[8], ones[4];
    impl {
        Accumulator<8> acc(clk <- clk, d <- d, en <- en, clr <- clr, q -> total);
        PopCount<8>    pc(x <- total, y -> ones);
    }
}`
	f, diags := parser.ParseFile(source.NewFile("sum.hdl", []byte(src)))
	if len(diags) > 0 {
		t.Fatal(diags)
	}
	d := elab.New([]*ast.File{f}, elab.Options{Libraries: []*builtin.Library{core.Library, Library}})
	nl, err := d.Netlist("Sum")
	if err != nil || nl == nil {
		t.Fatalf("%v %v", err, d.Diagnostics())
	}
	s, bd := sim.Build(nl, sim.Options{})
	if len(bd) > 0 {
		t.Fatal(bd)
	}
	set := func(name string, v uint64) {
		op, _ := nl.Lookup(name)
		s.Set(op, v)
	}
	get := func(name string) uint64 {
		op, _ := nl.Lookup(name)
		return s.Get(op)
	}
	var steps []string
	for _, x := range []struct{ d, en, clr uint64 }{{5, 1, 0}, {7, 1, 0}, {9, 0, 0}, {250, 1, 0}, {1, 1, 1}} {
		set("d", x.d)
		set("en", x.en)
		set("clr", x.clr)
		s.Settle()
		s.Edge()
		s.Settle()
		steps = append(steps, sim.Format(get("total"), 8)+"/"+sim.Format(get("ones"), 4))
	}
	// 5, 12, 12, 262 mod 256 = 6, then cleared; their 1 bits: 2, 2, 2, 2, 0.
	if got := strings.Join(steps, " "); got != "0x05/0x2 0x0c/0x2 0x0c/0x2 0x06/0x2 0x00/0x0" {
		t.Errorf("steps: %s", got)
	}
	// An accumulator is a one-cell memory: the tool can set it and dump it.
	if m, ok := s.Memory("top.acc"); !ok || m.Layout().Depth != 1 {
		t.Errorf("top.acc is not a memory")
	}
}
