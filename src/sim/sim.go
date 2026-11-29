// Package sim simulates a netlist, one clock cycle at a time.
//
// A cycle has three steps, as in the language spec: settle (evaluate every
// chip once, in netlist order, from the current state), sample (the caller
// records values), and edge (every clocked chip takes the values seen while
// settling). No Tick writes a signal, so the order of ticks never matters.
package sim

import (
	"fmt"
	"strings"
	"time"

	"github.com/ideras/mhdl/builtin"
	"github.com/ideras/mhdl/diag"
	"github.com/ideras/mhdl/elab"
	"github.com/ideras/mhdl/wave"
)

// DefaultMaxCells is the storage budget of a design (E051 past it).
const DefaultMaxCells = 1 << 22

// Options configure a simulation.
type Options struct {
	Strict   bool // an out-of-range memory access is a fault
	MaxCells int  // the storage budget; 0 means DefaultMaxCells
	// OnWrite, when set, is called for every cell a circuit write changes.
	OnWrite func(path string, cell int, prev, next uint64)
}

// Sim is a running simulation of one netlist.
type Sim struct {
	nl       *elab.Netlist
	opts     Options
	vals     []uint64
	nodes    []*node
	clocked  []*node
	memories map[string]builtin.Memory
	memPaths []string
	memChips map[string]string // the chip of each memory, for messages
	pins     []pin             // the pins of every built-in, built on first use
	cells    int
	faults   []string
	cycle    int
}

type node struct {
	comp    builtin.Component // nil for a copy
	clk     builtin.Clocked
	in, out []elab.Operand
	inBuf   []uint64
	outBuf  []uint64
}

// Build creates every chip of the netlist in its power-on state, with the
// design's names and init statements applied. Running out of storage budget
// is E051, reported at the chip that asked; a problem with names or init is
// E053 or E054.
func Build(nl *elab.Netlist, opts Options) (*Sim, diag.List) {
	if opts.MaxCells == 0 {
		opts.MaxCells = DefaultMaxCells
	}
	s := &Sim{nl: nl, opts: opts, vals: make([]uint64, len(nl.Signals)),
		memories: map[string]builtin.Memory{}, memChips: map[string]string{}}
	for _, n := range nl.Nodes {
		nd := &node{in: n.Inputs, out: n.Outputs, inBuf: make([]uint64, len(n.Inputs)), outBuf: make([]uint64, len(n.Outputs))}
		if n.Spec != nil {
			c, err := n.Spec.New(n.Params, &env{s: s, path: n.Path})
			if err != nil {
				code := "E050"
				if _, ok := err.(budgetError); ok {
					code = "E051"
				}
				d := diag.Errorf(code, n.Span, "%v", err)
				if code == "E051" {
					d.WithHelp("the memories of a design may hold %s cells in all; give this one a smaller DEPTH", thousands(s.opts.MaxCells))
				}
				return nil, diag.List{d}
			}
			nd.comp = c
			if clk, ok := c.(builtin.Clocked); ok {
				nd.clk = clk
				s.clocked = append(s.clocked, nd)
			}
			if m, ok := c.(builtin.Memory); ok {
				s.memories[n.Path] = m
				s.memPaths = append(s.memPaths, n.Path)
				s.memChips[n.Path] = n.Spec.Name
			}
		}
		s.nodes = append(s.nodes, nd)
	}
	if diags := s.applyMems(); len(diags) > 0 {
		return nil, diags
	}
	return s, nil
}

// Netlist returns the netlist being simulated.
func (s *Sim) Netlist() *elab.Netlist { return s.nl }

// Cycle returns the number of clock edges so far.
func (s *Sim) Cycle() int { return s.cycle }

// Get returns the current value of an operand.
func (s *Sim) Get(o elab.Operand) uint64 {
	if o.Sig < 0 {
		return o.Const
	}
	return s.vals[o.Sig] >> o.Lo & builtin.Mask(o.Width)
}

// Set changes the bits of an operand, masked to its width. Setting a top
// input holds the value until it is set again.
func (s *Sim) Set(o elab.Operand, v uint64) {
	if o.Sig < 0 {
		return
	}
	m := builtin.Mask(o.Width) << o.Lo
	s.vals[o.Sig] = s.vals[o.Sig]&^m | v<<o.Lo&m
}

