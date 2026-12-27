package main

import (
	"bytes"
	"os"
	"strings"

	"github.com/ideras/mhdl/graph"
	"github.com/ideras/mhdl/memfile"
)

// graph draws one chip as a Graphviz diagram, in DOT: on the standard
// output, or in the file of -o. Without --top, the files must define one
// chip, as for mhdl run.
func (s *session) graph() int {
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
	g, err := d.Graph(top)
	s.finish(d)
	s.writeText()
	if err != nil {
		return s.usageError("%v", err)
	}
	if g == nil || s.diags.HasErrors() {
		return exitCompile
	}
	var dot bytes.Buffer
	graph.WriteDOT(&dot, g)
	if s.opts.output == "" {
		s.stdout.Write(dot.Bytes())
		return exitOK
	}
	if err := os.WriteFile(s.opts.output, dot.Bytes(), 0o644); err != nil {
		return s.usageError("cannot write '%s': %v", s.opts.output, memfile.OSError(err))
	}
	return exitOK
}
