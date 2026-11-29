package elab

import (
	"strings"
	"testing"
)

// What the elaborator checks of init and names: the target, reached through
// the instances of user chips, and the form of each name.
func TestMemErrors(t *testing.T) {
	rom := "ROM<AW = 4, DW = 8, DEPTH = 16> table(addr <- a, rd -> y);"
	inner := "chip In { in a[4]; out y[8]; impl { " + rom + " } }\n"
	head := "chip A { in clock clk; in a[4]; out y[8]; reg r[8]; impl { on rising clk { r <- y; } "
	tests := []struct{ name, src, code, msg, help string }{
		{"a register", head + rom + " init r { 1 } } }",
			"E053", "a reg starts at 0, so 'r' takes no init", "Reg<N, INIT>"},
		{"names on a register", head + rom + " names r { \"a\" } } }",
			"E054", "'r' is a register, one cell, so it takes no names", "names its one cell"},
		{"a signal", head + rom + " init a { 1 } } }",
			"E053", "'a' is a signal of A, not a memory", "such as a ROM or a RegFile"},
		{"an unknown label", head + rom + " init tabel { 1 } } }",
			"E053", "no instance named 'tabel' in A; did you mean 'table'?", ""},
		{"a user chip", inner + head + "In u(a <- a, y -> y); init u { 1 } } }",
			"E053", "'u' is an instance of In, not a memory", "'init u.' and the memory's label"},
		{"through a built-in", head + rom + " names table.w { \"a\" } } }",
			"E054", "'table' is a ROM, a built-in chip, so it has no instances inside", "write 'names table'"},
		{"unknown inside", inner + head + "In u(a <- a, y -> y); init u.tbl { 1 } } }",
			"E053", "no instance named 'tbl' in u, a In; did you mean 'table'?", ""},
		{"a register inside", "chip In { in clock clk; in a[4]; out y[8]; reg r[8]; impl { on rising clk { r <- 'd0; } y <- r; } }\n" +
			"chip A { in clock clk; in a[4]; out y[8]; impl { In u(clk <- clk, a <- a, y -> y); init u.r { 1 } } }",
			"E053", "a reg starts at 0, so 'u.r' takes no init", ""},
		{"init twice", head + rom + " init table { 1 } init table { 2 } } }",
			"E053", "'init table' is written twice, here and at line 1", "one 'init' statement"},
		{"names twice in a loop", head + rom + " for i = 0 .. 1 { names table { \"a\" } } } }",
			"E054", "'names table' is written twice, here and at line 1", "one 'names' statement"},
		{"an empty name", head + rom + ` names table { "" } } }`,
			"E054", "an empty string cannot name a cell", "an optional '$'"},
		{"a dollar alone", head + rom + ` names table { "$" } } }`,
			"E054", "'$' cannot name a cell", ""},
		{"a dot", head + rom + ` names table { "a.b" } } }`,
			"E054", "'a.b' cannot name a cell: it has '.'", "letters, digits and '_'"},
		{"a number", head + rom + ` names table { "0x10" } } }`,
			"E054", "'0x10' cannot name a cell: it reads as an address", `as in "r0x10"`},
		{"an unknown constant", head + rom + " init table { $X } } }",
			"E032", "unknown name 'X'", ""},
	}
	for _, tt := range tests {
		_, diags := elabSrc(t, tt.src, "")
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
	// A target whose instance had an error says nothing more.
	_, diags := elabSrc(t, "chip A { in a[4]; out y[8]; impl { Nope table(a <- a); init table { 1 } y <- '0; } }", "")
	if got := codes(diags); got != "E010" {
		t.Errorf("diagnostics %q:\n%s", got, render(diags))
	}
}

// The netlist holds every statement with the path of its memory, the
// chips inside first, and the entries evaluated.
func TestMemNetlist(t *testing.T) {
	src := `chip In { in a[4]; out y[8]; impl {
		ROM<AW = 4, DW = 8, DEPTH = 16> table(addr <- a, rd -> y);
		names table { "zero", "one" }
		init table { 7, "one": 8'd9 }
	} }
	chip A<N = 2> { in a[4]; out y[8], z[16]; impl {
		const BASE = 4;
		init u[1].table { $BASE: ${N:8} }
		for i = 0 .. 1 { In u[i](a <- a, y -> z[i*8+7..i*8]); }
		y <- '0;
	} }`
	nl, diags := elabSrc(t, src, "A")
	if len(diags) > 0 {
		t.Fatalf("diagnostics:\n%s", render(diags))
	}
	var got []string
	for _, m := range nl.Mems {
		kw := "init"
		if m.Names {
			kw = "names"
		}
		got = append(got, kw+" "+m.Path+" ("+m.Chip+" "+m.Target+")")
	}
	want := "names top.u[0].table (In table), init top.u[0].table (In table), " +
		"names top.u[1].table (In table), init top.u[1].table (In table), init top.u[1].table (A u[1].table)"
	if strings.Join(got, ", ") != want {
		t.Errorf("statements:\n got  %s\n want %s", strings.Join(got, ", "), want)
	}
	last := nl.Mems[len(nl.Mems)-1].Entries[0]
	if last.Pos != PosAddr || last.Addr != 4 || last.Value != 2 || last.Width != 8 || last.ValAt.Text() != "${N:8}" {
		t.Errorf("init u[1].table: %+v", last)
	}
	e := nl.Mems[1].Entries
	if e[0].Pos != PosNext || e[0].Value != 7 || e[1].Pos != PosName || e[1].Cell != "one" || e[1].Width != 8 {
		t.Errorf("init table: %+v", e)
	}
	if n := nl.Mems[0].Entries[1]; n.Name != "one" || n.Pos != PosNext {
		t.Errorf("names table: %+v", n)
	}
}
