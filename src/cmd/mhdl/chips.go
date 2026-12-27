package main

import (
	"fmt"
	"io"
	"strings"

	"github.com/ideras/mhdl/ast"
	"github.com/ideras/mhdl/builtin"
	"github.com/ideras/mhdl/compile"
	"github.com/ideras/mhdl/diag"
	"github.com/ideras/mhdl/elab"
	"github.com/ideras/mhdl/parser"
	"github.com/ideras/mhdl/sim"
	"github.com/ideras/mhdl/source"
	"github.com/ideras/mhdl/stdlib"
	"github.com/ideras/mhdl/term"
)

// chipInfo describes one chip for mhdl chips: a built-in, a std chip or a
// chip of a file named on the command line. The JSON form is for tools such
// as the VS Code extension.
type chipInfo struct {
	Name      string      `json:"name"`
	Signature string      `json:"signature"`
	Library   string      `json:"library,omitempty"` // a built-in's library
	File      string      `json:"file,omitempty"`    // where an MHDL chip is defined
	Doc       string      `json:"doc,omitempty"`
	Params    []paramInfo `json:"params,omitempty"`
	Pins      []pinInfo   `json:"pins"`
	Clocked   bool        `json:"clocked,omitempty"`
	Loadable  bool        `json:"loadable,omitempty"`
	Memory    *memoryInfo `json:"memory,omitempty"`  // the memory of the instance with the defaults
	Example   string      `json:"example,omitempty"` // an instance of the chip: a built-in's own, else made from its ports

	lines []portLine
	is    string // the "is" line of a built-in
}

type paramInfo struct {
	Name     string `json:"name"`
	Default  string `json:"default,omitempty"` // an expression for an MHDL chip
	Required bool   `json:"required,omitempty"`
	Min      uint64 `json:"min,omitempty"`
	Max      uint64 `json:"max,omitempty"`
}

type pinInfo struct {
	Name   string `json:"name"`
	Dir    string `json:"dir"`            // in, out
	Width  string `json:"width"`          // as written: "1", "N", "clog2(NREGS)"
	Type   string `json:"type,omitempty"` // the enum or the struct it is declared with
	AtEdge bool   `json:"atEdge,omitempty"`
	Clock  bool   `json:"clock,omitempty"` // the chip's clock: "in clock clk"
	Doc    string `json:"doc,omitempty"`
}

type memoryInfo struct {
	Cell   string `json:"cell,omitempty"`
	Depth  int    `json:"depth"`
	Width  int    `json:"width"`
	Base   uint64 `json:"base"`
	Stride uint64 `json:"stride"`
}

// portLine is one line of pins in the text form, with a note on the right.
type portLine struct {
	dir  string
	pins []pinInfo
	note string
}

// chipGroup is one section of the list: a library, a std file or a file.
type chipGroup struct {
	Library string     `json:"library,omitempty"`
	File    string     `json:"file,omitempty"`
	Chips   []chipInfo `json:"chips"`
}

// chipsJSON is the document of mhdl chips --json without a name.
type chipsJSON struct {
	Libraries []chipGroup `json:"libraries,omitempty"`
	Std       *stdJSON    `json:"std,omitempty"`
	Files     []chipGroup `json:"files,omitempty"`
}

type stdJSON struct {
	Folder string      `json:"folder"` // "" when there is none
	Note   string      `json:"note,omitempty"`
	Files  []chipGroup `json:"files"`
}