// Settle evaluates every chip once, in order, from the current state.
func (s *Sim) Settle() {
	for _, n := range s.nodes {
		for i, o := range n.in {
			n.inBuf[i] = s.Get(o)
		}
		if n.comp == nil {
			s.Set(n.out[0], n.inBuf[0])
			continue
		}
		n.comp.Eval(n.inBuf, n.outBuf)
		for i, o := range n.out {
			s.Set(o, n.outBuf[i])
		}
	}
}

// Edge applies one clock edge and reports whether any state changed.
func (s *Sim) Edge() (changed bool) {
	for _, n := range s.clocked {
		for i, o := range n.in {
			n.inBuf[i] = s.Get(o)
		}
		if n.clk.Tick(n.inBuf) {
			changed = true
		}
	}
	s.cycle++
	return changed
}

// Fault returns the first runtime fault, such as an out-of-range access
// under --strict, or nil.
func (s *Sim) Fault() error {
	if len(s.faults) == 0 {
		return nil
	}
	return fmt.Errorf("%s", s.faults[0])
}

// Memory returns the memory of the instance at path ("top.pcReg", or
// "pcReg" below the top chip).
func (s *Sim) Memory(path string) (builtin.Memory, bool) {
	if !strings.HasPrefix(path, "top.") && path != "top" {
		path = "top." + path
	}
	m, ok := s.memories[path]
	return m, ok
}

// Memories returns the paths of every memory, in netlist order.
func (s *Sim) Memories() []string { return s.memPaths }

// FindMemory returns the memory at path, or an error that lists the
// memories of the design.
func (s *Sim) FindMemory(path string) (builtin.Memory, error) {
	if m, ok := s.Memory(path); ok {
		return m, nil
	}
	return nil, fmt.Errorf("'%s' is not a memory of %s (%s)", path, s.nl.Top, s.describeMemories())
}

func (s *Sim) describeMemories() string {
	if len(s.memPaths) == 0 {
		return "it has no memories"
	}
	var parts []string
	for _, p := range s.memPaths {
		parts = append(parts, fmt.Sprintf("%s (%s)", p, s.memChips[p]))
	}
	return "its memories: " + strings.Join(parts, ", ")
}

// Cell finds the memory cell that name gives: the path of a one-cell memory,
// such as top.pcReg, or PATH.LABEL[KEY], such as top.rf.r[$t0] or
// top.dmem.w[4]. KEY is a cell name or a number read as an address.
func (s *Sim) Cell(name string) (builtin.Memory, int, error) {
	if m, ok := s.Memory(name); ok {
		if l := m.Layout(); l.Depth != 1 {
			return nil, 0, fmt.Errorf("'%s' has %d cells: name one, as in %s[0]", name, l.Depth, l.CellPrefix(name))
		}
		return m, 0, nil
	}
	if _, m, key, ok := s.cellParts(name); ok {
		i, err := m.Layout().Lookup(key)
		return m, i, err
	}
	return nil, 0, fmt.Errorf("'%s' is neither an input of the top chip nor a memory cell", name)
}

// cellParts splits PATH.LABEL[KEY] into the memory at PATH and KEY, if PATH
// is a memory whose cells have that label, or PATH[KEY], if PATH is a
// memory whose cells its own path names (a register array).
func (s *Sim) cellParts(name string) (string, builtin.Memory, string, bool) {
	open := strings.LastIndex(name, "[")
	if open <= 0 || !strings.HasSuffix(name, "]") {
		return "", nil, "", false
	}
	prefix, key := name[:open], name[open+1:len(name)-1]
	if m, ok := s.Memory(prefix); ok && m.Layout().Cell == "" && m.Layout().Depth > 1 {
		if !strings.HasPrefix(prefix, "top.") && prefix != "top" {
			prefix = "top." + prefix
		}
		return prefix, m, key, true
	}
	dot := strings.LastIndex(prefix, ".")
	if dot <= 0 {
		return "", nil, "", false
	}
	m, ok := s.Memory(prefix[:dot])
	if !ok || m.Layout().Cell != prefix[dot+1:] {
		return "", nil, "", false
	}
	if !strings.HasPrefix(prefix, "top.") && prefix != "top" {
		prefix = "top." + prefix
	}
	return prefix[:strings.LastIndex(prefix, ".")], m, key, true
}

// Stop says why a run ended.
type Stop int

