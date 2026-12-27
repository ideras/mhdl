package sim

import (
	"errors"
	"strings"
	"testing"

	"github.com/ideras/mhdl/wave"
)

// The top chip has an input that feeds a pin (en, r.we), a register whose
// name is a signal and a memory (value), and a memory with a hardwired cell (rf).
const outside = `
chip Top { in clock clk; in en, a[5]; out count[4], y[32]; reg value[4]; impl {
	on rising clk { value <- select en { 1: value + 'd1, 0: value }; }
	count <- value;
	RegFile<32, 32> rf(clk <- clk, ra1 <- a, ra2 <- a, wa <- a, wd <- 32'd0, we <- en, rd1 -> y, rd2 -> _);
	names rf { "$zero", "$at" }
} }`

func reasonOf(err error) Reason {
	var ae *AccessError
	if errors.As(err, &ae) {
		return ae.Reason
	}
	return Invalid
}

func TestSet(t *testing.T) {
	s := build(t, outside, "Top")
	for _, tt := range []struct {
		path string
		v    uint64
		want string // "": accepted
	}{
		{"en", 1, ""},
		{"top.a", 31, ""},
		{"a", 32, "32 does not fit in 'a', which has 5 bits"},
		{"clk", 1, "'clk' is the clock of Top"},
		{"top.clk", 1, "'top.clk' is the clock of Top"},
		{"rf.clk", 1, "'rf.clk' is the clock of Top"},
		{"rf.we", 1, "'rf.we' is neither an input of the top chip nor a memory cell"}, // the pin that en feeds
		{"count", 1, "'count' is neither an input of the top chip nor a memory cell"},
		{"value", 5, ""}, // the cell of the register
		{"value", 16, "16 does not fit in a cell of 4 bits"},
		{"rf.r[$at]", 7, ""},
		{"top.rf.r[2]", 8, ""},
		{"rf.r[0]", 0, ""},
		{"rf.r[0]", 5, "'rf.r[0]' is hardwired to 0, so it cannot be set to 5"},
		{"rf.r[32]", 1, "outside the memory"},
		{"rf", 1, "'rf' has 32 cells: name one, as in rf.r[0]"},
	} {
		err := s.SetPath(tt.path, tt.v)
		if (tt.want == "") != (err == nil) || err != nil && !strings.Contains(err.Error(), tt.want) {
			t.Errorf("SetPath(%s, %d): %v; want %q", tt.path, tt.v, err, tt.want)
		}
		if isClock := strings.Contains(tt.want, "is the clock"); isClock != (reasonOf(err) == IsClock) {
			t.Errorf("SetPath(%s): reason %v", tt.path, reasonOf(err))
		}
	}
	s.Settle()
	for path, want := range map[string]uint64{"en": 1, "a": 31, "value": 5} {
		if e, err := s.Expect(path, want); err != nil || !e.Holds() {
			t.Errorf("%s is not %d after SetPath: %v", path, want, err)
		}
	}

	if err := s.SetCell("rf", "3", 9); err != nil {
		t.Error(err)
	}
	if err := s.SetCell("value", "0", 2); err != nil {
		t.Error(err)
	}
	for _, tt := range []struct {
		mem, key string
		v        uint64
		want     string
	}{
		{"nope", "0", 1, "'nope' is not a memory of Top (its memories: "},
		{"rf", "$sp", 1, "$sp"},
		{"rf", "1", 1 << 32, "4294967296 does not fit in a cell of 32 bits"},
		{"rf", "$zero", 5, "'rf.r[$zero]' is hardwired to 0, so it cannot be set to 5"},
	} {
		if err := s.SetCell(tt.mem, tt.key, tt.v); err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("SetCell(%s, %s, %d): %v; want %q", tt.mem, tt.key, tt.v, err, tt.want)
		}
	}
}

