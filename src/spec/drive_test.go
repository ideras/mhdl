package spec

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/ideras/mhdl/ast"
	"github.com/ideras/mhdl/builtin"
	"github.com/ideras/mhdl/elab"
	"github.com/ideras/mhdl/lib/core"
	"github.com/ideras/mhdl/parser"
	"github.com/ideras/mhdl/sim"
	"github.com/ideras/mhdl/source"
	"github.com/ideras/mhdl/stdlib"
	"github.com/ideras/mhdl/wave"
)

const counter = `chip Counter { in clock clk; in en; out count[4]; impl {
	Reg<4> r(clk <- clk, d <- next, we <- en, q -> count);
	Add<4> inc(a <- count, b <- 4'd1, cin <- false, sum -> next, cout -> _);
} }`

func simOf(t *testing.T, top string) *sim.Sim {
	t.Helper()
	f, _ := parser.ParseFile(source.NewFile("c.hdl", []byte(counter)))
	d := elab.New([]*ast.File{f}, elab.Options{Libraries: []*builtin.Library{core.Library}})
	nl, err := d.Netlist(top)
	if err != nil || nl == nil {
		t.Fatalf("%v %v", err, d.Diagnostics())
	}
	s, diags := sim.Build(nl, sim.Options{})
	if len(diags) > 0 {
		t.Fatal(diags)
	}
	return s
}

func runSpec(t *testing.T, json, top string) (*Result, error) {
	t.Helper()
	path := write(t, filepath.Join(t.TempDir(), "s.json"), json)
	f, err := Load(path, nil, stdlib.Dir{})
	if err != nil {
		return nil, err
	}
	return Run(f, simOf(t, top), Options{})
}

// A run test drives its inputs with waveforms, in times or cycles, and the
// report gives the time the run took.
func TestDrive(t *testing.T) {
	r, err := runSpec(t, `{ "kind": "run", "top": "Counter", "period": "500ps",
		"drive": { "en": { "0": 1, "2.5ns": 0 } }, "expect": { "signals": { "count": 5 } } }`, "Counter")
	if err != nil || !r.OK || r.Results[0].Message != "stopped after 6 cycles (3 ns)" {
		t.Fatalf("%v %+v", err, r)
	}
	// Without a period, a cycle is 10 ns.
	r, err = runSpec(t, `{ "kind": "run", "top": "Counter", "drive": { "en": { "0ns": 1, "20ns": 0 } },
		"expect": { "signals": { "count": 2 } } }`, "Counter")
	if err != nil || !r.OK || r.Results[0].Message != "stopped after 3 cycles (30 ns)" {
		t.Fatalf("%v %+v", err, r)
	}
	for _, tt := range []struct{ json, want string }{
		{`{ "kind": "run", "drive": { "en": { "15ns": 1 } } }`,
			"drive 'en': '15ns' is inside cycle 1, which runs from 10 ns to 20 ns: a change happens at the start of a cycle, so write 10ns or 20ns"},
		{`{ "kind": "run", "drive": { "en": { "2": 1, "1": 0 } } }`, "'1' (cycle 1) comes after '2' (cycle 2)"},
		{`{ "kind": "run", "drive": { "en": { "1": 1, "10ns": 0 } } }`, "'1' and '10ns' are both cycle 1"},
		{`{ "kind": "run", "maxCycles": 5, "drive": { "en": { "0": 1, "50ns": 0 } } }`,
			"drive 'en': '50ns' is cycle 5, but the run stops at its ceiling of 5 cycles (\"maxCycles\")"},
		{`{ "kind": "run", "drive": { "clk": { "0": 1 } } }`, "drive 'clk': 'clk' is the clock of Counter: the tool drives it, and \"period\" sets the length of a cycle"},
		{`{ "kind": "run", "drive": { "en": { "0": 0 }, "top.en": { "0": 1 } } }`, "drive 'top.en': 'en' is driven twice: give all its changes together"},
		{`{ "kind": "chip", "vectors": [ { "set": { "en": 0, "top.en": 1 } } ] }`, "vector 1: 'top.en' is given twice, also as 'en'"},
		{`{ "kind": "run", "drive": { "en": {} } }`, "drive 'en' has no changes"},
		{`{ "kind": "run", "drive": { "en": 1 } }`, "give an object of times and values"},
		{`{ "kind": "run", "expect": { "signals": { "clk": 1 } } }`, "\"final state\": 'clk' is the clock, which has no value during a cycle"},
		{`{ "kind": "chip", "vectors": [ { "set": { "clk": 1 } } ] }`, "vector 1: 'clk' is the clock of Counter: \"tick\" advances it"},
		{`{ "kind": "chip", "vectors": [ { "name": "start", "expect": { "nope": 1 } } ] }`, "vector \"start\": 'nope' is neither a signal nor a memory cell of Counter"},
	} {
		_, err := runSpec(t, tt.json, "Counter")
		if err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%s:\n got  %v\n want %s", tt.json, err, tt.want)
		}
	}
	// Errors found when the spec is read.
	for _, tt := range []struct{ json, want string }{
		{`{ "kind": "chip", "drive": { "en": { "0": 1 } } }`, "\"drive\" is for run tests; a chip test sets its inputs in the vectors"},
		{`{ "kind": "run", "period": "10" }`, "\"period\": '10' has no unit"},
		{`{ "kind": "run", "period": "1ps" }`, "too short"},
	} {
		path := write(t, filepath.Join(t.TempDir(), "s.json"), tt.json)
		if _, err := Load(path, nil, stdlib.Dir{}); err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%s: %v, want %q", tt.json, err, tt.want)
		}
	}
	f := &File{}
	if f.Period() != wave.DefaultPeriod {
		t.Errorf("default period %v", f.Period())
	}
}

