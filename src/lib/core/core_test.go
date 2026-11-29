package core

import (
	"strings"
	"testing"

	"github.com/ideras/mhdl/builtin"
	"github.com/ideras/mhdl/builtin/testkit"
)

func TestContracts(t *testing.T) { testkit.Check(t, Library) }

// eval builds a chip and returns its outputs for in, masked to their widths.
func eval(t *testing.T, s *builtin.Spec, p builtin.Params, in ...uint64) []uint64 {
	t.Helper()
	for _, prm := range s.Params {
		if _, ok := p[prm.Name]; !ok {
			p[prm.Name] = prm.Default
		}
	}
	widths, err := s.PinWidths(p)
	if err != nil {
		t.Fatal(err)
	}
	c, err := s.New(p, &testkit.Env{})
	if err != nil {
		t.Fatal(err)
	}
	var outW []int
	for i, pin := range s.Pins {
		if pin.Dir == builtin.DirOut {
			outW = append(outW, widths[i])
		}
	}
	out := make([]uint64, len(outW))
	c.Eval(in, out)
	for i := range out {
		out[i] &= builtin.Mask(outW[i])
	}
	return out
}

func TestBehavior(t *testing.T) {
	tests := []struct {
		spec *builtin.Spec
		p    builtin.Params
		in   []uint64
		want []uint64
	}{
		{Nand, builtin.Params{"N": 4}, []uint64{0b0011, 0b0101}, []uint64{0b1110}},
		{And, builtin.Params{"N": 4}, []uint64{0b0011, 0b0101}, []uint64{0b0001}},
		{Or, builtin.Params{"N": 4}, []uint64{0b0011, 0b0101}, []uint64{0b0111}},
		{Xor, builtin.Params{"N": 4}, []uint64{0b0011, 0b0101}, []uint64{0b0110}},
		{Nor, builtin.Params{"N": 4}, []uint64{0b0011, 0b0101}, []uint64{0b1000}},
		{Not, builtin.Params{"N": 4}, []uint64{0b0011}, []uint64{0b1100}},
		{AndReduce, builtin.Params{"N": 3}, []uint64{0b111}, []uint64{1}},
		{AndReduce, builtin.Params{"N": 3}, []uint64{0b101}, []uint64{0}},
		{OrReduce, builtin.Params{"N": 3}, []uint64{0}, []uint64{0}},
		{Eq, builtin.Params{"N": 8}, []uint64{7, 7}, []uint64{1}},
		{Lt, builtin.Params{"N": 8}, []uint64{1, 2}, []uint64{1}},
		{Lt, builtin.Params{"N": 8}, []uint64{2, 2}, []uint64{0}},
		{Lt, builtin.Params{"N": 8}, []uint64{0xFF, 1}, []uint64{0}},                              // 255 < 1: no
		{Lt, builtin.Params{"N": 8, "SIGNED": 1}, []uint64{0xFF, 1}, []uint64{1}},                 // -1 < 1
		{Lt, builtin.Params{"N": 8, "SIGNED": 1}, []uint64{1, 0x80}, []uint64{0}},                 // 1 < -128: no
		{Lt, builtin.Params{"N": 8, "SIGNED": 1}, []uint64{0x80, 0x7F}, []uint64{1}},              // -128 < 127
		{Lt, builtin.Params{"N": 1, "SIGNED": 1}, []uint64{1, 0}, []uint64{1}},                    // -1 < 0
		{Lt, builtin.Params{"N": 32, "SIGNED": 1}, []uint64{0xFFFFFFFE, 0xFFFFFFFF}, []uint64{1}}, // -2 < -1
		{Lt, builtin.Params{"N": 64, "SIGNED": 1}, []uint64{1 << 63, 0}, []uint64{1}},
		{Lt, builtin.Params{"N": 64}, []uint64{1 << 63, 0}, []uint64{0}},
		{Mux, builtin.Params{"N": 8}, []uint64{1, 2, 1}, []uint64{2}},
		{Mux4, builtin.Params{"N": 8}, []uint64{10, 11, 12, 13, 2}, []uint64{12}},
		{Decoder, builtin.Params{"K": 3}, []uint64{5}, []uint64{0b0010_0000}},
		{Decoder, builtin.Params{"K": 6}, []uint64{63}, []uint64{1 << 63}},
		{Add, builtin.Params{"N": 8}, []uint64{0xFF, 0x01, 0}, []uint64{0x00, 1}},
		{Add, builtin.Params{"N": 8}, []uint64{0x7F, 0x01, 1}, []uint64{0x81, 0}},
		{Add, builtin.Params{"N": 64}, []uint64{1<<64 - 1, 0, 1}, []uint64{0, 1}},
		{SignExt, builtin.Params{"IN": 16, "OUT": 32}, []uint64{0x8001}, []uint64{0xFFFF8001}},
		{SignExt, builtin.Params{"IN": 16, "OUT": 32}, []uint64{0x7001}, []uint64{0x7001}},
		{ZeroExt, builtin.Params{"IN": 16, "OUT": 32}, []uint64{0x8001}, []uint64{0x8001}},
		{ShiftL, builtin.Params{"N": 32, "K": 2}, []uint64{0xFFFF8001}, []uint64{0xFFFE0004}},
	}
	for _, tt := range tests {
		got := eval(t, tt.spec, tt.p, tt.in...)
		for i := range tt.want {
			if got[i] != tt.want[i] {
				t.Errorf("%s%v(%v) = %#x, want %#x", tt.spec.Name, tt.p, tt.in, got, tt.want)
				break
			}
		}
	}
}