func TestExpect(t *testing.T) {
	s := build(t, outside, "Top")
	s.SetPath("en", 1)
	s.SetPath("value", 5)
	s.SetPath("rf.r[$at]", 7)
	s.Settle()
	e, err := s.Expect("count", 6)
	if want, got := e.Texts(); err != nil || e.Holds() || want != "0x6" || got != "0x5" {
		t.Errorf("count: %v, want %s, got %s", err, want, got)
	}
	// An expectation reads the value of the moment it is asked.
	s.Edge()
	s.Settle()
	if !e.Holds() {
		t.Error("count is not 6 after an edge")
	}
	if e, err := s.Expect("rf.we", 1); err != nil || !e.Holds() {
		t.Errorf("a pin: %v", err)
	}
	if e, err := s.ExpectCell("rf", "$at", 7); err != nil || !e.Holds() || e.Watch.Path != "top.rf.r[$at]" {
		t.Errorf("a cell: %v %+v", err, e.Watch)
	}
	for _, tt := range []struct {
		path string
		v    uint64
		want string
	}{
		{"nope", 1, "'nope' is not a signal of Top"},
		{"clk", 1, "'clk' is the clock, which has no value during a cycle"},
		{"count", 16, "16 does not fit in 'count', which has 4 bits"},
	} {
		if _, err := s.Expect(tt.path, tt.v); err == nil || err.Error() != tt.want {
			t.Errorf("Expect(%s, %d): %v; want %q", tt.path, tt.v, err, tt.want)
		}
	}
	if _, err := s.ExpectCell("rf", "1", 1<<32); err == nil || err.Error() != "4294967296 does not fit in a cell of 32 bits" {
		t.Errorf("ExpectCell: %v", err)
	}
}

func TestDrive(t *testing.T) {
	s := build(t, outside, "Top")
	points := func(kv ...any) (ps []wave.Point) {
		for i := 0; i < len(kv); i += 2 {
			ps = append(ps, wave.Point{Key: kv[i].(string), Value: uint64(kv[i+1].(int))})
		}
		return ps
	}
	in, err := s.Drive(nil, "en", points("0", 1, "20ns", 0), wave.DefaultPeriod, 5)
	if err == nil {
		in, err = s.Drive(in, "top.a", points("4", 3), wave.DefaultPeriod, 5)
	}
	if err != nil || len(in) != 2 || in[0].Wave.Last() != 2 {
		t.Fatalf("Drive: %v %v", in, err)
	}
	for _, tt := range []struct {
		path   string
		points []wave.Point
		cycles int
		reason Reason
		want   string
	}{
		{"top.en", points("0", 0), 5, Invalid, "'en' is driven twice: give all its changes together"},
		{"rf.we", points("0", 0), 5, Invalid, "'rf.we' is not an input of Top"},
		{"clk", points("0", 0), 5, IsClock, "'clk' is the clock of Top"},
	} {
		if _, err := s.Drive(in, tt.path, tt.points, wave.DefaultPeriod, tt.cycles); err == nil || err.Error() != tt.want || reasonOf(err) != tt.reason {
			t.Errorf("Drive(%s): %v; want %q", tt.path, err, tt.want)
		}
	}
	for _, tt := range []struct {
		points []wave.Point
		cycles int
		reason Reason
		want   string
	}{
		{points("0", 2), 5, Invalid, "at '0': 2 does not fit in 1 bit"},
		{points("0", 1, "50ns", 0), 5, PastEnd, "'50ns' is cycle 5, but the run stops at its ceiling of 5 cycles"},
		{points("1", 1), 0, PastEnd, "'1' is cycle 1, but a run of 0 cycles only settles the logic once"},
	} {
		if _, err := s.Drive(nil, "en", tt.points, wave.DefaultPeriod, tt.cycles); err == nil || err.Error() != tt.want || reasonOf(err) != tt.reason {
			t.Errorf("Drive: %v; want %q", err, tt.want)
		}
	}
	if _, err := s.Drive(nil, "en", points("0", 1), wave.DefaultPeriod, 0); err != nil {
		t.Errorf("a value from cycle 0 in a run of 0 cycles: %v", err)
	}
}

func TestAdvise(t *testing.T) {
	advice := map[Reason]string{IsClock: ": use tick"}
	if err := Advise(&AccessError{IsClock, "x"}, advice); err.Error() != "x: use tick" {
		t.Error(err)
	}
	if err := invalid("y"); Advise(err, advice) != err || Advise(nil, advice) != nil {
		t.Error("advice added to an error it is not for")
	}
}