const (
	Settled    Stop = iota // MaxCycles was 0: the logic settled once
	FixedPoint             // a cycle changed no state
	Until                  // the Until condition held
	CycleLimit             // MaxCycles cycles ran without stopping
	Faulted                // a runtime fault
	TimedOut               // the wall-clock limit
)

// Input is a top input that changes during a run: a waveform.
type Input struct {
	Op   elab.Operand
	Wave wave.Waveform
}

// RunOptions configure Run.
type RunOptions struct {
	MaxCycles  int     // 0 only settles the logic once
	Inputs     []Input // set at the start of the cycles their waveforms name
	HaltOnLoop bool    // stop at the first cycle that changes no state, after the last input change
	Until      func() bool
	Sample     func(cycle int) // called after each settle
	Edge       func(cycle int) // called after the clock edge of each cycle
	Timeout    time.Duration   // 0 means none
}

// Result is how a run ended.
type Result struct {
	Cycles int // clock cycles run
	Stop   Stop
}

// Run runs cycles until a stop condition. Afterwards the signals agree with
// the final state.
func (s *Sim) Run(o RunOptions) Result {
	sample := func(c int) {
		if o.Sample != nil {
			o.Sample(c)
		}
	}
	// A waveform changes its input at the start of a cycle, before the
	// logic settles. A run whose state stops changing before the last
	// change, as during a reset, is not finished.
	next := make([]int, len(o.Inputs))
	last := 0
	for _, in := range o.Inputs {
		last = max(last, in.Wave.Last())
	}
	drive := func(c int) {
		for i, in := range o.Inputs {
			if j := next[i]; j < len(in.Wave) && in.Wave[j].Cycle == c {
				s.Set(in.Op, in.Wave[j].Value)
				next[i]++
			}
		}
	}
	if o.MaxCycles == 0 {
		drive(0)
		s.Settle()
		if s.Fault() != nil {
			return Result{Stop: Faulted}
		}
		sample(0)
		return Result{Stop: Settled}
	}
	start := time.Now()
	for c := range o.MaxCycles {
		drive(c)
		s.Settle()
		if s.Fault() != nil {
			return Result{Cycles: c, Stop: Faulted}
		}
		sample(c)
		if o.Until != nil && o.Until() {
			return Result{Cycles: c + 1, Stop: Until}
		}
		changed := s.Edge()
		if o.Edge != nil {
			o.Edge(c)
		}
		if s.Fault() != nil {
			return Result{Cycles: c + 1, Stop: Faulted}
		}
		if !changed && o.HaltOnLoop && c >= last {
			return Result{Cycles: c + 1, Stop: FixedPoint}
		}
		if o.Timeout > 0 && c%1024 == 1023 && time.Since(start) > o.Timeout {
			s.Settle()
			return Result{Cycles: c + 1, Stop: TimedOut}
		}
	}
	s.Settle()
	return Result{Cycles: o.MaxCycles, Stop: CycleLimit}
}

// Format returns a value as the tool prints it: 0 or 1 for one bit, hex
// with a digit for every 4 bits otherwise.
func Format(v uint64, width int) string {
	if width == 1 {
		return fmt.Sprint(v)
	}
	return fmt.Sprintf("0x%0*x", (width+3)/4, v)
}

type budgetError struct{ max int }

func (e budgetError) Error() string {
	return fmt.Sprintf("memories need more than %s cells", thousands(e.max))
}

func thousands(n int) string {
	s := fmt.Sprint(n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}

// env is the builtin.Env of one chip.
type env struct {
	s    *Sim
	path string
}

func (e *env) Path() string { return e.path }
func (e *env) Strict() bool { return e.s.opts.Strict }

// Reserve takes cells from the budget. A negative count stands for a depth
// too large to count, so it is over budget too.
func (e *env) Reserve(cells int) error {
	if cells < 0 || cells > e.s.opts.MaxCells-e.s.cells {
		return budgetError{e.s.opts.MaxCells}
	}
	e.s.cells += cells
	return nil
}

func (e *env) Fault(format string, args ...any) {
	e.s.faults = append(e.s.faults, fmt.Sprintf("cycle %d: ", e.s.cycle)+fmt.Sprintf(format, args...))
}

func (e *env) Wrote(i int, prev, next uint64) {
	if e.s.opts.OnWrite != nil {
		e.s.opts.OnWrite(e.path, i, prev, next)
	}
}
