// Command mhdl checks, simulates and tests Mini-HDL designs.
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime/debug"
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
	"github.com/ideras/mhdl/stdlib"
	"github.com/ideras/mhdl/term"
	"github.com/ideras/mhdl/trace"
	"github.com/ideras/mhdl/wave"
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
  chips [files...] [NAME]       list the chips a design can use: the built-ins
                                and the std chips; or the chips of the files;
                                or describe the chip NAME
  graph files... [--top NAME]   draw a chip as a Graphviz (DOT) diagram: its
                                ports, the chips inside it, its constructs
                                and the signals between them
  help                          show this help
  version                       print the version of mhdl

Files named std/NAME.hdl, such as std/mips.hdl, are the reference chips of
the std folder when there is no such file: the folder next to mhdl, or
../share/mhdl/std from it, or $MHDL_STD. 'mhdl chips' shows which one.

Flags for every command:
  --top NAME        the chip to check or simulate, such as "RippleAdder<8>"
  --lib LIST        the built-in libraries to use (default core,mips)
  --allow LIST      the only built-in chips the design may use
  --no-std          do not look in the std folder
  -Wnone            hide every warning
  -Wno-CODE         hide one warning code, such as -Wno-W003 (can repeat)
  --color WHEN      colors in a terminal: auto (default: when the output is
                    a terminal and NO_COLOR is not set), always or never

Flags for check, test and chips:
  --json            print one JSON document instead of text (run has it too)

Flags for graph:
  -o FILE           write the diagram to FILE, not to the standard output; see
                    it with Graphviz, as in: dot -Tsvg FILE -o chip.svg

Flags for test:
  -I DIR            also look for the files a spec names in DIR, and let the
                    spec use files there (can repeat)

Flags for run:
  --cycles N        the cycle ceiling (default 10000); 0 only settles the logic
  --load PATH=FILE  load the memory at PATH, such as top.imem, from a .hex or
                    .bin file (can repeat)
  --set NAME=VALUE  set a top input, or a memory cell, after loading
  --drive NAME=TIME:VALUE,...
                    change a top input during the run: NAME is VALUE from
                    each TIME on, a time such as 20ns at the start of a cycle,
                    or a cycle number, as in --drive 'rst=0:1, 1:0'; a run
                    does not stop at a fixed point before the last change
                    (can repeat)
  --period TIME     the length of a cycle (default 10ns), such as 500ps: the
                    time of traces, waveforms and the report
  --until PATH==V   stop at the first cycle where the signal PATH is V
  --no-halt-on-loop keep running when a cycle changes no state
  --table           print every cycle, not only the last one
  --timeout D       the wall-clock limit (default 10s)
  --dump PATH[:VIEW][@ADDR:COUNT][=FILE]
                    print the final cells of a memory, or COUNT cells from the
                    address ADDR; with =FILE, write them to a .hex or .bin file
                    (can repeat); a view adds a column next to the hex value
  --changes         print a line for every memory cell the circuit changes
  --view NAME=CMD   a view of values printed by a program, such as
                    --view asm=mips-disasm for --watch top.inst:asm; the
                    program reads a line per value ("20080005 32", plus the
                    address in a dump) and writes a line of text (can repeat)
  --json            print one JSON document: the final signals and state,
                    and the rows (with --table or --watch) and changes

