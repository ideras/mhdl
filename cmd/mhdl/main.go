// Command mhdl checks, simulates and tests Mini-HDL designs.
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/ideras/mhdl/ast"
	"github.com/ideras/mhdl/builtin"
	"github.com/ideras/mhdl/diag"
	"github.com/ideras/mhdl/elab"
	"github.com/ideras/mhdl/lib/core"
	"github.com/ideras/mhdl/lib/mips"
	"github.com/ideras/mhdl/memfile"
	"github.com/ideras/mhdl/parser"
	"github.com/ideras/mhdl/sim"
	"github.com/ideras/mhdl/source"
	"github.com/ideras/mhdl/spec"
)

// Exit codes from the language spec.
const (
	exitOK      = 0
	exitFailed  = 1
	exitCompile = 2
	exitRuntime = 3
	exitUsage   = 4
)

// maxErrors is how many errors the text output shows.
const maxErrors = 20

const usage = `usage: mhdl <command> [flags] [files...]

Commands:
  check files...                parse and check a design
  run files... [--top NAME]     simulate a design
  test [files...] --spec FILE   run a JSON test spec
  help                          show this help

Flags for every command:
  --top NAME        the chip to check or simulate, such as "RippleAdder<8>"
  --lib LIST        the built-in libraries to use (default core,mips)
  --allow LIST      the only built-in chips the design may use
  -Wnone            hide every warning
  -Wno-CODE         hide one warning code, such as -Wno-W003 (can repeat)

Flags for check and test:
  --json            print one JSON document instead of text

Flags for test:
  -I DIR            also look for the files a spec names in DIR, and let the
                    spec use files there (can repeat)

Flags for run:
  --cycles N        the cycle ceiling (default 10000); 0 only settles the logic
  --load PATH=FILE  load the memory at PATH, such as top.imem, from a .hex or
                    .bin file (can repeat)
  --set NAME=VALUE  set a top input, or a memory cell, after loading
  --until PATH==V   stop at the first cycle where the signal PATH is V
  --no-halt-on-loop keep running when a cycle changes no state
  --table           print every cycle, not only the last one
  --timeout D       the wall-clock limit (default 10s)
  --dump PATH[@ADDR:COUNT][=FILE]
                    print the final cells of a memory, or COUNT cells from the
                    address ADDR; with =FILE, write them to a .hex or .bin file
                    (can repeat)

Flags for run and test:
  --strict          an access outside a memory is a runtime error
  --endian E        the byte order of .bin files: little (default) or big

Not implemented yet: mhdl chips, --watch, --trace, --changes and value views
such as :asm.

Exit codes: 0 success, 1 a test failed, 2 compile error, 3 runtime error,
4 usage or I/O error.
`

var libraries = map[string]*builtin.Library{"core": core.Library, "mips": mips.Library}

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, usage)
		return exitUsage
	}
	cmd := args[0]
	switch cmd {
	case "help", "-h", "--help":
		fmt.Fprint(stdout, usage)
		return exitOK
	case "check", "run", "test":
	case "chips":
		fmt.Fprintf(stderr, "mhdl: '%s' is not implemented yet\n", cmd)
		return exitUsage
	default:
		fmt.Fprintf(stderr, "mhdl: unknown command '%s'\n\n%s", cmd, usage)
		return exitUsage
	}
	opts, err := parseFlags(cmd, args[1:])
	if err != nil {
		fmt.Fprintf(stderr, "mhdl %s: %v\n", cmd, err)
		return exitUsage
	}
	s := &session{cmd: cmd, opts: opts, stdout: stdout, stderr: stderr, order: map[*source.File]int{}}
	switch cmd {
	case "check":
		return s.check()
	case "run":
		return s.simulate()
	default:
		return s.test()
	}
}

// options are the parsed flags of a command.
type options struct {
	json, table, strict, noHalt bool
	noWarnings                  bool
	hidden                      map[string]bool
	top, lib, allow, spec       string
	until                       string
	cycles                      int
	timeout                     time.Duration
	sets                        []string
	loads                       []memLoad // --load, in order
	dumps                       []memDump // --dump, in order
	bigEndian                   bool
	includes                    []string        // -I directories
	set                         map[string]bool // the value flags that were given
	files                       []string
}

