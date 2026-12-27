// Package spec reads JSON test specs and runs them on a simulation.
//
// A chip test sets inputs, settles, compares outputs and applies clock
// edges, vector by vector. A run test runs the design until it stops, then
// checks the final signals and memories. The result has the shape of the
// spec's --json output, so the exam platform can use this package directly.
package spec

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/ideras/mhdl/builtin"
	"github.com/ideras/mhdl/diag"
	"github.com/ideras/mhdl/elab"
	"github.com/ideras/mhdl/memfile"
	"github.com/ideras/mhdl/sim"
	"github.com/ideras/mhdl/source"
	"github.com/ideras/mhdl/stdlib"
	"github.com/ideras/mhdl/wave"
)

// DefaultMaxCycles is the cycle ceiling of a run test without maxCycles.
const DefaultMaxCycles = 10_000

// File is a test spec.
type File struct {
	Kind            string                     `json:"kind"`
	Top             string                     `json:"top"`
	Files           []string                   `json:"files"`
	Lib             []string                   `json:"lib"`
	Allow           []string                   `json:"allow"`
	Vectors         []Vector                   `json:"vectors"`
	MaxCycles       int                        `json:"maxCycles"`
	AllowCycleLimit bool                       `json:"allowCycleLimit"`
	PeriodText      string                     `json:"period"` // the length of a cycle, "10ns"
	Drive           map[string]json.RawMessage `json:"drive"`  // a run test: the waveform of each input
	Init            map[string]json.RawMessage `json:"init"`
	Load            map[string]string          `json:"load"`
	Expect          *Expect                    `json:"expect"`

	Dir      string     `json:"-"` // the spec's directory
	Includes []string   `json:"-"` // the -I directories
	Std      stdlib.Dir `json:"-"` // where "std/NAME.hdl" in "files" is found

	period wave.Time
}

// Period returns the length of a cycle: the spec's "period", or 10 ns.
func (f *File) Period() wave.Time {
	if f.period == 0 {
		return wave.DefaultPeriod
	}
	return f.period
}

// Options configure Run.
type Options struct {
	Mem    memfile.Options // how to read memory files (--endian)
	Sample func()          // called after the logic settles, as for a row of a trace
	Edge   func()          // called after each clock edge
}

func (o Options) sample() {
	if o.Sample != nil {
		o.Sample()
	}
}

func (o Options) edge() {
	if o.Edge != nil {
		o.Edge()
	}
}

// Vector is one step of a chip test.
type Vector struct {
	Name   string           `json:"name"`
	Set    map[string]Value `json:"set"`
	Expect map[string]Value `json:"expect"`
	Tick   int              `json:"tick"`
}

// Expect is the final state a run test checks.
type Expect struct {
	Signals map[string]Value           `json:"signals"`
	State   map[string]json.RawMessage `json:"state"`
}

// Value is a number in a spec: a JSON number, or a string in decimal, hex
// (0x) or binary (0b), with optional '_' separators.
type Value struct{ V uint64 }

func (v *Value) UnmarshalJSON(data []byte) error {
	text := string(data)
	if strings.HasPrefix(text, `"`) {
		if err := json.Unmarshal(data, &text); err != nil {
			return err
		}
	}
	n, err := builtin.ParseUint(text)
	if err != nil {
		return fmt.Errorf("%s is not a non-negative integer", string(data))
	}
	v.V = n
	return nil
}

// Load reads a spec. includes are the -I directories: where the files it
// names are also looked for, and where they may be. std is where a design
// file named "std/NAME.hdl" is found when the spec's folder and the -I
// directories have none.
func Load(path string, includes []string, std stdlib.Dir) (*File, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	dec := json.NewDecoder(bytes.NewReader(source.TrimBOM(data)))
	dec.DisallowUnknownFields()
	f := &File{Dir: filepath.Dir(path), Includes: includes, Std: std}
	if err := dec.Decode(f); err != nil {
		return nil, fmt.Errorf("%s: %v", path, err)
	}
	switch f.Kind {
	case "chip", "run":
	case "":
		return nil, fmt.Errorf("%s: no \"kind\": use \"chip\" or \"run\"", path)
	default:
		return nil, fmt.Errorf("%s: unknown kind %q: use \"chip\" or \"run\"", path, f.Kind)
	}
	if f.PeriodText != "" {
		t, err := wave.ParsePeriod(f.PeriodText)
		if err != nil {
			return nil, fmt.Errorf("%s: \"period\": %v", path, err)
		}
		f.period = t
	}
	if f.Kind == "chip" && f.Drive != nil {
		return nil, fmt.Errorf("%s: \"drive\" is for run tests; a chip test sets its inputs in the vectors", path)
	}
	for _, p := range f.Files {
		if _, _, err := f.Design(p); err != nil {
			return nil, fmt.Errorf("%s: %v", path, err)
		}
	}
	return f, nil
}

