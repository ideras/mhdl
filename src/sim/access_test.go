package sim

import (
	"errors"
	"strings"
	"testing"

	"github.com/ideras/mhdl/builtin"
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
		{"value", 16, "16 does not fit in 'value', a cell of 4 bits"},
		{"rf.r[$at]", 7, ""},
		{"top.rf.r[2]", 8, ""},
		{"rf.r[0]", 0, ""},
		{"rf.r[0]", 5, "'rf.r[0]' is hardwired to 0, so it cannot be set to 5"},
		{"rf.r[32]", 1, "outside the memory"},
		{"rf", 1, "'rf' has 32 cells: name one, as in rf.r[0]"},
	} {
		err := s.Settings().Path(tt.path, builtin.Number(tt.v))
		if (tt.want == "") != (err == nil) || err != nil && !strings.Contains(err.Error(), tt.want) {
			t.Errorf("Path(%s, %d): %v; want %q", tt.path, tt.v, err, tt.want)
		}
		if isClock := strings.Contains(tt.want, "is the clock"); isClock != (reasonOf(err) == IsClock) {
			t.Errorf("Path(%s): reason %v", tt.path, reasonOf(err))
		}
	}
	s.Settle()
	for path, want := range map[string]uint64{"en": 1, "a": 31, "value": 5} {
		if e, err := s.Expect(path, builtin.Number(want)); err != nil || !e.Holds() {
			t.Errorf("%s is not %d after it is set: %v", path, want, err)
		}
	}

	if err := s.Settings().Cell("rf", "3", builtin.Number(9)); err != nil {
		t.Error(err)
	}
	if err := s.Settings().Cell("value", "0", builtin.Number(2)); err != nil {
		t.Error(err)
	}
	for _, tt := range []struct {
		mem, key string
		v        uint64
		want     string
	}{
		{"nope", "0", 1, "'nope' is not a memory of Top (its memories: "},
		{"rf", "$sp", 1, "$sp"},
		{"rf", "1", 1 << 32, "4294967296 does not fit in 'top.rf.r[1]', a cell of 32 bits"},
		{"rf", "$zero", 5, "'top.rf.r[$zero]' is hardwired to 0, so it cannot be set to 5"},
	} {
		if err := s.Settings().Cell(tt.mem, tt.key, builtin.Number(tt.v)); err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("Cell(%s, %s, %d): %v; want %q", tt.mem, tt.key, tt.v, err, tt.want)
		}
	}
}

