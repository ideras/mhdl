package parser

import (
	"strings"
	"testing"
)

// "in clock NAME;" declares the clock. 'clock' is a word only there, so an
// input may still be called clock. The printer lines the names up after
// "in clock ".
func TestClockPort(t *testing.T) {
	src := `chip Counter<N = 8> {
  in clock clk;  // the clock
  in rst, en;
  out count[N];
  impl { }
}
chip Named { in clock; in clock[2], b; out y; impl { } }
`
	want := `chip Counter<N = 8> {
    in clock clk;
    in       rst, en;
    out      count[N];
    impl {
    }
}

chip Named {
    in  clock;
    in  clock[2], b;
    out y;
    impl {
    }
}
`
	f, diags := parse(t, src)
	if len(diags) > 0 {
		t.Fatalf("diagnostics: %v", diags)
	}
	if !f.Chips[0].Ports[0].Clock || f.Chips[0].Ports[0].Decls[0].Name.Name != "clk" || f.Chips[0].Ports[1].Clock {
		t.Errorf("ports: %+v", f.Chips[0].Ports)
	}
	if f.Chips[1].Ports[0].Clock || f.Chips[1].Ports[0].Decls[0].Name.Name != "clock" {
		t.Errorf("'in clock;' is not an input called clock")
	}
	if doc := f.Chips[0].Ports[0].Doc(); doc != "the clock" {
		t.Errorf("doc of the clock line: %q", doc)
	}
	if got := f.String(); got != want {
		t.Fatalf("canonical form:\n%s\nwant:\n%s", got, want)
	}
	if f2, _ := parse(t, want); f2.String() != want {
		t.Errorf("the canonical form does not parse back to itself:\n%s", f2.String())
	}
}

func TestClockPortErrors(t *testing.T) {
	tests := []struct{ src, msg, help string }{
		{"chip A { in clock clk¦[2]; impl { } }", "the clock is 1 bit, so it has no width", "write 'in clock clk;'"},
		{"chip A { in clock clk¦, rst; impl { } }", "the clock goes on a line of its own", "write 'in clock clk;' and the other inputs on another line, as in 'in rst;'"},
		{"chip A { out clock¦ x; impl { } }", "expected ';' after the port list", "a clock is an input: in clock x;"},
		{"chip A { in clock clk¦ impl { } }", "expected ';' after 'in clock clk'", ""},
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