// chips lists the chips a design can use: the built-ins of the libraries,
// grouped by library, and the std chips; or, given files, the chips of
// those files. Given a name, it describes that chip.
func (s *session) chips() int {
	var files, names []string
	for _, a := range s.opts.files {
		if strings.HasSuffix(a, ".hdl") {
			files = append(files, a)
		} else {
			names = append(names, a)
		}
	}
	if len(names) > 1 {
		return s.usageError("give at most one chip name, got %s", strings.Join(names, ", "))
	}
	s.opts.files = files
	b, err := compile.Select(s.opts.lib, nil)
	if err != nil {
		return s.usageError("%v", err)
	}
	if !s.readNamed() {
		return exitUsage
	}
	given, ok := s.parseGroups(s.files)
	stdGroups, stdNote := s.stdGroups()
	if !ok {
		return exitCompile
	}
	var libGroups []chipGroup
	for _, l := range b.Libraries {
		g := chipGroup{Library: l.Name}
		for _, spec := range l.Specs {
			g.Chips = append(g.Chips, builtinInfo(l.Name, spec))
		}
		libGroups = append(libGroups, g)
	}

	if len(names) == 0 {
		if s.opts.json {
			doc := chipsJSON{Files: given}
			if len(files) == 0 {
				doc.Libraries = libGroups
				doc.Std = &stdJSON{Folder: s.std.Path, Note: stdNote, Files: stdGroups}
				if doc.Std.Files == nil {
					doc.Std.Files = []chipGroup{}
				}
				if stdNote != "" {
					doc.Std.Folder = ""
				}
			}
			writeJSON(s.stdout, doc)
			return exitOK
		}
		p := s.colors(s.stdout)
		if len(files) > 0 {
			writeGroups(s.stdout, given, "", listColumn(given), p)
			return exitOK
		}
		col := listColumn(append(append([]chipGroup{}, libGroups...), stdGroups...))
		writeGroups(s.stdout, libGroups, "", col, p)
		fmt.Fprintln(s.stdout)
		if stdNote == "" {
			fmt.Fprintf(s.stdout, "%s %s\n", p.Paint("std folder", term.Bold), s.std.Path)
		} else {
			fmt.Fprintf(s.stdout, "%s %s\n", p.Paint("std folder:", term.Bold), stdNote)
		}
		writeGroups(s.stdout, stdGroups, "  ", col-2, p)
		return exitOK
	}

	name := names[0]
	var found []chipInfo
	var candidates []string
	for _, groups := range [][]chipGroup{given, libGroups, stdGroups} {
		for _, g := range groups {
			for _, c := range g.Chips {
				candidates = append(candidates, c.Name)
				if c.Name == name {
					found = append(found, c)
				}
			}
		}
	}
	if len(found) == 0 {
		if lib := compile.LibraryOf(name); lib != "" {
			return s.usageError("'%s' is in the %s library, which --lib leaves out", name, lib)
		}
		if near := elab.Suggest(name, candidates); near != "" {
			return s.usageError("no chip named '%s'; did you mean '%s'?", name, near)
		}
		return s.usageError("no chip named '%s'; 'mhdl chips' lists them", name)
	}
	if s.opts.json {
		writeJSON(s.stdout, found)
		return exitOK
	}
	for i, c := range found {
		if i > 0 {
			fmt.Fprintln(s.stdout)
		}
		writeChip(s.stdout, c, s.colors(s.stdout))
	}
	return exitOK
}

// parseGroups parses files and describes their chips, one group per file.
// After a syntax error it prints the diagnostics and reports false.
func (s *session) parseGroups(files []*source.File) ([]chipGroup, bool) {
	var groups []chipGroup
	var parsed []*ast.File
	types := typeWidths{enums: map[string]*ast.Enum{}, structs: map[string]*ast.Struct{}} // of all the files: they are one design
	ok := true
	for _, f := range files {
		a, diags := parser.ParseFile(f)
		for _, d := range diags {
			diag.WriteColor(s.stderr, d, s.colors(s.stderr))
			ok = false
		}
		parsed = append(parsed, a)
		for _, e := range a.Enums {
			types.enums[e.Name.Name] = e
		}
		for _, st := range a.Structs {
			types.structs[st.Name.Name] = st
		}
	}
	for i, a := range parsed {
		g := chipGroup{File: files[i].Name}
		for _, c := range a.Chips {
			g.Chips = append(g.Chips, mhdlInfo(files[i].Name, c, types))
		}
		groups = append(groups, g)
	}
	return groups, ok
}

// stdGroups describes the chips of every file of the std folder, and says
// why there are none.
func (s *session) stdGroups() ([]chipGroup, string) {
	switch {
	case s.std.Off:
		return nil, "left out by --no-std"
	case s.std.Path == "":
		_, err := s.std.Resolve("std/core.hdl")
		return nil, fmt.Sprint(err)
	}
	names, err := s.std.Files()
	if err != nil {
		if s.std.Env {
			return nil, fmt.Sprintf("%s is '%s', which is not a folder", stdlib.EnvVar, s.std.Path)
		}
		return nil, fmt.Sprintf("cannot read %s: %v", s.std.Path, unwrapPath(err))
	}
	in, _ := s.inputs(names)
	var files []*source.File
	for _, i := range in {
		if f, ok := s.load(i); ok {
			files = append(files, f)
		}
	}
	groups, _ := s.parseGroups(files)
	return groups, ""
}

