// Package trace writes value-change dumps (VCD) of a simulation, the
// waveform files that GTKWave opens.
//
// A Recorder samples a list of watches: once after the logic settles in
// each cycle, as the --table rows do. One cycle is one period of trace time
// (10 ns unless the run sets it), and the design's clock, under its own name,
// rises at each clock edge and falls half a period later, so values change
// right after each rising edge, as in a real waveform.
package trace

import (
	"bufio"
	"fmt"
	"io"
	"strconv"
)

// Var is a variable of a VCD file.
type Var struct {
	Scope []string // "top", "fa[3]"
	Name  string   // "cout"
	Width int
	code  string
}

// VCD writes a value-change dump. Declare every variable with Var (or
// Alias), then call Start once, and Time and Value for every change.
type VCD struct {
	Timescale string // "1ns" unless set before Start
	w         *bufio.Writer
	vars      []*Var
	codes     int
	last      map[string]uint64 // the last value written for each code
}

// NewVCD returns a writer of a VCD file to w.
func NewVCD(w io.Writer) *VCD {
	return &VCD{Timescale: "1ns", w: bufio.NewWriter(w), last: map[string]uint64{}}
}

// Var declares a variable with a waveform of its own and returns its code.
func (v *VCD) Var(scope []string, name string, width int) string {
	code := idCode(v.codes)
	v.codes++
	v.vars = append(v.vars, &Var{Scope: scope, Name: name, Width: width, code: code})
	return code
}

// Alias declares another name for the waveform of code, such as a pin of a
// built-in chip that carries a whole signal. Values written to code show
// under both names.
func (v *VCD) Alias(scope []string, name string, width int, code string) {
	v.vars = append(v.vars, &Var{Scope: scope, Name: name, Width: width, code: code})
}

// idCode is the n-th identifier code: printable ASCII from '!' to '~'.
func idCode(n int) string {
	var b []byte
	for {
		b = append(b, byte('!'+n%94))
		n /= 94
		if n == 0 {
			return string(b)
		}
		n--
	}
}

// Start writes the header, with the variables grouped by scope.
func (v *VCD) Start(comment string) {
	fmt.Fprintf(v.w, "$version mhdl $end\n")
	if comment != "" {
		fmt.Fprintf(v.w, "$comment %s $end\n", comment)
	}
	fmt.Fprintf(v.w, "$timescale %s $end\n", v.Timescale)
	root := &scope{children: map[string]*scope{}}
	for _, vr := range v.vars {
		s := root
		for _, part := range vr.Scope {
			child, ok := s.children[part]
			if !ok {
				child = &scope{name: part, children: map[string]*scope{}}
				s.children[part] = child
				s.order = append(s.order, part)
			}
			s = child
		}
		s.vars = append(s.vars, vr)
	}
	root.write(v.w)
	fmt.Fprintf(v.w, "$enddefinitions $end\n")
}

type scope struct {
	name     string
	vars     []*Var
	order    []string
	children map[string]*scope
}

func (s *scope) write(w *bufio.Writer) {
	if s.name != "" {
		fmt.Fprintf(w, "$scope module %s $end\n", s.name)
	}
	for _, vr := range s.vars {
		if vr.Width == 1 {
			fmt.Fprintf(w, "$var wire 1 %s %s $end\n", vr.code, vr.Name)
		} else {
			fmt.Fprintf(w, "$var wire %d %s %s [%d:0] $end\n", vr.Width, vr.code, vr.Name, vr.Width-1)
		}
	}
	for _, name := range s.order {
		s.children[name].write(w)
	}
	if s.name != "" {
		fmt.Fprintf(w, "$upscope $end\n")
	}
}

// Time starts the changes at time t, in the unit of the timescale.
func (v *VCD) Time(t uint64) { fmt.Fprintf(v.w, "#%d\n", t) }

// Value writes the value of a code if it changed, or if force is set (the
// first values of the dump).
func (v *VCD) Value(code string, width int, val uint64, force bool) {
	if last, ok := v.last[code]; ok && last == val && !force {
		return
	}
	v.last[code] = val
	if width == 1 {
		fmt.Fprintf(v.w, "%d%s\n", val&1, code)
	} else {
		fmt.Fprintf(v.w, "b%s %s\n", strconv.FormatUint(val, 2), code)
	}
}

// Begin and End bracket the first values of the dump ($dumpvars).
func (v *VCD) Begin() { fmt.Fprintf(v.w, "$dumpvars\n") }

// End closes the first values of the dump.
func (v *VCD) End() { fmt.Fprintf(v.w, "$end\n") }

// Flush writes everything buffered.
func (v *VCD) Flush() error { return v.w.Flush() }

// SplitPath splits a hierarchical path into its scopes and its last name:
// "top.fa[3].cout" is [top fa[3]] and cout. Dots inside brackets, as in a
// slice, do not split.
func SplitPath(path string) ([]string, string) {
	var parts []string
	depth, start := 0, 0
	for i := 0; i < len(path); i++ {
		switch path[i] {
		case '[':
			depth++
		case ']':
			depth--
		case '.':
			if depth == 0 {
				parts = append(parts, path[start:i])
				start = i + 1
			}
		}
	}
	parts = append(parts, path[start:])
	if len(parts) == 1 {
		return parts, parts[0] // "top" itself: the memory of a built-in top chip
	}
	return parts[:len(parts)-1], parts[len(parts)-1]
}
