package sim

import (
	"math/rand"
	"strings"
	"testing"

	"github.com/ideras/mhdl/builtin"
	"github.com/ideras/mhdl/wave"
)

// One pipeline register of 68 bits, written with structs and with plain
// signals: nested fields, holds, selects of more than 64 bits, a struct as a
// bus, and struct ports of a child wired to structs and to buses.
const structPipe = `
struct Ctl { we, op[2] }
struct Ex { Ctl ctl, a[32], b[33] }
chip Dec { in op[2]; out Ctl ctl; impl { ctl <- select op { 0: '0, 3: Ctl { op: 'd2, _: '1 }, _: Ctl { we: op[0], op: op } }; } }
chip Use { in Ctl ctl; in x[32]; out y[32]; impl { y <- select ctl.op { 0: x, 1: ~x, _: {x[30..0], ctl.we} }; } }
chip S { in clock clk; in op[2], a[32], b[33], stall, flush; out Ex ex; out y[32], z[32], same; out Ctl swapped; out bus[3]; reg Ex r; impl {
	Dec d(op <- op, ctl -> ctl);
	on rising clk { r <- select {flush, stall} { 0: Ex { ctl: ctl, a: a, b: b }, 1: r, _: Ex { b: r.b, _: '0 } }; }
	Use u(ctl <- r.ctl, x <- r.a, y -> y);
	Use v(ctl <- {op, stall}, x <- a, y -> z);
	Dec e(op <- r.ctl.op, ctl -> bus);
	ex <- r;
	same <- r.ctl == ctl;
	swapped <- {ctl.op, ctl.we};
} }`

const plainPipe = `
chip Dec { in op[2]; out we, o[2]; impl { wire c[3] <- select op { 0: '0, 3: 3'b110, _: {op[0], op} }; we <- c[2]; o <- c[1..0]; } }
chip Use { in we, op[2]; in x[32]; out y[32]; impl { y <- select op { 0: x, 1: ~x, _: {x[30..0], we} }; } }
chip P { in clock clk; in op[2], a[32], b[33], stall, flush; out y[32], z[32], same; out bus[3], ra[32], rb[33], rc[3], sw[3]; reg r[3], qa[32], qb[33]; impl {
	Dec d(op <- op, we -> we, o -> o);
	on rising clk {
		r  <- select {flush, stall} { 0: {we, o}, 1: r, _: '0 };
		qa <- select {flush, stall} { 0: a, 1: qa, _: '0 };
		qb <- select {flush, stall} { 0: b, 1: qb, _: qb };
	}
	Use u(we <- r[2], op <- r[1..0], x <- qa, y -> y);
	Use v(we <- op[1], op <- {op[0], stall}, x <- a, y -> z);
	Dec e(op <- r[1..0], we -> bus[2], o -> bus[1..0]);
	same <- r == {we, o};
	ra <- qa; rb <- qb; rc <- r; sw <- {o, we};
} }`

func TestStructPipeline(t *testing.T) {
	s, p := build(t, structPipe, "S"), build(t, plainPipe, "P")
	rng := rand.New(rand.NewSource(3))
	for cycle := range 500 {
		for name, bits := range map[string]int{"op": 2, "a": 32, "b": 33, "stall": 1, "flush": 1} {
			v := rng.Uint64() & builtin.Mask(bits)
			set(t, s, name, v)
			set(t, p, name, v)
		}
		s.Settle()
		p.Settle()
		for a, b := range map[string]string{"y": "y", "z": "z", "same": "same", "bus": "bus", "ex.a": "ra", "ex.b": "rb"} {
			if x, y := get(t, s, a), get(t, p, b); x != y {
				t.Fatalf("cycle %d: %s = %#x, want %#x", cycle, a, x, y)
			}
		}
		if got, want := get(t, s, "ex.ctl.we")<<2|get(t, s, "ex.ctl.op"), get(t, p, "rc"); got != want {
			t.Fatalf("cycle %d: ex.ctl = %#x, want %#x", cycle, got, want)
		}
		if got, want := get(t, s, "swapped.we")<<2|get(t, s, "swapped.op"), get(t, p, "sw"); got != want {
			t.Fatalf("cycle %d: swapped = %#x, want %#x", cycle, got, want)
		}
		s.Edge()
		p.Edge()
	}
}

func TestStructPaths(t *testing.T) {
	s := build(t, structPipe, "S")
	names := func(path string) string {
		ws, err := s.Resolve(path)
		if err != nil {
			return err.Error()
		}
		var out []string
		for _, w := range ws {
			out = append(out, w.Name())
		}
		return strings.Join(out, " ")
	}
	for path, want := range map[string]string{
		"top.r":       "r.ctl.we r.ctl.op r.a r.b",
		"r.ctl":       "r.ctl.we r.ctl.op",
		"r.a":         "r.a",
		"d.ctl":       "d.ctl.we d.ctl.op",
		"top.s*":      "stall same swapped.we swapped.op",
		"top.ctl.*":   "ctl.we ctl.op",
		"top.ctl.opp": "'top.ctl' has no field 'opp'; did you mean 'op'?",
		"top.r.zzz":   "'top.r' has no field 'zzz': its fields are ctl, a and b",
	} {
		if got := names(path); got != want {
			t.Errorf("%s: %s; want %s", path, got, want)
		}
	}
	l := s.Settings()
	n := builtin.Number
	if err := l.Cell("top.r", "ctl.op", n(3)); err != nil || s.Settings().Path("r.a", n(7)) != nil {
		t.Errorf("a field of a register: %v", err)
	}
	s.Settle()
	for path, want := range map[string]uint64{"ex.ctl.op": 3, "ex.a": 7} {
		if got := get(t, s, path); got != want {
			t.Errorf("%s = %d, want %d", path, got, want)
		}
	}
	if e, err := s.ExpectCell("r", "a", n(7)); err != nil || !e.Holds() {
		t.Errorf("ExpectCell: %v", err)
	}
	fails := func(what string, err error, want string) {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v; want %q", what, err, want)
		}
	}
	fails("the same field twice", l.Path("top.r.ctl.op", n(1)), "is given twice")
	fails("all of a struct", l.Path("r", n(1)), "'r' is a struct: give its fields one by one, as in r.ctl.we")
	fails("no such field", l.Cell("top.r", "c", n(1)), "'top.r' has no field 'c'")
	_, err := s.Expect("ctl", n(1))
	fails("Expect of a struct", err, "is a struct")
	_, err = s.Drive(nil, "r.x", []wave.Point{{Key: "0", Value: n(1)}}, wave.DefaultPeriod, 5)
	fails("Drive of no field", err, "'top.r' has no field 'x'")
}
