package sim

import (
	"math/rand"
	"strings"
	"testing"

	"github.com/ideras/mhdl/ast"
	"github.com/ideras/mhdl/builtin"
	"github.com/ideras/mhdl/elab"
	"github.com/ideras/mhdl/lib/core"
	"github.com/ideras/mhdl/parser"
	"github.com/ideras/mhdl/source"
)

// Run-time indexes and register arrays give what a direct model gives: a
// bit of a bus, an element of a wire array, and a register array with two
// read ports and a write port whose enable is a hold arm. A read in the
// cycle of a write sees the old value.
func TestArrays(t *testing.T) {
	src := `chip A { in clock clk; in x[8], i[3], ra[2], rb[2], wa[2], wd[6], we, k[2]; out bit, el[6], d1[6], d2[6], s[6]; reg m[4][6]; impl {
		wire q[4][6];
		for j = 0 .. 3 { q[j] <- wd + ${j:6}; }
		bit <- x[i];
		el <- q[k];
		on rising clk { m[wa] <- select we { 1: wd, 0: m[wa] }; }
		d1 <- m[ra];
		d2 <- m[rb];
		s <- m[ra] + m[3];
	} }`
	s := build(t, src, "A")
	rng := rand.New(rand.NewSource(5))
	var mem [4]uint64
	for cycle := range 400 {
		in := map[string]uint64{"x": rng.Uint64() & 255, "i": rng.Uint64() & 7, "ra": rng.Uint64() & 3, "rb": rng.Uint64() & 3,
			"wa": rng.Uint64() & 3, "wd": rng.Uint64() & 63, "we": rng.Uint64() & 1, "k": rng.Uint64() & 3}
		for name, v := range in {
			set(t, s, name, v)
		}
		s.Settle()
		want := map[string]uint64{
			"bit": in["x"] >> in["i"] & 1, "el": (in["wd"] + in["k"]) & 63,
			"d1": mem[in["ra"]], "d2": mem[in["rb"]], "s": (mem[in["ra"]] + mem[3]) & 63,
		}
		for name, v := range want {
			if got := get(t, s, name); got != v {
				t.Fatalf("cycle %d: %s = %d, want %d (inputs %v)", cycle, name, got, v, in)
			}
		}
		if in["we"] == 1 {
			mem[in["wa"]] = in["wd"]
		}
		s.Edge()
	}
	// The array is one memory, top.m, whose cells its own path names.
	m, err := s.FindMemory("top.m")
	if err != nil || m.Layout().Depth != 4 || m.Peek(2) != mem[2] {
		t.Fatalf("top.m: %v", err)
	}
	if w, err := s.Cell("top.m[2]"); err != nil || w.Cell != 2 || w.MemAt != "top.m" {
		t.Errorf("top.m[2]: %+v %v", w, err)
	}
	if _, err := s.Cell("top.m"); err == nil || !strings.Contains(err.Error(), "as in top.m[0]") {
		t.Errorf("top.m as a cell: %v", err)
	}
	// Watching a wire array is watching its elements; a pattern of cells
	// matches the cells of the array.
	ws, err := s.Resolve("top.q")
	if err != nil || names(ws) != "q[0] q[1] q[2] q[3]" {
		t.Errorf("top.q: %s %v", names(ws), err)
	}
	ws, err = s.Resolve("top.m[*]")
	if err != nil || names(ws) != "m[0] m[1] m[2] m[3]" {
		t.Errorf("top.m[*]: %s %v", names(ws), err)
	}
}

// A run-time index past the last element reads 0, and under --strict it
// stops the run; so does a read past the last cell of a register array.
func TestIndexOutside(t *testing.T) {
	tests := []struct{ src, fault string }{
		{`chip A { in i[3]; out y[4]; impl { wire q[5][4]; for j = 0 .. 4 { q[j] <- ${j:4} + 'd1; } y <- q[i]; } }`,
			"cycle 0: q[i]: the index is 6, but q has 5 elements"},
		{`chip A { in i[3]; out y[4]; reg rom[5][4]; impl { init rom { 1, 2, 3, 4, 5 } y <- rom[i]; } }`,
			"cycle 0: read of cell 6 is outside top.rom (cells 0 to 4)"},
	}
	for _, tt := range tests {
		f, _ := parser.ParseFile(source.NewFile("t.hdl", []byte(tt.src)))
		d := elab.New([]*ast.File{f}, elab.Options{Libraries: []*builtin.Library{core.Library}})
		nl, err := d.Netlist("A")
		if err != nil || nl == nil {
			t.Fatalf("%v %v", err, d.Diagnostics())
		}
		for _, strict := range []bool{false, true} {
			s, diags := Build(nl, Options{Strict: strict})
			if len(diags) > 0 {
				t.Fatal(diags)
			}
			set(t, s, "i", 4)
			s.Settle()
			if get(t, s, "y") != 5 || s.Fault() != nil {
				t.Errorf("index 4 = %d, fault %v", get(t, s, "y"), s.Fault())
			}
			set(t, s, "i", 6)
			s.Settle()
			if get(t, s, "y") != 0 {
				t.Errorf("index 6 = %d, want 0", get(t, s, "y"))
			}
			f := s.Fault()
			switch {
			case !strict && f != nil:
				t.Errorf("fault without --strict: %v", f)
			case strict && (f == nil || f.Error() != tt.fault):
				t.Errorf("fault under --strict: %v, want %q", f, tt.fault)
			}
		}
	}
}
