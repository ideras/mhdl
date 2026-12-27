package sim

import (
	"strings"
	"testing"

	"github.com/ideras/mhdl/ast"
	"github.com/ideras/mhdl/builtin"
	"github.com/ideras/mhdl/diag"
	"github.com/ideras/mhdl/elab"
	"github.com/ideras/mhdl/lib/core"
	"github.com/ideras/mhdl/lib/mips"
	"github.com/ideras/mhdl/parser"
	"github.com/ideras/mhdl/source"
)

// buildDiags builds a design and returns the diagnostics of Build.
func buildDiags(t *testing.T, src, top string) diag.List {
	t.Helper()
	f, diags := parser.ParseFile(source.NewFile("t.hdl", []byte(src)))
	if len(diags) > 0 {
		t.Fatal(diags)
	}
	d := elab.New([]*ast.File{f}, elab.Options{Libraries: []*builtin.Library{core.Library, mips.Library}})
	nl, err := d.Netlist(top)
	if err != nil || nl == nil {
		t.Fatalf("%v %v", err, d.Diagnostics())
	}
	s, bd := Build(nl, Options{})
	if (s == nil) != (len(bd) > 0) {
		t.Fatalf("Build gave a simulation and diagnostics: %v", bd)
	}
	return bd
}

const tableChip = `chip In { in a[4]; out y[8]; impl {
	ROM<AW = 4, DW = 8, DEPTH = 16> table(addr <- a, rd -> y);
	names table { "zero", "one", 15: "last" }
	init table { 0x10, 0x11, "last": 0xFF, 4: 0x44 }
} }
`

// names, then init, from the inside out: the enclosing chip's init wins,
// cell by cell, and names given inside reach the cells' paths.
func TestMemApplied(t *testing.T) {
	src := tableChip + `chip A { in a[4]; out y[8], z[8]; impl {
		In u(a <- a, y -> y);
		In v(a <- a, y -> z);
		init u.table { "one": 0x99 }
	} }`
	s := build(t, src, "A")
	m, _ := s.Memory("top.u.table")
	want := map[int]uint64{0: 0x10, 1: 0x99, 2: 0, 4: 0x44, 15: 0xFF}
	for i, v := range want {
		if got := m.Peek(i); got != v {
			t.Errorf("u.table[%d] = %#x, want %#x", i, got, v)
		}
	}
	if m, _ := s.Memory("top.v.table"); m.Peek(1) != 0x11 {
		t.Errorf("v.table[1] = %#x: the init of u.table reached v", m.Peek(1))
	}
	if w, err := s.Cell("top.u.table.w[last]"); err != nil || w.Cell != 15 {
		t.Errorf("top.u.table.w[last]: %d %v", w.Cell, err)
	}
	set(t, s, "a", 1)
	s.Settle()
	if got := get(t, s, "y"); got != 0x99 {
		t.Errorf("y = %#x, want the ROM's cell 1", got)
	}
	// A memory with an address that is not its cell number: positions are
	// addresses, as in a .hex file.
	s = build(t, `chip B { in a[8]; out y[8]; impl {
		ROM<AW = 8, DW = 8, DEPTH = 4, BASE = 0x40, STRIDE = 4> t(addr <- a, rd -> y);
		init t { 1, 0x48: 3, 4 }
		names t { 0x44: "b" }
	} }`, "B")
	m, _ = s.Memory("top.t")
	if m.Peek(0) != 1 || m.Peek(1) != 0 || m.Peek(2) != 3 || m.Peek(3) != 4 || m.Layout().Names[1] != "b" {
		t.Errorf("cells %d %d %d %d, names %q", m.Peek(0), m.Peek(1), m.Peek(2), m.Peek(3), m.Layout().Names)
	}
}