// A vector sets and expects cells of memories, one by its path or many in
// an object, and so does a run test's expect.signals.
func TestCells(t *testing.T) {
	r, err := runSpec(t, `{ "kind": "chip", "vectors": [
		{ "set": { "r": 9 }, "expect": { "count": 9, "r": 9, "top.r": 9 } },
		{ "set": { "en": 1, "r": { "0": 14 } }, "expect": { "r": { "0": 14 }, "r.q": 14 }, "tick": 1 },
		{ "expect": { "count": 15, "r": 15 }, "tick": 1 },
		{ "expect": { "r": 1 } } ] }`, "Counter")
	if err != nil || r.Passed != 3 || r.Failed != 1 || r.Results[3].Actual["r"] != "0x0" {
		t.Errorf("cells in vectors: %+v %v", r, err)
	}
	r, err = runSpec(t, `{ "kind": "run", "drive": { "en": { "0": 1, "3": 0 } }, "expect": { "signals": { "r": 3 }, "state": { "r": 3 } } }`, "Counter")
	if err != nil || !r.OK {
		t.Errorf("a cell in signals: %+v %v", r, err)
	}
	for _, tt := range []struct{ json, want string }{
		{`{ "kind": "chip", "vectors": [ { "set": { "en": { "0": 1 } } } ] }`, "vector 1: 'en': 'en' is not a memory of Counter"},
		{`{ "kind": "chip", "vectors": [ { "set": { "r": 16 } } ] }`, "vector 1: 16 does not fit in 'r', a cell of 4 bits"},
		{`{ "kind": "chip", "vectors": [ { "set": { "r": { "$t0": 1 } } } ] }`, "vector 1: 'r': no cell is named '$t0'"},
		{`{ "kind": "chip", "vectors": [ { "set": { "r": { "0": 1 }, "top.r": 1 } } ] }`, "vector 1: 'top.r' is given twice"},
		{`{ "kind": "chip", "vectors": [ { "expect": { "inc.cout": 0 } } ] }`, "vector 1: 'inc.cout' is connected to _, so it has no value"},
		{`{ "kind": "chip", "init": { "en": 1 } }`, "init 'en': 'en' is not a memory of Counter"},
		{`{ "kind": "chip", "init": { "r": 1, "top.r": 2 } }`, "init 'top.r': 'top.r' is given twice"},
	} {
		if _, err := runSpec(t, tt.json, "Counter"); err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%s:\n got  %v\n want %s", tt.json, err, tt.want)
		}
	}
}