var (
	valueFlags = map[string]string{ // flag: the commands it applies to
		"--top": "check run test", "--lib": "check run test", "--allow": "check run test",
		"--spec": "test", "--cycles": "run", "--set": "run", "--until": "run", "--timeout": "run",
		"--load": "run", "--dump": "run", "--endian": "run test",
	}
	boolFlags = map[string]string{
		"--json": "check test", "--table": "run", "--strict": "run test", "--no-halt-on-loop": "run",
	}
	warningCode = regexp.MustCompile(`^W[0-9]{3}$`)
)

func parseFlags(cmd string, args []string) (*options, error) {
	o := &options{hidden: map[string]bool{}, set: map[string]bool{}, cycles: 10_000, timeout: 10 * time.Second}
	flags := true
	for i := 0; i < len(args); i++ {
		a := args[i]
		name, val, hasVal := strings.Cut(a, "=")
		switch {
		case !flags || a == "-" || !strings.HasPrefix(a, "-"):
			o.files = append(o.files, a)
		case a == "--":
			flags = false
		case a == "-I" || strings.HasPrefix(a, "-I"):
			if cmd != "test" {
				return nil, fmt.Errorf("'-I' does not apply to mhdl %s", cmd)
			}
			dir := strings.TrimPrefix(a, "-I")
			if dir == "" {
				if i+1 >= len(args) {
					return nil, fmt.Errorf("'-I' needs a directory")
				}
				i++
				dir = args[i]
			}
			o.includes = append(o.includes, dir)
		case a == "-Wnone":
			o.noWarnings = true
		case strings.HasPrefix(a, "-Wno-"):
			code := strings.TrimPrefix(a, "-Wno-")
			if !warningCode.MatchString(code) {
				return nil, fmt.Errorf("'%s': only warnings can be hidden, by a code such as W003", a)
			}
			o.hidden[code] = true
		case valueFlags[name] != "":
			if !strings.Contains(valueFlags[name], cmd) {
				return nil, fmt.Errorf("'%s' does not apply to mhdl %s", name, cmd)
			}
			if !hasVal {
				if i+1 >= len(args) {
					return nil, fmt.Errorf("'%s' needs a value", name)
				}
				i++
				val = args[i]
			}
			if err := o.setValue(name, val); err != nil {
				return nil, err
			}
		case boolFlags[name] != "":
			if !strings.Contains(boolFlags[name], cmd) {
				return nil, fmt.Errorf("'%s' does not apply to mhdl %s", name, cmd)
			}
			if hasVal {
				return nil, fmt.Errorf("'%s' takes no value", name)
			}
			switch name {
			case "--json":
				o.json = true
			case "--table":
				o.table = true
			case "--strict":
				o.strict = true
			case "--no-halt-on-loop":
				o.noHalt = true
			}
		default:
			return nil, fmt.Errorf("unknown flag '%s'", a)
		}
	}
	return o, nil
}

func (o *options) setValue(name, val string) error {
	o.set[name] = true
	switch name {
	case "--top":
		o.top = val
	case "--lib":
		o.lib = val
	case "--allow":
		o.allow = val
	case "--spec":
		o.spec = val
	case "--until":
		o.until = val
	case "--set":
		o.sets = append(o.sets, val)
	case "--load":
		path, file, ok := strings.Cut(val, "=")
		if !ok || path == "" || file == "" {
			return fmt.Errorf("--load needs PATH=FILE, such as --load top.imem=prog.hex; got '%s'", val)
		}
		o.loads = append(o.loads, memLoad{flag: "--load " + path, path: path, file: file})
	case "--dump":
		d, err := parseDump(val)
		if err != nil {
			return err
		}
		o.dumps = append(o.dumps, d)
	case "--endian":
		switch val {
		case "little":
			o.bigEndian = false
		case "big":
			o.bigEndian = true
		default:
			return fmt.Errorf("--endian is little or big, got '%s'", val)
		}
	case "--cycles":
		n, err := strconv.Atoi(val)
		if err != nil || n < 0 {
			return fmt.Errorf("--cycles needs a number of cycles, got '%s'", val)
		}
		o.cycles = n
	case "--timeout":
		d, err := time.ParseDuration(val)
		if err != nil || d <= 0 {
			return fmt.Errorf("--timeout needs a duration such as 10s, got '%s'", val)
		}
		o.timeout = d
	}
	return nil
}

