package mips

import (
	"strings"
	"testing"

	"github.com/ideras/mhdl/builtin"
	"github.com/ideras/mhdl/builtin/testkit"
)

func TestContracts(t *testing.T) { testkit.Check(t, Library) }

func build(t *testing.T, s *builtin.Spec, p builtin.Params, env builtin.Env) builtin.Component {
	t.Helper()
	for _, prm := range s.Params {
		if _, ok := p[prm.Name]; !ok {
			p[prm.Name] = prm.Default
		}
	}
	if s.Validate != nil {
		if err := s.Validate(p); err != nil {
			t.Fatal(err)
		}
	}
	c, err := s.New(p, env)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestALU(t *testing.T) {
	alu := build(t, ALU, builtin.Params{"N": 32}, &testkit.Env{})
	tests := []struct {
		name            string
		op, a, b, shamt uint64
		y, zero         uint64
	}{
		{"and", 0b0000, 0xF0F0F0F0, 0x0FF00FF0, 0, 0x00F000F0, 0},
		{"or", 0b0001, 0xF0F0F0F0, 0x0FF00FF0, 0, 0xFFF0FFF0, 0},
		{"add wraps, zero is from the 32-bit result", 0b0010, 0xFFFFFFFF, 1, 0, 0, 1},
		{"xor", 0b0011, 0xF0F0F0F0, 0x0FF00FF0, 0, 0xFF00FF00, 0},
		{"sll shifts b", 0b0100, 0x12345678, 1, 31, 0x80000000, 0},
		{"srl", 0b0101, 0, 0x80000000, 4, 0x08000000, 0},
		{"sub", 0b0110, 3, 5, 0, 0xFFFFFFFE, 0},
		{"sub equal", 0b0110, 5, 5, 0, 0, 1},
		{"slt signed", 0b0111, 0xFFFFFFFF, 1, 0, 1, 0},
		{"slt signed, not less", 0b0111, 1, 0xFFFFFFFF, 0, 0, 1},
		{"sltu unsigned", 0b1000, 0xFFFFFFFF, 1, 0, 0, 1},
		{"sltu", 0b1000, 1, 0xFFFFFFFF, 0, 1, 0},
		{"sra", 0b1001, 0, 0x80000000, 4, 0xF8000000, 0},
		{"sra of a positive b", 0b1001, 0, 0x40000000, 4, 0x04000000, 0},
		{"nor", 0b1100, 0xF0F0F0F0, 0x0FF00FF0, 0, 0x000F000F, 0},
		{"reserved", 0b1010, 1, 2, 0, 0, 1},
		{"reserved", 0b1111, 1, 2, 0, 0, 1},
	}
	for _, tt := range tests {
		out := []uint64{0, 0}
		alu.Eval([]uint64{tt.a, tt.b, tt.shamt, tt.op}, out)
		if out[0] != tt.y || out[1] != tt.zero {
			t.Errorf("%s: y = %#x zero = %d, want %#x and %d", tt.name, out[0], out[1], tt.y, tt.zero)
		}
	}
	// At 8 bits, signs and shifts are 8-bit ones.
	alu8 := build(t, ALU, builtin.Params{"N": 8}, &testkit.Env{})
	for _, tc := range [][6]uint64{
		{0b0111, 0x80, 0x01, 0, 1, 0}, // -128 < 1
		{0b1001, 0, 0x80, 7, 0xFF, 0}, // sra by 7 fills with the sign
		{0b0010, 0xFF, 1, 0, 0, 1},    // wraps at 8 bits
		{0b0100, 0, 0x81, 1, 0x02, 0}, // sll drops the top bit
	} {
		out := []uint64{0, 0}
		alu8.Eval([]uint64{tc[1], tc[2], tc[3], tc[0]}, out)
		if out[0] != tc[4] || out[1] != tc[5] {
			t.Errorf("ALU<8> op %04b(%#x, %#x, %d) = %#x zero %d", tc[0], tc[1], tc[2], tc[3], out[0], out[1])
		}
	}
	if w, _ := ALU.PinWidths(builtin.Params{"N": 32}); w[2] != 5 {
		t.Errorf("shamt of ALU<32> has %d bits", w[2])
	}
}

func TestRegFile(t *testing.T) {
	env := &testkit.Env{Name: "top.rf"}
	c := build(t, RegFile, builtin.Params{}, env)
	rf := c.(interface {
		builtin.Component
		builtin.Clocked
		builtin.Loadable
	})
	read := func(ra1, ra2 uint64) (uint64, uint64) {
		out := []uint64{0, 0}
		rf.Eval([]uint64{ra1, ra2, 0, 0, 0}, out)
		return out[0], out[1]
	}
	// A write lands at the edge; a read in the same cycle saw the old value.
	if rd1, _ := read(8, 0); rd1 != 0 {
		t.Errorf("$t0 starts at %#x", rd1)
	}
	if !rf.Tick([]uint64{0, 0, 8, 0xCAFE, 1}) {
		t.Error("a write reported no change")
	}
	if rd1, rd2 := read(8, 8); rd1 != 0xCAFE || rd2 != 0xCAFE {
		t.Errorf("after the edge: %#x %#x", rd1, rd2)
	}
	if rf.Tick([]uint64{0, 0, 9, 0x5555, 0}) || rf.Peek(9) != 0 {
		t.Error("we = 0 wrote")
	}
	// $zero ignores writes, Pokes included.
	if rf.Tick([]uint64{0, 0, 0, 0x1234, 1}) || rf.Peek(0) != 0 {
		t.Error("a write to $zero took")
	}
	if rf.Poke(0, 5); rf.Peek(0) != 0 {
		t.Error("a Poke of $zero took")
	}
	// The registers have no names until the design gives them.
	l := rf.Layout()
	if _, err := l.Lookup("$gp"); err == nil || l.Cell != "r" || l.HasNames() {
		t.Errorf("$gp: %v, layout %+v", err, l)
	}
	names := make([]string, 32)
	names[28] = "$gp"
	rf.(builtin.Nameable).SetNames(names)
	if i, err := rf.Layout().Lookup("$gp"); err != nil || i != 28 {
		t.Errorf("$gp after SetNames = %d %v", i, err)
	}
	if _, err := rf.Layout().Lookup(""); err == nil {
		t.Errorf("an empty key names a cell with no name")
	}
	if len(env.Faults) != 0 {
		t.Errorf("faults: %v", env.Faults)
	}
	// With 24 registers, a 5-bit address can name a register that does not
	// exist: a misconfigured circuit, a fault under --strict.
	env = &testkit.Env{Name: "top.rf"}
	odd := build(t, RegFile, builtin.Params{"NREGS": 24}, env)
	odd.Eval([]uint64{30, 1, 0, 0, 0}, []uint64{0, 0})
	if len(env.Faults) != 1 || env.Faults[0] != "read of cell 30 is outside top.rf (cells 0 to 23)" {
		t.Errorf("faults: %q", env.Faults)
	}
}

func TestWordMemories(t *testing.T) {
	env := &testkit.Env{Name: "top.dmem"}
	c := build(t, DataMem, builtin.Params{"DEPTH": 16, "BASE": 0x10010000}, env)
	dm := c.(interface {
		builtin.Component
		builtin.Clocked
		builtin.Loadable
	})
	if !dm.Tick([]uint64{0x10010007, 0, 0xDEADBEEF, 1}) || dm.Peek(1) != 0xDEADBEEF {
		t.Error("a write at 0x10010007 missed word 1")
	}
	out := []uint64{0}
	if dm.Eval([]uint64{0x10010004, 1, 0, 0}, out); out[0] != 0xDEADBEEF {
		t.Errorf("read = %#x", out[0])
	}
	// The ALU result reaches addr on every instruction; only a read with
	// re = 1 counts.
	if dm.Eval([]uint64{5, 0, 0, 0}, out); out[0] != 0 || len(env.Faults) != 0 {
		t.Errorf("re = 0: rd %#x, faults %v", out[0], env.Faults)
	}
	if dm.Eval([]uint64{0, 1, 0, 0}, out); len(env.Faults) != 1 || !strings.Contains(env.Faults[0], "read at address 0x00000000 is outside top.dmem (0x10010000 to 0x1001003c)") {
		t.Errorf("faults %q", env.Faults)
	}
	im := build(t, InstrMem, builtin.Params{"DEPTH": 4, "BASE": 0x00400000}, &testkit.Env{})
	if _, ok := im.(builtin.Clocked); ok {
		t.Error("InstrMem is Clocked")
	}
	if l := im.(builtin.Memory).Layout(); l.Cell != "w" || l.Stride != 4 || l.Width != 32 || l.Addr(3) != 0x0040000c {
		t.Errorf("layout %+v", l)
	}
	for _, p := range []builtin.Params{{"DEPTH": 4, "BASE": 0x00400002}, {"DEPTH": 1 << 20, "BASE": 0xFFFF0000}} {
		if err := InstrMem.Validate(p); err == nil {
			t.Errorf("InstrMem%v accepted", p)
		}
	}
}
