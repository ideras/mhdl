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
	Kind            string                  `json:"kind"`
	Top             string                  `json:"top"`
	Files           []string                `json:"files"`
	Lib             []string                `json:"lib"`
	Allow           []string                `json:"allow"`
	Vectors         []Vector                `json:"vectors"`
	MaxCycles       int                     `json:"maxCycles"`
	AllowCycleLimit bool                    `json:"allowCycleLimit"`
	PeriodText      string                  `json:"period"` // the length of a cycle, "10ns"
	Drive           Object[json.RawMessage] `json:"drive"`  // a run test: the waveform of each input
	Init            Object[Values]          `json:"init"`
	Load            Object[string]          `json:"load"`
	Expect          *Expect                 `json:"expect"`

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
	Names  bool            // show the values of an enum by name, in Expected and Actual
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
	Name   string         `json:"name"`
	Set    Object[Values] `json:"set"`
	Expect Object[Values] `json:"expect"`
	Tick   int            `json:"tick"`
}

// Expect is the final state a run test checks.
type Expect struct {
	Signals Object[Values] `json:"signals"`
	State   Object[Values] `json:"state"`
}

// Value is a number in a spec: a JSON number, or a string in decimal, hex
// (0x) or binary (0b), with optional '_' separators; or, for a signal
// declared with an enum, a string with the name of the value.
type Value struct{ V builtin.Literal }

func (v *Value) UnmarshalJSON(data []byte) error {
	text := string(data)
	if strings.HasPrefix(text, `"`) {
		if err := json.Unmarshal(data, &text); err != nil {
			return err
		}
		if l, err := builtin.ParseLiteral(text); err == nil {
			v.V = l
			return nil
		}
	}
	n, err := builtin.ParseUint(text)
	if err != nil {
		return fmt.Errorf("%s is not a non-negative integer", string(data))
	}
	v.V = builtin.Number(n)
	return nil
}

// Values is what a spec gives to a path: one number, or, for a memory, an
// object from cell names or addresses to numbers, or, for a struct, one from
// its fields.
type Values struct {
	One   Value
	Cells Object[Value] // nil for one number
}

func (v *Values) UnmarshalJSON(data []byte) error {
	if bytes.HasPrefix(data, []byte("{")) {
		v.Cells = Object[Value]{}
		return json.Unmarshal(data, &v.Cells)
	}
	return json.Unmarshal(data, &v.One)
}

// Object is a JSON object that gives each key once. In a plain map, the
// last of two values for a key would silently win.
type Object[V any] map[string]V