// session carries one command through reading, parsing, elaborating and
// building the design.
type session struct {
	cmd            string
	opts           *options
	stdout, stderr io.Writer
	files          []*source.File
	order          map[*source.File]int // the position of each file on the command line
	diags          diag.List
}

func (s *session) usageError(format string, args ...any) int {
	fmt.Fprintf(s.stderr, "mhdl %s: %s\n", s.cmd, fmt.Sprintf(format, args...))
	return exitUsage
}

// read reads every file. A missing file is a usage error, and nothing is
// checked.
func (s *session) read(names []string) bool {
	ok := true
	for _, name := range names {
		src, err := os.ReadFile(name)
		if err != nil {
			var pe *os.PathError
			if errors.As(err, &pe) {
				err = pe.Err
			}
			fmt.Fprintf(s.stderr, "mhdl %s: cannot read '%s': %v\n", s.cmd, name, err)
			ok = false
			continue
		}
		f := source.NewFile(name, src)
		s.order[f] = len(s.files)
		s.files = append(s.files, f)
	}
	return ok
}

// libraries returns the libraries and the allow list the flags (or a spec)
// ask for.
func (s *session) libraries(lib string, allow []string) ([]*builtin.Library, []string, error) {
	if lib == "" {
		lib = "core,mips"
	}
	var libs []*builtin.Library
	known := map[string]bool{}
	for _, name := range strings.Split(lib, ",") {
		l, ok := libraries[strings.TrimSpace(name)]
		if !ok {
			return nil, nil, fmt.Errorf("unknown library '%s' in --lib; the libraries are core and mips", name)
		}
		libs = append(libs, l)
		for _, n := range l.Names() {
			known[n] = true
		}
	}
	for _, n := range allow {
		if !known[n] {
			return nil, nil, fmt.Errorf("no built-in chip named '%s' in --allow", n)
		}
	}
	return libs, allow, nil
}

// isBuiltin reports whether a --top such as "ALU<32>" names a built-in chip,
// which needs no input files.
func isBuiltin(libs []*builtin.Library, top string) bool {
	name, _, _ := strings.Cut(top, "<")
	for _, l := range libs {
		if l.Lookup(strings.TrimSpace(name)) != nil {
			return true
		}
	}
	return false
}

func splitList(s string) []string {
	var out []string
	for _, part := range strings.Split(s, ",") {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}
	return out
}

// compile parses the files and collects the design. It returns nil after a
// syntax error, since later messages would only be noise.
func (s *session) compile(libs []*builtin.Library, allow []string) *elab.Design {
	var asts []*ast.File
	syntax := false
	for _, f := range s.files {
		a, diags := parser.ParseFile(f)
		asts = append(asts, a)
		s.diags = append(s.diags, diags...)
		for _, d := range diags {
			syntax = syntax || d.Code == "E001"
		}
	}
	if syntax {
		return nil
	}
	return elab.New(asts, elab.Options{Libraries: libs, Allow: allow})
}

// netlist elaborates one top chip and builds its simulation. It returns an
// exit code other than exitOK on failure, after collecting the diagnostics.
func (s *session) netlist(d *elab.Design, top string) (*elab.Netlist, *sim.Sim, int) {
	nl, err := d.Netlist(top)
	if err != nil {
		s.diags = append(s.diags, d.Diagnostics()...)
		return nil, nil, s.usageError("%v", err)
	}
	if nl == nil {
		return nil, nil, exitCompile
	}
	sm, diags := sim.Build(nl, sim.Options{Strict: s.opts.strict})
	s.diags = append(s.diags, diags...)
	if sm == nil {
		return nil, nil, exitCompile
	}
	return nl, sm, exitOK
}