// Path finds a file the spec names: next to the spec first, then in each -I
// directory in order, like #include "x.h" in gcc. ".." is allowed, but the
// file must be inside the spec's directory, the current directory or an -I
// directory, and absolute paths are rejected. A spec names memory files whose
// contents the results can show, so this keeps a spec from an untrusted
// source from reading other files of the grading machine.
func (f *File) Path(p string) (string, error) {
	path, found, err := f.lookup(p)
	if err != nil || found {
		return path, err
	}
	return "", f.notFound(p)
}

// Design finds a design file of "files", as Path does, except that a std
// name, such as "std/mips.hdl", that Path does not find is looked up in the
// std folder. Files of the std folder are part of the tool, so the limits of
// Path do not apply to them. name is what diagnostics show: the std name for
// a std file, else the path.
func (f *File) Design(p string) (name, path string, err error) {
	path, found, err := f.lookup(p)
	switch {
	case err != nil:
		return "", "", err
	case found:
		return path, path, nil
	case !stdlib.IsStd(p):
		return "", "", f.notFound(p)
	case f.Std.Off:
		return "", "", fmt.Errorf("%v (--no-std leaves out the std folder)", f.notFound(p))
	}
	path, err = f.Std.Resolve(p)
	if err != nil {
		return "", "", fmt.Errorf("cannot find %q: %v", p, err)
	}
	return filepath.ToSlash(filepath.Clean(p)), path, nil
}

// lookup looks for p next to the spec, then in the -I directories. found is
// false when no candidate exists.
func (f *File) lookup(p string) (path string, found bool, err error) {
	if filepath.IsAbs(p) {
		return "", false, fmt.Errorf("%q is an absolute path; paths in a spec are relative", p)
	}
	for _, dir := range append([]string{f.Dir}, f.Includes...) {
		candidate := filepath.Join(dir, p)
		if _, err := os.Stat(candidate); err != nil {
			continue
		}
		if !f.allowed(candidate) {
			return "", true, fmt.Errorf("%q is outside the spec's directory, the current directory and the -I directories", p)
		}
		return candidate, true, nil
	}
	return "", false, nil
}

func (f *File) notFound(p string) error {
	if len(f.Includes) == 0 {
		return fmt.Errorf("cannot find %q next to the spec", p)
	}
	return fmt.Errorf("cannot find %q next to the spec or in the -I directories", p)
}

func (f *File) allowed(path string) bool {
	target, err := realPath(path)
	if err != nil {
		return false
	}
	for _, root := range append([]string{f.Dir, "."}, f.Includes...) {
		r, err := realPath(root)
		if err != nil {
			continue
		}
		rel, err := filepath.Rel(r, target)
		if err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return true
		}
	}
	return false
}

// realPath returns the absolute path of p with symbolic links resolved, so
// that a link cannot lead outside the allowed directories. The path is made
// absolute first, so that the links above the current directory resolve
// too: on macOS /var is a link to /private/var, and on Windows a folder may
// have a short name (RUNNER~1).
func realPath(p string) (string, error) {
	abs, err := filepath.Abs(p)
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(abs)
}

// Result is the outcome of a spec, in the shape of the --json output.
type Result struct {
	OK      bool          `json:"ok"`
	Passed  int           `json:"passed"`
	Failed  int           `json:"failed"`
	Errors  []diag.Record `json:"errors"`
	Results []Case        `json:"results"`
}

// Case is the outcome of one vector, or of the final state of a run.
type Case struct {
	Name     string            `json:"name"`
	OK       bool              `json:"ok"`
	Expected map[string]string `json:"expected,omitempty"`
	Actual   map[string]string `json:"actual,omitempty"`
	Message  string            `json:"message,omitempty"`
}

