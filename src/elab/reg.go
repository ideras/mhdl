package elab

import (
	"fmt"
	"strings"

	"github.com/ideras/mhdl/ast"
	"github.com/ideras/mhdl/builtin"
	"github.com/ideras/mhdl/lib/core"
)

// Registers: "reg value[N];" declares one, and a statement of a clock block,
// "on rising clk { value <- ...; }", writes it. Each register becomes a core
// Reg named after it, so top.value is both the signal and the one-cell
// memory. An arm of a select that names the register itself holds its value:
// it becomes the Reg's enable, so a hold needs no feedback multiplexer.

// clockName is the name of the chip's clock, for messages: "clk" when the
// chip has none yet.
func (c *ctx) clockName() string {
	if c.clock != nil {
		return c.clock.name
	}
	return "clk"
}

// blockClock checks that a clock block names the chip's clock (E036).
func (c *ctx) blockClock(b *ast.ClockBlock) bool {
	name := b.Clock.Name
	if c.clock != nil && name == c.clock.name {
		c.clock.used = true
		return true
	}
	chip := c.t.chip.Name.Name
	if c.clock != nil {
		c.clock.used = true // the block meant it: no W001 besides this error
	}
	switch s := c.t.byName[name]; {
	case c.clock == nil:
		c.errorf("E036", b.Clock.At, "on rising %s: chip %s has no clock", name, chip).
			WithHelp("declare it, 'in clock %s;', after the other ports, and connect it in the chips that use %s", name, chip)
	case s != nil:
		c.errorf("E036", b.Clock.At, "on rising %s: '%s' is not the clock of chip %s", name, name, chip).
			WithHelp("the clock of chip %s is '%s': write 'on rising %s'; to make a register change less often, use a hold arm", chip, c.clock.name, c.clock.name)
	default:
		d := c.errorf("E032", b.Clock.At, "unknown name '%s'", name)
		d.WithHelp("the clock of chip %s is '%s': write 'on rising %s'", chip, c.clock.name, c.clock.name)
	}
	return false
}

// buildClocked builds a statement of a clock block: the Reg of its register,
// or the write port of its register array.
func (c *ctx) buildClocked(pa *pendAssign) {
	r := pa.target
	skip := func() { // after an error: no W001 about what the statement reads
		c.markUsed(pa.src)
		for _, p := range r.picks() {
			c.markUsed(p)
		}
	}
	s := c.clockedReg(r)
	if s == nil {
		skip()
		return
	}
	array := s.count > 0
	var cell *rIndex // of an array: the cell written
	var ok bool
	if array {
		s.mem.written = true
		cell, ok = c.wholeCell(s, r)
	} else {
		ok = c.wholeReg(s, r)
	}
	if prev := s.leafWritten(); ok && prev != nil {
		if array {
			c.errorf("E037", r.nameSpan(), "'%s' is written twice, but a register array has one write port", s.name).
				WithHelp("write one cell per cycle, choosing its index and value with select; registers that all change at each edge are separate 'reg' lines")
		} else {
			d := c.errorf("E037", r.nameSpan(), "'%s' is written twice, here and at line %d", s.name, prev.At.Position().Line).
				WithHelp("write each register in one statement, and choose between its values with select")
			if s.root().strct != nil {
				d.WithHelp("write the register whole or field by field, each field in one statement")
			}
		}
		skip()
		return
	}
	for _, l := range s.leaves() {
		l.written = pa.stmt
	}
	if !ok || !pa.blockOK {
		skip()
		return
	}
	if !array {
		if ds, we, ok := c.clockedValue(pa.src, s, nil, "the register"); ok {
			for i, l := range s.leaves() {
				c.addReg(l, ds[i], we)
			}
		}
		return
	}
	addr, ok := c.cellAddress(s, cell)
	if !ok {
		skip()
		return
	}
	if d, we, ok := c.clockedValue(pa.src, s, cell, "the register array"); ok {
		s.mem.write = &writePort{addr: addr, data: d[0], en: we}
	}
}

