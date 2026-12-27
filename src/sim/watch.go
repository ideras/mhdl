package sim

import (
	"fmt"
	"strings"

	"github.com/ideras/mhdl/builtin"
	"github.com/ideras/mhdl/elab"
)

// A Watch is one value the tool can observe while a design runs: a signal,
// a pin of a built-in chip, or a cell of a memory. Tables, traces and JSON
// rows are lists of watches.
type Watch struct {
	Path  string // "top.aluY", "top.alu.y", "top.rf.r[$t0]"
	Width int
	Op    elab.Operand   // a signal or a pin
	Mem   builtin.Memory // a cell: its memory; nil for a signal or a pin
	MemAt string         // a cell: the path of its memory, "top.rf"
	Cell  int
}

// Name is the path below the top chip, as tables show it: "alu.y".
func (w Watch) Name() string {
	if w.Path == "top" {
		return w.Path
	}
	return strings.TrimPrefix(w.Path, "top.")
}

// Value returns the current value of a watch.
func (s *Sim) Value(w Watch) uint64 {
	if w.Mem != nil {
		return w.Mem.Peek(w.Cell)
	}
	return s.Get(w.Op)
}

// Enum returns the enum that names the values of a watch, or nil: that of
// the signal it shows whole, or of the register whose cell it is. A pin
// connected to a whole signal shows that signal.
func (s *Sim) Enum(w Watch) *elab.Enum {
	op := w.Op
	if w.Mem != nil {
		reg, ok := s.nl.Lookup(w.MemAt)
		if !ok || w.Mem.Layout().Depth != 1 {
			return nil
		}
		op = reg
	}
	if op.Sig < 0 {
		return nil
	}
	if sig := s.nl.Signals[op.Sig]; op.Lo == 0 && op.Width == sig.Width {
		return sig.Enum
	}
	return nil
}

// Text returns v, a value of w, as the tool prints it: with names, by its
// name in the enum of w; without, or when it has none, as Format does.
func (s *Sim) Text(w Watch, v uint64, names bool) string {
	if names {
		if e := s.Enum(w); e != nil {
			if name := e.NameOf(v); name != "" {
				return name
			}
		}
	}
	return Format(v, w.Width)
}

// CellWatch returns the watch of cell i of the memory at path.
func (s *Sim) CellWatch(path string, m builtin.Memory, i int) Watch {
	return cellAt(path, m, i, m.Layout().Key(i))
}

// IsClock reports whether a watch shows the clock: the top chip's, a clock
// port inside, or a clock pin. The clock has no value during a cycle, so
// tables leave it out, and traces draw it.
func (s *Sim) IsClock(w Watch) bool {
	return w.Mem == nil && w.Op.Sig >= 0 && s.nl.Signals[w.Op.Sig].Clock
}

// SignalWatch returns the watch of a whole signal.
func (s *Sim) SignalWatch(sig int) Watch {
	return Watch{Path: s.nl.Signals[sig].Path, Width: s.nl.Signals[sig].Width,
		Op: elab.Operand{Sig: sig, Width: s.nl.Signals[sig].Width}}
}

// pin is a pin of a built-in instance, with its path.
type pin struct {
	elab.Pin
	path string
}

// builtinPins returns the pins of every built-in instance, in netlist order.
func (s *Sim) builtinPins() []pin {
	if s.pins != nil {
		return s.pins
	}
	for _, n := range s.nl.Nodes {
		if n.Hidden {
			continue
		}
		for _, p := range n.Pins {
			s.pins = append(s.pins, pin{p, n.Path + "." + p.Name})
		}
	}
	return s.pins
}

// Everything returns every named signal and every connected pin of a
// built-in, in netlist order: what --trace-all records. Memory cells are
// left out; watch them by path.
func (s *Sim) Everything() []Watch {
	var out []Watch
	seen := map[string]bool{}
	for i, sig := range s.nl.Signals {
		if !sig.Hidden {
			out = append(out, s.SignalWatch(i))
			seen[sig.Path] = true
		}
	}
	for _, p := range s.builtinPins() {
		if !p.Discarded() && !seen[p.path] {
			out = append(out, Watch{Path: p.path, Width: p.Op.Width, Op: p.Op})
		}
	}
	return out
}