// builtinInfo describes a built-in chip, with the memory of its instance
// with the default parameters.
func builtinInfo(lib string, spec *builtin.Spec) chipInfo {
	c := chipInfo{Name: spec.Name, Signature: spec.Signature(), Library: lib, Doc: spec.Doc, Example: spec.Example, Pins: []pinInfo{}}
	for _, p := range spec.Params {
		pi := paramInfo{Name: p.Name, Required: p.Required, Min: p.Min, Max: p.Max}
		if !p.Required {
			pi.Default = fmt.Sprint(p.Default)
		}
		c.Params = append(c.Params, pi)
	}
	for _, p := range spec.Pins {
		dir := "in"
		if p.Dir == builtin.DirOut {
			dir = "out"
		}
		pin := pinInfo{Name: p.Name, Dir: dir, Width: p.Width, AtEdge: p.AtEdge, Clock: p.Clock}
		c.Pins = append(c.Pins, pin)
		if n := len(c.lines); n > 0 && !p.Clock && c.lines[n-1].dir == dir && !c.lines[n-1].pins[0].Clock && c.lines[n-1].pins[0].AtEdge == p.AtEdge {
			c.lines[n-1].pins = append(c.lines[n-1].pins, pin)
			continue
		}
		line := portLine{dir: dir, pins: []pinInfo{pin}}
		if p.AtEdge {
			line.note = "sampled at the clock edge"
		}
		c.lines = append(c.lines, line)
	}
	describeInstance(&c, spec)
	return c
}

// typeWidths are the enums and the structs of the files that mhdl chips reads.
type typeWidths struct {
	enums   map[string]*ast.Enum
	structs map[string]*ast.Struct
}

// of returns the width of a type as text, or "" when it is unknown: no file
// has it, or its declaration has an error, which mhdl check reports. depth
// stops at a struct that holds itself.
func (t typeWidths) of(name string, depth int) string {
	if e := t.enums[name]; e != nil {
		return ast.ExprString(e.Width)
	}
	st := t.structs[name]
	if st == nil || depth > elab.MaxDepth {
		return ""
	}
	total := uint64(0)
	for _, f := range st.Fields {
		width := "1"
		switch {
		case f.Type != nil:
			width = t.of(f.Type.Name, depth+1)
		case f.Width != nil:
			w, err := ast.Eval(f.Width, func(string) (uint64, bool) { return 0, false })
			if err != nil {
				return ""
			}
			width = fmt.Sprint(w)
		}
		w, err := builtin.ParseUint(width)
		if err != nil {
			return ""
		}
		total += w
	}
	return fmt.Sprint(total)
}

// describeInstance builds the chip with its default parameters (a required
// one takes its smallest value, at least 1) and fills in the "is" line.
func describeInstance(c *chipInfo, spec *builtin.Spec) {
	p := builtin.Params{}
	for _, prm := range spec.Params {
		p[prm.Name] = prm.Default
		if prm.Required {
			p[prm.Name] = max(prm.Min, 1)
		}
	}
	if spec.Validate != nil && spec.Validate(p) != nil {
		return
	}
	comp, err := spec.New(p, &chipEnv{})
	if err != nil {
		return
	}
	var parts []string
	if _, ok := comp.(builtin.Clocked); ok {
		c.Clocked = true
		parts = append(parts, "Clocked")
	}
	if m, ok := comp.(builtin.Memory); ok {
		l := m.Layout()
		c.Memory = &memoryInfo{Cell: l.Cell, Depth: l.Depth, Width: l.Width, Base: l.Base, Stride: max(l.Stride, 1)}
		text := fmt.Sprintf("Memory %s[%d] of %s", l.Cell, l.Depth, diag.Count(l.Width, "bit"))
		if l.Depth == 1 {
			text = "Memory: one cell of " + diag.Count(l.Width, "bit")
		}
		if len(spec.Params) > 0 {
			text += " with the defaults"
		}
		if !l.Indexed() {
			text += ", at " + l.Bounds()
		}
		parts = append(parts, text)
	}
	if _, ok := comp.(builtin.Loadable); ok {
		c.Loadable = true
		parts = append(parts, "Loadable")
	}
	if len(parts) == 0 {
		parts = append(parts, "combinational")
	}
	c.is = strings.Join(parts, "; ")
}