func TestRegisters(t *testing.T) {
	env := &testkit.Env{}
	c, err := Reg.New(builtin.Params{"N": 8, "INIT": 0x42}, env)
	if err != nil {
		t.Fatal(err)
	}
	r := c.(interface {
		builtin.Component
		builtin.Clocked
		builtin.Loadable
	})
	out := []uint64{0}
	if r.Eval(nil, out); out[0] != 0x42 {
		t.Errorf("Reg starts at %#x, want INIT 0x42", out[0])
	}
	if r.Tick([]uint64{7, 0}) || r.Peek(0) != 0x42 {
		t.Error("Reg loaded with we = 0")
	}
	if !r.Tick([]uint64{7, 1}) || r.Peek(0) != 7 {
		t.Error("Reg did not load with we = 1")
	}
	if r.Tick([]uint64{7, 1}) {
		t.Error("loading the same value reported a change")
	}
	if l := r.Layout(); l.Cell != "" || l.Depth != 1 || l.Width != 8 {
		t.Errorf("layout %+v", l)
	}

	if err := Reg.Validate(builtin.Params{"N": 8, "INIT": 0x100}); err == nil {
		t.Error("INIT 0x100 accepted for N = 8")
	}
	if err := SignExt.Validate(builtin.Params{"IN": 32, "OUT": 16}); err == nil {
		t.Error("SignExt<32, 16> accepted")
	}
	if err := ShiftL.Validate(builtin.Params{"N": 8, "K": 8}); err == nil {
		t.Error("ShiftL<8, 8> accepted")
	}
}

// memory is the interface of every memory chip in these tests.
type memory interface {
	builtin.Component
	builtin.Loadable
}

func newMemory(t *testing.T, s *builtin.Spec, p builtin.Params, env builtin.Env) memory {
	t.Helper()
	for _, prm := range s.Params {
		if _, ok := p[prm.Name]; !ok {
			p[prm.Name] = prm.Default
		}
	}
	if err := s.Validate(p); err != nil {
		t.Fatal(err)
	}
	c, err := s.New(p, env)
	if err != nil {
		t.Fatal(err)
	}
	return c.(memory)
}

// lax is a test environment without --strict.
type lax struct{ testkit.Env }

func (*lax) Strict() bool { return false }

func TestRAM(t *testing.T) {
	env := &testkit.Env{Name: "top.mem"}
	m := newMemory(t, RAM, builtin.Params{"AW": 8, "DW": 8, "DEPTH": 16, "BASE": 0x40, "STRIDE": 4}, env)
	clk := m.(builtin.Clocked)
	read := func(addr, re uint64) uint64 {
		out := []uint64{0x55}
		m.Eval([]uint64{addr, re, 0, 0}, out)
		return out[0] & 0xFF
	}
	// A write lands at the edge, at the cell the address names; the low bits
	// of the address pick no other cell.
	if clk.Tick([]uint64{0x44, 1, 0x1AB, 0}) || m.Peek(1) != 0 {
		t.Error("RAM wrote with we = 0")
	}
	if !clk.Tick([]uint64{0x47, 0, 0x1AB, 1}) || m.Peek(1) != 0xAB {
		t.Errorf("write at 0x47: cell 1 = %#x, want 0xAB (masked to 8 bits)", m.Peek(1))
	}
	if got := read(0x45, 1); got != 0xAB {
		t.Errorf("read at 0x45 = %#x, want 0xAB", got)
	}
	// With re = 0 the read port gives 0, and nothing is checked.
	if got := read(0x44, 0); got != 0 {
		t.Errorf("read with re = 0 = %#x, want 0", got)
	}
	if read(0x00, 0); len(env.Faults) != 0 {
		t.Errorf("a read with re = 0 faulted: %v", env.Faults)
	}
	// Outside the memory: 0, and a fault under --strict. 0x3C is below BASE.
	if got := read(0x3C, 1); got != 0 || len(env.Faults) != 1 {
		t.Errorf("read below BASE = %#x, faults %v", got, env.Faults)
	}
	if want := "read at address 0x0000003c is outside top.mem (0x00000040 to 0x0000007c)"; env.Faults[0] != want {
		t.Errorf("fault %q, want %q", env.Faults[0], want)
	}
	if clk.Tick([]uint64{0x80, 0, 1, 1}) || len(env.Faults) != 2 || !strings.HasPrefix(env.Faults[1], "write at address 0x00000080") {
		t.Errorf("write past the end: faults %v", env.Faults)
	}
	// Without --strict, the same accesses are quietly 0 and ignored.
	quiet := &lax{}
	m = newMemory(t, RAM, builtin.Params{"AW": 8, "DW": 8, "DEPTH": 16}, quiet)
	m.Eval([]uint64{200, 1, 0, 0}, []uint64{0})
	m.(builtin.Clocked).Tick([]uint64{200, 1, 7, 1})
	if len(quiet.Faults) != 0 {
		t.Errorf("faults without --strict: %v", quiet.Faults)
	}
	if l := m.Layout(); l.Cell != "w" || l.Width != 8 || l.Depth != 16 {
		t.Errorf("layout %+v", l)
	}
}