// SpecError is a problem with the spec itself, such as a signal it names
// that the design does not have. The command line reports it with exit code 4.
type SpecError struct{ Msg string }

func (e *SpecError) Error() string { return e.Msg }

func specErr(format string, args ...any) error { return &SpecError{fmt.Sprintf(format, args...)} }

// RuntimeError is a fault during the run, such as an out-of-range access
// under --strict. The command line reports it with exit code 3.
type RuntimeError struct{ Msg string }

func (e *RuntimeError) Error() string { return e.Msg }

// Run runs the spec on a freshly built simulation.
func Run(f *File, s *sim.Sim, opt Options) (*Result, error) {
	if err := loadMemories(f, s, opt.Mem); err != nil {
		return nil, err
	}
	if err := initState(f, s); err != nil {
		return nil, err
	}
	var cases []Case
	var err error
	if f.Kind == "chip" {
		cases, err = runChip(f, s, opt)
	} else {
		cases, err = runRun(f, s, opt)
	}
	if err != nil {
		return nil, err
	}
	r := &Result{Errors: []diag.Record{}, Results: cases}
	for _, c := range cases {
		if c.OK {
			r.Passed++
		} else {
			r.Failed++
		}
	}
	r.OK = r.Failed == 0
	return r, nil
}

func runChip(f *File, s *sim.Sim, opt Options) ([]Case, error) {
	nl := s.Netlist()
	inputs := map[string]int{}
	for _, i := range nl.Inputs {
		inputs[nl.Signals[i].Name] = i
	}
	var cases []Case
	clock, hasClock := nl.ClockName()
	for vi, v := range f.Vectors {
		name := v.Name
		label := fmt.Sprintf("vector %q", name)
		if name == "" {
			name = fmt.Sprintf("vector %d", vi+1)
			label = name // unnamed: not `vector "vector 1"`, which says it twice
		}
		given := map[int]bool{}
		for _, k := range sortedKeys(v.Set) {
			i, ok := inputs[strings.TrimPrefix(k, "top.")]
			if hasClock && strings.TrimPrefix(k, "top.") == clock {
				return nil, specErr("%s sets '%s', the clock of %s: \"tick\" advances it", label, k, nl.Top)
			}
			if !ok {
				return nil, specErr("%s sets '%s', which is not an input of %s", label, k, nl.Top)
			}
			if given[i] {
				return nil, specErr("%s sets '%s' twice, as '%s' and '%s'", label, nl.Signals[i].Name, nl.Signals[i].Name, k)
			}
			given[i] = true
			w := nl.Signals[i].Width
			if !builtin.Fits(v.Set[k].V, w) {
				return nil, specErr("%s: %d does not fit in '%s', which has %s", label, v.Set[k].V, k, diag.Count(w, "bit"))
			}
			s.Set(elab.Operand{Sig: i, Width: w}, v.Set[k].V)
		}
		s.Settle()
		if err := s.Fault(); err != nil {
			return nil, &RuntimeError{err.Error()}
		}
		opt.sample()
		c, err := compareSignals(s, name, label, v.Expect)
		if err != nil {
			return nil, err
		}
		cases = append(cases, c)
		for t := range v.Tick {
			if t > 0 {
				s.Settle()
				opt.sample()
			}
			s.Edge()
			opt.edge()
			if err := s.Fault(); err != nil {
				return nil, &RuntimeError{err.Error()}
			}
		}
	}
	return cases, nil
}

func runRun(f *File, s *sim.Sim, opt Options) ([]Case, error) {
	max := f.MaxCycles
	if max == 0 {
		max = DefaultMaxCycles
	}
	inputs, err := driven(f, s, max)
	if err != nil {
		return nil, err
	}
	r := s.Run(sim.RunOptions{MaxCycles: max, Inputs: inputs, HaltOnLoop: true,
		Sample: func(int) { opt.sample() }, Edge: func(int) { opt.edge() }})
	if r.Stop == sim.Faulted {
		return nil, &RuntimeError{s.Fault().Error()}
	}
	c := Case{Name: "final state", OK: true, Expected: map[string]string{}, Actual: map[string]string{}}
	if f.Expect != nil {
		sc, err := compareSignals(s, c.Name, fmt.Sprintf("%q", c.Name), f.Expect.Signals)
		if err != nil {
			return nil, err
		}
		merge(&c, sc)
		for _, path := range sortedKeys(f.Expect.State) {
			mc, err := compareMemory(s, path, f.Expect.State[path])
			if err != nil {
				return nil, err
			}
			merge(&c, mc)
		}
	}
	if r.Stop == sim.CycleLimit && !f.AllowCycleLimit {
		c.OK = false
		c.Message = fmt.Sprintf("the run did not stop within %s", diag.Count(max, "cycle"))
	} else {
		c.Message = fmt.Sprintf("stopped after %s (%s)", diag.Count(r.Cycles, "cycle"), f.Period().Of(r.Cycles).Text())
	}
	return []Case{c}, nil
}

