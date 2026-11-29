package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/ideras/mhdl/builtin"
	"github.com/ideras/mhdl/diag"
	"github.com/ideras/mhdl/sim"
	"github.com/ideras/mhdl/source"
	"github.com/ideras/mhdl/trace"
	"github.com/ideras/mhdl/wave"
)

// watchFlag is one entry of --watch: a path or pattern, and a view.
type watchFlag struct {
	path string
	view string // the name of a view, "" for hex
}

// column is one column of a table: the top chip's ports, the probes, then
// the watches.
type column struct {
	name  string // "aluY", "aluY:signed"
	w     sim.Watch
	view  view
	width int // of the printed text
}

func newColumn(w sim.Watch, v view) column {
	name := w.Name() + v.suffix()
	return column{name: name, w: w, view: v, width: max(len(name), v.widest(w.Width))}
}

// defaultColumns are the top chip's ports, then every probed signal.
func defaultColumns(sm *sim.Sim) []column {
	nl := sm.Netlist()
	var cols []column
	for _, i := range append(append([]int{}, nl.Inputs...), nl.Outputs...) {
		cols = append(cols, newColumn(sm.SignalWatch(i), view{}))
	}
	for _, p := range nl.Probes {
		cols = append(cols, newColumn(sim.Watch{Path: "top." + p.Name, Width: p.Op.Width, Op: p.Op}, view{}))
	}
	return cols
}

// watchedColumns resolves --watch. A path that matches nothing is warning
// W002, and the run goes on.
func (s *session) watchedColumns(sm *sim.Sim) []column {
	var cols []column
	for _, wf := range s.opts.watches {
		ws, err := sm.Resolve(wf.path)
		if err != nil {
			d := diag.Warningf("W002", source.Span{}, "--watch %v", err)
			var pe *sim.PathError
			if errors.As(err, &pe) && pe.Help != "" {
				d.WithHelp("%s", pe.Help)
			}
			s.diags = append(s.diags, d)
			continue
		}
		clocks := 0
		for _, w := range ws {
			cols = append(cols, newColumn(w, s.view(wf.view)))
			if sm.IsClock(w) {
				clocks++
			}
		}
		if clocks == len(ws) && s.opts.trace == "" {
			s.diags = append(s.diags, diag.Warningf("W002", source.Span{}, "--watch '%s' is the clock, which has no value during a cycle", wf.path).
				WithHelp("the cycle column counts the clock's edges, and a trace (--trace FILE) draws it"))
		}
	}
	return cols
}

// withoutClock leaves the clock out of a table: it has no value during a
// cycle. Traces draw it.
func withoutClock(sm *sim.Sim, cols []column) []column {
	var out []column
	for _, c := range cols {
		if !sm.IsClock(c.w) {
			out = append(out, c)
		}
	}
	return out
}

// dedup keeps the first column of each name.
func dedup(cols []column) []column {
	var out []column
	seen := map[string]bool{}
	for _, c := range cols {
		if !seen[c.name] {
			seen[c.name] = true
			out = append(out, c)
		}
	}
	return out
}

func header(cols []column) []string {
	h := []string{"cycle"}
	for _, c := range cols {
		h = append(h, c.name)
	}
	return h
}

func row(sm *sim.Sim, cols []column, cycle int) []string {
	r := []string{strconv.Itoa(cycle)}
	for _, c := range cols {
		r = append(r, c.view.format(sm.Value(c.w), c.w.Width, ""))
	}
	return r
}

func printRow(w io.Writer, cells []string, cols []column) {
	var b strings.Builder
	fmt.Fprintf(&b, "%-6s", cells[0])
	for i, c := range cols {
		fmt.Fprintf(&b, "  %-*s", c.width, cells[i+1])
	}
	fmt.Fprintln(w, strings.TrimRight(b.String(), " "))
}

// rawValues are the values of a row as JSON carries them: hex, by name.
func rawValues(sm *sim.Sim, cols []column) map[string]string {
	vals := map[string]string{}
	for _, c := range cols {
		vals[c.w.Name()] = sim.Format(sm.Value(c.w), c.w.Width)
	}
	return vals
}

// cellText names a cell for --changes and JSON: its name, else its address
// in a memory whose addresses are not cell numbers, else its label. A
// one-cell memory needs none.
func cellText(m builtin.Memory, path string, i int) string {
	l := m.Layout()
	switch {
	case l.Depth == 1:
		return ""
	case i < len(l.Names) && l.Names[i] != "":
		return l.Names[i]
	case !l.Indexed():
		return l.FormatAddr(l.Addr(i))
	}
	return fmt.Sprintf("%s[%d]", l.CellLabel(path), i)
}

