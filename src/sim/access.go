package sim

import (
	"errors"
	"fmt"

	"github.com/ideras/mhdl/builtin"
	"github.com/ideras/mhdl/diag"
	"github.com/ideras/mhdl/elab"
	"github.com/ideras/mhdl/wave"
)

// This file is how a test, a flag or anything else outside the circuit
// reaches a simulation: it sets a value (SetPath, SetCell), drives an input
// with a waveform (Drive) or compares a value (Expect, ExpectCell), each by
// path. The rules are here, once: what a path may name, that the tool
// drives the clock, that a value fits, that a hardwired cell keeps its
// value. A caller parses its own syntax, and adds to an error what it was
// reading and its own advice.
//
// One name may be both a signal and a memory: top.value, for a reg, is its
// signal and the one-cell memory that holds it. Comparing reads the signal;
// setting takes a top input first, and then a cell.

// AccessError is a mistake in what the outside asks of a simulation.
type AccessError struct {
	Reason Reason
	Msg    string
}

func (e *AccessError) Error() string { return e.Msg }

// Reason tells apart the mistakes for which a caller has advice of its own,
// such as the flag that sets the length of a cycle.
type Reason int

const (
	Invalid Reason = iota // the message says it all
	IsClock               // the path is the clock, which the tool drives
	PastEnd               // a waveform changes after the run has ended
)

// Advise adds to err what the caller can do about it, when err is an
// AccessError whose reason has an entry in advice.
func Advise(err error, advice map[Reason]string) error {
	var ae *AccessError
	if errors.As(err, &ae) && advice[ae.Reason] != "" {
		return fmt.Errorf("%w%s", err, advice[ae.Reason])
	}
	return err
}

func invalid(format string, args ...any) error {
	return &AccessError{Msg: fmt.Sprintf(format, args...)}
}

// TopInput returns the input of the top chip that path names, by the
// input's own name: a pin that an input feeds is not the input.
func (s *Sim) TopInput(path string) (Watch, error) {
	if op, ok := s.nl.Lookup(path); ok && s.IsClock(Watch{Op: op}) {
		return Watch{}, &AccessError{IsClock, fmt.Sprintf("'%s' is the clock of %s", path, s.nl.Top)}
	}
	full := elab.FullPath(path)
	for _, i := range s.nl.Inputs {
		if s.nl.Signals[i].Path == full {
			return s.SignalWatch(i), nil
		}
	}
	return Watch{}, invalid("'%s' is not an input of %s", path, s.nl.Top)
}

// SetPath sets the top input or the memory cell that path names. It is not
// a circuit write: --changes does not show it. An input holds the value
// until it is set again; the circuit may write the cell at the next edge.
func (s *Sim) SetPath(path string, v uint64) error {
	in, err := s.TopInput(path)
	if err == nil {
		if err := fits(path, in, v); err != nil {
			return err
		}
		s.Set(in.Op, v)
		return nil
	}
	if err.(*AccessError).Reason == IsClock {
		return err
	}
	m, i, err := s.Cell(path)
	if err != nil {
		return err
	}
	return setCell(path, m, i, v)
}

// SetCell sets one cell of the memory at path. key is a cell name or a
// number read as an address.
func (s *Sim) SetCell(path, key string, v uint64) error {
	m, i, err := s.cellOf(path, key)
	if err != nil {
		return err
	}
	return setCell(cellPath(path, key, m), m, i, v)
}

func setCell(name string, m builtin.Memory, i int, v uint64) error {
	lm, err := loadable(name, m)
	if err != nil {
		return err
	}
	if err := fits(name, Watch{Width: m.Layout().Width, Mem: m}, v); err != nil {
		return err
	}
	if !builtin.Put(lm, i, v) {
		return invalid("'%s' is hardwired to %d, so it cannot be set to %d", name, m.Peek(i), v)
	}
	return nil
}

// Loadable returns the memory at path, for a caller that fills it from a
// file.
func (s *Sim) Loadable(path string) (builtin.Loadable, error) {
	m, err := s.FindMemory(path)
	if err != nil {
		return nil, err
	}
	return loadable(path, m)
}