// Resolve returns what a watch path names, in netlist order:
//
//   - a signal ("pc", "top.fa[3].cout") or a pin of a built-in ("top.alu.y");
//   - a struct ("top.ctl"), which is all of its fields, or one of them
//     ("top.ctl.regDst");
//   - a memory cell ("top.rf.r[$t0]", "top.dmem.w[0x10010004]");
//   - a memory: a one-cell memory ("top.pcReg") is its cell, and a larger
//     one ("top.rf") is every cell.
//
// A '*' matches any characters within one part of the path, so top.alu.*
// is every pin of the ALU and top.fa[*].cout every carry. Memory cells match
// only a pattern for cells, such as top.rf.r[*], so top.dmem.* is the pins
// of the memory, not its 1024 words. The error says why nothing matched.
func (s *Sim) Resolve(path string) ([]Watch, error) {
	path = elab.FullPath(path)
	if strings.Contains(path, "*") {
		return s.match(path)
	}
	if s.discarded(path) {
		return nil, fmt.Errorf("'%s' is connected to _, so it has no value", path)
	}
	if op, ok := s.nl.Lookup(path); ok {
		return []Watch{{Path: path, Width: op.Width, Op: op}}, nil
	}
	if fields := s.nl.Struct(path); fields != nil {
		var ws []Watch
		for _, f := range fields {
			op, _ := s.nl.Lookup(f)
			ws = append(ws, Watch{Path: f, Width: op.Width, Op: op})
		}
		return ws, nil
	}
	if m, ok := s.Memory(path); ok {
		return cells(path, m, 0, m.Layout().Depth), nil
	}
	if ws := s.elements(path); len(ws) > 0 {
		return ws, nil
	}
	switch w, err := s.Cell(path); err {
	case nil:
		return []Watch{w}, nil
	case errNoCell:
	default:
		return nil, err
	}
	if msg, ok := s.nl.NoField(path); ok {
		return nil, &PathError{Msg: msg, Help: "the path of a field goes on from its struct, as in top.ctl.regDst"}
	}
	return nil, &PathError{Msg: fmt.Sprintf("'%s' not found", path), Help: s.near(path)}
}

// discarded reports whether path names an output of a built-in that is
// connected to _, whose value is never stored.
func (s *Sim) discarded(path string) bool {
	p, ok := s.nl.Pin(path)
	return ok && p.Discarded()
}

// elements returns the elements of the wire array at path, q[0] to q[N-1].
func (s *Sim) elements(path string) []Watch {
	var out []Watch
	for i := 0; ; i++ {
		op, ok := s.nl.Lookup(fmt.Sprintf("%s[%d]", path, i))
		if !ok {
			return out
		}
		out = append(out, Watch{Path: fmt.Sprintf("%s[%d]", path, i), Width: op.Width, Op: op})
	}
}

// PathError is a watch path that names nothing, with a hint for the help
// line of W002.
type PathError struct{ Msg, Help string }

func (e *PathError) Error() string { return e.Msg }

// near helps with a path that names nothing: the pins of the built-in
// instance the path goes into, or the closest path.
func (s *Sim) near(path string) string {
	parent := path[:max(strings.LastIndex(path, "."), 0)]
	var pins []string
	for _, p := range s.builtinPins() {
		if strings.HasPrefix(p.path, parent+".") && !strings.Contains(p.path[len(parent)+1:], ".") {
			pins = append(pins, p.path[len(parent)+1:])
		}
	}
	if len(pins) > 0 {
		if near := elab.Suggest(path[len(parent)+1:], pins); near != "" {
			return fmt.Sprintf("did you mean '%s.%s'?", parent, near)
		}
		return fmt.Sprintf("the pins of %s are %s", parent, joinAnd(pins))
	}
	var all []string
	for _, sig := range s.nl.Signals {
		if !sig.Hidden {
			all = append(all, sig.Path)
		}
	}
	for _, p := range s.builtinPins() {
		all = append(all, p.path)
	}
	all = append(all, s.memPaths...)
	if near := elab.Suggest(path, all); near != "" {
		return fmt.Sprintf("did you mean '%s'?", near)
	}
	return "a pattern such as 'top.*' shows what there is to watch"
}