// clockedReg returns the register or the register array that a statement of a
// clock block writes, or nil after reporting that it names something else.
func (c *ctx) clockedReg(r rRef) *signal {
	s := c.t.byName[r.name]
	switch {
	case r.bad:
		return nil
	case s == nil && r.fields != nil:
		c.badField(r)
		return nil
	case s == nil:
		if c.poisoned[r.name] {
			c.failed = true
		} else {
			c.errorf("E032", r.nameSpan(), "unknown name '%s'", r.name).
				WithHelp("declare the register after the ports: 'reg %s[N];'", r.name)
		}
		return nil
	case s.kind == sigReg:
		return s
	}
	what := map[sigKind]string{sigIn: "an 'in' port", sigOut: "an 'out' port", sigWire: "a wire", sigImplicit: "a signal"}[s.kind]
	if s.clock {
		what = "the clock"
	}
	quiet(s) // its drivers are not checked: no E031 besides this error
	d := c.errorf("E037", r.nameSpan(), "'%s' is %s, and a clock block writes only registers", r.name, what)
	switch s.kind {
	case sigOut:
		d.WithHelp("declare a register, 'reg %s;', write it in the block, and drive the port from it: '%s <- value;'", s.declAs("value"), r.name)
	case sigWire, sigImplicit:
		d.WithHelp("declare it as a register, 'reg %s;', or drive it outside the block", s.root().declAs(s.root().name))
	}
	return nil
}

// wholeReg checks that a target names a whole register, not a part of it.
func (c *ctx) wholeReg(s *signal, r rRef) bool {
	if r.names(s, nil) {
		return true
	}
	c.errorf("E037", r.span, "a clock block writes a whole register, not '%s'", r.text).
		WithHelp("write all of '%s' in one statement, joining its parts with a concatenation, as in '%s <- {...};'", r.name, r.name)
	return false
}

// clockedValue builds what a statement of a clock block writes to s, or to
// one cell of it: the data, for each field of a struct, and the enable, which
// is 0 when a hold arm is taken.
func (c *ctx) clockedValue(v rValue, s *signal, cell *rIndex, what string) (d []operand, we operand, ok bool) {
	where := fmt.Sprintf("%s '%s'", what, s.name)
	data, en, hold := c.holds(v, func(v rValue) bool { return v.kind == vRef && v.ref.names(s, cell) })
	// The enable and the data are both built, even when one has an error, so
	// that each construct is checked (E060 for both a select and the '+' in
	// one of its arms).
	we, weOK := operand{width: 1, value: 1}, true
	if hold {
		we, weOK = c.input(en, 1, where)
	}
	dataOK := true
	switch {
	case s.strct != nil && data != nil:
		d, dataOK = c.structInput(*data, s.strct, where)
	case data != nil:
		d = []operand{{}}
		d[0], dataOK = c.input(*data, s.width, where)
	default: // it always holds
		for _, l := range s.leaves() {
			d = append(d, operand{width: l.width})
		}
	}
	if !weOK {
		c.markUsed(v)
	}
	return d, we, weOK && dataOK
}

// names reports whether a reference is all of the register s, or, when cell
// is not nil, that cell of the register array s, with the same index.
func (r rRef) names(s *signal, cell *rIndex) bool {
	switch {
	case r.name != s.name || r.elem != nil:
		return false
	case cell == nil:
		return !r.index && r.pick == nil
	case r.pick != nil:
		return r.pick.key == cell.key
	}
	return r.index && !r.slice && fmt.Sprint(r.hi) == cell.key
}

// addReg adds the Reg of register s, named after it.
func (c *ctx) addReg(s *signal, d, we operand) {
	clock := operand{}
	if c.clock != nil {
		clock = operand{sig: c.clock, width: 1}
		c.clock.used = true
	}
	c.t.insts = append(c.t.insts, &inst{label: s.name, at: s.decl, spec: core.Reg,
		params: builtin.Params{"N": uint64(s.width), "INIT": 0}, inputs: []operand{d, we},
		outputs: []operand{{sig: s, width: s.width}}, clock: clock})
	s.drivers = append(s.drivers, driver{width: s.width, desc: "register " + s.name, span: s.decl})
}

