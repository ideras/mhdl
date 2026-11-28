package sim

import (
	"testing"

	"github.com/ideras/mhdl/wave"
)

// A waveform changes its input at the start of the cycles it names, before
// the logic settles, and the fixed-point stop waits for its last change.
func TestInputs(t *testing.T) {
	s := build(t, counter, "Counter<4>")
	en, _ := s.Netlist().Lookup("en")
	var counts []uint64
	r := s.Run(RunOptions{MaxCycles: 100, HaltOnLoop: true,
		Inputs: []Input{{Op: en, Wave: wave.Waveform{{Cycle: 0, Value: 1}, {Cycle: 3, Value: 0}, {Cycle: 6, Value: 1}, {Cycle: 7, Value: 0}}}},
		Sample: func(int) { counts = append(counts, get(t, s, "count")) }})
	// Counts in cycles 0 to 2, holds in 3 to 5 (no state changes, but en
	// changes later), counts in cycle 6, and stops after cycle 7.
	want := []uint64{0, 1, 2, 3, 3, 3, 3, 4}
	if r.Stop != FixedPoint || r.Cycles != 8 || len(counts) != len(want) {
		t.Fatalf("stop %v after %d cycles, counts %v", r.Stop, r.Cycles, counts)
	}
	for i := range want {
		if counts[i] != want[i] {
			t.Errorf("cycle %d: count %d, want %d (%v)", i, counts[i], want[i], counts)
		}
	}
	// Without a waveform, the run stops at the first cycle that changes
	// nothing; --cycles 0 applies the changes of cycle 0.
	s = build(t, counter, "Counter<4>")
	if r := s.Run(RunOptions{MaxCycles: 100, HaltOnLoop: true}); r.Stop != FixedPoint || r.Cycles != 1 {
		t.Errorf("no waveform: %+v", r)
	}
	s = build(t, "chip N { in a; out y; impl { Not(x <- a, y -> y); } }", "N")
	a, _ := s.Netlist().Lookup("a")
	if r := s.Run(RunOptions{Inputs: []Input{{Op: a, Wave: wave.Waveform{{Cycle: 0, Value: 1}}}}}); r.Stop != Settled || get(t, s, "y") != 0 {
		t.Errorf("--cycles 0: %+v, y = %d", r, get(t, s, "y"))
	}
}
