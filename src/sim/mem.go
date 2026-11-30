package sim

import (
	"fmt"

	"github.com/ideras/mhdl/builtin"
	"github.com/ideras/mhdl/diag"
	"github.com/ideras/mhdl/elab"
	"github.com/ideras/mhdl/source"
)

// The init and names statements of the design, applied when it is built:
// every names statement first, then every init, in netlist order, so a
// chip's init comes after those of the chips inside it and wins, cell by
// cell. Afterwards the tool applies --load, a spec's load, --set and a
// spec's init, which override them.
//
// What depends on the built memory is checked here: whether the target is a
// memory, its cells and their width, and its names. A problem in init is
// E053 and one in names E054, reported once for each place in the source,
// however many instances share the statement.

type memDiags struct {
	list diag.List
	seen map[string]bool
}

func (d *memDiags) add(code string, at source.Span, format string, args ...any) *diag.Diagnostic {
	x := diag.Errorf(code, at, format, args...)
	key := fmt.Sprintf("%s|%p|%d|%d|%s", x.Code, x.Span.File, x.Span.Start, x.Span.End, x.Message)
	if d.seen[key] {
		return &diag.Diagnostic{} // its help goes nowhere
	}
	d.seen[key] = true
	d.list = append(d.list, x)
	return x
}

// applyMems applies the netlist's init and names statements.
func (s *Sim) applyMems() diag.List {
	d := &memDiags{seen: map[string]bool{}}
	chips := map[string]string{} // the chip of every built-in instance
	for _, n := range s.nl.Nodes {
		if n.Spec != nil && !n.Hidden {
			chips[n.Path] = n.Spec.Name
		}
	}
	named := map[string]*elab.MemStmt{}
	badNames := map[string]bool{} // memories whose names statement failed
	for _, names := range []bool{true, false} {
		for i := range s.nl.Mems {
			st := &s.nl.Mems[i]
			if st.Names != names {
				continue
			}
			code, kw := "E053", "init"
			if st.Names {
				code, kw = "E054", "names"
			}
			m, ok := s.memories[st.Path]
			if !ok {
				d.add(code, st.At, "%s is not a memory, so '%s' takes no %s", chips[st.Path], st.Target, kw).
					WithHelp("'%s' takes a memory: an instance of a chip with cells, such as a ROM or a RegFile", kw)
				continue
			}
			if st.Names {
				if !s.applyNames(d, st, m, named) {
					badNames[st.Path] = true
				}
			} else {
				s.applyInit(d, st, m, badNames[st.Path])
			}
		}
	}
	d.list.Sort()
	return d.list
}

func (s *Sim) applyNames(d *memDiags, st *elab.MemStmt, m builtin.Memory, named map[string]*elab.MemStmt) bool {
	l := m.Layout()
	nm, ok := m.(builtin.Nameable)
	switch {
	case l.Depth == 1:
		d.add("E054", st.At, "%s has one cell, so '%s' takes no names", s.memChips[st.Path], st.Target).
			WithHelp("the path of a one-cell memory names its cell")
		return false
	case !ok:
		d.add("E054", st.At, "the cells of %s cannot take names", st.Target)
		return false
	}
	if prev := named[st.Path]; prev != nil {
		d.add("E054", st.At, "the cells of %s are named twice, in %s and in %s", st.Target, prev.Chip, st.Chip).
			WithHelp("a memory is named once in a design: keep one of the two 'names' statements")
		return false
	}
	named[st.Path] = st
	names := make([]string, l.Depth)
	given := map[int]elab.MemEntry{} // the entry that named each cell
	cellOf := map[string]int{}
	good := true
	cell := 0
	for _, e := range st.Entries {
		if e.Pos == elab.PosAddr {
			i, ok := s.cellAt(d, "E054", e, st, l)
			if !ok {
				return false
			}
			cell = i
		}
		if cell >= l.Depth {
			d.add("E054", e.ValAt, "'%s' would go to %s, past the end of %s (%s)", e.Name, cellText(l, cell), st.Target, l.Bounds()).
				WithHelp("%s has %s", st.Target, diag.Count(l.Depth, "cell"))
			return false
		}
		switch prev, twice := given[cell]; {
		case twice:
			d.add("E054", e.ValAt, "%s of %s is named twice, '%s' and '%s'", cellText(l, cell), st.Target, prev.Name, e.Name).
				WithHelp("give each cell one name")
			good = false
		default:
			if j, dup := cellOf[e.Name]; dup {
				both := fmt.Sprintf("cells %d and %d", j, cell)
				if !l.Indexed() {
					both = fmt.Sprintf("the cells at %s and %s", l.FormatAddr(l.Addr(j)), l.FormatAddr(l.Addr(cell)))
				}
				d.add("E054", e.ValAt, "'%s' names %s", e.Name, both).
					WithHelp("each cell needs a name of its own")
				good = false
			}
			names[cell], given[cell], cellOf[e.Name] = e.Name, e, cell
		}
		cell++
	}
	if good {
		nm.SetNames(names)
	}
	return good
}

