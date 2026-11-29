package parser

import (
	"strings"
	"testing"
)

// Registers are declared after the ports and written in clock blocks; the
// printer lines the names up with the ports and keeps both arrow forms.
func TestRegisters(t *testing.T) {
	src := `chip C<N = 8> {
  in clock clk;
  in en;
  out count[N];
  reg value[N], spare;
  impl {
    on rising clk {
      value <- select en { 1: value + 'd1, 0: value };
      ('0) -> spare;
    }
    count <- value;
  }
}
`
	want := `chip C<N = 8> {
    in clock clk;
    in       en;
    out      count[N];
    reg      value[N], spare;
    impl {
        on rising clk {
            value <- select en { 1: value + 'd1, 0: value };
            ('0) -> spare;
        }
        count <- value;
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
	// 'on' and 'rising' are words only at the start of a clock block.
	if _, diags := parse(t, "chip A { in on, rising; out y; impl { y <- on & rising; } }"); len(diags) > 0 {
		t.Errorf("signals called on and rising: %v", diags)
	}
}

func TestRegisterErrors(t *testing.T) {
	tests := []struct{ src, msg, help string }{
		{"chip A { reg r[4]¦[8]; impl { } }", "arrays of registers are not part of the language yet", "use a RAM"},
		{"chip A { reg r[4] ¦<- x; impl { } }", "a register cannot be driven in its declaration", "on rising clk { r <- ...; }"},
		{"chip A { reg pc[32] ¦= 4; impl { } }", "a register cannot be given a start value", "Reg<N, INIT>"},
		{"chip A { reg r; ¦in a; impl { } }", "the ports are declared before the registers", "move this line above"},
		{"chip A { impl { ¦reg r; } }", "registers are declared before 'impl'", ""},
		{"chip A { impl { on ¦falling clk { } } }", "registers change at the rising edge: write 'on rising'", ""},
		{"chip A { impl { on rising clk { r <- a; ¦on rising clk { } } } }", "clock blocks do not nest", ""},
		{"chip A { impl { on rising clk { ¦wire w; } } }", "a clock block holds only register writes, found keyword 'wire'", "put wires and instances outside"},
		{"chip A { impl { on rising clk { ¦Reg r(d <- a); } } }", "a clock block holds only register writes, found 'Reg'", ""},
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
