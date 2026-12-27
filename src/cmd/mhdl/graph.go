package main

import (
	"bytes"
	"os"

	"github.com/ideras/mhdl/compile"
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
	b, err := compile.Select(s.opts.lib, splitList(s.opts.allow))
	if err != nil {
		return s.usageError("%v", err)
	}
	if !s.readNamed() {
		return exitUsage
	}
	d := s.compile(b)
	g, err := d.Graph(s.opts.top)
	if err != nil {
		return s.usageError("%v", err)
	}
	s.writeText(s.found(d))
	if g == nil {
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