func loadable(name string, m builtin.Memory) (builtin.Loadable, error) {
	if lm, ok := m.(builtin.Loadable); ok {
		return lm, nil
	}
	return nil, invalid("'%s' cannot be set from outside the circuit", name)
}

// Drive adds to inputs the waveform of the top input that path names, for a
// run of at most cycles cycles.
func (s *Sim) Drive(inputs []Input, path string, points []wave.Point, period wave.Time, cycles int) ([]Input, error) {
	in, err := s.TopInput(path)
	if err != nil {
		return nil, err
	}
	for _, prev := range inputs {
		if prev.Op == in.Op {
			return nil, invalid("'%s' is driven twice: give all its changes together", in.Name())
		}
	}
	w, err := wave.New(points, period, in.Width)
	if err != nil {
		return nil, err
	}
	if last := w.Last(); last > 0 && last >= cycles {
		end := "the run stops at its ceiling of " + diag.Count(cycles, "cycle")
		if cycles == 0 {
			end = "a run of 0 cycles only settles the logic once"
		}
		return nil, &AccessError{PastEnd, fmt.Sprintf("'%s' is cycle %d, but %s", points[len(points)-1].Key, last, end)}
	}
	return append(inputs, Input{Op: in.Op, Wave: w}), nil
}

// Expectation is a value that a signal or a cell should have.
type Expectation struct {
	Watch Watch
	Want  uint64
	sim   *Sim
}

// Holds reports whether the value is the wanted one now.
func (e Expectation) Holds() bool { return e.sim.Value(e.Watch) == e.Want }

// Texts returns the wanted value and the present one, as the tool prints
// them.
func (e Expectation) Texts() (want, got string) {
	return Format(e.Want, e.Watch.Width), Format(e.sim.Value(e.Watch), e.Watch.Width)
}

// Expect prepares the comparison of the signal, or the pin of a built-in,
// that path names.
func (s *Sim) Expect(path string, want uint64) (Expectation, error) {
	op, ok := s.nl.Lookup(path)
	if !ok {
		return Expectation{}, invalid("'%s' is not a signal of %s", path, s.nl.Top)
	}
	w := Watch{Path: elab.FullPath(path), Width: op.Width, Op: op}
	if s.IsClock(w) {
		return Expectation{}, &AccessError{IsClock, fmt.Sprintf("'%s' is the clock, which has no value during a cycle", path)}
	}
	if err := fits(path, w, want); err != nil {
		return Expectation{}, err
	}
	return Expectation{w, want, s}, nil
}

// ExpectCell prepares the comparison of one cell of the memory at path. key
// is a cell name or a number read as an address.
func (s *Sim) ExpectCell(path, key string, want uint64) (Expectation, error) {
	m, i, err := s.cellOf(path, key)
	if err != nil {
		return Expectation{}, err
	}
	full := elab.FullPath(path)
	w := Watch{Path: cellPath(full, key, m), Width: m.Layout().Width, Mem: m, MemAt: full, Cell: i}
	if err := fits(path, w, want); err != nil {
		return Expectation{}, err
	}
	return Expectation{w, want, s}, nil
}

func (s *Sim) cellOf(path, key string) (builtin.Memory, int, error) {
	m, err := s.FindMemory(path)
	if err != nil {
		return nil, 0, err
	}
	i, err := m.Layout().Lookup(key)
	return m, i, err
}

// cellPath is the path of a cell as the outside wrote it: top.rf.r[$t0], or
// the path of the memory when it has one cell.
func cellPath(path, key string, m builtin.Memory) string {
	l := m.Layout()
	if l.Depth == 1 {
		return path
	}
	return l.CellPrefix(path) + "[" + key + "]"
}

func fits(name string, w Watch, v uint64) error {
	switch {
	case builtin.Fits(v, w.Width):
		return nil
	case w.Mem != nil:
		return invalid("%d does not fit in a cell of %s", v, diag.Count(w.Width, "bit"))
	}
	return invalid("%d does not fit in '%s', which has %s", v, name, diag.Count(w.Width, "bit"))
}