Flags for run and test:
  --watch PATHS     also show signals, pins or memory cells, such as
                    'top.alu.y,top.rf.r[$t0]', 'top.alu.*' or 'top.rf'; add a
                    view, :dec, :signed or one of --view, to add a column with
                    the value in decimal or as the view prints it (can
                    repeat; on test, it adds to the trace)
  --trace FILE      write a VCD trace for GTKWave: the clock, the top chip's
                    ports, the probes and the watches, one cycle per period
                    (10 ns, or the spec's "period" on test)
  --trace-all       trace every signal and pin of the design
  --strict          an access outside a memory is a runtime error
  --endian E        the byte order of .bin files: little (default) or big

Exit codes: 0 success, 1 a test failed, 2 compile error, 3 runtime error,
4 usage or I/O error.
`

// libraries are the built-in libraries --lib can name: a new library is one
// more entry here. defaultLibs is the --lib of a command that gives none.
var libraries = map[string]*builtin.Library{"core": core.Library, "mips": mips.Library}

const defaultLibs = "core,mips"

// libraryNames returns the names of the libraries, sorted.
func libraryNames() []string {
	names := make([]string, 0, len(libraries))
	for n := range libraries {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

// version is set by the Makefile, from git describe:
// go build -ldflags '-X main.version=v0.1.0' ./cmd/mhdl.
var version string

// versionText is the version of this build: the one the Makefile set, else
// the commit that go build recorded, else "dev".
func versionText() string {
	if version != "" {
		return version
	}
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return "dev"
	}
	var rev, dirty string
	for _, s := range info.Settings {
		switch s.Key {
		case "vcs.revision":
			rev = s.Value
		case "vcs.modified":
			if s.Value == "true" {
				dirty = "-dirty"
			}
		}
	}
	if rev == "" {
		return "dev"
	}
	return rev[:min(len(rev), 7)] + dirty
}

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
	case "version", "--version":
		fmt.Fprintf(stdout, "mhdl %s\n", versionText())
		return exitOK
	case "check", "run", "test", "chips", "graph":
	default:
		fmt.Fprintf(stderr, "mhdl: unknown command '%s'\n\n%s", cmd, usage)
		return exitUsage
	}
	opts, err := parseFlags(cmd, args[1:])
	if err != nil {
		fmt.Fprintf(stderr, "mhdl %s: %v\n", cmd, err)
		return exitUsage
	}
	s := &session{cmd: cmd, opts: opts, stdout: stdout, stderr: stderr, order: map[*source.File]int{}, std: stdlib.Find()}
	s.std.Off = opts.noStd
	switch cmd {
	case "check":
		return s.check()
	case "run":
		return s.simulate()
	case "chips":
		return s.chips()
	case "graph":
		return s.graph()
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
	period                      wave.Time // --period
	sets                        []string
	drives                      []string  // --drive, in order
	loads                       []memLoad // --load, in order
	dumps                       []memDump // --dump, in order
	bigEndian                   bool
	watches                     []watchFlag // --watch, in order
	trace                       string      // --trace FILE
	output                      string      // -o FILE
	traceAll, changes           bool
	noStd                       bool                // --no-std
	color                       string              // --color: auto, always or never
	views                       map[string][]string // --view NAME=COMMAND: the words of the command
	includes                    []string            // -I directories
	set                         map[string]bool     // the value flags that were given
	files                       []string
}

var (
	valueFlags = map[string]string{ // flag: the commands it applies to
		"--top": "check run test graph", "--lib": "check run test chips graph", "--allow": "check run test graph",
		"--spec": "test", "--cycles": "run", "--set": "run", "--until": "run", "--timeout": "run",
		"--load": "run", "--dump": "run", "--endian": "run test", "--watch": "run test", "--trace": "run test",
		"--view": "run", "--period": "run", "--drive": "run", "--color": "check run test chips graph", "-o": "graph",
	}
	boolFlags = map[string]string{
		"--json": "check run test chips", "--table": "run", "--strict": "run test", "--no-halt-on-loop": "run",
		"--trace-all": "run test", "--changes": "run", "--no-std": "check run test chips graph",
	}
	warningCode = regexp.MustCompile(`^W[0-9]{3}$`)
)

func parseFlags(cmd string, args []string) (*options, error) {
	o := &options{hidden: map[string]bool{}, set: map[string]bool{}, cycles: 10_000, timeout: 10 * time.Second,
		period: wave.DefaultPeriod}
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
			case "--trace-all":
				o.traceAll = true
			case "--changes":
				o.changes = true
			case "--no-std":
				o.noStd = true
			}
		default:
			return nil, fmt.Errorf("unknown flag '%s'", a)
		}
	}
	if o.traceAll && o.trace == "" {
		return nil, fmt.Errorf("--trace-all needs --trace FILE")
	}
	if cmd == "test" && len(o.watches) > 0 && o.trace == "" {
		return nil, fmt.Errorf("--watch on mhdl test adds to the trace, so it needs --trace FILE")
	}
	for _, w := range o.watches {
		if err := o.checkView(cmd, w.view); err != nil {
			return nil, fmt.Errorf("--watch '%s:%s': %v", w.path, w.view, err)
		}
	}
	for _, d := range o.dumps {
		if err := o.checkView(cmd, d.view); err != nil {
			return nil, fmt.Errorf("%s: %v", d.flag, err)
		}
	}
	return o, nil
}

func (o *options) setValue(name, val string) error {
	o.set[name] = true
	switch name {
	case "--color":
		if err := term.CheckMode(val); err != nil {
			return err
		}
		o.color = val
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
	case "--drive":
		o.drives = append(o.drives, val)
	case "--period":
		t, err := wave.ParsePeriod(val)
		if err != nil {
			return fmt.Errorf("--period: %v", err)
		}
		o.period = t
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
	case "--watch":
		for _, part := range splitList(val) {
			path, v := splitView(part)
			o.watches = append(o.watches, watchFlag{path, v})
		}
	case "--view":
		return o.parseViewFlag(val)
	case "--trace":
		o.trace = val
	case "-o":
		o.output = val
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
	std            stdlib.Dir // where std/NAME.hdl files are found
	files          []*source.File
	order          map[*source.File]int // the position of each file on the command line
	diags          diag.List
	built          map[string]bool                                // the diagnostics of building a design, which tops share
	onWrite        func(path string, cell int, prev, next uint64) // circuit writes: --changes
	filters        map[string]*filter                             // the running programs of --view
}

// colors returns the Painter of an output of the session, s.stdout or
// s.stderr, by --color.
func (s *session) colors(w io.Writer) term.Painter {
	mode := ""
	if s.opts != nil {
		mode = s.opts.color
	}
	return term.For(w, mode)
}

func (s *session) usageError(format string, args ...any) int {
	fmt.Fprintf(s.stderr, "mhdl %s: %s\n", s.cmd, fmt.Sprintf(format, args...))
	return exitUsage
}

// input is a design file to read: the name diagnostics show, and the file.
type input struct{ name, path string }

// inputs finds the files named on the command line. A std name, such as
// std/mips.hdl, with no file of that name on disk is a file of the std
// folder.
func (s *session) inputs(names []string) ([]input, bool) {
	var in []input
	ok := true
	for _, name := range names {
		if _, err := os.Stat(name); err != nil && stdlib.IsStd(name) && !s.std.Off {
			path, err := s.std.Resolve(name)
			if err != nil {
				fmt.Fprintf(s.stderr, "mhdl %s: cannot read '%s': %v\n", s.cmd, name, err)
				ok = false
				continue
			}
			in = append(in, input{filepath.ToSlash(filepath.Clean(name)), path})
			continue
		}
		in = append(in, input{name, name})
	}
	return in, ok
}

// read reads every file. A missing file is a usage error, and nothing is
// checked.
func (s *session) read(files []input) bool {
	ok := true
	for _, in := range files {
		f, read := s.load(in)
		if !read {
			ok = false
			continue
		}
		s.order[f] = len(s.files)
		s.files = append(s.files, f)
	}
	return ok
}

// load reads one file, or says why it cannot.
func (s *session) load(in input) (*source.File, bool) {
	src, err := os.ReadFile(in.path)
	if err != nil {
		err = memfile.OSError(err)
		if s.std.Off && stdlib.IsStd(in.name) {
			err = fmt.Errorf("%v (--no-std leaves out the std folder)", err)
		}
		fmt.Fprintf(s.stderr, "mhdl %s: cannot read '%s': %v\n", s.cmd, in.name, err)
		return nil, false
	}
	return source.NewFile(in.name, src), true
}

// readNamed finds and reads the files named on the command line.
func (s *session) readNamed() bool {
	in, ok := s.inputs(s.opts.files)
	return s.read(in) && ok
}

// libraries returns the libraries and the allow list the flags (or a spec)
// ask for.
func (s *session) libraries(lib string, allow []string) ([]*builtin.Library, []string, error) {
	if lib == "" {
		lib = defaultLibs
	}
	var libs []*builtin.Library
	known := map[string]bool{}
	for _, name := range strings.Split(lib, ",") {
		l, ok := libraries[strings.TrimSpace(name)]
		if !ok {
			names := libraryNames()
			list := strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1]
			return nil, nil, fmt.Errorf("unknown library '%s' in --lib; the libraries are %s", name, list)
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
	return elab.New(asts, elab.Options{Libraries: libs, Allow: allow, Elsewhere: s.elsewhere(libs)})
}

// elsewhere says where the chips are that the design cannot use, for the
// help of E010: in a library that --lib leaves out, or in a std file that
// is not named.
func (s *session) elsewhere(libs []*builtin.Library) map[string]string {
	where := map[string]string{}
	if s.std.Usable() {
		names, _ := s.std.Files()
		in, _ := s.inputs(names)
		for _, i := range in {
			src, err := os.ReadFile(i.path)
			if err != nil {
				continue
			}
			f, _ := parser.ParseFile(source.NewFile(i.name, src))
			for _, c := range f.Chips {
				where[c.Name.Name] = fmt.Sprintf("%s: name that file too, on the command line or in a spec's \"files\"", i.name)
			}
		}
	}
	used := map[*builtin.Library]bool{}
	for _, l := range libs {
		used[l] = true
	}
	for _, name := range libraryNames() {
		if l := libraries[name]; !used[l] {
			for _, n := range l.Names() {
				where[n] = fmt.Sprintf("the %s library, which --lib leaves out", name)
			}
		}
	}
	return where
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
	sm, diags := sim.Build(nl, sim.Options{Strict: s.opts.strict,
		OnWrite: func(path string, cell int, prev, next uint64) {
			if s.onWrite != nil {
				s.onWrite(path, cell, prev, next)
			}
		}})
	// mhdl check builds every top: a chip inside several of them reports a
	// bad init once.
	if s.built == nil {
		s.built = map[string]bool{}
	}
	for _, d := range diags {
		key := fmt.Sprintf("%s|%p|%d|%d|%s", d.Code, d.Span.File, d.Span.Start, d.Span.End, d.Message)
		if !s.built[key] {
			s.built[key] = true
			s.diags = append(s.diags, d)
		}
	}
	// An error anywhere in the design stops here, even one outside the top
	// chip, such as a chip defined twice.
	if sm == nil || s.diags.HasErrors() || d.HasErrors() {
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
		diag.WriteColor(s.stderr, d, s.colors(s.stderr))
	}
	if total > shown {
		fmt.Fprintf(s.stderr, "mhdl %s: %s not shown\n", s.cmd, diag.Count(total-shown, "more error"))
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
	enc.SetEscapeHTML(false) // "Mux<32>" and "sel <- x" as written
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
	if !s.readNamed() {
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
	if !s.readNamed() {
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
	var watched []column
	if code == exitOK && !s.opts.json {
		if err := s.startViews(); err != nil {
			s.closeViews()
			return s.usageError("%v", err)
		}
		defer s.closeViews() // after an early return; the end of the run closes them first
	}
	if code == exitOK {
		watched = s.watchedColumns(sm)
	}
	s.finish(d)
	doc := &runJSON{Errors: []diag.Record{}, Warnings: []diag.Record{}}
	doc.Errors, doc.Warnings = s.split()
	if !s.opts.json {
		s.writeText()
	}
	if code != exitOK {
		if s.opts.json && code == exitCompile {
			writeJSON(s.stdout, doc)
		}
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
	inputs, err := s.driven(sm)
	if err != nil {
		return s.usageError("%v", err)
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
		if sm.IsClock(sim.Watch{Op: op}) {
			return s.usageError("--until: '%s' is the clock, which has no value during a cycle; --cycles N stops after N cycles", strings.TrimSpace(path))
		}
		v, err := builtin.ParseUint(strings.TrimSpace(val))
		if err != nil {
			return s.usageError("--until: %v", err)
		}
		if !builtin.Fits(v, op.Width) {
			return s.usageError("--until: %d does not fit in '%s', which has %s", v, strings.TrimSpace(path), diag.Count(op.Width, "bit"))
		}
		until = func() bool { return sm.Get(op) == v }
	}
	var rec *trace.Recorder
	closeTrace := func() error { return nil }
	if s.opts.trace != "" {
		var err error
		if rec, closeTrace, err = s.openTrace(sm, watched, s.opts.period); err != nil {
			return s.usageError("%v", err)
		}
	}
	if s.opts.changes {
		s.onWrite = func(path string, cell int, prev, next uint64) {
			c := newChange(sm, path, cell, prev, next)
			if s.opts.json {
				doc.Changes = append(doc.Changes, c)
			} else {
				fmt.Fprintln(s.stdout, c)
			}
		}
	}

	cols := dedup(withoutClock(sm, append(defaultColumns(sm), watched...)))
	keepRows := s.opts.table || len(s.opts.watches) > 0
	var last []string
	if s.opts.table && !s.opts.json {
		printRow(s.stdout, header(cols), cols)
	}
	r := sm.Run(sim.RunOptions{
		MaxCycles:  s.opts.cycles,
		Inputs:     inputs,
		HaltOnLoop: !s.opts.noHalt,
		Until:      until,
		Timeout:    s.opts.timeout,
		Sample: func(cycle int) {
			switch {
			case s.opts.json:
				doc.Signals = rawValues(sm, cols)
				if keepRows {
					doc.Rows = append(doc.Rows, jsonRow{cycle, doc.Signals})
				}
			default:
				last = row(sm, cols, cycle)
				if s.opts.table {
					printRow(s.stdout, last, cols)
				}
			}
			if rec != nil {
				rec.Sample()
			}
		},
		Edge: func(int) {
			if rec != nil {
				rec.Edge()
			}
		},
	})
	s.onWrite = nil
	if !s.opts.table && !s.opts.json && last != nil {
		printRow(s.stdout, header(cols), cols)
		printRow(s.stdout, last, cols)
	}
	code = exitOK
	var msg string
	took := s.opts.period.Of(r.Cycles).Text()
	switch r.Stop {
	case sim.Settled:
		msg = "settled the logic once (--cycles 0)"
	case sim.FixedPoint:
		msg = fmt.Sprintf("stopped at a fixed point after %s (%s)", diag.Count(r.Cycles, "cycle"), took)
	case sim.Until:
		msg = fmt.Sprintf("stopped at %s after %s (%s)", s.opts.until, diag.Count(r.Cycles, "cycle"), took)
	case sim.CycleLimit:
		msg = fmt.Sprintf("reached the cycle ceiling of %d (%s)", r.Cycles, took)
		code = exitRuntime
	case sim.TimedOut:
		msg = fmt.Sprintf("timed out after %v (%s)", s.opts.timeout, diag.Count(r.Cycles, "cycle"))
		code = exitRuntime
	case sim.Faulted:
		msg = sm.Fault().Error()
		code = exitRuntime
	}
	if !s.opts.json {
		if code == exitRuntime {
			fmt.Fprintf(s.stderr, "mhdl run: runtime error: %s\n", msg)
		} else {
			fmt.Fprintf(s.stderr, "mhdl run: %s\n", msg)
		}
	}
	problem := func(err error) {
		fmt.Fprintf(s.stderr, "mhdl run: %v\n", err)
		if code == exitOK {
			code = exitUsage
		}
	}
	if err := closeTrace(); err != nil {
		problem(err)
	}
	// Dumps come whatever stopped the run: a run that did not stop is when
	// they help the most.
	for i := range s.opts.dumps {
		d := &s.opts.dumps[i]
		if s.opts.json && d.file == "" {
			if doc.Dumps == nil {
				doc.Dumps = map[string]any{}
			}
			doc.Dumps[d.path] = memoryJSON(d.mem, d.first, d.size, false)
			continue
		}
		if err := d.write(s.stdout, opt, s.view(d.view)); err != nil {
			problem(err)
		}
	}
	if err := s.closeViews(); err != nil {
		problem(err)
	}
	if s.opts.json {
		doc.OK, doc.Stop, doc.Cycles = code == exitOK, stopNames[r.Stop], r.Cycles
		doc.Period, doc.Time = s.opts.period.String(), s.opts.period.Of(r.Cycles).String()
		if code == exitRuntime {
			doc.Error = msg
		}
		doc.State = finalState(sm)
		writeJSON(s.stdout, doc)
	}
	return code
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
	if op, ok, err := topInput(sm, name); err != nil {
		return err
	} else if ok {
		if !builtin.Fits(v, op.Width) {
			return fmt.Errorf("%d does not fit in '%s', which has %s", v, name, diag.Count(op.Width, "bit"))
		}
		sm.Set(op, v)
		return nil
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
		return fmt.Errorf("%d does not fit in a cell of %s", v, diag.Count(m.Layout().Width, "bit"))
	}
	if !builtin.Put(lm, cell, v) {
		return fmt.Errorf("'%s' is hardwired to %d, so it cannot be set to %d", name, m.Peek(cell), v)
	}
	return nil
}

// topInput finds a whole input of the top chip by name. The clock is not
// one: the tool drives it.
func topInput(sm *sim.Sim, name string) (elab.Operand, bool, error) {
	nl := sm.Netlist()
	op, found := nl.Lookup(name)
	if !found {
		return op, false, nil
	}
	if nl.Clock >= 0 && op.Sig == nl.Clock {
		return op, false, fmt.Errorf("'%s' is the clock of %s: the tool drives it, one rising edge per cycle, and --period sets the length of a cycle", name, nl.Top)
	}
	for _, i := range nl.Inputs {
		if op.Sig == i && op.Lo == 0 && op.Width == nl.Signals[i].Width {
			return op, true, nil
		}
	}
	return op, false, nil
}

// driven reads --drive: a waveform for each input it names. An input that
// --set also gives, a change the run never reaches and the clock are errors.
func (s *session) driven(sm *sim.Sim) ([]sim.Input, error) {
	setBy := map[string]bool{}
	for _, kv := range s.opts.sets {
		name, _, _ := strings.Cut(kv, "=")
		setBy[strings.TrimPrefix(strings.TrimSpace(name), "top.")] = true
	}
	var inputs []sim.Input
	driven := map[string]bool{}
	for _, flag := range s.opts.drives {
		name, points, err := wave.ParseFlag(flag)
		if err != nil {
			return nil, fmt.Errorf("--drive: %v", err)
		}
		short := strings.TrimPrefix(name, "top.")
		op, ok, err := topInput(sm, name)
		switch {
		case err != nil:
			return nil, fmt.Errorf("--drive %s: %v", name, err)
		case !ok:
			return nil, fmt.Errorf("--drive %s: '%s' is not an input of %s; a waveform drives an input of the top chip", name, name, sm.Netlist().Top)
		case setBy[short]:
			return nil, fmt.Errorf("--drive %s: --set also gives '%s'; a --set is a waveform with one value, so keep one of them", name, name)
		case driven[short]:
			return nil, fmt.Errorf("--drive %s: '%s' is driven twice; give all its changes in one --drive", name, name)
		}
		driven[short] = true
		w, err := wave.New(points, s.opts.period, op.Width)
		if err != nil {
			return nil, fmt.Errorf("--drive %s: %v", name, err)
		}
		if last := points[len(points)-1].Key; s.opts.cycles == 0 && w.Last() > 0 {
			return nil, fmt.Errorf("--drive %s: '%s' is cycle %d, but --cycles 0 only settles the logic once", name, last, w.Last())
		} else if s.opts.cycles > 0 && w.Last() >= s.opts.cycles {
			return nil, fmt.Errorf("--drive %s: '%s' is cycle %d, but the run stops at its ceiling of %s (--cycles)", name, last, w.Last(), diag.Count(s.opts.cycles, "cycle"))
		}
		inputs = append(inputs, sim.Input{Op: op, Wave: w})
	}
	return inputs, nil
}

// test runs a JSON test spec.
func (s *session) test() int {
	if s.opts.spec == "" {
		return s.usageError("--spec is required")
	}
	f, err := spec.Load(s.opts.spec, s.opts.includes, s.std)
	if err != nil {
		return s.usageError("%v", err)
	}
	files, ok := s.inputs(s.opts.files)
	if !ok {
		return exitUsage
	}
	for _, p := range f.Files {
		name, path, _ := f.Design(p)
		files = append(files, input{name, path})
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
	var watched []column
	if d != nil {
		_, sm, code = s.netlist(d, top)
		if code == exitUsage {
			return exitUsage
		}
		if code == exitOK {
			watched = s.watchedColumns(sm)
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
	opts := spec.Options{Mem: memfile.Options{BigEndian: s.opts.bigEndian}}
	closeTrace := func() error { return nil }
	if s.opts.trace != "" {
		rec, closer, err := s.openTrace(sm, watched, f.Period())
		if err != nil {
			return s.usageError("%v", err)
		}
		opts.Sample, opts.Edge, closeTrace = rec.Sample, rec.Edge, closer
	}
	r, err := spec.Run(f, sm, opts)
	if terr := closeTrace(); terr != nil {
		fmt.Fprintf(s.stderr, "mhdl test: %v\n", terr)
		if err == nil && r.OK {
			return exitUsage
		}
	}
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