// finish collects the design's diagnostics and sorts everything in the
// order of the files on the command line.
func (s *session) finish(d *elab.Design) {
	if d != nil {
		s.diags = append(s.diags, d.Diagnostics()...)
	}
	sort.SliceStable(s.diags, func(i, j int) bool {
		a, b := s.diags[i].Span, s.diags[j].Span
		ai, aok := s.order[a.File]
		bi, bok := s.order[b.File]
		if !aok {
			ai = -1
		}
		if !bok {
			bi = -1
		}
		if ai != bi {
			return ai < bi
		}
		return a.Start < b.Start
	})
	var kept diag.List
	for _, d := range s.diags {
		if d.Severity == diag.Warning && (s.opts.noWarnings || s.opts.hidden[d.Code]) {
			continue
		}
		kept = append(kept, d)
	}
	s.diags = kept
}

// writeText prints the diagnostics. After maxErrors errors it stops and
// says how many more there are.
func (s *session) writeText() {
	shown, total := 0, 0
	for _, d := range s.diags {
		if d.Severity == diag.Error {
			total++
			if shown == maxErrors {
				continue
			}
			shown++
		}
		diag.Write(s.stderr, d)
	}
	if total > shown {
		fmt.Fprintf(s.stderr, "mhdl %s: %d more errors not shown\n", s.cmd, total-shown)
	}
}

func (s *session) split() (errs, warnings []diag.Record) {
	errs, warnings = []diag.Record{}, []diag.Record{}
	for _, d := range s.diags {
		if d.Severity == diag.Error {
			errs = append(errs, d.Record())
		} else {
			warnings = append(warnings, d.Record())
		}
	}
	return errs, warnings
}

func writeJSON(w io.Writer, v any) {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	enc.Encode(v)
}

// check checks the top chip, or every chip whose generics have defaults.
func (s *session) check() int {
	if len(s.opts.files) == 0 {
		return s.usageError("no input files")
	}
	libs, allow, err := s.libraries(s.opts.lib, splitList(s.opts.allow))
	if err != nil {
		return s.usageError("%v", err)
	}
	if !s.read(s.opts.files) {
		return exitUsage
	}
	d := s.compile(libs, allow)
	if d != nil {
		tops := []string{s.opts.top}
		if s.opts.top == "" {
			tops = d.DefaultTops()
		}
		for _, top := range tops {
			if _, _, code := s.netlist(d, top); code == exitUsage {
				return exitUsage
			}
		}
	}
	s.finish(d)
	errs, warnings := s.split()
	if s.opts.json {
		writeJSON(s.stdout, struct {
			OK       bool          `json:"ok"`
			Errors   []diag.Record `json:"errors"`
			Warnings []diag.Record `json:"warnings"`
		}{len(errs) == 0, errs, warnings})
	} else {
		s.writeText()
	}
	if len(errs) > 0 {
		return exitCompile
	}
	return exitOK
}

