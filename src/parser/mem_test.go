package parser

import (
	"strings"
	"testing"

	"github.com/ideras/mhdl/ast"
)

// init and names name their memory by a path and list its entries; the
// printer keeps a short list on one line and puts eight entries on each line
// of a longer one.
func TestMemStatements(t *testing.T) {
	src := `chip C {
  in clock clk;
  out y[7];
  impl {
    init rf { "$gp": 0x10010000, "$sp": 0x7FFFEFFC }
    names rf {
      "$zero", "$at", "$v0", "$v1", "$a0", "$a1", "$a2", "$a3", "$t0"
    }
    init table { 0x3F, 0x06, 4: 7'h66, $SIX: 0x7D, ${N:7} }
    init cpu.rf { 8: 1 }
    for i = 0 .. 1 { names fa[i].rom { 0: "a", 2: "c", } }
  }
}
`
	want := `chip C {
    in clock clk;
    out      y[7];
    impl {
        init rf { "$gp": 0x10010000, "$sp": 0x7FFFEFFC }
        names rf {
            "$zero", "$at", "$v0", "$v1", "$a0", "$a1", "$a2", "$a3",
            "$t0"
        }
        init table {
            0x3F, 0x06, 4: 7'h66, $SIX: 0x7D, ${N:7}
        }
        init cpu.rf { 8: 1 }
        for i = 0 .. 1 {
            names fa[i].rom { 0: "a", 2: "c" }
        }
    }
}
`
	f, diags := parse(t, src)
	if len(diags) > 0 {
		t.Fatalf("diagnostics: %v", diags)
	}
	if got := f.String(); got != want {
		t.Fatalf("canonical form:\n%s\nwant:\n%s", got, want)
	}
	if f2, d2 := parse(t, want); len(d2) > 0 || f2.String() != want {
		t.Errorf("the canonical form does not parse back to itself: %v\n%s", d2, f2.String())
	}
	s := f.Chips[0].Body[3].(*ast.MemStmt)
	if s.Names || len(s.Target) != 2 || s.TargetSpan().Text() != "cpu.rf" || s.Entries[0].Pos.(*ast.IntValue).Value != 8 {
		t.Errorf("init cpu.rf: %+v", s)
	}
	if name := f.Chips[0].Body[1].(*ast.MemStmt).Entries[0].Value.(*ast.StringLit).Value; name != "$zero" {
		t.Errorf("the first name is %q", name)
	}
	// init and names are words only at the start of a statement, before a
	// path and '{': a signal may be called init, and a chip too.
	for _, src := range []string{
		"chip A { in init, names; out y; impl { y <- init & names; } }",
		"chip A { in a; out y; impl { init u(a <- a, y -> y); } }",
		"chip A { in a; out y; impl { wire init; init <- a; y <- init; } }",
	} {
		if _, diags := parse(t, src); len(diags) > 0 {
			t.Errorf("%s: %v", src, diags)
		}
	}
}

func TestMemStatementErrors(t *testing.T) {
	tests := []struct{ src, msg, help string }{
		{`chip A { out y; impl { y <- ¦"a"; } }`, "a string names a memory cell, in 'names' or 'init'", ""},
		{`chip A { out y; impl { Foo<¦"x"> u(); } }`, "a string names a memory cell, in 'names' or 'init'", ""},
		{`chip A { out y; impl { init rf { 1 } y <- ¦"a"; } }`, "a string names a memory cell, in 'names' or 'init'", ""},
		{"chip A { out y; impl { y <- top¦.y; } }", "unexpected '.'", "the target of 'init' and 'names'"},
		{"chip A { impl { init rf¦ } }", "expected '{' after 'init rf'", "init table { 0x3F, 0x06 }"},
		{"chip A { impl { names cpu.rf¦; } }", "expected '{' after 'names cpu.rf'", `names rf { "zero", "r1" }`},
		{"chip A { impl { init rf { ¦} } }", "'init rf' is empty", "every cell starts at 0"},
		{"chip A { impl { names rf { ¦} } }", "'names rf' is empty", "leave the statement out"},
		{"chip A { impl { init rf { 1¦ 2 } } }", "expected ',' or '}' after '1'", ""},
		{"chip A { impl { init rf { ¦'d1 } } }", "''d1' cannot be a value of init", "a sized literal such as 8'hFF"},
		{"chip A { impl { init rf { ¦x } } }", "expected a value, found 'x'", "$x"},
		{`chip A { impl { init rf { ¦"$gp" } } }`, `'"$gp"' is a cell name, not a value`, `"$gp": 0x10010000`},
		{`chip A { impl { init rf { ¦8'd3: 1 } } }`, "an address is a number, not a sized literal", "write 3"},
		{`chip A { impl { names rf { ¦zero } } }`, "expected a cell name, found 'zero'", `write "zero"`},
		{`chip A { impl { names rf { ¦5 } } }`, "expected a cell name, found '5'", `"r5"`},
		{`chip A { impl { names rf { ¦"a": "b" } } }`, "a position in 'names' is an address", `0: "zero"`},
		{`chip A { impl { names rf { "a", ¦"b } } }`, "unterminated string", "on the same line"},
		{`chip A { impl { init ¦.rf { 1 } } }`, "unexpected '.'", "the target of 'init' and 'names'"},
	}
	for _, tt := range tests {
		at := strings.Index(tt.src, "¦")
		src := strings.Replace(tt.src, "¦", "", 1)
		_, diags := parse(t, src)
		if len(diags) != 1 || diags[0].Code != "E001" {
			t.Errorf("%s: %v", src, diags)
			continue
		}
		d := diags[0]
		if d.Message != tt.msg || !strings.Contains(d.Help, tt.help) || d.Span.Start != at {
			t.Errorf("%s:\n got  %q (help %q) at %d\n want %q (help %q) at %d", src, d.Message, d.Help, d.Span.Start, tt.msg, tt.help, at)
		}
	}
}