func joinAnd(items []string) string {
	if len(items) < 2 {
		return strings.Join(items, "")
	}
	return strings.Join(items[:len(items)-1], ", ") + " and " + items[len(items)-1]
}

// cells returns the watches of n cells of a memory from cell first, named
// by their keys: top.rf.r[$t0], top.dmem.w[0x10010004].
func cells(path string, m builtin.Memory, first, n int) []Watch {
	l := m.Layout()
	if l.Depth == 1 {
		return []Watch{{Path: path, Width: l.Width, Mem: m, MemAt: path}}
	}
	var out []Watch
	for i := first; i < first+n; i++ {
		out = append(out, Watch{Path: l.CellPrefix(path) + "[" + l.Key(i) + "]", Width: l.Width, Mem: m, MemAt: path, Cell: i})
	}
	return out
}

func (s *Sim) match(pattern string) ([]Watch, error) {
	pat := splitPath(pattern)
	var out []Watch
	seen := map[string]bool{}
	add := func(w Watch) {
		if !seen[w.Path] {
			seen[w.Path] = true
			out = append(out, w)
		}
	}
	for i, sig := range s.nl.Signals {
		if !sig.Hidden && s.matchSignal(pat, sig.Path) {
			add(s.SignalWatch(i))
		}
	}
	for _, p := range s.builtinPins() {
		if !p.Discarded() && matchPath(pat, splitPath(p.path)) {
			add(Watch{Path: p.path, Width: p.Op.Width, Op: p.Op})
		}
	}
	if last := pat[len(pat)-1]; strings.Contains(last, "[") {
		for _, mp := range s.memPaths {
			m := s.memories[mp]
			l := m.Layout()
			parts := splitPath(l.CellPrefix(mp))
			if l.Depth <= 1 || !matchPath(pat[:len(pat)-1], parts[:len(parts)-1]) {
				continue
			}
			for _, w := range cells(mp, m, 0, l.Depth) {
				// A cell with a name matches by its address too.
				label := splitPath(w.Path)[len(parts)-1]
				if matchPart(last, label) || matchPart(last, l.CellLabel(mp)+"["+l.FormatAddr(l.Addr(w.Cell))+"]") {
					add(w)
				}
			}
		}
	}
	if len(out) == 0 {
		help := "'*' matches within one part of a path: top.alu.* is the pins of top.alu"
		if strings.Contains(pat[len(pat)-1], "[") {
			help = "memory cells match a pattern of cells, such as top.rf.r[*] or top.rf.r[$t*]"
		}
		return nil, &PathError{Msg: fmt.Sprintf("'%s' matches nothing", pattern), Help: help}
	}
	return out, nil
}

// matchSignal reports whether a pattern matches a signal, or a struct that
// the signal is a field of: top.* takes in every field of top.ctl.
func (s *Sim) matchSignal(pat []string, path string) bool {
	for {
		if matchPath(pat, splitPath(path)) {
			return true
		}
		dot := strings.LastIndexByte(path, '.')
		if dot < 0 || s.nl.Struct(path[:dot]) == nil {
			return false
		}
		path = path[:dot]
	}
}

// splitPath splits a path at its dots, but not at the dots of a slice
// inside brackets.
func splitPath(p string) []string {
	var parts []string
	depth, start := 0, 0
	for i := 0; i < len(p); i++ {
		switch p[i] {
		case '[':
			depth++
		case ']':
			depth--
		case '.':
			if depth == 0 {
				parts = append(parts, p[start:i])
				start = i + 1
			}
		}
	}
	return append(parts, p[start:])
}

func matchPath(pat, parts []string) bool {
	if len(pat) != len(parts) {
		return false
	}
	for i := range pat {
		if !matchPart(pat[i], parts[i]) {
			return false
		}
	}
	return true
}

// matchPart matches one part of a path against a pattern in which only '*'
// is special: it matches any run of characters.
func matchPart(pat, s string) bool {
	star := strings.IndexByte(pat, '*')
	if star < 0 {
		return pat == s
	}
	if !strings.HasPrefix(s, pat[:star]) {
		return false
	}
	rest := pat[star+1:]
	for i := star; i <= len(s); i++ {
		if matchPart(rest, s[i:]) {
			return true
		}
	}
	return false
}