func TestROM(t *testing.T) {
	env := &testkit.Env{Name: "top.table"}
	m := newMemory(t, ROM, builtin.Params{"AW": 4, "DW": 7, "DEPTH": 10}, env)
	if _, ok := m.(builtin.Clocked); ok {
		t.Error("a ROM is Clocked: the circuit could write it")
	}
	m.Poke(9, 0x7F)
	out := []uint64{0}
	if m.Eval([]uint64{9}, out); out[0] != 0x7F {
		t.Errorf("rd = %#x", out[0])
	}
	// A ROM read always counts: under --strict, an address past the end
	// faults, as a PC that runs past the program does.
	if m.Eval([]uint64{12}, out); out[0] != 0 || len(env.Faults) != 1 ||
		env.Faults[0] != "read at address 12 is outside top.table (0 to 9)" {
		t.Errorf("rd = %#x, faults %q", out[0], env.Faults)
	}
}

func TestMemoryParams(t *testing.T) {
	bad := []builtin.Params{
		{"AW": 8, "DW": 32, "DEPTH": 1024, "BASE": 0, "STRIDE": 1},          // addr cannot reach cell 256
		{"AW": 32, "DW": 32, "DEPTH": 16, "BASE": 0xFFFFFFF0, "STRIDE": 4},  // the last cells are past 32 bits
		{"AW": 64, "DW": 32, "DEPTH": 1 << 62, "BASE": 0, "STRIDE": 1 << 8}, // past 64 bits
	}
	for _, p := range bad {
		if err := RAM.Validate(p); err == nil {
			t.Errorf("RAM%v accepted", p)
		}
	}
	ok := []builtin.Params{
		{"AW": 4, "DW": 7, "DEPTH": 16, "BASE": 0, "STRIDE": 1},
		{"AW": 40, "DW": 32, "DEPTH": 1 << 40, "BASE": 0, "STRIDE": 1}, // valid, but over the storage budget
		{"AW": 32, "DW": 32, "DEPTH": 1024, "BASE": 0x10010000, "STRIDE": 4},
	}
	for _, p := range ok {
		if err := ROM.Validate(p); err != nil {
			t.Errorf("ROM%v: %v", p, err)
		}
	}
	// A depth over the budget, or too large to count, is a budget error, not a crash.
	for _, depth := range []uint64{1 << 40, 1 << 63, 1<<64 - 1} {
		p := builtin.Params{"AW": 64, "DW": 8, "DEPTH": depth, "BASE": 0, "STRIDE": 1}
		if _, err := RAM.New(p, &testkit.Env{}); err == nil || !strings.Contains(err.Error(), "more than 4,194,304 cells") {
			t.Errorf("DEPTH %d: %v", depth, err)
		}
	}
}

// The chips the elaborator makes for arrays keep the contracts too: an
// index chip, and the memory of a register array, read-only or written,
// with any number of read ports.
func TestArrayChips(t *testing.T) {
	for _, n := range []int{1, 2, 5, 8} {
		testkit.CheckSpec(t, IndexSpec(n, "q[ra]", "q", "elements"))
	}
	for _, reads := range []int{0, 1, 3} {
		testkit.CheckSpec(t, ArraySpec(reads, false))
		testkit.CheckSpec(t, ArraySpec(reads, true))
	}
}