// What only the built memory knows is checked by Build: E053 for init and
// E054 for names, with E020 and E022 for a value that does not fit a cell.
func TestMemBuildErrors(t *testing.T) {
	rom := "ROM<AW = 4, DW = 8, DEPTH = 16> table(addr <- a, rd -> y);"
	head := "chip A { in clock clk; in a[4]; out y[8]; impl { "
	addressed := "chip A { in a[12]; out y[8]; impl { ROM<AW = 12, DW = 8, DEPTH = 16, BASE = 0x100, STRIDE = 4> t(addr <- a, rd -> y); "
	tests := []struct{ name, src, code, msg, help string }{
		{"not a memory", head + "Not<8> n(x <- '0, y -> y); init n { 1 } } }",
			"E053", "Not is not a memory, so 'n' takes no init", "such as a ROM"},
		{"names on one cell", head + "Reg<8> pc(clk <- clk, d <- '0, we <- true, q -> y); names pc { \"a\" } } }",
			"E054", "Reg has one cell, so 'pc' takes no names", "the path of a one-cell memory"},
		{"outside", head + rom + " init table { 16: 1 } } }",
			"E053", "table has no cell 16: its cells are 0 to 15", ""},
		{"past the end", head + rom + " init table { 15: 1, 2 } } }",
			"E053", "2 would go to cell 16, past the end of table (0 to 15)", "table has 16 cells"},
		{"outside the addresses", addressed + "init t { 0x200: 1 } } }",
			"E053", "t has no cell at 0x00000200: its cells are at 0x00000100 to 0x0000013c", ""},
		{"between cells", addressed + "names t { 0x102: \"a\" } } }",
			"E054", "0x00000102 is not the address of a cell of t: its cells are 4 apart, from 0x00000100", ""},
		{"given twice", head + rom + " init table { 1, 0: 2 } } }",
			"E053", "cell 0 of table is given twice, also by '1'", "one value"},
		{"a sized value of the wrong width", head + rom + " init table { 4'd1 } } }",
			"E020", "'4'd1' has 4 bits, but the cells of table have 8", "write it with 8 bits, or as a number, 1"},
		{"too wide", head + rom + " init table { 0x100 } } }",
			"E022", "0x100 does not fit in the 8 bits of a cell of table", "8 bits hold 0 to 255"},
		{"no names", head + rom + ` init table { "one": 1 } } }`,
			"E053", "'one' is not a cell name of table: its cells have no names", "with a 'names' statement"},
		{"an unknown name", head + rom + ` names table { "zero", "one" } init table { "on": 1 } } }`,
			"E053", "'on' is not a cell name of table", "did you mean 'one'?"},
		{"a name for two cells", head + rom + ` names table { "a", 8: "b", "a" } } }`,
			"E054", "'a' names cells 0 and 9", "a name of its own"},
		{"a name for two addressed cells", addressed + `names t { "a", "a" } } }`,
			"E054", "'a' names the cells at 0x00000100 and 0x00000104", ""},
		{"a cell named twice", head + rom + ` names table { "a", 0: "b" } } }`,
			"E054", "cell 0 of table is named twice, 'a' and 'b'", ""},
		{"names past the end", head + rom + ` names table { 15: "a", "b" } } }`,
			"E054", "'b' would go to cell 16, past the end of table (0 to 15)", ""},
		{"named in two chips", tableChip + "chip A { in a[4]; out y[8]; impl { In u(a <- a, y -> y); names u.table { \"z\" } } }",
			"E054", "the cells of u.table are named twice, in In and in A", "keep one of the two"},
		{"a hardwired register", "chip A { in clock clk; out y[32]; impl { RegFile<32, 32> rf(clk <- clk, ra1 <- '0, ra2 <- '0, " +
			"wa <- '0, wd <- '0, we <- false, rd1 -> y, rd2 -> _); init rf { 5, 6 } } }",
			"E053", "register 0 of rf is hardwired to 0, so it takes no init", "RegFile ignores writes to it"},
	}
	for _, tt := range tests {
		diags := buildDiags(t, tt.src, "A")
		found := false
		for _, d := range diags {
			if d.Code == tt.code && d.Message == tt.msg && strings.Contains(d.Help, tt.help) {
				found = true
			}
		}
		if !found {
			t.Errorf("%s: no %s %q (help %q) in:\n%s", tt.name, tt.code, tt.msg, tt.help, render(diags))
		}
	}
	// One mistake, one message: a chip used twice reports its bad init once,
	// and an init by name after a failed names statement says nothing more.
	src := "chip In { in a[4]; out y[8]; impl { " + rom + " init table { 16: 1 } } }\n" +
		"chip A { in a[4]; out y[8], z[8]; impl { In u(a <- a, y -> y); In v(a <- a, y -> z); } }"
	if diags := buildDiags(t, src, "A"); len(diags) != 1 {
		t.Errorf("a chip used twice:\n%s", render(diags))
	}
	src = head + rom + ` names table { "a", "a" } init table { "a": 1 } } }`
	if diags := buildDiags(t, src, "A"); len(diags) != 1 || diags[0].Code != "E054" {
		t.Errorf("after a failed names:\n%s", render(diags))
	}
}

func render(l diag.List) string {
	var b strings.Builder
	for _, d := range l {
		diag.Write(&b, d)
	}
	return b.String()
}

// A register array takes init and names like any memory, in its chip or
// from a chip above it through a path.
func TestMemArrays(t *testing.T) {
	src := `chip Regs { in clock clk; in ra[2], wa[2], wd[8], we; out rd[8]; reg r[4][8]; impl {
		on rising clk { r[wa] <- select we { 1: wd, 0: r[wa] }; }
		names r { "zero", "a", "b", "sp" }
		init r { "sp": 0xF0 }
		rd <- r[ra];
	} }
	chip A { in clock clk; in ra[2]; out y[8]; impl {
		Regs u(clk <- clk, ra <- ra, wa <- '0, wd <- '0, we <- false, rd -> y);
		init u.r { "a": 7, "sp": 0xEE }
	} }`
	s := build(t, src, "A")
	w, err := s.Cell("top.u.r[sp]")
	if err != nil || w.Cell != 3 || w.Mem.Peek(3) != 0xEE || w.Mem.Peek(1) != 7 {
		t.Fatalf("top.u.r[sp]: %d %v", w.Cell, err)
	}
	set(t, s, "ra", 1)
	s.Settle()
	if got := get(t, s, "y"); got != 7 {
		t.Errorf("y = %d, want the cell a", got)
	}
}
