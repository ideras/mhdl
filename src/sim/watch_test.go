package sim

import (
	"strings"
	"testing"
)

const watched = `
chip Sub { in a[4]; out y[4]; impl { Not<4>(x <- a, y -> y); } }
chip W { in clock clk; in sel; out count[4], bits[8]; impl {
	Reg<4> r(clk <- clk, d <- next, we <- true, q -> count);
	Add<4> inc(a <- count, b <- 4'd1, cin <- false, sum -> next, cout -> _);
	RAM<AW = 2, DW = 4, DEPTH = 4> mem(clk <- clk, addr <- count[1..0], re <- true, wd <- count, we <- sel, rd -> _);
	Sub s1(a <- count, y -> inv);
	bits <- {inv, count};
} }`

func names(ws []Watch) string {
	var out []string
	for _, w := range ws {
		out = append(out, w.Name())
	}
	return strings.Join(out, " ")
}

func TestResolve(t *testing.T) {
	s := build(t, watched, "W")
	for path, want := range map[string]string{
		"count":        "count",
		"top.inc.sum":  "inc.sum",
		"inc.b":        "inc.b",
		"s1.y":         "s1.y",
		"top.r":        "r",
		"top.mem":      "mem.w[0] mem.w[1] mem.w[2] mem.w[3]",
		"top.mem.w[2]": "mem.w[2]",
		"top.inc.*":    "inc.a inc.b inc.cin inc.sum",
		"top.s1.*":     "s1.a s1.y",
		"top.mem.w[*]": "mem.w[0] mem.w[1] mem.w[2] mem.w[3]",
		"top.mem.*":    "mem.clk mem.addr mem.re mem.wd mem.we",
		"top.mem.clk":  "mem.clk",
		"*.y":          "s1.y",
		"top.*":        "clk sel count bits next inv",
	} {
		ws, err := s.Resolve(path)
		if err != nil || names(ws) != want {
			t.Errorf("Resolve(%q) = %q, %v; want %q", path, names(ws), err, want)
		}
	}
	for path, want := range map[string]string{
		"inc.cout":     "'top.inc.cout' is connected to _, so it has no value",
		"top.nothing":  "'top.nothing' not found",
		"top.x*":       "'top.x*' matches nothing",
		"top.mem.w[9]": "'top.mem.w[9]': address 9 is outside the memory (0 to 3)",
	} {
		if _, err := s.Resolve(path); err == nil || err.Error() != want {
			t.Errorf("Resolve(%q): %v, want %q", path, err, want)
		}
	}
	// Values, of a signal, a constant input and a cell.
	set(t, s, "sel", 1)
	s.Run(RunOptions{MaxCycles: 3})
	for path, want := range map[string]uint64{"count": 3, "inc.b": 1, "mem.w[1]": 1, "mem.w[2]": 2, "r": 3} {
		ws, _ := s.Resolve(path)
		if got := s.Value(ws[0]); got != want {
			t.Errorf("%s = %d, want %d", path, got, want)
		}
	}
	if ws, _ := s.Resolve("mem.w[1]"); ws[0].MemAt != "top.mem" {
		t.Errorf("MemAt = %q", ws[0].MemAt)
	}
	// --trace-all: every named signal and connected pin, no hidden bus, no cells.
	all := names(s.Everything())
	if strings.Contains(all, "{") || strings.Contains(all, "inc.cout") || strings.Contains(all, "w[") ||
		!strings.Contains(all, "s1.a s1.y") || !strings.Contains(all, "inc.sum") || !strings.Contains(all, "r.q") {
		t.Errorf("Everything: %s", all)
	}
}

func TestMatchPart(t *testing.T) {
	for _, tc := range []struct {
		pat, s string
		want   bool
	}{
		{"*", "abc", true}, {"a*", "abc", true}, {"*c", "abc", true}, {"a*c", "abc", true},
		{"a*d", "abc", false}, {"fa[*]", "fa[3]", true}, {"fa[*]", "fb[3]", false}, {"r[$t*]", "r[$t0]", true},
		{"**", "", true}, {"x", "xy", false},
	} {
		if got := matchPart(tc.pat, tc.s); got != tc.want {
			t.Errorf("matchPart(%q, %q) = %v", tc.pat, tc.s, got)
		}
	}
}