// simulate runs the top chip and prints its values.
func (s *session) simulate() int {
	libs, allow, err := s.libraries(s.opts.lib, splitList(s.opts.allow))
	if err != nil {
		return s.usageError("%v", err)
	}
	if len(s.opts.files) == 0 && !isBuiltin(libs, s.opts.top) {
		return s.usageError("no input files")
	}
	if !s.read(s.opts.files) {
		return exitUsage
	}
	d := s.compile(libs, allow)
	if d == nil {
		s.finish(nil)
		s.writeText()
		return exitCompile
	}
	top := s.opts.top
	if top == "" {
		chips := d.Chips()
		if len(chips) != 1 {
			return s.usageError("--top is required: the files define %s", strings.Join(chips, ", "))
		}
		top = chips[0]
	}
	nl, sm, code := s.netlist(d, top)
	s.finish(d)
	s.writeText()
	if code != exitOK {
		return code
	}

	opt := memfile.Options{BigEndian: s.opts.bigEndian}
	for _, ld := range s.opts.loads {
		if err := load(sm, ld, opt); err != nil {
			return s.usageError("%v", err)
		}
	}
	for _, kv := range s.opts.sets {
		if err := setValue(sm, kv); err != nil {
			return s.usageError("--set %s: %v", kv, err)
		}
	}
	for i := range s.opts.dumps {
		if err := s.opts.dumps[i].prepare(sm); err != nil {
			return s.usageError("%v", err)
		}
	}
	var until func() bool
	if s.opts.until != "" {
		path, val, ok := strings.Cut(s.opts.until, "==")
		if !ok {
			return s.usageError("--until needs PATH==VALUE, got '%s'", s.opts.until)
		}
		op, found := nl.Lookup(strings.TrimSpace(path))
		if !found {
			return s.usageError("--until: no signal '%s'", path)
		}
		v, err := builtin.ParseUint(strings.TrimSpace(val))
		if err != nil {
			return s.usageError("--until: %v", err)
		}
		until = func() bool { return sm.Get(op) == v }
	}

	cols := columns(nl)
	var last []string
	if s.opts.table {
		printRow(s.stdout, header(cols), cols)
	}
	r := sm.Run(sim.RunOptions{
		MaxCycles:  s.opts.cycles,
		HaltOnLoop: !s.opts.noHalt,
		Until:      until,
		Timeout:    s.opts.timeout,
		Sample: func(cycle int) {
			last = row(sm, cols, cycle)
			if s.opts.table {
				printRow(s.stdout, last, cols)
			}
		},
	})
	if !s.opts.table && last != nil {
		printRow(s.stdout, header(cols), cols)
		printRow(s.stdout, last, cols)
	}
	code = exitOK
	switch r.Stop {
	case sim.Settled:
		fmt.Fprintf(s.stderr, "mhdl run: settled the logic once (--cycles 0)\n")
	case sim.FixedPoint:
		fmt.Fprintf(s.stderr, "mhdl run: stopped at a fixed point after %d cycles\n", r.Cycles)
	case sim.Until:
		fmt.Fprintf(s.stderr, "mhdl run: stopped at %s after %d cycles\n", s.opts.until, r.Cycles)
	case sim.CycleLimit:
		fmt.Fprintf(s.stderr, "mhdl run: runtime error: reached the cycle ceiling of %d\n", r.Cycles)
		code = exitRuntime
	case sim.TimedOut:
		fmt.Fprintf(s.stderr, "mhdl run: runtime error: timed out after %v (%d cycles)\n", s.opts.timeout, r.Cycles)
		code = exitRuntime
	case sim.Faulted:
		fmt.Fprintf(s.stderr, "mhdl run: runtime error: %v\n", sm.Fault())
		code = exitRuntime
	}
	// Dumps come whatever stopped the run: a run that did not stop is when
	// they help the most.
	for i := range s.opts.dumps {
		if err := s.opts.dumps[i].write(s.stdout, opt); err != nil {
			fmt.Fprintf(s.stderr, "mhdl run: %v\n", err)
			if code == exitOK {
				code = exitUsage
			}
		}
	}
	return code
}

type column struct {
	name  string
	op    elab.Operand
	width int // of the printed text
}

