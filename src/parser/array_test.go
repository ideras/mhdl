package parser

import (
	"strings"
	"testing"

	"github.com/ideras/mhdl/ast"
)

// Arrays are declared count first, width last; a reg line may give its
// arrays a BASE and a STRIDE. An index in brackets is an expression, or a
// signal expression when it has what only one of those has.
func TestArrays(t *testing.T) {
	src := `chip A {
  in clock clk;
  in ra[3], pc[32], sel[3];
  out y[8], z, w[4];
  reg r[32][32];
  reg<BASE = 0x00400000, STRIDE = 4> imem[1024][32], dmem[16][32];
  impl {
    wire q[8][8], one;
    y <- q[ra];
    z <- q[ra][sel];
    w <- q[N-1][7..4];
    q[0] <- imem[pc[11..2]][7..0];
    on rising clk { r[ra + 'd1] <- select we { 1: d, 0: r[ra + 'd1] }; }
    one <- x[{a, b}];
  }
}
`
	want := `chip A {
    in clock clk;
    in       ra[3], pc[32], sel[3];
    out      y[8], z, w[4];
    reg      r[32][32];
    reg<BASE = 0x00400000, STRIDE = 4> imem[1024][32], dmem[16][32];
    impl {
        wire q[8][8], one;
        y <- q[ra];
        z <- q[ra][sel];
        w <- q[N-1][7..4];
        q[0] <- imem[pc[11..2]][7..0];
        on rising clk {
            r[ra + 'd1] <- select we { 1: d, 0: r[ra + 'd1] };
        }
        one <- x[{a, b}];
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
	chip := f.Chips[0]
	if d := chip.Regs[0].Decls[0]; d.Count == nil || ast.ExprString(d.Count) != "32" || ast.ExprString(d.Width) != "32" {
		t.Errorf("reg r: %+v", d)
	}
	if args := chip.Regs[1].Args; len(args) != 2 || args[1].Name.Name != "STRIDE" {
		t.Errorf("reg args: %+v", args)
	}
	// q[ra] is an expression, whose name the elaborator finds to be a
	// signal; imem[pc[11..2]] can only be a signal expression.
	y := chip.Body[1].(*ast.AssignStmt).Source.(*ast.Ref)
	if y.Hi == nil || y.Pick != nil || y.Elem != nil {
		t.Errorf("q[ra]: %+v", y)
	}
	q := chip.Body[4].(*ast.AssignStmt).Source.(*ast.Ref)
	if q.Elem == nil || q.Elem.Value == nil || q.Hi == nil || q.Lo == nil {
		t.Errorf("imem[pc[11..2]][7..0]: %+v", q)
	}
}

func TestArrayErrors(t *testing.T) {
	tests := []struct{ src, msg, help string }{
		{"chip A { in a[4]¦[8]; impl { } }", "arrays as ports are not part of the language yet", "wire a[4][8];"},
		{"chip A { impl { wire q[4][8]¦[2]; } }", "an array has one count and one width", "arrays of arrays"},
		{"chip A { impl { wire q[4][8] ¦<- x; } }", "an array cannot be driven in its declaration", "q[0] <- ...;"},
		{"chip A { impl { y <- q¦[3..0][1]; } }", "a slice of 'q' cannot take another index", "q[3][7..4]"},
		{"chip A { impl { y <- q[1][2]¦[3]; } }", "'q[1][2]' takes two indexes at most", ""},
		{"chip A { impl { y <- q[a + 'd1¦..0]; } }", "a slice has compile-time bounds", "q[sel][7..4]"},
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
