package elab

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/ideras/mhdl/ast"
	"github.com/ideras/mhdl/builtin"
	"github.com/ideras/mhdl/source"
)

// init and names: "init rf { "$gp": 0x10010000 }" gives a memory its
// power-on contents, and "names rf { "$zero", ... }" the names of its cells.
// The elaborator checks what the source shows: the target, an instance of a
// built-in chip reached through the instances of user chips, and the form
// of each name. What only the built memory knows (whether the chip is a
// memory, its cells, their width and names) is checked by sim.Build, which
// applies the statements.

// PosKind says where an entry of init or names goes.
type PosKind uint8

const (
	PosNext PosKind = iota // no position: the cell after the previous entry's, or the first cell
	PosAddr                // an address: "8: ..."
	PosName                // a cell name, in init: "\"$gp\": ..."
)

// MemEntry is one entry of an init or names statement, evaluated.
type MemEntry struct {
	At    source.Span // the whole entry
	Pos   PosKind
	PosAt source.Span // the position, when there is one
	Addr  uint64      // PosAddr: the address
	Cell  string      // PosName: the name of the cell
	ValAt source.Span // the value, or the name
	Value uint64      // init: the value
	Width int         // init: the width of a sized value; 0 for an integer or a constant
	Name  string      // names: the name the cell takes
}

// memStmt is an init or names statement of a chip type, with its target
// resolved and its entries evaluated.
type memStmt struct {
	stmt    *ast.MemStmt
	target  []string // the labels of the path, indexes evaluated: ["cpu", "rf"], ["fa[2]"]
	entries []MemEntry
}

// pendMem is a memStmt after pass 1. Its target is resolved after the
// instances are built, since a statement may come before its instance.
type pendMem struct {
	memStmt
	ok bool // the target's indexes and the entries' values evaluated
}

// memStmt evaluates the compile-time parts of an init or names statement:
// the indexes of its target and its entries.
func (c *ctx) memStmt(s *ast.MemStmt, sc *scope) {
	pm := &pendMem{memStmt: memStmt{stmt: s}, ok: true}
	for _, l := range s.Target {
		name := l.Name.Name
		if l.Index != nil {
			idx, ok := c.eval(l.Index, sc)
			if !ok {
				pm.ok = false
				continue
			}
			name = fmt.Sprintf("%s[%d]", name, idx)
		}
		pm.target = append(pm.target, name)
	}
	constant := func(v *ast.CompValue) (uint64, int) {
		rv := c.value(v, sc)
		if rv.kind != vComp {
			pm.ok = false
		}
		return rv.value, rv.width
	}
	for _, e := range s.Entries {
		me := MemEntry{At: e.At, ValAt: e.Value.Span()}
		if e.Pos != nil {
			me.PosAt = e.Pos.Span()
			switch p := e.Pos.(type) {
			case *ast.IntValue:
				me.Pos, me.Addr = PosAddr, p.Value
			case *ast.CompValue:
				me.Pos = PosAddr
				me.Addr, _ = constant(p)
			case *ast.StringLit:
				me.Pos, me.Cell = PosName, p.Value
			}
		}
		switch v := e.Value.(type) {
		case *ast.IntValue:
			me.Value = v.Value
		case *ast.SizedLit:
			me.Value, me.Width = v.Value, v.Width
			if v.Width == 0 { // reported by the lexer (E022)
				pm.ok = false
			}
		case *ast.CompValue:
			me.Value, me.Width = constant(v)
		case *ast.StringLit:
			me.Name = v.Value
			if !c.cellName(v) {
				pm.ok = false
			}
		}
		pm.entries = append(pm.entries, me)
	}
	c.mems = append(c.mems, pm)
}

// cellName checks the form of a name in names (E054): an optional '$', then
// letters, digits and '_', and not a number, which would read as an address.
func (c *ctx) cellName(v *ast.StringLit) bool {
	name := v.Value
	body := strings.TrimPrefix(name, "$")
	form := "a name is an optional '$', then letters, digits and '_'"
	switch {
	case name == "":
		c.errorf("E054", v.At, "an empty string cannot name a cell").WithHelp("%s", form)
		return false
	case body == "":
		c.errorf("E054", v.At, "'$' cannot name a cell").WithHelp("%s", form)
		return false
	}
	for _, r := range body {
		if r < utf8.RuneSelf && (isWordByte(byte(r))) {
			continue
		}
		c.errorf("E054", v.At, "'%s' cannot name a cell: it has '%c'", name, r).WithHelp("%s", form)
		return false
	}
	if _, err := builtin.ParseUint(name); err == nil {
		c.errorf("E054", v.At, "'%s' cannot name a cell: it reads as an address", name).
			WithHelp("a key such as %s already means an address; start the name with a letter, as in \"r%s\"", name, name)
		return false
	}
	return true
}