// columns are the top chip's ports, then every probed signal.
func columns(nl *elab.Netlist) []column {
	var cols []column
	seen := map[string]bool{}
	add := func(name string, op elab.Operand) {
		if !seen[name] {
			seen[name] = true
			w := max(len(name), len(sim.Format(0, op.Width)))
			cols = append(cols, column{name, op, w})
		}
	}
	for _, i := range append(append([]int{}, nl.Inputs...), nl.Outputs...) {
		add(nl.Signals[i].Name, elab.Operand{Sig: i, Width: nl.Signals[i].Width})
	}
	for _, p := range nl.Probes {
		add(p.Name, p.Op)
	}
	return cols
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
		r = append(r, sim.Format(sm.Get(c.op), c.op.Width))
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

// setValue applies --set NAME=VALUE: a top input, or a memory cell (a
// one-cell memory by its path, or PATH.CELL[KEY]).
func setValue(sm *sim.Sim, kv string) error {
	name, val, ok := strings.Cut(kv, "=")
	if !ok {
		return fmt.Errorf("needs NAME=VALUE")
	}
	v, err := builtin.ParseUint(val)
	if err != nil {
		return err
	}
	nl := sm.Netlist()
	if op, found := nl.Lookup(name); found {
		for _, i := range nl.Inputs {
			if op.Sig == i && op.Lo == 0 && op.Width == nl.Signals[i].Width {
				if !builtin.Fits(v, op.Width) {
					return fmt.Errorf("%d does not fit in '%s', which has %d bits", v, name, op.Width)
				}
				sm.Set(op, v)
				return nil
			}
		}
	}
	m, cell, err := sm.Cell(name)
	if err != nil {
		return err
	}
	lm, ok := m.(builtin.Loadable)
	if !ok {
		return fmt.Errorf("'%s' cannot be set from outside the circuit", name)
	}
	if !builtin.Fits(v, m.Layout().Width) {
		return fmt.Errorf("%d does not fit in a cell of %d bits", v, m.Layout().Width)
	}
	lm.Poke(cell, v)
	return nil
}

// test runs a JSON test spec.
func (s *session) test() int {
	if s.opts.spec == "" {
		return s.usageError("--spec is required")
	}
	f, err := spec.Load(s.opts.spec, s.opts.includes)
	if err != nil {
		return s.usageError("%v", err)
	}
	files := append([]string{}, s.opts.files...)
	for _, p := range f.Files {
		path, _ := f.Path(p)
		files = append(files, path)
	}
	top := f.Top
	if s.opts.set["--top"] {
		top = s.opts.top
	}
	if top == "" {
		return s.usageError("no top chip: give --top or the spec's \"top\"")
	}
	lib := strings.Join(f.Lib, ",")
	if s.opts.set["--lib"] {
		lib = s.opts.lib
	}
	allow := f.Allow
	if s.opts.set["--allow"] {
		allow = splitList(s.opts.allow)
	}
	libs, allow, err := s.libraries(lib, allow)
	if err != nil {
		return s.usageError("%v", err)
	}
	if len(files) == 0 && !isBuiltin(libs, top) {
		return s.usageError("no input files: name them on the command line or in the spec's \"files\"")
	}
	if !s.read(files) {
		return exitUsage
	}
	d := s.compile(libs, allow)
	var sm *sim.Sim
	code := exitCompile
	if d != nil {
		_, sm, code = s.netlist(d, top)
		if code == exitUsage {
			return exitUsage
		}
	}
	s.finish(d)
	errs, _ := s.split()
	if code != exitOK || len(errs) > 0 {
		if s.opts.json {
			writeJSON(s.stdout, spec.Result{Errors: errs, Results: []spec.Case{}})
		} else {
			s.writeText()
		}
		return exitCompile
	}
	if !s.opts.json {
		s.writeText() // warnings
	}
	f.MemOptions = memfile.Options{BigEndian: s.opts.bigEndian}
	r, err := spec.Run(f, sm)
	if err != nil {
		var rt *spec.RuntimeError
		if errors.As(err, &rt) {
			fmt.Fprintf(s.stderr, "mhdl test: runtime error: %v\n", err)
			return exitRuntime
		}
		return s.usageError("%s: %v", s.opts.spec, err)
	}
	if s.opts.json {
		writeJSON(s.stdout, r)
	} else {
		for _, c := range r.Results {
			status := "PASS"
			if !c.OK {
				status = "FAIL"
			}
			fmt.Fprintf(s.stdout, "%s  %s\n", status, c.Name)
			if !c.OK {
				for _, k := range sortedKeys(c.Expected) {
					if c.Expected[k] != c.Actual[k] {
						fmt.Fprintf(s.stdout, "      %s: expected %s, got %s\n", k, c.Expected[k], c.Actual[k])
					}
				}
				if c.Message != "" {
					fmt.Fprintf(s.stdout, "      %s\n", c.Message)
				}
			}
		}
		fmt.Fprintf(s.stdout, "%d passed, %d failed\n", r.Passed, r.Failed)
	}
	if !r.OK {
		return exitFailed
	}
	return exitOK
}

func sortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
