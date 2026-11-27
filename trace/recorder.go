package trace

import (
	"fmt"
	"io"

	"github.com/ideras/mhdl/sim"
)

// Recorder traces a list of watches of a simulation. Call Sample after the
// logic settles, Edge after each clock edge, and Close at the end.
type Recorder struct {
	vcd     *VCD
	sim     *sim.Sim
	items   []item
	clk     string
	samples int  // the samples written so far: the next one is at 10 ns * samples
	edged   bool // a clock edge came after the last sample
	started bool
}

// item is one waveform: a code and the watch whose value it shows.
type item struct {
	code string
	w    sim.Watch
}

// NewRecorder returns a recorder of the watches, which writes to w. Two
// watches of the same bits share one waveform, so a pin connected to a whole
// signal costs nothing. A watch whose path is already traced is left out.
func NewRecorder(w io.Writer, s *sim.Sim, watches []sim.Watch) *Recorder {
	r := &Recorder{vcd: NewVCD(w), sim: s}
	seen := map[string]bool{}
	codes := map[string]string{} // the same bits: one code
	for _, wt := range watches {
		if seen[wt.Path] {
			continue
		}
		seen[wt.Path] = true
		scope, name := SplitPath(wt.Path)
		key := keyOf(wt)
		if code, ok := codes[key]; ok {
			r.vcd.Alias(scope, name, wt.Width, code)
			continue
		}
		code := r.vcd.Var(scope, name, wt.Width)
		codes[key] = code
		r.items = append(r.items, item{code, wt})
	}
	clk := "clk"
	for seen["top."+clk] {
		clk += "_"
	}
	r.clk = r.vcd.Var([]string{"top"}, clk, 1)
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
	t := uint64(r.samples) * 10
	first := !r.started
	if first {
		r.vcd.Start(fmt.Sprintf("mhdl trace of %s: one cycle is 10 ns; clk rises at each clock edge", r.sim.Netlist().Top))
		r.started = true
		r.vcd.Time(0)
		r.vcd.Begin()
	} else {
		r.vcd.Time(t)
	}
	r.vcd.Value(r.clk, 1, b2u(r.edged), first)
	for _, it := range r.items {
		r.vcd.Value(it.code, it.w.Width, r.sim.Value(it.w), first)
	}
	if first {
		r.vcd.End()
	}
	if r.edged {
		r.vcd.Time(t + 5)
		r.vcd.Value(r.clk, 1, 0, false)
	}
	r.edged = false
	r.samples++
}

// Edge records that a clock edge happened.
func (r *Recorder) Edge() { r.edged = true }

// Close ends the trace: what a last clock edge changed, and a last time
// stamp, so that the last cycle shows in full. It does not close w.
func (r *Recorder) Close() error {
	if !r.started {
		r.Sample()
	}
	t := uint64(r.samples) * 10
	r.vcd.Time(t)
	if r.edged {
		r.vcd.Value(r.clk, 1, 1, false)
		for _, it := range r.items {
			r.vcd.Value(it.code, it.w.Width, r.sim.Value(it.w), false)
		}
		r.vcd.Time(t + 5)
		r.vcd.Value(r.clk, 1, 0, false)
	}
	return r.vcd.Flush()
}

func b2u(b bool) uint64 {
	if b {
		return 1
	}
	return 0
}