// mhdlInfo describes a chip written in Mini-HDL, with the doc comments of
// the chip and of its port lines. types gives the width of the ports declared
// with an enum or a struct.
func mhdlInfo(file string, ch *ast.Chip, types typeWidths) chipInfo {
	c := chipInfo{Name: ch.Name.Name, Signature: ch.Name.Name, File: file, Doc: ch.Doc(), Pins: []pinInfo{}}
	var ps []string
	for _, prm := range ch.Params {
		pi := paramInfo{Name: prm.Name.Name, Required: prm.Default == nil}
		text := prm.Name.Name
		if prm.Default != nil {
			pi.Default = ast.ExprString(prm.Default)
			text += " = " + pi.Default
		}
		c.Params = append(c.Params, pi)
		ps = append(ps, text)
	}
	if len(ps) > 0 {
		c.Signature += "<" + strings.Join(ps, ", ") + ">"
	}
	for _, port := range ch.Ports {
		line := portLine{dir: port.Dir.String(), note: port.Doc()}
		for _, d := range port.Decls {
			width := "1"
			if d.Width != nil {
				width = ast.ExprString(d.Width)
			}
			typ := ""
			if d.Type != nil {
				typ = d.Type.Name
				width = types.of(typ, 0)
			}
			pin := pinInfo{Name: d.Name.Name, Dir: line.dir, Width: width, Type: typ, Clock: port.Clock, Doc: line.note}
			c.Pins = append(c.Pins, pin)
			line.pins = append(line.pins, pin)
		}
		c.lines = append(c.lines, line)
	}
	c.Example = example(ch)
	return c
}

// example writes an instance of an MHDL chip, each pin connected to a signal
// of its name: "HalfAdder halfAdder(a <- a, b <- b, sum -> sum, carry ->
// carry);". A parameter with no default is written as its name, for the
// reader to replace.
func example(ch *ast.Chip) string {
	name := ch.Name.Name
	label := strings.ToLower(name[:1]) + name[1:]
	var args []string
	named := false
	for _, prm := range ch.Params {
		switch {
		case prm.Default != nil:
			named = true // a later required parameter needs its name
		case named:
			args = append(args, prm.Name.Name+" = "+prm.Name.Name)
		default:
			args = append(args, prm.Name.Name)
		}
	}
	generics := ""
	if len(args) > 0 {
		generics = "<" + strings.Join(args, ", ") + ">"
	}
	var conns []string
	for _, port := range ch.Ports {
		for _, d := range port.Decls {
			arrow := " <- "
			if port.Dir == ast.Output {
				arrow = " -> "
			}
			conns = append(conns, d.Name.Name+arrow+d.Name.Name)
		}
	}
	return fmt.Sprintf("%s%s %s(%s);", name, generics, label, strings.Join(conns, ", "))
}

// noteColumn is where the notes on the right of mhdl chips start.
const noteColumn = 50

// writeChip prints one chip in full:
//
//	RegFile<N = 32, NREGS = 32>                        library mips
//	  two combinational read ports, one write port at the edge; register 0 is hardwired to 0
//	  in   ra1[clog2(NREGS)], ra2[clog2(NREGS)]
//	  in   wa[clog2(NREGS)], wd[N], we                 sampled at the clock edge
//	  out  rd1[N], rd2[N]
//	  is   Clocked; Memory r[32] of 32 bits with the defaults; Loadable
//	  use  RegFile<32, 32> rf(clk <- clk, ra1 <- rs, ...);
//
// In colors: the chip's name in bold and its parameters and widths in cyan,
// in green, out in blue and the clock in yellow, the example in bold, and
// what is about the chip rather than its use (where it is, its limits, the
// pins' notes, what it is) dimmed.
func writeChip(w io.Writer, c chipInfo, p term.Painter) {
	where := "library " + c.Library
	if c.Library == "" {
		where = c.File
	}
	noted(w, c.Signature, signature(c, p), p.Paint(where, term.Dim))
	for _, line := range strings.Split(c.Doc, "\n") {
		if line != "" {
			fmt.Fprintf(w, "  %s\n", line)
		}
	}
	if r := ranges(c.Params); r != "" {
		fmt.Fprintf(w, "  %s\n", p.Paint("where "+r, term.Dim))
	}
	for _, l := range c.lines {
		var plain, painted []string
		for _, pin := range l.pins {
			plain = append(plain, pinText(pin))
			painted = append(painted, pinColors(pin, p))
		}
		label := fmt.Sprintf("%-4s", l.dir)
		color := term.Green
		if l.dir == "out" {
			color = term.Blue
		}
		noted(w, "  "+label+" "+strings.Join(plain, ", "), "  "+p.Paint(label, color)+" "+strings.Join(painted, ", "),
			p.Paint(l.note, term.Dim))
	}
	if c.is != "" {
		fmt.Fprintf(w, "  %s\n", p.Paint("is   "+c.is, term.Dim))
	}
	if c.Example != "" {
		fmt.Fprintf(w, "  %s %s\n", p.Paint("use ", term.Bold, term.Magenta), p.Paint(c.Example, term.Bold))
		if stdlib.IsStd(c.File) {
			fmt.Fprintf(w, "  %s\n", p.Paint(fmt.Sprintf("     with %s: name it on the command line, or in a spec's \"files\"", c.File), term.Dim))
		}
	}
}