// change is one line of --changes.
type change struct {
	Cycle  int    `json:"cycle"`
	Memory string `json:"memory"`
	Cell   string `json:"cell,omitempty"`
	From   string `json:"from"`
	To     string `json:"to"`
}

func newChange(sm *sim.Sim, path string, cell int, prev, next uint64) change {
	m, _ := sm.Memory(path)
	w := m.Layout().Width
	return change{Cycle: sm.Cycle(), Memory: path, Cell: cellText(m, path, cell), From: sim.Format(prev, w), To: sim.Format(next, w)}
}

// String is the text form: "cycle 2  top.rf  $t2  0x00000000 -> 0x0000000f".
func (c change) String() string {
	parts := []string{fmt.Sprintf("cycle %d", c.Cycle), c.Memory}
	if c.Cell != "" {
		parts = append(parts, c.Cell)
	}
	return strings.Join(append(parts, c.From+" -> "+c.To), "  ")
}

// openTrace starts --trace: the default columns (or, with --trace-all,
// every signal and pin), then the watches.
func (s *session) openTrace(sm *sim.Sim, watched []column, period wave.Time) (*trace.Recorder, func() error, error) {
	var ws []sim.Watch
	if s.opts.traceAll {
		ws = sm.Everything()
	} else {
		for _, c := range defaultColumns(sm) {
			ws = append(ws, c.w)
		}
	}
	for _, c := range watched {
		ws = append(ws, c.w)
	}
	f, err := os.Create(s.opts.trace)
	if err != nil {
		return nil, nil, fmt.Errorf("--trace: cannot write '%s': %v", s.opts.trace, unwrapPath(err))
	}
	rec := trace.NewRecorder(f, sm, ws, period)
	return rec, func() error {
		err := rec.Close()
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			return fmt.Errorf("--trace: cannot write '%s': %v", s.opts.trace, unwrapPath(err))
		}
		return nil
	}, nil
}

// runJSON is the document of mhdl run --json.
type runJSON struct {
	OK       bool              `json:"ok"`
	Stop     string            `json:"stop,omitempty"` // settled, fixed-point, until, cycle-limit, timeout, fault
	Cycles   int               `json:"cycles"`
	Period   string            `json:"period,omitempty"` // the length of a cycle: "10ns"
	Time     string            `json:"time,omitempty"`   // the time the cycles take: "120ns"
	Error    string            `json:"error,omitempty"`
	Errors   []diag.Record     `json:"errors"`
	Warnings []diag.Record     `json:"warnings"`
	Signals  map[string]string `json:"signals,omitempty"` // the last row
	State    map[string]any    `json:"state,omitempty"`   // every memory the circuit can write
	Rows     []jsonRow         `json:"rows,omitempty"`    // with --table or --watch
	Changes  []change          `json:"changes,omitempty"` // with --changes
	Dumps    map[string]any    `json:"dumps,omitempty"`   // --dump without =FILE
}

type jsonRow struct {
	Cycle  int               `json:"cycle"`
	Values map[string]string `json:"values"`
}

var stopNames = map[sim.Stop]string{
	sim.Settled: "settled", sim.FixedPoint: "fixed-point", sim.Until: "until",
	sim.CycleLimit: "cycle-limit", sim.TimedOut: "timeout", sim.Faulted: "fault",
}

// memoryJSON is a memory in the shape of a test spec's expect.state: a
// value for a one-cell memory, else an object from cell names or addresses
// to values. With nonZero, cells that hold 0 are left out.
func memoryJSON(m builtin.Memory, first, n int, nonZero bool) any {
	l := m.Layout()
	if l.Depth == 1 {
		return sim.Format(m.Peek(0), l.Width)
	}
	cells := map[string]string{}
	for i := first; i < first+n; i++ {
		v := m.Peek(i)
		if v == 0 && nonZero {
			continue
		}
		key := l.FormatAddr(l.Addr(i))
		if i < len(l.Names) && l.Names[i] != "" {
			key = l.Names[i]
		}
		cells[key] = sim.Format(v, l.Width)
	}
	return cells
}

// finalState is every memory the circuit can write (not the ROMs, whose
// contents are the program), without the cells that hold 0.
func finalState(sm *sim.Sim) map[string]any {
	state := map[string]any{}
	for _, p := range sm.Memories() {
		m, _ := sm.Memory(p)
		if _, ok := m.(builtin.Clocked); ok {
			state[p] = memoryJSON(m, 0, m.Layout().Depth, true)
		}
	}
	return state
}

func unwrapPath(err error) error {
	if pe, ok := err.(*os.PathError); ok {
		return pe.Err
	}
	return err
}