// A place takes one value in a list, whatever names the list gives it; a
// second list may give it another.
func TestGivenTwice(t *testing.T) {
	s := build(t, outside, "Top")
	l := s.Settings()
	for _, err := range []error{l.Path("en", builtin.Number(1)), l.Path("rf.r[1]", builtin.Number(7)), l.Path("value", builtin.Number(3)), l.Path("rf.r[2]", builtin.Number(7))} {
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, tt := range []struct {
		err  error
		want string
	}{
		{l.Path("en", builtin.Number(0)), "'en' is given twice"},
		{l.Path("top.en", builtin.Number(1)), "'top.en' is given twice, also as 'en'"},
		{l.Path("rf.r[$at]", builtin.Number(8)), "'rf.r[$at]' is given twice, also as 'rf.r[1]'"},
		{l.Cell("rf", "0x2", builtin.Number(8)), "'top.rf.r[0x2]' is given twice, also as 'rf.r[2]'"},
		{l.Cell("value", "0", builtin.Number(4)), "'top.value' is given twice, also as 'value'"},
	} {
		if tt.err == nil || tt.err.Error() != tt.want {
			t.Errorf("%v; want %q", tt.err, tt.want)
		}
	}
	if e, err := s.Expect("rf.r[1]", builtin.Number(7)); err != nil || !e.Holds() {
		t.Errorf("a rejected value was set: %v", err)
	}
	if !l.GivesInput("top.en") || l.GivesInput("a") || l.GivesInput("value") {
		t.Error("GivesInput")
	}
	if err := s.Settings().Path("en", builtin.Number(0)); err != nil {
		t.Errorf("another list: %v", err)
	}
}

// The path the tool prints for a cell is the path of that cell, also when
// addresses are not cell numbers.
func TestCellPaths(t *testing.T) {
	s := build(t, `chip M { in clock clk; in a[32]; out q[32]; impl {
		DataMem<DEPTH = 8, BASE = 0> dm(clk <- clk, addr <- a, wd <- 32'd0, re <- true, we <- false, rd -> q);
	} }`, "M")
	if err := s.Settings().Path("dm.w[4]", builtin.Number(7)); err != nil {
		t.Fatal(err)
	}
	ws, err := s.Resolve("dm.w[*]")
	if err != nil || len(ws) != 8 || ws[1].Path != "top.dm.w[0x00000004]" || s.Value(ws[1]) != 7 {
		t.Fatalf("dm.w[*]: %v %+v", err, ws)
	}
	for _, w := range ws {
		if again, err := s.Cell(w.Path); err != nil || again != w {
			t.Errorf("%s is %+v, %v", w.Path, again, err)
		}
	}
	s = build(t, `chip M { in clock clk; in a[32]; out q[32]; impl {
		DataMem<DEPTH = 8, BASE = 64> dm(clk <- clk, addr <- a, wd <- 32'd0, re <- true, we <- false, rd -> q);
	} }`, "M")
	if _, err := s.Cell("dm"); err == nil || err.Error() != "'dm' has 8 cells: name one, as in dm.w[0x00000040]" {
		t.Errorf("dm: %v", err)
	}
}

func TestExpect(t *testing.T) {
	s := build(t, outside, "Top")
	l := s.Settings()
	l.Path("en", builtin.Number(1))
	l.Path("value", builtin.Number(5))
	l.Path("rf.r[$at]", builtin.Number(7))
	s.Settle()
	e, err := s.Expect("count", builtin.Number(6))
	if want, got := e.Texts(true); err != nil || e.Holds() || want != "0x6" || got != "0x5" {
		t.Errorf("count: %v, want %s, got %s", err, want, got)
	}
	// An expectation reads the value of the moment it is asked.
	s.Edge()
	s.Settle()
	if !e.Holds() {
		t.Error("count is not 6 after an edge")
	}
	if e, err := s.Expect("rf.we", builtin.Number(1)); err != nil || !e.Holds() {
		t.Errorf("a pin: %v", err)
	}
	if e, err := s.ExpectCell("rf", "$at", builtin.Number(7)); err != nil || !e.Holds() || e.Watch.Path != "top.rf.r[$at]" {
		t.Errorf("a cell: %v %+v", err, e.Watch)
	}
	for _, tt := range []struct {
		path string
		v    uint64
		want string
	}{
		{"nope", 1, "'nope' is neither a signal nor a memory cell of Top"},
		{"rf", 1, "'rf' has 32 cells: name one, as in rf.r[0]"},
		{"rf.r[40]", 1, "'rf.r[40]': address 40 is outside the memory (0 to 31)"},
		{"top.rf.rd2", 0, "'top.rf.rd2' is connected to _, so it has no value"},
		{"clk", 1, "'clk' is the clock, which has no value during a cycle"},
		{"count", 16, "16 does not fit in 'count', which has 4 bits"},
	} {
		if _, err := s.Expect(tt.path, builtin.Number(tt.v)); err == nil || err.Error() != tt.want {
			t.Errorf("Expect(%s, %d): %v; want %q", tt.path, tt.v, err, tt.want)
		}
	}
	for _, path := range []string{"rf.r[$at]", "top.rf.r[1]"} {
		if e, err := s.Expect(path, builtin.Number(7)); err != nil || !e.Holds() {
			t.Errorf("%s: %v", path, err)
		}
	}
	if _, err := s.ExpectCell("rf", "1", builtin.Number(1<<32)); err == nil || err.Error() != "4294967296 does not fit in 'top.rf.r[1]', a cell of 32 bits" {
		t.Errorf("ExpectCell: %v", err)
	}
}

func TestDrive(t *testing.T) {
	s := build(t, outside, "Top")
	points := func(kv ...any) (ps []wave.Point) {
		for i := 0; i < len(kv); i += 2 {
			ps = append(ps, wave.Point{Key: kv[i].(string), Value: builtin.Number(uint64(kv[i+1].(int)))})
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