// driven reads "drive": the waveform of each input, with its changes in the
// order they are written.
func driven(f *File, s *sim.Sim, max int) ([]sim.Input, error) {
	nl := s.Netlist()
	inputs := map[string]int{}
	for _, i := range nl.Inputs {
		inputs[nl.Signals[i].Name] = i
	}
	clock, hasClock := nl.ClockName()
	var out []sim.Input
	given := map[int]bool{}
	for _, name := range sortedKeys(f.Drive) {
		short := strings.TrimPrefix(name, "top.")
		i, ok := inputs[short]
		switch {
		case hasClock && short == clock:
			return nil, specErr("drive '%s': '%s' is the clock of %s; the tool drives it, and \"period\" sets the length of a cycle", name, name, nl.Top)
		case !ok:
			return nil, specErr("drive '%s': '%s' is not an input of %s", name, name, nl.Top)
		case given[i]:
			return nil, specErr("drive '%s': '%s' is driven twice; give all its changes in one entry", name, short)
		}
		given[i] = true
		points, err := orderedPoints(f.Drive[name])
		if err != nil {
			return nil, specErr("drive '%s': %v", name, err)
		}
		if len(points) == 0 {
			return nil, specErr("drive '%s' has no changes: give it at least one, such as {\"0\": 1}", name)
		}
		w, err := wave.New(points, f.Period(), nl.Signals[i].Width)
		if err != nil {
			return nil, specErr("drive '%s': %v", name, err)
		}
		if w.Last() >= max {
			return nil, specErr("drive '%s': '%s' is cycle %d, but the run stops at its ceiling of %s (\"maxCycles\")",
				name, points[len(points)-1].Key, w.Last(), diag.Count(max, "cycle"))
		}
		out = append(out, sim.Input{Op: elab.Operand{Sig: i, Width: nl.Signals[i].Width}, Wave: w})
	}
	return out, nil
}

// orderedPoints reads a waveform object, {"0ns": 1, "10ns": 0}, keeping its
// keys in the order they are written, since that order is checked.
func orderedPoints(raw json.RawMessage) ([]wave.Point, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	if t, err := dec.Token(); err != nil || t != json.Delim('{') {
		return nil, fmt.Errorf("give an object of times and values, such as {\"0ns\": 1, \"10ns\": 0}")
	}
	var points []wave.Point
	for dec.More() {
		t, err := dec.Token()
		if err != nil {
			return nil, err
		}
		key := t.(string)
		var v Value
		if err := dec.Decode(&v); err != nil {
			return nil, fmt.Errorf("at '%s': %v", key, err)
		}
		points = append(points, wave.Point{Key: key, Value: v.V})
	}
	return points, nil
}

func merge(c *Case, other Case) {
	for k, v := range other.Expected {
		c.Expected[k] = v
	}
	for k, v := range other.Actual {
		c.Actual[k] = v
	}
	c.OK = c.OK && other.OK
}

// compareSignals checks the signals of the case name. label names the case
// in a message: vector "reset", vector 1, "final state".
func compareSignals(s *sim.Sim, name, label string, expect map[string]Value) (Case, error) {
	c := Case{Name: name, OK: true, Expected: map[string]string{}, Actual: map[string]string{}}
	nl := s.Netlist()
	for _, k := range sortedKeys(expect) {
		op, ok := nl.Lookup(k)
		if !ok {
			return c, specErr("%s expects '%s', which %s does not have", label, k, nl.Top)
		}
		if s.IsClock(sim.Watch{Op: op}) {
			return c, specErr("%s expects '%s', the clock, which has no value during a cycle", label, k)
		}
		want := expect[k].V
		if !builtin.Fits(want, op.Width) {
			return c, specErr("%s: %d does not fit in '%s', which has %s", label, want, k, diag.Count(op.Width, "bit"))
		}
		got := s.Get(op)
		c.Expected[k], c.Actual[k] = sim.Format(want, op.Width), sim.Format(got, op.Width)
		if got != want {
			c.OK = false
		}
	}
	return c, nil
}

