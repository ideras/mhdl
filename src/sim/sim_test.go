package sim

import (
	"testing"

	"github.com/ideras/mhdl/ast"
	"github.com/ideras/mhdl/builtin"
	"github.com/ideras/mhdl/elab"
	"github.com/ideras/mhdl/lib/core"
	"github.com/ideras/mhdl/lib/mips"
	"github.com/ideras/mhdl/parser"
	"github.com/ideras/mhdl/source"
)

func build(t *testing.T, src, top string) *Sim {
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
	if len(bd) > 0 {
		t.Fatal(bd)
	}
	return s
}

func get(t *testing.T, s *Sim, path string) uint64 {
	t.Helper()
	op, ok := s.Netlist().Lookup(path)
	if !ok {
		t.Fatalf("no %s", path)
	}
	return s.Get(op)
}

func set(t *testing.T, s *Sim, path string, v uint64) {
	t.Helper()
	op, ok := s.Netlist().Lookup(path)
	if !ok {
		t.Fatalf("no %s", path)
	}
	s.Set(op, v)
}

const ripple = `
chip FA { in a, b, c; out s, co; impl {
	Xor x1(a <- a, b <- b, y -> t); Xor x2(a <- t, b <- c, y -> s);
	And a1(a <- a, b <- b, y -> g); And a2(a <- t, b <- c, y -> p); Or o(a <- g, b <- p, y -> co);
} }
chip Ripple<N = 8> { in a[N], b[N], cin; out s[N], co; impl {
	wire c[N];
	for i = 0 .. N-1 {
		if (i == 0) { FA fa[i](a <- a[i], b <- b[i], c <- cin, s -> s[i], co -> c[i]); }
		else { FA fa[i](a <- a[i], b <- b[i], c <- c[i-1], s -> s[i], co -> c[i]); }
	}
	co <- c[N-1];
} }`

// A gate-level adder through chip boundaries, slices and copies.
func TestRippleAdder(t *testing.T) {
	s := build(t, ripple, "Ripple<8>")
	for _, tc := range [][5]uint64{{1, 2, 0, 3, 0}, {0xFF, 1, 0, 0, 1}, {0x7F, 1, 1, 0x81, 0}, {0xAA, 0x55, 1, 0, 1}} {
		set(t, s, "a", tc[0])
		set(t, s, "b", tc[1])
		set(t, s, "cin", tc[2])
		s.Settle()
		if sum, co := get(t, s, "s"), get(t, s, "co"); sum != tc[3] || co != tc[4] {
			t.Errorf("%#x + %#x + %d = %#x carry %d, want %#x carry %d", tc[0], tc[1], tc[2], sum, co, tc[3], tc[4])
		}
	}
	if got := get(t, s, "top.fa[7].co"); got != 1 {
		t.Errorf("fa[7].co = %d", got)
	}
}

const counter = `
chip Counter<N = 4> { in clock clk; in en; out count[N]; impl {
	const ONE = 1;
	Reg<N> r(clk <- clk, d <- next, we <- en, q -> count);
	Add<N> inc(a <- count, b <- $ONE, cin <- false, sum -> next, cout -> _);
} }
chip CountTo<N = 8, LIMIT = 10> { in clock clk; out count[N]; impl {
	${LIMIT:N} -> limit;
	Eq<N> atLimit(a <- count, b <- limit, y -> done);
	Not stop(x <- done, y -> en);
	Counter<N> c(clk <- clk, en <- en, count -> count);
} }`

func TestCounterAndFixedPoint(t *testing.T) {
	s := build(t, counter, "Counter<4>")
	set(t, s, "en", 1)
	for want := range uint64(20) {
		s.Settle()
		if got := get(t, s, "count"); got != want%16 {
			t.Fatalf("cycle %d: count = %d", want, got)
		}
		s.Edge()
	}

	s = build(t, counter, "CountTo")
	var rows []uint64
	r := s.Run(RunOptions{MaxCycles: 100, HaltOnLoop: true, Sample: func(int) { rows = append(rows, get(t, s, "count")) }})
	if r.Stop != FixedPoint || r.Cycles != 11 || get(t, s, "count") != 10 || len(rows) != 11 {
		t.Errorf("run = %+v, count %d, %d rows", r, get(t, s, "count"), len(rows))
	}
	m, ok := s.Memory("top.c.r")
	if !ok || m.Peek(0) != 10 || m.Layout().Depth != 1 {
		t.Errorf("memory top.c.r: %v %v", ok, m)
	}

	// Without halting at the fixed point, the ceiling stops the run.
	s = build(t, counter, "CountTo")
	if r := s.Run(RunOptions{MaxCycles: 50}); r.Stop != CycleLimit || r.Cycles != 50 {
		t.Errorf("run = %+v", r)
	}
	// Until stops before the edge of the cycle where it holds.
	s = build(t, counter, "CountTo")
	if r := s.Run(RunOptions{MaxCycles: 50, HaltOnLoop: true, Until: func() bool { return get(t, s, "count") == 4 }}); r.Stop != Until || r.Cycles != 5 {
		t.Errorf("run = %+v", r)
	}
}

