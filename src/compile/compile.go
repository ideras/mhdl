// Package compile turns the text of design files into a simulation or a
// diagram: it parses the files, elaborates a top chip into a netlist and
// builds its chips. Every command of mhdl goes through it, so they agree on
// what an error is, on its order and on what stops.
//
// The package reads no files. Its caller finds and reads them, prints the
// diagnostics and chooses the exit code.
package compile

import (
	"fmt"
	"sort"
	"strings"

	"github.com/ideras/mhdl/ast"
	"github.com/ideras/mhdl/builtin"
	"github.com/ideras/mhdl/diag"
	"github.com/ideras/mhdl/elab"
	"github.com/ideras/mhdl/graph"
	"github.com/ideras/mhdl/parser"
	"github.com/ideras/mhdl/sim"
	"github.com/ideras/mhdl/source"
)

// Design is a set of files compiled together. An error in any of them, even
// outside the top chip, stops Build and Graph: they return nil, and
// Diagnostics says why.
//
// The methods return an error only for a mistake in what the caller asks,
// such as a top chip that does not exist.
type Design struct {
	files []*source.File
	elab  *elab.Design // nil after a syntax error, since later messages would only be noise
	diags diag.Set     // from the parser, from building the chips, and from Warn
}

// Files parses the files of one design. std are the files of the std
// folder, for the help that says where a chip is that no file defines.
func Files(files []*source.File, b *Builtins, std []*source.File) *Design {
	d := &Design{files: files}
	var asts []*ast.File
	syntax := false
	for _, f := range files {
		a, diags := parser.ParseFile(f)
		asts = append(asts, a)
		for _, x := range diags {
			d.diags.Add(x)
			syntax = syntax || x.Code == "E001"
		}
	}
	if !syntax {
		d.elab = elab.New(asts, elab.Options{Libraries: b.Libraries, Allow: b.allow, Elsewhere: elsewhere(b, std)})
	}
	return d
}

// elsewhere says where the chips are that the design cannot use, for the
// help of E010: in a library that --lib leaves out, or in a std file that
// is not named.
func elsewhere(b *Builtins, std []*source.File) map[string]string {
	where := map[string]string{}
	for _, s := range std {
		f, _ := parser.ParseFile(s)
		for _, c := range f.Chips {
			where[c.Name.Name] = fmt.Sprintf("%s: name that file too, on the command line or in a spec's \"files\"", s.Name)
		}
	}
	used := map[*builtin.Library]bool{}
	for _, l := range b.Libraries {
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

// Check finds every error of a top chip, or, when top is "", of every chip
// whose parameters all have defaults.
func (d *Design) Check(top string) error {
	if d.elab == nil {
		return nil
	}
	tops := []string{top}
	if top == "" {
		tops = d.elab.DefaultTops()
	}
	for _, t := range tops {
		if _, err := d.simulation(t, sim.Options{}); err != nil {
			return err
		}
	}
	return nil
}

// Build returns the simulation of a top chip in its power-on state, or nil
// when the design has errors. top may be "" when the files define one chip.
func (d *Design) Build(top string, opts sim.Options) (*sim.Sim, error) {
	if d.elab == nil {
		return nil, nil
	}
	top, err := d.top(top)
	if err != nil {
		return nil, err
	}
	s, err := d.simulation(top, opts)
	if d.hasErrors() {
		return nil, err
	}
	return s, err
}

// Graph returns the diagram of a top chip, or nil when the design has
// errors. top may be "" when the files define one chip.
func (d *Design) Graph(top string) (*graph.Graph, error) {
	if d.elab == nil {
		return nil, nil
	}
	top, err := d.top(top)
	if err != nil {
		return nil, err
	}
	g, err := d.elab.Graph(top)
	if err != nil || d.hasErrors() {
		return nil, err
	}
	return g, nil
}

func (d *Design) top(name string) (string, error) {
	if name != "" {
		return name, nil
	}
	chips := d.elab.Chips()
	if len(chips) != 1 {
		return "", fmt.Errorf("--top is required: the files define %s", strings.Join(chips, ", "))
	}
	return chips[0], nil
}

// simulation elaborates and builds one top chip. Tops share chips, so the
// same problem may come from several of them; it is kept once.
func (d *Design) simulation(top string, opts sim.Options) (*sim.Sim, error) {
	nl, err := d.elab.Netlist(top)
	if err != nil || nl == nil {
		return nil, err
	}
	s, diags := sim.Build(nl, opts)
	for _, x := range diags {
		d.diags.Add(x)
	}
	return s, nil
}

// Warn adds a warning about what the caller asks of the design, such as a
// --watch path that matches nothing.
func (d *Design) Warn(w *diag.Diagnostic) { d.diags.Add(w) }

func (d *Design) hasErrors() bool {
	return d.diags.List.HasErrors() || d.elab != nil && d.elab.HasErrors()
}

// Diagnostics returns what has been found so far, each problem once: first
// what is about no file, then in the order of the files and of their text.
func (d *Design) Diagnostics() diag.List {
	list := append(diag.List{}, d.diags.List...)
	if d.elab != nil {
		list = append(list, d.elab.Diagnostics()...)
	}
	order := map[*source.File]int{}
	for i, f := range d.files {
		order[f] = i + 1 // 0: no file, or a text of the command line, such as --top
	}
	sort.SliceStable(list, func(i, j int) bool {
		a, b := list[i].Span, list[j].Span
		if order[a.File] != order[b.File] {
			return order[a.File] < order[b.File]
		}
		return a.Start < b.Start
	})
	return list
}