func (s *Sim) applyInit(d *memDiags, st *elab.MemStmt, m builtin.Memory, badNames bool) {
	l := m.Layout()
	lm, ok := m.(builtin.Loadable)
	if !ok {
		d.add("E053", st.At, "%s cannot be set from outside the circuit, so '%s' takes no init", s.memChips[st.Path], st.Target)
		return
	}
	given := map[int]elab.MemEntry{}
	cell := 0
	for _, e := range st.Entries {
		switch e.Pos {
		case elab.PosAddr:
			i, ok := s.cellAt(d, "E053", e, st, l)
			if !ok {
				return
			}
			cell = i
		case elab.PosName:
			i, ok := l.Named(e.Cell)
			switch {
			case ok:
				cell = i
			case badNames: // its names statement failed, and said why
				return
			case !l.HasNames():
				d.add("E053", e.PosAt, "'%s' is not a cell name of %s: its cells have no names", e.Cell, st.Target).
					WithHelp("name the cells with a 'names' statement, or give the cell's number")
				return
			default:
				x := d.add("E053", e.PosAt, "'%s' is not a cell name of %s", e.Cell, st.Target)
				if near := elab.Suggest(e.Cell, l.Names); near != "" {
					x.WithHelp("did you mean '%s'?", near)
				}
				return
			}
		}
		value := e.ValAt.Text()
		switch prev, twice := given[cell]; {
		case cell >= l.Depth:
			d.add("E053", e.ValAt, "%s would go to %s, past the end of %s (%s)", value, cellText(l, cell), st.Target, l.Bounds()).
				WithHelp("%s has %s", st.Target, diag.Count(l.Depth, "cell"))
			return
		case twice:
			d.add("E053", e.At, "%s of %s is given twice, also by '%s'", cellText(l, cell), st.Target, prev.At.Text()).
				WithHelp("give each cell one value")
		case e.Width > 0 && e.Width != l.Width:
			d.add("E020", e.ValAt, "'%s' has %s, but the cells of %s have %d", value, diag.Count(e.Width, "bit"), st.Target, l.Width).
				WithHelp("write it with %s, or as a number, %d", diag.Count(l.Width, "bit"), e.Value)
		case !builtin.Fits(e.Value, l.Width):
			d.add("E022", e.ValAt, "%s does not fit in the %s of a cell of %s", value, diag.Count(l.Width, "bit"), st.Target).
				WithHelp("%s", diag.Holds(l.Width))
		default:
			lm.Poke(cell, e.Value)
			if got := m.Peek(cell); got != e.Value {
				noun := "cell"
				if l.Cell == "r" {
					noun = "register"
				}
				d.add("E053", e.At, "%s %d of %s is hardwired to %d, so it takes no init", noun, cell, st.Target, got).
					WithHelp("%s ignores writes to it: leave it out", s.memChips[st.Path])
			}
		}
		given[cell] = e
		cell++
	}
}

// cellAt returns the cell at the address of an entry, or reports why there
// is none.
func (s *Sim) cellAt(d *memDiags, code string, e elab.MemEntry, st *elab.MemStmt, l builtin.Layout) (int, bool) {
	i, ok := l.Index(e.Addr)
	switch {
	case !ok && l.Indexed():
		d.add(code, e.PosAt, "%s has no cell %d: its cells are %s", st.Target, e.Addr, l.Bounds())
		return 0, false
	case !ok:
		d.add(code, e.PosAt, "%s has no cell at %s: its cells are at %s", st.Target, l.FormatAddr(e.Addr), l.Bounds())
		return 0, false
	case l.Addr(i) != e.Addr:
		d.add(code, e.PosAt, "%s is not the address of a cell of %s: its cells are %d apart, from %s",
			l.FormatAddr(e.Addr), st.Target, l.Stride, l.FormatAddr(l.Base))
		return 0, false
	}
	return i, true
}

// cellText names cell i for messages: "cell 8", or "the cell at 0x10010004"
// in a memory whose addresses are not its cell numbers.
func cellText(l builtin.Layout, i int) string {
	if l.Indexed() {
		return fmt.Sprintf("cell %d", i)
	}
	return "the cell at " + l.FormatAddr(l.Addr(i))
}