func TestSlicesAndLiterals(t *testing.T) {
	src := `chip A<K = 9> { in x[16]; out swapped[16], top4[4], z[8], k[4], ones[3]; impl {
		wire hi <- x[15..8], lo <- x[7..0];
		swapped <- {lo, hi};
		z <- {2'b11, 2'b00, 4'hF};
		top4 <- x[15..12];
		${K:4} -> k;
		ones <- '1;
	} }`
	s := build(t, src, "A")
	set(t, s, "x", 0x1234)
	s.Settle()
	for path, want := range map[string]uint64{"swapped": 0x3412, "top4": 1, "z": 0xCF, "k": 9, "ones": 7, "hi": 0x12, "lo": 0x34} {
		if got := get(t, s, path); got != want {
			t.Errorf("%s = %#x, want %#x", path, got, want)
		}
	}
}

func TestConcatAndRepeat(t *testing.T) {
	src := `chip A<N = 4> { in x[16], sel, a[2]; out
			fan[N], sext[32], zext[32], shl[16], jump[8], pairs[8], nested[8], k[12], w[6], twice[N];
		impl {
		wire s[N] <- {$N{sel}};
		fan <- s;
		sext <- {{16{x[15]}}, x};
		zext <- {16'd0, x};
		shl <- {x[13..0], 2'b00};
		wire hi4 <- x[15..12];
		jump <- {hi4, a, 2'b01};
		pairs <- {$N{a}};
		const H = 2;
		nested <- {{2{a[1]}}, {${H}{true, false}}, a};
		{3{4'hA}} -> k;
		wire inferred <- {a, a, a};
		w <- inferred;
		And<N>(a <- {$N{sel}}, b <- {$N{sel}}, y -> twice);
	} }`
	s := build(t, src, "A")
	set(t, s, "x", 0x8421)
	set(t, s, "sel", 1)
	set(t, s, "a", 0b10)
	s.Settle()
	for path, want := range map[string]uint64{
		"fan": 0xF, "sext": 0xFFFF8421, "zext": 0x8421, "shl": 0x1084, "jump": 0b1000_10_01,
		"pairs": 0b10101010, "nested": 0b11_1010_10, "k": 0xAAA, "w": 0b101010, "twice": 0xF,
	} {
		if got := get(t, s, path); got != want {
			t.Errorf("%s = %#b, want %#b", path, got, want)
		}
	}
	set(t, s, "sel", 0)
	s.Settle()
	if got := get(t, s, "fan"); got != 0 {
		t.Errorf("fan with sel = 0: %#x", got)
	}
}

func TestBuiltinTop(t *testing.T) {
	s := build(t, "", "Add<8>")
	set(t, s, "a", 200)
	set(t, s, "b", 100)
	s.Settle()
	if get(t, s, "sum") != 44 || get(t, s, "cout") != 1 {
		t.Errorf("200 + 100 = %d carry %d", get(t, s, "sum"), get(t, s, "cout"))
	}
	if _, ok := build(t, "", "Reg<8, 3>").Memory("top"); !ok {
		t.Error("a built-in top's memory is not at 'top'")
	}
}

func TestFormat(t *testing.T) {
	for _, tc := range []struct {
		v     uint64
		width int
		want  string
	}{{1, 1, "1"}, {5, 4, "0x5"}, {5, 8, "0x05"}, {0x40000c, 32, "0x0040000c"}, {3, 5, "0x03"}} {
		if got := Format(tc.v, tc.width); got != tc.want {
			t.Errorf("Format(%d, %d) = %s, want %s", tc.v, tc.width, got, tc.want)
		}
	}
}

// A memory over the storage budget is E051 when the chips are built, which
// mhdl check does too.
func TestStorageBudget(t *testing.T) {
	src := `chip Huge { in clock clk; in addr[40]; out y[32]; impl {
		RAM<AW = 40, DW = 32, DEPTH = 1 << 40> big(clk <- clk, addr <- addr, re <- true, wd <- '0, we <- false, rd -> y);
	} }`
	f, _ := parser.ParseFile(source.NewFile("t.hdl", []byte(src)))
	d := elab.New([]*ast.File{f}, elab.Options{Libraries: []*builtin.Library{core.Library}})
	nl, err := d.Netlist("Huge")
	if err != nil || nl == nil {
		t.Fatalf("%v %v", err, d.Diagnostics())
	}
	_, diags := Build(nl, Options{})
	if len(diags) != 1 || diags[0].Code != "E051" || diags[0].Message != "memories need more than 4,194,304 cells" {
		t.Errorf("diagnostics: %v", diags)
	}
	// Two memories that fit alone but not together.
	src = `chip Two { in clock clk; in a[22]; out x[8], y[8]; impl {
		RAM<AW = 22, DW = 8, DEPTH = 1 << 22> m1(clk <- clk, addr <- a, re <- true, wd <- '0, we <- false, rd -> x);
		RAM<AW = 22, DW = 8, DEPTH = 1>       m2(clk <- clk, addr <- a, re <- true, wd <- '0, we <- false, rd -> y);
	} }`
	f, _ = parser.ParseFile(source.NewFile("t.hdl", []byte(src)))
	d = elab.New([]*ast.File{f}, elab.Options{Libraries: []*builtin.Library{core.Library}})
	nl, _ = d.Netlist("Two")
	if _, diags := Build(nl, Options{}); len(diags) != 1 || diags[0].Code != "E051" {
		t.Errorf("diagnostics: %v", diags)
	}
}
