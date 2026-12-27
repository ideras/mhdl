package sim

import (
	"math/rand"
	"testing"
)

// Registers with holds at any depth of nested selects take, at each edge,
// what a direct model of their statements gives.
func TestRegisters(t *testing.T) {
	src := `chip H { in clock clk; in a, b, c[2], x[4], y[4]; out q[4], p[4], n[4]; reg r[4], s[4], u[4]; impl {
		on rising clk {
			r <- select a { 1: select b { 1: r, 0: x }, 0: y };
			s <- select c { 0: s, 1: x + s, 2: s, _: y };
		}
		on rising clk { u <- u + 'd1; }
		q <- r; p <- s; n <- u;
	} }`
	s := build(t, src, "H")
	rng := rand.New(rand.NewSource(7))
	var r, sv, u uint64
	for cycle := range 300 {
		a, b, c, x, y := rng.Uint64()&1, rng.Uint64()&1, rng.Uint64()&3, rng.Uint64()&15, rng.Uint64()&15
		for name, v := range map[string]uint64{"a": a, "b": b, "c": c, "x": x, "y": y} {
			set(t, s, name, v)
		}
		s.Settle()
		if got := get(t, s, "q"); got != r {
			t.Fatalf("cycle %d: r = %d, want %d", cycle, got, r)
		}
		if got := get(t, s, "p"); got != sv {
			t.Fatalf("cycle %d: s = %d, want %d", cycle, got, sv)
		}
		if got := get(t, s, "n"); got != u {
			t.Fatalf("cycle %d: u = %d, want %d", cycle, got, u)
		}
		switch {
		case a == 0:
			r = y
		case b == 0:
			r = x
		}
		switch c {
		case 1:
			sv = (x + sv) & 15
		case 3:
			sv = y
		}
		u = (u + 1) & 15
		s.Edge()
	}
	// A register is a one-cell memory under its own name.
	if m, ok := s.Memory("top.r"); !ok || m.Layout().Width != 4 || m.Peek(0) != r {
		t.Errorf("top.r as a memory: %v %v", m, ok)
	}
}

// Two arms that load different selects on one signal stay two values, though
// messages write both as "select b { … }".
func TestRegisterArmsWithEqualText(t *testing.T) {
	s := build(t, `chip H { in clock clk; in a[2], b, x[4], y[4]; out q[4]; reg r[4]; impl {
		on rising clk {
			r <- select a { 0: select b { 0: x, 1: y }, 1: select b { 0: y, 1: x }, _: r };
		}
		q <- r;
	} }`, "H")
	set(t, s, "x", 3)
	set(t, s, "y", 9)
	for _, tt := range []struct{ a, b, want uint64 }{{0, 0, 3}, {1, 0, 9}, {2, 0, 9}, {1, 1, 3}, {0, 1, 9}} {
		set(t, s, "a", tt.a)
		set(t, s, "b", tt.b)
		s.Settle()
		s.Edge()
		s.Settle()
		if got := get(t, s, "q"); got != tt.want {
			t.Errorf("a = %d, b = %d: r takes %d, want %d", tt.a, tt.b, got, tt.want)
		}
	}
}