func isWordByte(b byte) bool {
	return b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= '0' && b <= '9' || b == '_'
}

// resolveMems checks the target of every init and names statement and
// keeps the good ones in the chip type. A chip writes each statement once
// for a memory.
func (c *ctx) resolveMems() {
	seen := map[string]*ast.MemStmt{}
	for _, pm := range c.mems {
		if !pm.ok || !c.memTarget(pm) {
			continue
		}
		s := pm.stmt
		target := strings.Join(pm.target, ".")
		key := s.Keyword() + " " + target
		if prev := seen[key]; prev != nil {
			line := prev.At.Position().Line
			if s.Names {
				c.errorf("E054", s.TargetSpan(), "'names %s' is written twice, here and at line %d", target, line).
					WithHelp("a memory is named once: put all its names in one 'names' statement")
			} else {
				c.errorf("E053", s.TargetSpan(), "'init %s' is written twice, here and at line %d", target, line).
					WithHelp("a chip fills a memory once: put all its cells in one 'init' statement")
			}
			continue
		}
		seen[key] = s
		c.t.mems = append(c.t.mems, &pm.memStmt)
	}
}

// memTarget checks the target of an init or names statement: each label
// but the last an instance of a user chip, and the last an instance of a
// built-in chip. It reports a register, a signal, a user chip and a label
// that names nothing (E053 for init, E054 for names).
func (c *ctx) memTarget(pm *pendMem) bool {
	s := pm.stmt
	kw := s.Keyword()
	code := "E053"
	if s.Names {
		code = "E054"
	}
	t := c.t
	for i, label := range pm.target {
		at := s.Target[i].At
		path := strings.Join(pm.target[:i+1], ".")
		chip := t.chip.Name.Name
		if sig := t.byName[label]; sig != nil {
			last := i == len(pm.target)-1
			switch {
			case sig.kind == sigReg && sig.count > 0 && last:
				return true // a register array: its memory
			case sig.kind == sigReg && sig.count > 0:
				c.errorf(code, s.Target[i+1].At, "'%s' is a register array, so it has no instances inside", path).
					WithHelp("its memory is '%s' itself: write '%s %s'", path, kw, path)
			case sig.kind == sigReg && s.Names:
				c.errorf(code, at, "'%s' is a register, one cell, so it takes no names", path).
					WithHelp("the path of a register names its one cell")
			case sig.kind == sigReg:
				c.errorf(code, at, "a reg starts at 0, so '%s' takes no init", path).
					WithHelp("give it a start value with a reset, as in '%s <- select rst { 1: ..., 0: ... };' in its clock block, or use Reg<N, INIT>", label)
			default:
				c.errorf(code, at, "'%s' is a signal of %s, not a memory", path, chip).
					WithHelp("'%s' takes a memory: an instance of a chip with cells, such as a ROM or a RegFile", kw)
			}
			return false
		}
		in := findInst(t, label)
		if in == nil {
			// An instance with an error, already reported, is not built.
			if _, failed := c.labels[label]; (t == c.t && failed) || (t != c.t && !t.ok) {
				c.failed = true
				return false
			}
			var labels []string
			for _, in := range t.insts {
				if !in.hidden && t.byName[in.label] == nil {
					labels = append(labels, in.label)
				}
			}
			msg := fmt.Sprintf("no instance named '%s' in %s", label, chip)
			if i > 0 {
				msg = fmt.Sprintf("no instance named '%s' in %s, a %s", label, strings.Join(pm.target[:i], "."), chip)
			}
			if near := Suggest(label, labels); near != "" {
				msg += fmt.Sprintf("; did you mean '%s'?", near)
			}
			c.errorf(code, at, "%s", msg)
			return false
		}
		last := i == len(pm.target)-1
		switch {
		case in.spec != nil && !last:
			c.errorf(code, s.Target[i+1].At, "'%s' is a %s, a built-in chip, so it has no instances inside", path, in.spec.Name).
				WithHelp("its memory is '%s' itself: write '%s %s'", path, kw, path)
			return false
		case in.spec != nil:
			return true
		case last:
			c.errorf(code, at, "'%s' is an instance of %s, not a memory", path, in.child.chip.Name.Name).
				WithHelp("give the path of a memory inside it: '%s %s.' and the memory's label", kw, path)
			return false
		}
		t = in.child
	}
	return false
}

// findInst returns the instance of t with the label, or nil. Instances made
// by operators have no label of their own.
func findInst(t *chipType, label string) *inst {
	for _, in := range t.insts {
		if !in.hidden && in.label == label {
			return in
		}
	}
	return nil
}
