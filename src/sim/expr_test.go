package sim

import (
	"fmt"
	"math/rand"
	"strings"
	"testing"

	"github.com/ideras/mhdl/builtin"
)

// The operators on signals give what Go's arithmetic gives, at every width,
// for random operands and for the values at the edges.
func TestOperators(t *testing.T) {
	ops := []struct {
		name, expr string
		f          func(a, b uint64, w int) uint64
	}{
		{"and", "a & b", func(a, b uint64, _ int) uint64 { return a & b }},
		{"or", "a | b", func(a, b uint64, _ int) uint64 { return a | b }},
		{"xor", "a ^ b", func(a, b uint64, _ int) uint64 { return a ^ b }},
		{"not", "~a", func(a, _ uint64, _ int) uint64 { return ^a }},
		{"add", "a + b", func(a, b uint64, _ int) uint64 { return a + b }},
		{"sub", "a - b", func(a, b uint64, _ int) uint64 { return a - b }},
		{"inc", "a + 'd1", func(a, _ uint64, _ int) uint64 { return a + 1 }},
		{"eq", "a == b", func(a, b uint64, _ int) uint64 { return b2u(a == b) }},
		{"ne", "a != b", func(a, b uint64, _ int) uint64 { return b2u(a != b) }},
		{"lt", "a < b", func(a, b uint64, _ int) uint64 { return b2u(a < b) }},
		{"le", "a <= b", func(a, b uint64, _ int) uint64 { return b2u(a <= b) }},
		{"gt", "a > b", func(a, b uint64, _ int) uint64 { return b2u(a > b) }},
		{"ge", "a >= b", func(a, b uint64, _ int) uint64 { return b2u(a >= b) }},
		{"mix", "(a & ~b) | (a ^ 'h5)", func(a, b uint64, _ int) uint64 { return (a &^ b) | (a ^ 5) }},
		{"pick", "select (a < b) { 1: b - a, 0: a - b }", func(a, b uint64, _ int) uint64 {
			if a < b {
				return b - a
			}
			return a - b
		}},
	}
	for _, w := range []int{1, 3, 8, 32, 64} {
		var outs, body []string
		for _, op := range ops {
			ow := w
			if strings.ContainsAny(op.expr, "=<>!") && op.name != "pick" {
				ow = 1
			}
			if op.name == "inc" && w < 3 || op.name == "mix" && w < 3 {
				continue // 'd1 and 'h5 need the bits
			}
			outs = append(outs, fmt.Sprintf("%s[%d]", op.name, ow))
			body = append(body, fmt.Sprintf("%s <- %s;", op.name, op.expr))
		}
		src := fmt.Sprintf("chip Ops { in a[%d], b[%d]; out %s; impl { %s } }", w, w, strings.Join(outs, ", "), strings.Join(body, " "))
		s := build(t, src, "Ops")
		mask := builtin.Mask(w)
		values := []uint64{0, 1, mask, mask >> 1, mask>>1 + 1}
		r := rand.New(rand.NewSource(int64(w)))
		for range 40 {
			values = append(values, r.Uint64()&mask)
		}
		for _, a := range values {
			for _, b := range values[:8] {
				set(t, s, "a", a)
				set(t, s, "b", b)
				s.Settle()
				for _, op := range ops {
					if op.name == "inc" && w < 3 || op.name == "mix" && w < 3 {
						continue
					}
					want := op.f(a, b, w)
					if strings.ContainsAny(op.expr, "=<>!") && op.name != "pick" {
						want &= 1
					} else {
						want &= mask
					}
					if got := get(t, s, op.name); got != want {
						t.Errorf("width %d: %s with a = %#x, b = %#x: %#x, want %#x", w, op.expr, a, b, got, want)
					}
				}
			}
		}
	}
}

func b2u(b bool) uint64 {
	if b {
		return 1
	}
	return 0
}

// select as a table, on one bit (a Mux), on a concatenation, with several
// labels per arm, with '_', nested, and on a selector wider than the table
// can hold (a map).
func TestSelect(t *testing.T) {
	src := `chip Sel { in s[4], c, d, x[8], big[20]; out seg[7], two[8], cat[2], many[8], nested[8], wide[8]; impl {
		const FIVE = 5;
		seg <- select s {
			 0: 7'h3F,  1: 7'h06,  2: 7'h5B,  3: 7'h4F,
			 4: 7'h66,  5: 7'h6D,  6: 7'h7D,  7: 7'h07,
			 8: 7'h7F,  9: 7'h6F, 10: 7'h77, 11: 7'h7C,
			12: 7'h39, 13: 7'h5E, 14: 7'h79, 15: 7'h71
		};
		two <- select c { 1: x, 0: ~x };
		cat <- select {c, d} { 2'b00: 'd0, 2'b01: 'd1, 2'b10: 'd2, 2'b11: 'd3 };
		many <- select s { 0, 1, 2: 'd10, $FIVE: x, _: 'hFF };
		nested <- select c { 1: select d { 1: 'd7, 0: 'd6 }, 0: x + 'd1 };
		wide <- select big { 0: 'd1, 0xFFFFF: 'd2, 12345: 'd3, _: 'd4 };
	} }`
	s := build(t, src, "Sel")
	segs := []uint64{0x3F, 0x06, 0x5B, 0x4F, 0x66, 0x6D, 0x7D, 0x07, 0x7F, 0x6F, 0x77, 0x7C, 0x39, 0x5E, 0x79, 0x71}
	set(t, s, "x", 0x2A)
	for sv := range uint64(16) {
		set(t, s, "s", sv)
		s.Settle()
		if got := get(t, s, "seg"); got != segs[sv] {
			t.Errorf("seg for %d = %#x, want %#x", sv, got, segs[sv])
		}
		want := uint64(0xFF)
		switch {
		case sv <= 2:
			want = 10
		case sv == 5:
			want = 0x2A
		}
		if got := get(t, s, "many"); got != want {
			t.Errorf("many for %d = %#x, want %#x", sv, got, want)
		}
	}
	for _, cd := range []struct{ c, d, two, cat, nested uint64 }{
		{0, 0, 0xD5, 0, 0x2B}, {0, 1, 0xD5, 1, 0x2B}, {1, 0, 0x2A, 2, 6}, {1, 1, 0x2A, 3, 7},
	} {
		set(t, s, "c", cd.c)
		set(t, s, "d", cd.d)
		s.Settle()
		for name, want := range map[string]uint64{"two": cd.two, "cat": cd.cat, "nested": cd.nested} {
			if got := get(t, s, name); got != want {
				t.Errorf("c = %d, d = %d: %s = %#x, want %#x", cd.c, cd.d, name, got, want)
			}
		}
	}
	for big, want := range map[uint64]uint64{0: 1, 0xFFFFF: 2, 12345: 3, 7: 4} {
		set(t, s, "big", big)
		s.Settle()
		if got := get(t, s, "wide"); got != want {
			t.Errorf("wide for %#x = %d, want %d", big, got, want)
		}
	}
}

// The chips that operators and selects become have no paths: the pins a
// watch or --trace-all can name are those of the design.
func TestHiddenNodes(t *testing.T) {
	s := build(t, "chip A { in a[4], b[4]; out y[4], z; impl { y <- a & b; z <- a == b; Not<4> n(x <- a, y -> _); } }", "A")
	for _, w := range s.Everything() {
		if strings.Contains(w.Path, "&") || strings.Contains(w.Path, "==") {
			t.Errorf("--trace-all records %s", w.Path)
		}
	}
	if _, ok := s.Netlist().Lookup("top.n.x"); !ok {
		t.Errorf("the pins of a named instance are lost")
	}
}
