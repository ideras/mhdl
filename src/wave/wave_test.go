package wave

import (
	"strings"
	"testing"

	"github.com/ideras/mhdl/builtin"
)

func TestParseTime(t *testing.T) {
	good := map[string]Time{
		"10ns": 10 * NS, "2.5ns": 2500, "500ps": 500, "1us": US, "1.25us": 1250 * NS,
		"3ms": 3 * MS, "0ns": 0, " 20ns ": 20 * NS, "0.001ns": 1, "2.50ns": 2500,
	}
	for s, want := range good {
		if got, err := ParseTime(s); err != nil || got != want {
			t.Errorf("ParseTime(%q) = %d, %v; want %d", s, got, err, want)
		}
	}
	bad := map[string]string{
		"10":       "has no unit: write it as 10ns",
		"10s":      "is not a time",
		"ns":       "is not a time",
		"-5ns":     "is not a time",
		"0.5ps":    "is not a whole number of picoseconds",
		"1.0001ns": "is not a whole number of picoseconds",
		"1e3ns":    "is not a time",
	}
	for s, want := range bad {
		if _, err := ParseTime(s); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("ParseTime(%q): %v, want an error containing %q", s, err, want)
		}
	}
	if _, err := ParsePeriod("1ps"); err == nil || !strings.Contains(err.Error(), "at least 2ps") {
		t.Errorf("ParsePeriod(1ps): %v", err)
	}
}

func TestTimeString(t *testing.T) {
	for want, tm := range map[string]Time{
		"0ns": 0, "1ps": 1, "500ps": 500, "10ns": 10 * NS, "2.5ns": 2500, "120ns": 120 * NS,
		"1.5us": 1500 * NS, "100us": 100 * US, "1.000001ms": MS + NS,
	} {
		if got := tm.String(); got != want {
			t.Errorf("%d ps prints %q, want %q", uint64(tm), got, want)
		}
		if back, err := ParseTime(tm.String()); err != nil || back != tm {
			t.Errorf("%q reads back as %d, %v", tm.String(), back, err)
		}
	}
	if got := (120 * NS).Text(); got != "120 ns" {
		t.Errorf("Text = %q", got)
	}
}

func TestCycle(t *testing.T) {
	period := 10 * NS
	for key, want := range map[string]int{"0": 0, "3": 3, "0ns": 0, "20ns": 2, "1us": 100} {
		if got, err := Cycle(key, period); err != nil || got != want {
			t.Errorf("Cycle(%q) = %d, %v; want %d", key, got, err, want)
		}
	}
	_, err := Cycle("25ns", period)
	want := "'25ns' is inside cycle 2, which runs from 20 ns to 30 ns: a change happens at the start of a cycle, so write 20ns or 30ns"
	if err == nil || err.Error() != want {
		t.Errorf("Cycle(25ns): %v\nwant %s", err, want)
	}
	if _, err := Cycle("soon", period); err == nil || !strings.Contains(err.Error(), "neither a cycle number nor a time") {
		t.Errorf("Cycle(soon): %v", err)
	}
	if got, err := Cycle("750ps", 250*PS); err != nil || got != 3 {
		t.Errorf("Cycle(750ps) with 250ps = %d, %v", got, err)
	}
}

func TestNew(t *testing.T) {
	w, err := New([]Point{{"0ns", builtin.Number(1)}, {"10ns", builtin.Number(0)}, {"5", builtin.Number(3)}}, 10*NS, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(w) != 3 || w[1] != (Change{1, 0}) || w.Last() != 5 {
		t.Errorf("waveform %v", w)
	}
	for _, tt := range []struct {
		points []Point
		want   string
	}{
		{[]Point{{"10ns", builtin.Number(1)}, {"1", builtin.Number(0)}}, "'10ns' and '1' are both cycle 1"},
		{[]Point{{"20ns", builtin.Number(1)}, {"10ns", builtin.Number(0)}}, "'10ns' (cycle 1) comes after '20ns' (cycle 2): write the changes in the order they happen"},
		{[]Point{{"0", builtin.Number(4)}}, "at '0': 4 does not fit in 2 bits"},
		{[]Point{{"15ns", builtin.Number(1)}}, "is inside cycle 1"},
	} {
		if _, err := New(tt.points, 10*NS, 2); err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%v: %v, want %q", tt.points, err, tt.want)
		}
	}
}

func TestParseFlag(t *testing.T) {
	name, points, err := ParseFlag("rst=0ns:1, 10ns:0,2:0x3")
	if err != nil || name != "rst" || len(points) != 3 || points[2] != (Point{"2", builtin.Number(3)}) {
		t.Errorf("ParseFlag = %q, %v, %v", name, points, err)
	}
	for s, want := range map[string]string{
		"rst":         "needs NAME=TIME:VALUE",
		"rst=":        "needs NAME=TIME:VALUE",
		"rst=10ns":    "'10ns' needs TIME:VALUE",
		"rst=10ns:2x": "at '10ns': '2x' is not a number",
	} {
		if _, _, err := ParseFlag(s); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("ParseFlag(%q): %v, want %q", s, err, want)
		}
	}
}
