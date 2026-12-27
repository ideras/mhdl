package main

import (
	"fmt"
	"io"
	"strings"

	"github.com/ideras/mhdl/builtin"
	"github.com/ideras/mhdl/diag"
	"github.com/ideras/mhdl/memfile"
	"github.com/ideras/mhdl/sim"
)

// memLoad is one --load PATH=FILE.
type memLoad struct {
	flag       string // "--load top.rf", for messages
	path, file string
}

// memDump is one --dump PATH[:VIEW][@ADDR:COUNT][=FILE].
type memDump struct {
	flag        string // for messages
	path        string
	view        string // the name of a view, "" for hex
	from        uint64 // with ranged, COUNT cells from the address from
	count       int
	ranged      bool
	file        string // write the cells to this file instead of printing them
	mem         builtin.Memory
	first, size int // the cells to dump, found before the run
}

// parseDump reads PATH[:VIEW][@ADDR:COUNT][=FILE].
func parseDump(val string) (memDump, error) {
	d := memDump{flag: "--dump " + val}
	spec, file, hasFile := strings.Cut(val, "=")
	if hasFile && file == "" {
		return d, fmt.Errorf("--dump %s: no file after '='", val)
	}
	d.file = file
	path, rng, ranged := strings.Cut(spec, "@")
	path, v := splitView(path)
	if v != "" && v != "hex" && file != "" {
		return d, fmt.Errorf("--dump %s: a view sets how a table prints, but =FILE writes the file's own format", val)
	}
	d.view = v
	if path == "" {
		return d, fmt.Errorf("--dump needs PATH[@ADDR:COUNT][=FILE], such as --dump top.dmem@0x10010000:16; got '%s'", val)
	}
	d.path = path
	if ranged {
		from, count, err := parseRange(rng)
		if err != nil {
			return d, fmt.Errorf("--dump %s: %v", val, err)
		}
		d.from, d.count, d.ranged = from, count, true
	}
	return d, nil
}

// parseRange reads ADDR:COUNT.
func parseRange(s string) (uint64, int, error) {
	a, c, ok := strings.Cut(s, ":")
	if !ok {
		return 0, 0, fmt.Errorf("needs ADDR:COUNT, such as 0x10010000:16; got '%s'", s)
	}
	from, err := builtin.ParseUint(a)
	if err != nil {
		return 0, 0, fmt.Errorf("ADDR: %v", err)
	}
	n, err := builtin.ParseUint(c)
	if err != nil || n == 0 || n > 1<<30 {
		return 0, 0, fmt.Errorf("COUNT must be a number of cells from 1, got '%s'", c)
	}
	return from, int(n), nil
}

// load applies one --load.
func load(sm *sim.Sim, ld memLoad, opt memfile.Options) error {
	m, err := sm.Loadable(ld.path)
	if err != nil {
		return fmt.Errorf("%s: %v", ld.flag, err)
	}
	if err := memfile.Import(m, ld.file, opt); err != nil {
		return fmt.Errorf("%s: %v", ld.flag, err)
	}
	return nil
}

// dumpFields puts, in place of the dump of a register declared with a struct,
// one of each of its fields.
func dumpFields(sm *sim.Sim, dumps []memDump) []memDump {
	var out []memDump
	for _, d := range dumps {
		fields := sm.Struct(d.path)
		if fields == nil || d.ranged || d.file != "" {
			out = append(out, d)
			continue
		}
		for _, f := range fields {
			d.path = f
			out = append(out, d)
		}
	}
	return out
}

// prepare finds the memory and the cells of a dump, before the run, so that
// a mistake in a --dump flag does not cost a whole run.
func (d *memDump) prepare(sm *sim.Sim) error {
	m, err := sm.FindMemory(d.path)
	if err != nil {
		return fmt.Errorf("%s: %v", d.flag, err)
	}
	l := m.Layout()
	from, count := l.Base, 0
	if d.ranged {
		from, count = d.from, d.count
	}
	img, err := memfile.Snapshot(m, from, count)
	if err != nil {
		return fmt.Errorf("%s: %v", d.flag, err)
	}
	if d.file != "" {
		if _, err := memfile.ForPath(d.file); err != nil {
			return fmt.Errorf("%s: %v", d.flag, err)
		}
	}
	d.mem = m
	d.first, _ = l.Index(img[0].Addr)
	d.size = len(img[0].Cells)
	return nil
}

// dumpView is the view of a dump: its own, or the names of the enum that a
// register is declared with. Every row has the hex value already.
func (s *session) dumpView(sm *sim.Sim, d *memDump) view {
	v := s.view(d.view)
	if v.name == "hex" {
		v.name = ""
	} else if s.names() {
		v.enum = sm.Enum(sm.CellWatch(d.path, d.mem, 0))
	}
	return v
}

// write prints the dump as a table, or exports it to its file.
func (d *memDump) write(w io.Writer, opt memfile.Options, v view) error {
	l := d.mem.Layout()
	if d.file != "" {
		if err := memfile.Export(d.mem, d.file, l.Addr(d.first), d.size, opt); err != nil {
			return fmt.Errorf("%s: %v", d.flag, err)
		}
		return nil
	}
	fmt.Fprintln(w)
	writeTable(w, d.path, d.mem, d.first, d.size, v)
	return nil
}

// writeTable prints size cells of a memory from cell first: one row per
// cell, with its label (r[4]), or its address when addresses are not cell
// numbers, its name when the memory names its cells, and its value. A view
// adds a column, so the value is always there in hex too, as do the names of
// an enum.
//
//	top.imem: 2 of 1024 cells of 32 bits
//	0x00400000  0x20080005  addi $t0, $zero, 5
//	0x00400004  0x2009000a  addi $t1, $zero, 10
func writeTable(w io.Writer, path string, m builtin.Memory, first, size int, v view) {
	l := m.Layout()
	cell := func(i int) []string {
		x := m.Peek(i)
		r := []string{sim.Format(x, l.Width)}
		if v.name != "" || v.enum != nil && v.enum.NameOf(x) != "" {
			r = append(r, v.format(x, l.Width, fmt.Sprintf("%08x", l.Addr(i))))
		}
		return r
	}
	if l.Depth == 1 {
		fmt.Fprintf(w, "%s: %s\n", path, strings.Join(cell(0), "  "))
		return
	}
	if size == l.Depth {
		fmt.Fprintf(w, "%s: %d cells of %s\n", path, l.Depth, diag.Count(l.Width, "bit"))
	} else {
		fmt.Fprintf(w, "%s: %d of %d cells of %s\n", path, size, l.Depth, diag.Count(l.Width, "bit"))
	}
	var rows [][]string
	for i := first; i < first+size; i++ {
		var r []string
		if l.Indexed() {
			r = append(r, fmt.Sprintf("%s[%d]", l.CellLabel(path), i))
		} else {
			r = append(r, l.FormatAddr(l.Addr(i)))
		}
		if len(l.Names) > 0 {
			r = append(r, l.Name(i))
		}
		rows = append(rows, append(r, cell(i)...))
	}
	widths := make([]int, len(rows[0]))
	for _, r := range rows {
		for c, cell := range r {
			widths[c] = max(widths[c], len(cell))
		}
	}
	for _, r := range rows {
		var b strings.Builder
		for c, cell := range r {
			if c == len(r)-1 {
				b.WriteString(cell)
			} else {
				fmt.Fprintf(&b, "%-*s  ", widths[c], cell)
			}
		}
		fmt.Fprintln(w, b.String())
	}
}