// unwrittenRegs warns about registers no clock block writes (W006). Each one
// is still a Reg, so it keeps its power-on value and the tool can set it.
func (c *ctx) unwrittenRegs() {
	warn := func(s *signal) {
		c.d.warnf("W006", s.decl, "register '%s' is never written, so it stays at 0", s.name).
			WithHelp("write it in a clock block: 'on rising %s { %s <- ...; }'", c.clockName(), s.name)
	}
	for _, s := range c.regs {
		some := s.leafWritten() != nil
		if !some && !s.bad {
			warn(s)
		}
		for _, l := range s.leaves() {
			if l.written != nil || l.bad {
				continue
			}
			if some {
				warn(l)
			}
			c.addReg(l, operand{width: l.width}, operand{width: 1})
		}
	}
}

// holds splits the value of a register's statement into the data the
// register takes and its enable. An arm of a select whose value is the
// register itself (isHold: for a register array, the cell written), at any
// depth, holds: the enable is 0 when such an arm is taken and 1 otherwise,
// and the data is the select without those arms. data is nil when every arm
// holds. hold is false when no arm holds: the data is v, and the register
// loads at every edge.
func (c *ctx) holds(v rValue, isHold func(rValue) bool) (data *rValue, en rValue, hold bool) {
	bit := func(b uint64) rValue {
		return rValue{kind: vConst, width: 1, value: b, text: fmt.Sprintf("1'b%d", b), span: v.span}
	}
	if isHold(v) {
		return nil, bit(0), true
	}
	if v.kind != vSelect {
		return &v, bit(1), false
	}
	type split struct {
		data *rValue
		en   rValue
	}
	var arms []split
	for _, arm := range v.sel.arms {
		d, e, h := c.holds(arm.value, isHold)
		hold = hold || h
		arms = append(arms, split{d, e})
	}
	if !hold {
		return &v, bit(1), false
	}
	// The enable: the same select, whose arms say whether to load.
	en = rValue{kind: vSelect, text: v.text, span: v.span, opAt: v.opAt, sel: &rSelect{},
		parts: []rValue{v.parts[0]}}
	for i, arm := range v.sel.arms {
		en.sel.arms = append(en.sel.arms, rArm{labels: arm.labels, value: arms[i].en})
		en.parts = append(en.parts, arms[i].en)
	}
	// The data: the arms that load. One value needs no select; otherwise the
	// arms that held go to the first arm that loads, through '_'.
	var kept []rArm
	texts := map[string]bool{}
	covered := 0
	anyArm := false
	for i, arm := range v.sel.arms {
		if arms[i].data == nil {
			continue
		}
		kept = append(kept, rArm{labels: append([]rLabel{}, arm.labels...), value: *arms[i].data})
		texts[arms[i].data.fullText()] = true
		for _, lb := range arm.labels {
			if lb.any {
				anyArm = true
			} else {
				covered++
			}
		}
	}
	switch {
	case len(kept) == 0:
		return nil, en, true
	case len(texts) == 1:
		d := kept[0].value
		return &d, en, true
	}
	if w := c.widthOf(v.parts[0]); !anyArm && (w == 0 || w >= 63 || covered != 1<<w) {
		kept[0].labels = append(kept[0].labels, rLabel{any: true, text: "_", span: v.span})
	}
	sel := rValue{kind: vSelect, text: v.text, span: v.span, opAt: v.opAt, sel: &rSelect{arms: kept},
		parts: []rValue{v.parts[0]}}
	for _, arm := range kept {
		sel.parts = append(sel.parts, arm.value)
	}
	return &sel, en, true
}

// fullText is the text of a value with the arms of a select, which its text
// leaves out, so that two values with one full text are the same value.
func (v rValue) fullText() string {
	if v.kind != vSelect {
		return v.text
	}
	var b strings.Builder
	b.WriteString("select " + v.parts[0].fullText() + " {")
	for _, arm := range v.sel.arms {
		for _, lb := range arm.labels {
			b.WriteString(" " + lb.text)
		}
		b.WriteString(": " + arm.value.fullText() + ";")
	}
	return b.String() + " }"
}
