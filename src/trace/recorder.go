package trace

import (
	"fmt"
	"io"

	"github.com/ideras/mhdl/sim"
	"github.com/ideras/mhdl/wave"
)

// Recorder traces a list of watches of a simulation. Call Sample after the
// logic settles, Edge after each clock edge, and Close at the end.
//
// A cycle lasts one period. The clock of the design rises at the start of
// each cycle that follows an edge and falls in its middle, so values change
// just after each rising edge, as in a real waveform. A design without a
// clock has no state, and its trace has no clock.
type Recorder struct {
	vcd     *VCD
	sim     *sim.Sim
	items   []item
	clk     string    // the code of the clock, "" when the design has none
	step    uint64    // the period, in the unit of the timescale
	period  wave.Time // for the comment
	samples int       // the samples written so far: the next one is at step * samples
	edged   bool      // a clock edge came after the last sample
	started bool
}

// item is one waveform: a code and the watch whose value it shows.
type item struct {
	code string
	w    sim.Watch
}

// NewRecorder returns a recorder of the watches, which writes to w, with a
// cycle of period. Two watches of the same bits share one waveform, so a pin
// connected to a whole signal costs nothing; every watch of the clock shares
// the clock's. A watch whose path is already traced is left out.
func NewRecorder(w io.Writer, s *sim.Sim, watches []sim.Watch, period wave.Time) *Recorder {
	r := &Recorder{vcd: NewVCD(w), sim: s, period: period, step: uint64(period)}
	// Whole nanoseconds when the clock falls on one, else picoseconds.
	r.vcd.Timescale = "1ps"
	if period%(2*wave.NS) == 0 {
		r.vcd.Timescale, r.step = "1ns", uint64(period/wave.NS)
	}
	seen := map[string]bool{}
	nl := s.Netlist()
	if name, ok := nl.ClockName(); ok {
		r.clk = r.vcd.Var([]string{"top"}, name, 1)
		seen["top."+name] = true
	}
	codes := map[string]string{} // the same bits: one code
	for _, wt := range watches {
		if seen[wt.Path] {
			continue
		}
		seen[wt.Path] = true
		scope, name := SplitPath(wt.Path)
		if s.IsClock(wt) {
			if r.clk != "" {
				r.vcd.Alias(scope, name, 1, r.clk)
			}
			continue
		}
		key := keyOf(wt)
		if code, ok := codes[key]; ok {
			r.vcd.Alias(scope, name, wt.Width, code)
			continue
		}
		code := r.vcd.Var(scope, name, wt.Width)
		codes[key] = code
		r.items = append(r.items, item{code, wt})
	}
	return r
}

func keyOf(w sim.Watch) string {
	switch {
	case w.Mem != nil:
		return fmt.Sprintf("cell %s %d", w.MemAt, w.Cell)
	case w.Op.Sig < 0:
		return fmt.Sprintf("const %d %d", w.Op.Width, w.Op.Const)
	}
	return fmt.Sprintf("bits %d %d %d", w.Op.Sig, w.Op.Lo, w.Op.Width)
}

// Sample records the values after the logic settled. The first sample
// writes the header and the first value of every waveform.
func (r *Recorder) Sample() {
	t := uint64(r.samples) * r.step
	first := !r.started
	if first {
		comment := fmt.Sprintf("mhdl trace of %s: one cycle is %s", r.sim.Netlist().Top, r.period.Text())
		if name, ok := r.sim.Netlist().ClockName(); ok {
			comment += fmt.Sprintf("; %s rises at each clock edge", name)
		}
		r.vcd.Start(comment)
		r.started = true
		r.vcd.Time(0)
		r.vcd.Begin()
	} else {
		r.vcd.Time(t)
	}
	r.clock(b2u(r.edged), first)
	for _, it := range r.items {
		r.vcd.Value(it.code, it.w.Width, r.sim.Value(it.w), first)
	}
	if first {
		r.vcd.End()
	}
	if r.edged && r.clk != "" {
		r.vcd.Time(t + r.step/2)
		r.clock(0, false)
	}
	r.edged = false
	r.samples++
}

func (r *Recorder) clock(v uint64, force bool) {
	if r.clk != "" {
		r.vcd.Value(r.clk, 1, v, force)
	}
}

// Edge records that a clock edge happened.
func (r *Recorder) Edge() { r.edged = true }

// Close ends the trace: what a last clock edge changed, and a last time
// stamp, so that the last cycle shows in full. It does not close w.
func (r *Recorder) Close() error {
	if !r.started {
		r.Sample()
	}
	t := uint64(r.samples) * r.step
	r.vcd.Time(t)
	if r.edged {
		r.clock(1, false)
		for _, it := range r.items {
			r.vcd.Value(it.code, it.w.Width, r.sim.Value(it.w), false)
		}
		if r.clk != "" {
			r.vcd.Time(t + r.step/2)
			r.clock(0, false)
		}
	}
	return r.vcd.Flush()
}

func b2u(b bool) uint64 {
	if b {
		return 1
	}
	return 0
}