func (o *Object[V]) UnmarshalJSON(data []byte) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	t, err := dec.Token()
	if err != nil || t == nil { // null
		return err
	}
	if t != json.Delim('{') {
		return fmt.Errorf("%s is not an object", data)
	}
	*o = Object[V]{}
	for dec.More() {
		t, err := dec.Token()
		if err != nil {
			return err
		}
		key := t.(string)
		if _, twice := (*o)[key]; twice {
			return fmt.Errorf("'%s' is given twice", key)
		}
		var v V
		if err := dec.Decode(&v); err != nil {
			return fmt.Errorf("'%s': %w", key, err)
		}
		(*o)[key] = v
	}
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
	names    bool              // show the values of an enum by name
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
	var cases []Case
	for vi, v := range f.Vectors {
		name := v.Name
		label := fmt.Sprintf("vector %q", name)
		if name == "" {
			name = fmt.Sprintf("vector %d", vi+1)
			label = name // unnamed: not `vector "vector 1"`, which says it twice
		}
		// Before the logic settles, so that it sees every value.
		sets := s.Settings()
		for _, k := range sortedKeys(v.Set) {
			var err error
			if vs := v.Set[k]; vs.Cells != nil {
				if err = setCells(s, sets, k, vs.Cells); err != nil {
					err = fmt.Errorf("'%s': %w", k, err)
				}
			} else {
				err = sets.Path(k, vs.One.V)
			}
			if err != nil {
				return nil, specErr("%s: %v", label, sim.Advise(err, map[sim.Reason]string{sim.IsClock: ": \"tick\" advances it"}))
			}
		}
		s.Settle()
		if err := s.Fault(); err != nil {
			return nil, &RuntimeError{err.Error()}
		}
		opt.sample()
		c := newCase(name, opt.Names)
		if err := c.compareAll(s, label, v.Expect); err != nil {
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
	c := newCase("final state", opt.Names)
	if f.Expect != nil {
		if err := c.compareAll(s, fmt.Sprintf("%q", c.Name), f.Expect.Signals); err != nil {
			return nil, err
		}
		for _, path := range sortedKeys(f.Expect.State) {
			cells, err := cellValues(s, path, f.Expect.State[path])
			if err == nil {
				err = c.compareCells(s, path, cells)
			}
			if err != nil {
				return nil, specErr("'%s': %v", path, err)
			}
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
	var out []sim.Input
	for _, name := range sortedKeys(f.Drive) {
		points, err := orderedPoints(f.Drive[name])
		if err != nil {
			return nil, specErr("drive '%s': %v", name, err)
		}
		if len(points) == 0 {
			return nil, specErr("drive '%s' has no changes: give it at least one, such as {\"0\": 1}", name)
		}
		out, err = s.Drive(out, name, points, f.Period(), max)
		if err != nil {
			return nil, specErr("drive '%s': %v", name, sim.Advise(err, map[sim.Reason]string{
				sim.IsClock: ": the tool drives it, and \"period\" sets the length of a cycle",
				sim.PastEnd: " (\"maxCycles\")"}))
		}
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

func newCase(name string, names bool) Case {
	return Case{Name: name, names: names, OK: true, Expected: map[string]string{}, Actual: map[string]string{}}
}

// compareAll checks the signals, pins and cells that expect names. label
// names the case in a message: vector "reset", vector 1, "final state".
func (c *Case) compareAll(s *sim.Sim, label string, expect Object[Values]) error {
	for _, k := range sortedKeys(expect) {
		if cells := expect[k].Cells; cells != nil {
			if err := c.compareCells(s, k, cells); err != nil {
				return specErr("%s: '%s': %v", label, k, err)
			}
			continue
		}
		e, err := s.Expect(k, expect[k].One.V)
		if err != nil {
			return specErr("%s: %v", label, err)
		}
		c.compare(k, e)
	}
	return nil
}

// compareCells checks cells of the memory at path, or fields of a struct.
func (c *Case) compareCells(s *sim.Sim, path string, cells Object[Value]) error {
	nameOf := func(key string) string { return path + "." + key }
	if s.Struct(path) == nil {
		m, err := s.FindMemory(path)
		if err != nil {
			return err
		}
		nameOf = func(key string) string {
			if m.Layout().Depth > 1 {
				return fmt.Sprintf("%s[%s]", path, key)
			}
			return path
		}
	}
	for _, key := range sortedKeys(cells) {
		e, err := s.ExpectCell(path, key, cells[key].V)
		if err != nil {
			return err
		}
		c.compare(nameOf(key), e)
	}
	return nil
}

// compare records the wanted and the present value of name.
func (c *Case) compare(name string, e sim.Expectation) {
	c.Expected[name], c.Actual[name] = e.Texts(c.names)
	c.OK = c.OK && e.Holds()
}

// cellValues returns the cells that "init" or "state" gives to the memory
// at path, where a number is the cell of a one-cell memory.
func cellValues(s *sim.Sim, path string, v Values) (Object[Value], error) {
	if v.Cells != nil {
		return v.Cells, nil
	}
	if fields := s.Struct(path); fields != nil {
		return nil, fmt.Errorf("it is a struct: give an object of its fields, such as {\"%s\": 1}", strings.TrimPrefix(fields[0], elab.FullPath(path)+"."))
	}
	m, err := s.FindMemory(path)
	if err != nil {
		return nil, err
	}
	if d := m.Layout().Depth; d != 1 {
		return nil, fmt.Errorf("it has %d cells: give an object of cells, such as {\"0x10\": 5}", d)
	}
	return Object[Value]{"0": v.One}, nil
}

// setCells sets cells of the memory at path, or fields of a struct.
func setCells(s *sim.Sim, sets *sim.Settings, path string, cells Object[Value]) error {
	if s.Struct(path) == nil {
		if _, err := s.Loadable(path); err != nil {
			return err
		}
	}
	for _, key := range sortedKeys(cells) {
		if err := sets.Cell(path, key, cells[key].V); err != nil {
			return err
		}
	}
	return nil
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
	m, err := s.Loadable(path)
	if err != nil {
		return specErr("%s: %v", what, err)
	}
	p, err := f.Path(file)
	if err != nil {
		return specErr("%s: %v", what, err)
	}
	if err := memfile.Import(m, p, opt); err != nil {
		return specErr("%s: %v", what, err)
	}
	return nil
}

func initState(f *File, s *sim.Sim) error {
	sets := s.Settings()
	for _, path := range sortedKeys(f.Init) {
		cells, err := cellValues(s, path, f.Init[path])
		if err == nil {
			err = setCells(s, sets, path, cells)
		}
		if err != nil {
			return specErr("init '%s': %v", path, err)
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
