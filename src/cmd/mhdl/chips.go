package main

import (
	"fmt"
	"io"
	"strings"

	"github.com/ideras/mhdl/ast"
	"github.com/ideras/mhdl/builtin"
	"github.com/ideras/mhdl/diag"
	"github.com/ideras/mhdl/elab"
	"github.com/ideras/mhdl/parser"
	"github.com/ideras/mhdl/sim"
	"github.com/ideras/mhdl/source"
	"github.com/ideras/mhdl/stdlib"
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
	Memory    *memoryInfo `json:"memory,omitempty"` // the memory of the instance with the defaults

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
	Dir    string `json:"dir"`   // in, out
	Width  string `json:"width"` // as written: "1", "N", "clog2(NREGS)"
	AtEdge bool   `json:"atEdge,omitempty"`
	Clock  bool   `json:"clock,omitempty"` // the chip's clock: "in clock clk"
	Doc    string `json:"doc,omitempty"`
}

type memoryInfo struct {
	Cell   string   `json:"cell,omitempty"`
	Depth  int      `json:"depth"`
	Width  int      `json:"width"`
	Base   uint64   `json:"base"`
	Stride uint64   `json:"stride"`
	Names  []string `json:"names,omitempty"`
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
	libs, _, err := s.libraries(s.opts.lib, nil)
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
	for _, l := range libs {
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
		if len(files) > 0 {
			writeGroups(s.stdout, given, "", listColumn(given))
			return exitOK
		}
		col := listColumn(append(append([]chipGroup{}, libGroups...), stdGroups...))
		writeGroups(s.stdout, libGroups, "", col)
		fmt.Fprintln(s.stdout)
		if stdNote == "" {
			fmt.Fprintf(s.stdout, "std folder %s\n", s.std.Path)
		} else {
			fmt.Fprintf(s.stdout, "std folder: %s\n", stdNote)
		}
		writeGroups(s.stdout, stdGroups, "  ", col-2)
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
		for _, l := range libraries {
			if l.Lookup(name) != nil {
				return s.usageError("'%s' is in the %s library, which --lib leaves out", name, l.Name)
			}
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
		writeChip(s.stdout, c)
	}
	return exitOK
}

// parseGroups parses files and describes their chips, one group per file.
// After a syntax error it prints the diagnostics and reports false.
func (s *session) parseGroups(files []*source.File) ([]chipGroup, bool) {
	var groups []chipGroup
	ok := true
	for _, f := range files {
		a, diags := parser.ParseFile(f)
		for _, d := range diags {
			diag.Write(s.stderr, d)
			ok = false
		}
		g := chipGroup{File: f.Name}
		for _, c := range a.Chips {
			g.Chips = append(g.Chips, mhdlInfo(f.Name, c))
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
	c := chipInfo{Name: spec.Name, Signature: spec.Signature(), Library: lib, Doc: spec.Doc, Pins: []pinInfo{}}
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
		c.Memory = &memoryInfo{Cell: l.Cell, Depth: l.Depth, Width: l.Width, Base: l.Base, Stride: max(l.Stride, 1), Names: l.Names}
		text := fmt.Sprintf("Memory %s[%d] of %s", l.Cell, l.Depth, bits(l.Width))
		if l.Depth == 1 {
			text = "Memory: one cell of " + bits(l.Width)
		}
		if len(spec.Params) > 0 {
			text += " with the defaults"
		}
		if !l.Indexed() {
			text += ", at " + l.Bounds()
		}
		if len(l.Names) > 1 {
			text += fmt.Sprintf(", named %s to %s", l.Names[0], l.Names[len(l.Names)-1])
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

func bits(n int) string {
	if n == 1 {
		return "1 bit"
	}
	return fmt.Sprintf("%d bits", n)
}

// mhdlInfo describes a chip written in Mini-HDL, with the doc comments of
// the chip and of its port lines.
func mhdlInfo(file string, ch *ast.Chip) chipInfo {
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
			pin := pinInfo{Name: d.Name.Name, Dir: line.dir, Width: width, Clock: port.Clock, Doc: line.note}
			c.Pins = append(c.Pins, pin)
			line.pins = append(line.pins, pin)
		}
		c.lines = append(c.lines, line)
	}
	return c
}

// noteColumn is where the notes on the right of mhdl chips start.
const noteColumn = 50

// writeChip prints one chip in full:
//
//	RegFile<N = 32, NREGS = 32>                        library mips
//	  two combinational read ports, one write port at the edge; $zero is hardwired
//	  in   ra1[clog2(NREGS)], ra2[clog2(NREGS)]
//	  in   wa[clog2(NREGS)], wd[N], we                 sampled at the clock edge
//	  out  rd1[N], rd2[N]
//	  is   Clocked; Memory r[32] of 32 bits with the defaults, named $zero to $ra; Loadable
func writeChip(w io.Writer, c chipInfo) {
	where := "library " + c.Library
	if c.Library == "" {
		where = c.File
	}
	noted(w, c.Signature, where)
	for _, line := range strings.Split(c.Doc, "\n") {
		if line != "" {
			fmt.Fprintf(w, "  %s\n", line)
		}
	}
	if r := ranges(c.Params); r != "" {
		fmt.Fprintf(w, "  where %s\n", r)
	}
	for _, l := range c.lines {
		var pins []string
		for _, p := range l.pins {
			pins = append(pins, pinText(p))
		}
		noted(w, fmt.Sprintf("  %-4s %s", l.dir, strings.Join(pins, ", ")), l.note)
	}
	if c.is != "" {
		fmt.Fprintf(w, "  is   %s\n", c.is)
	}
}

// noted prints text with a note on the right.
func noted(w io.Writer, text, note string) {
	if note == "" {
		fmt.Fprintln(w, text)
		return
	}
	fmt.Fprintf(w, "%-*s %s\n", max(noteColumn, len(text)+1), text, note)
}

func pinText(p pinInfo) string {
	if p.Clock {
		return "clock " + p.Name
	}
	if p.Width == "1" {
		return p.Name
	}
	return p.Name + "[" + p.Width + "]"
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
// signature and the first sentence of the documentation.
func writeGroups(w io.Writer, groups []chipGroup, indent string, col int) {
	for i, g := range groups {
		if i > 0 && indent == "" {
			fmt.Fprintln(w)
		}
		if g.Library != "" {
			fmt.Fprintf(w, "%slibrary %s\n", indent, g.Library)
		} else {
			fmt.Fprintf(w, "%s%s\n", indent, g.File)
		}
		for _, c := range g.Chips {
			syn := ast.Synopsis(c.Doc)
			switch {
			case syn == "":
				fmt.Fprintf(w, "%s  %s\n", indent, c.Signature)
			case len(c.Signature) > col:
				fmt.Fprintf(w, "%s  %s\n%s  %-*s  %s\n", indent, c.Signature, indent, col, "", syn)
			default:
				fmt.Fprintf(w, "%s  %-*s  %s\n", indent, col, c.Signature, syn)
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