// noted prints a line with a note on the right. plain is the line as it
// reads, which sets the column of the note, and painted the line to print.
func noted(w io.Writer, plain, painted, note string) {
	if note == "" {
		fmt.Fprintln(w, painted)
		return
	}
	pad := max(noteColumn, len(plain)+1) - len(plain)
	fmt.Fprintf(w, "%s%s %s\n", painted, strings.Repeat(" ", pad), note)
}

// signature paints a chip's signature: its name in bold, its parameters in
// cyan.
func signature(c chipInfo, p term.Painter) string {
	return p.Paint(c.Name, term.Bold) + p.Paint(c.Signature[len(c.Name):], term.Cyan)
}

func pinText(p pinInfo) string {
	if p.Clock {
		return "clock " + p.Name
	}
	if p.Type != "" {
		return p.Type + " " + p.Name
	}
	if p.Width == "1" {
		return p.Name
	}
	return p.Name + "[" + p.Width + "]"
}

// pinColors is pinText in colors: the clock in yellow, a width in cyan.
func pinColors(pin pinInfo, p term.Painter) string {
	switch {
	case pin.Clock:
		return p.Paint("clock", term.Yellow) + " " + pin.Name
	case pin.Type != "":
		return p.Paint(pin.Type, term.Cyan) + " " + pin.Name
	case pin.Width == "1":
		return pin.Name
	}
	return pin.Name + p.Paint("["+pin.Width+"]", term.Cyan)
}

// ranges describes the limits of the parameters: "1 <= N <= 64, DEPTH >= 1".
func ranges(params []paramInfo) string {
	var rs []string
	for _, p := range params {
		switch {
		case p.Max != 0:
			rs = append(rs, fmt.Sprintf("%d <= %s <= %d", p.Min, p.Name, p.Max))
		case p.Min != 0:
			rs = append(rs, fmt.Sprintf("%s >= %d", p.Name, p.Min))
		}
	}
	return strings.Join(rs, ", ")
}

// maxListColumn is the widest signature column of the list; a longer
// signature has its line to itself.
const maxListColumn = 28

// listColumn returns the width of the signature column of a list.
func listColumn(groups []chipGroup) int {
	width := 0
	for _, g := range groups {
		for _, c := range g.Chips {
			if len(c.Signature) <= maxListColumn {
				width = max(width, len(c.Signature))
			}
		}
	}
	return width
}

// writeGroups prints one line per chip, under a heading per group: the
// signature and the first sentence of the documentation. In colors, the
// headings and the names are bold, and the parameters cyan.
func writeGroups(w io.Writer, groups []chipGroup, indent string, col int, p term.Painter) {
	for i, g := range groups {
		if i > 0 && indent == "" {
			fmt.Fprintln(w)
		}
		if g.Library != "" {
			fmt.Fprintf(w, "%s%s\n", indent, p.Paint("library "+g.Library, term.Bold))
		} else {
			fmt.Fprintf(w, "%s%s\n", indent, p.Paint(g.File, term.Bold))
		}
		for _, c := range g.Chips {
			syn := ast.Synopsis(c.Doc)
			sig := signature(c, p)
			pad := strings.Repeat(" ", max(0, col-len(c.Signature)))
			switch {
			case syn == "":
				fmt.Fprintf(w, "%s  %s\n", indent, sig)
			case len(c.Signature) > col:
				fmt.Fprintf(w, "%s  %s\n%s  %s  %s\n", indent, sig, indent, strings.Repeat(" ", col), syn)
			default:
				fmt.Fprintf(w, "%s  %s%s  %s\n", indent, sig, pad, syn)
			}
		}
	}
}

// chipEnv is the environment of the instance that mhdl chips builds to
// describe a built-in: nothing runs, so it only keeps the storage budget.
type chipEnv struct{ cells int }

func (e *chipEnv) Path() string { return "top" }
func (e *chipEnv) Strict() bool { return false }
func (e *chipEnv) Reserve(cells int) error {
	if cells < 0 || e.cells+cells > sim.DefaultMaxCells {
		return fmt.Errorf("too many cells")
	}
	e.cells += cells
	return nil
}
func (e *chipEnv) Fault(string, ...any)      {}
func (e *chipEnv) Wrote(int, uint64, uint64) {}

var _ builtin.Env = (*chipEnv)(nil)