// cellValues reads the value of a memory in a spec: a number for a one-cell
// memory, or an object from cell names or addresses to numbers.
func cellValues(path string, m builtin.Memory, raw json.RawMessage) (map[string]Value, error) {
	var one Value
	if err := json.Unmarshal(raw, &one); err == nil {
		if m.Layout().Depth != 1 {
			return nil, specErr("'%s' has %d cells: give an object of cells, such as {\"0x10\": 5}", path, m.Layout().Depth)
		}
		return map[string]Value{"0": one}, nil
	}
	var cells map[string]Value
	if err := json.Unmarshal(raw, &cells); err != nil {
		return nil, specErr("'%s': %v", path, err)
	}
	return cells, nil
}

func memory(s *sim.Sim, path string) (builtin.Memory, error) {
	m, err := s.FindMemory(path)
	if err != nil {
		return nil, specErr("%v", err)
	}
	return m, nil
}

// loadMemories applies "load", before "init". Every file is found with
// File.Path, so it must be inside the allowed directories.
func loadMemories(f *File, s *sim.Sim, opt memfile.Options) error {
	for _, path := range sortedKeys(f.Load) {
		if err := loadFile(f, s, path, f.Load[path], opt); err != nil {
			return err
		}
	}
	return nil
}

func loadFile(f *File, s *sim.Sim, path, file string, opt memfile.Options) error {
	what := fmt.Sprintf("load '%s'", path)
	m, err := memory(s, path)
	if err != nil {
		return err
	}
	lm, ok := m.(builtin.Loadable)
	if !ok {
		return specErr("%s: '%s' cannot be loaded from outside the circuit", what, path)
	}
	p, err := f.Path(file)
	if err != nil {
		return specErr("%s: %v", what, err)
	}
	if err := memfile.Import(lm, p, opt); err != nil {
		return specErr("%s: %v", what, err)
	}
	return nil
}

func compareMemory(s *sim.Sim, path string, raw json.RawMessage) (Case, error) {
	c := Case{OK: true, Expected: map[string]string{}, Actual: map[string]string{}}
	m, err := memory(s, path)
	if err != nil {
		return c, err
	}
	cells, err := cellValues(path, m, raw)
	if err != nil {
		return c, err
	}
	l := m.Layout()
	for _, key := range sortedKeys(cells) {
		i, err := l.Lookup(key)
		if err != nil {
			return c, specErr("'%s': %v", path, err)
		}
		want := cells[key].V
		if !builtin.Fits(want, l.Width) {
			return c, specErr("'%s': %d does not fit in a cell of %s", path, want, diag.Count(l.Width, "bit"))
		}
		name := path
		if l.Depth > 1 {
			name = fmt.Sprintf("%s[%s]", path, key)
		}
		got := m.Peek(i)
		c.Expected[name], c.Actual[name] = sim.Format(want, l.Width), sim.Format(got, l.Width)
		if got != want {
			c.OK = false
		}
	}
	return c, nil
}

func initState(f *File, s *sim.Sim) error {
	for _, path := range sortedKeys(f.Init) {
		m, err := memory(s, path)
		if err != nil {
			return err
		}
		lm, ok := m.(builtin.Loadable)
		if !ok {
			return specErr("'%s' cannot be set from outside the circuit", path)
		}
		cells, err := cellValues(path, m, f.Init[path])
		if err != nil {
			return err
		}
		l := m.Layout()
		for _, key := range sortedKeys(cells) {
			i, err := l.Lookup(key)
			if err != nil {
				return specErr("init '%s': %v", path, err)
			}
			if !builtin.Fits(cells[key].V, l.Width) {
				return specErr("init '%s': %d does not fit in a cell of %s", path, cells[key].V, diag.Count(l.Width, "bit"))
			}
			if !builtin.Put(lm, i, cells[key].V) {
				return specErr("init '%s': cell '%s' is hardwired to %d, so it cannot be set to %d", path, key, m.Peek(i), cells[key].V)
			}
		}
	}
	return nil
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
