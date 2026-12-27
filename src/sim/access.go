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
// reaches a simulation: it sets values (Settings), drives an input with a
// waveform (Drive) or compares a value (Expect, ExpectCell), each by path.
// The rules are here, once: what a path may name, that the tool drives the
// clock, that a value fits, that a hardwired cell keeps its value, that a
// place gets one value. A caller parses its own syntax, and adds to an
// error what it was reading and its own advice.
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

// topInput returns the input of the top chip that path names, by the
// input's own name: a pin that an input feeds is not the input.
func (s *Sim) topInput(path string) (Watch, error) {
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

// Settings is one list of values from outside, such as the --set flags of a
// command or the "set" of a vector. Each value applies at once, but no
// place takes two values in one list, whatever names the list gives it.
//
// A setting is not a circuit write: --changes does not show it. An input
// holds the value until it is set again; the circuit may write a cell at
// the next edge.
type Settings struct {
	sim   *Sim
	given map[place]string // the name that gave each place its value
}

// place is a top input, by its path, or a cell of a memory.
type place struct {
	path string
	cell int // -1 for an input
}

func placeOf(w Watch) place {
	if w.Mem == nil {
		return place{w.Path, -1}
	}
	return place{w.MemAt, w.Cell}
}

// Settings starts a list of values.
func (s *Sim) Settings() *Settings {
	return &Settings{sim: s, given: map[place]string{}}
}

// Path sets the top input or the memory cell that path names.
func (l *Settings) Path(path string, v uint64) error {
	w, err := l.sim.topInput(path)
	if err != nil {
		if err.(*AccessError).Reason == IsClock {
			return err
		}
		w, err = l.sim.Cell(path)
		if err == errNoCell {
			return invalid("'%s' is neither an input of the top chip nor a memory cell", path)
		}
	}
	if err != nil {
		return err
	}
	return l.set(path, w, v)
}

// Cell sets one cell of the memory at path. key is a cell name or a number
// read as an address.
func (l *Settings) Cell(path, key string, v uint64) error {
	w, err := l.sim.cellOf(path, key)
	if err != nil {
		return err
	}
	return l.set(w.Path, w, v)
}

// GivesInput reports whether the list gives a value to the top input that
// path names.
func (l *Settings) GivesInput(path string) bool {
	in, err := l.sim.topInput(path)
	return err == nil && l.given[placeOf(in)] != ""
}

func (l *Settings) set(name string, w Watch, v uint64) error {
	switch prev := l.given[placeOf(w)]; prev {
	case "":
	case name:
		return invalid("'%s' is given twice", name)
	default:
		return invalid("'%s' is given twice, also as '%s'", name, prev)
	}
	if err := fits(name, w, v); err != nil {
		return err
	}
	if w.Mem == nil {
		l.sim.Set(w.Op, v)
	} else {
		lm, err := loadable(name, w.Mem)
		if err != nil {
			return err
		}
		if !builtin.Put(lm, w.Cell, v) {
			return invalid("'%s' is hardwired to %d, so it cannot be set to %d", name, w.Mem.Peek(w.Cell), v)
		}
	}
	l.given[placeOf(w)] = name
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
	in, err := s.topInput(path)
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

// Expect prepares the comparison of the signal, the pin of a built-in or
// the memory cell that path names.
func (s *Sim) Expect(path string, want uint64) (Expectation, error) {
	var w Watch
	if op, ok := s.nl.Lookup(path); ok {
		w = Watch{Path: elab.FullPath(path), Width: op.Width, Op: op}
		if s.IsClock(w) {
			return Expectation{}, &AccessError{IsClock, fmt.Sprintf("'%s' is the clock, which has no value during a cycle", path)}
		}
		if s.discarded(path) {
			return Expectation{}, invalid("'%s' is connected to _, so it has no value", path)
		}
	} else {
		var err error
		w, err = s.Cell(path)
		if err == errNoCell {
			return Expectation{}, invalid("'%s' is neither a signal nor a memory cell of %s", path, s.nl.Top)
		}
		if err != nil {
			return Expectation{}, err
		}
	}
	return s.expect(path, w, want)
}

// ExpectCell prepares the comparison of one cell of the memory at path. key
// is a cell name or a number read as an address.
func (s *Sim) ExpectCell(path, key string, want uint64) (Expectation, error) {
	w, err := s.cellOf(path, key)
	if err != nil {
		return Expectation{}, err
	}
	return s.expect(w.Path, w, want)
}

func (s *Sim) expect(name string, w Watch, want uint64) (Expectation, error) {
	if err := fits(name, w, want); err != nil {
		return Expectation{}, err
	}
	return Expectation{w, want, s}, nil
}

// errNoCell is the error of Cell for a name that is no memory cell. The
// caller says what else the name could have been.
var errNoCell = errors.New("not a memory cell")

// Cell finds the memory cell that name gives: the path of a one-cell memory,
// such as top.pcReg, or PATH.LABEL[KEY], such as top.rf.r[$t0] or
// top.dmem.w[0x10010004]. KEY is a cell name or a number read as an address.
func (s *Sim) Cell(name string) (Watch, error) {
	if m, ok := s.Memory(name); ok {
		if l := m.Layout(); l.Depth != 1 {
			return Watch{}, invalid("'%s' has %d cells: name one, as in %s[%s]", name, l.Depth, l.CellPrefix(name), l.FormatAddr(l.Base))
		}
		return cellAt(name, m, 0, ""), nil
	}
	if at, _, key, ok := s.cellParts(name); ok {
		w, err := s.cellOf(at, key)
		if err != nil {
			return Watch{}, invalid("'%s': %v", name, err)
		}
		return w, nil
	}
	return Watch{}, errNoCell
}

// cellOf returns the cell that key names in the memory at path.
func (s *Sim) cellOf(path, key string) (Watch, error) {
	m, err := s.FindMemory(path)
	if err != nil {
		return Watch{}, err
	}
	i, err := m.Layout().Lookup(key)
	if err != nil {
		return Watch{}, err
	}
	return cellAt(path, m, i, key), nil
}

// cellAt returns cell i of the memory m at path, with key as its name.
func cellAt(path string, m builtin.Memory, i int, key string) Watch {
	l, at := m.Layout(), elab.FullPath(path)
	w := Watch{Path: at, Width: l.Width, Mem: m, MemAt: at, Cell: i}
	if l.Depth != 1 {
		w.Path = l.CellPrefix(at) + "[" + key + "]"
	}
	return w
}

func fits(name string, w Watch, v uint64) error {
	switch {
	case builtin.Fits(v, w.Width):
		return nil
	case w.Mem != nil:
		return invalid("%d does not fit in '%s', a cell of %s", v, name, diag.Count(w.Width, "bit"))
	}
	return invalid("%d does not fit in '%s', which has %s", v, name, diag.Count(w.Width, "bit"))
}
