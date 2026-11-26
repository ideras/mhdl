package core

import (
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
	if l := r.Layout(); l.Role != "reg" || l.Depth != 1 || l.Width != 8 {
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
