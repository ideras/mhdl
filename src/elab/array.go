package elab

import (
	"fmt"
	"strings"

	"github.com/ideras/mhdl/ast"
	"github.com/ideras/mhdl/builtin"
	"github.com/ideras/mhdl/diag"
	"github.com/ideras/mhdl/lib/core"
	"github.com/ideras/mhdl/source"
)

// Arrays: "wire q[8][32];" declares 8 signals of 32 bits, q[0] to q[7], and
// "reg r[32][32];" a register array, which is one memory. A signal inside
// brackets picks at run time: x[sel] a bit of a bus, q[ra] an element of a
// wire array (both an index chip, which --allow counts as a Mux), r[ra] a
// cell of a register array (a read port of its memory). The index has
// exactly the bits it needs. One statement of a clock block, r[wa] <- v,
// writes a register array: its write port, whose enable is a hold arm that
// names the cell written, r[wa].

// MaxWireArray is the most elements a wire array may have: an index of 16
// bits.
const MaxWireArray = 1 << 16

// regArray is the memory of a register array while the chip is built: its
// read ports, made as reads are found, and its write port.
type regArray struct {
	s            *signal
	base, stride uint64
	ports        []readPort
	byKey        map[string]int // the read port of each index, by its text
	write        *writePort
	// written: the design writes the array, even in a statement that is an
	// error, so --allow counts it as a RAM. write is nil after such an error.
	written bool
}

type readPort struct{ addr, out operand }

type writePort struct{ addr, data, en operand }

// rIndex is the element index of a reference to an array: a number, or a
// run-time index.
type rIndex struct {
	at   uint64
	pick *rValue
	key  string // the index as text, for read ports and holds: "3", "ra"
	span source.Span
}

// indexBits is the width of an index of n elements, or of the bits of an
// n-bit bus: clog2(n), at least 1.
func indexBits(n int) int {
	if n < 2 {
		return 1
	}
	return bitsFor(uint64(n - 1))
}

// declareArray declares a wire array or a register array.
func (c *ctx) declareArray(d *ast.Decl, kind sigKind, sc *scope) *signal {
	n, ok := c.eval(d.Count, sc)
	s := c.declare(d.Name, d.Width, kind, sc)
	if s == nil {
		return nil
	}
	switch {
	case !ok:
		s.bad, n = true, 1
	case n < 1:
		c.errorf("E052", d.Count.Span(), "'%s' has %d elements, but an array has at least one", s.name, n)
		s.bad, n = true, 1
	case kind == sigWire && n > MaxWireArray:
		c.errorf("E052", d.Count.Span(), "'%s' has %d elements, but a wire array has at most %s", s.name, n, thousands(MaxWireArray)).
			WithHelp("a memory is a register array: 'reg %s[%d][%d];'", s.name, n, s.width)
		s.bad, n = true, 1
	case n > 1<<32:
		c.errorf("E052", d.Count.Span(), "'%s' has %d cells, but a register array has at most %s", s.name, n, thousands(1<<32))
		s.bad, n = true, 1
	}
	s.count = int(n)
	if kind == sigWire {
		for i := range s.count {
			e := &signal{name: fmt.Sprintf("%s[%d]", s.name, i), width: s.width, kind: sigWire, decl: d.Name.At,
				bad: s.bad, elemOf: s}
			s.elems = append(s.elems, e)
			c.t.signals = append(c.t.signals, e)
		}
	}
	return s
}

// regArgs reads the parameters of a reg line, BASE and STRIDE (E050).
func (c *ctx) regArgs(line *ast.RegLine, sc *scope) (base, stride uint64, ok bool) {
	stride, ok = 1, true
	seen := map[string]bool{}
	for _, a := range line.Args {
		if a.Name == nil {
			c.errorf("E050", a.Value.Span(), "the parameters of 'reg' are given by name").
				WithHelp("write reg<BASE = 0x00400000, STRIDE = 4>")
			ok = false
			continue
		}
		name := a.Name.Name
		if name != "BASE" && name != "STRIDE" {
			d := c.errorf("E050", a.Name.At, "'reg' has no parameter '%s'", name)
			if near := Suggest(name, []string{"BASE", "STRIDE"}); near != "" {
				d.WithHelp("did you mean '%s'? the parameters of reg are BASE and STRIDE", near)
			} else {
				d.WithHelp("the parameters of reg are BASE, the address of cell 0, and STRIDE, the distance between the addresses of two cells")
			}
			ok = false
			continue
		}
		if seen[name] {
			c.errorf("E050", a.Name.At, "'%s' is given twice", name)
			ok = false
			continue
		}
		seen[name] = true
		v, good := c.eval(a.Value, sc)
		switch {
		case !good:
			ok = false
		case name == "BASE":
			base = v
		case v < 1:
			c.errorf("E050", a.Value.Span(), "'STRIDE' must be at least 1, got %d", v)
			ok = false
		default:
			stride = v
		}
	}
	return base, stride, ok
}

// addRegArray adds a register array of a reg line.
func (c *ctx) addRegArray(s *signal, line *ast.RegLine, base, stride uint64) {
	if _, ok := core.LastAddr(base, uint64(s.count), stride); !ok {
		c.errorf("E050", line.Args[0].Span(), "%d cells from 0x%x, %d apart, go past the 64-bit addresses", s.count, base, stride)
		s.bad = true
	}
	s.mem = &regArray{s: s, base: base, stride: stride, byKey: map[string]int{}}
	c.arrays = append(c.arrays, s)
}

// --- pass 1: the indexes of a reference ---

// index evaluates one bracket of a reference: a compile-time index, or a
// run-time index when it names a signal. hi is the bracket's expression, or
// pick its signal expression.
func (c *ctx) index(hi ast.Expr, pick ast.Value, span source.Span, sc *scope) (*rIndex, bool) {
	ix := &rIndex{span: span}
	if hi != nil {
		v, ct, ok := c.indexExpr(hi, sc)
		if !ok {
			return nil, false
		}
		if ct {
			ix.at, ix.key = v, fmt.Sprint(v)
			return ix, true
		}
		pick = exprValue(hi)
	}
	rv := c.value(pick, sc)
	ix.pick, ix.key = &rv, ast.ValueString(pick)
	return ix, rv.kind != vBad
}

// indexExpr evaluates an index written as an expression. An index whose
// names are all compile-time names is a number (ct); one whose names are
// signals is a run-time index, and the caller makes a signal expression of
// it. A number next to a signal must be written as one ('d1).
func (c *ctx) indexExpr(e ast.Expr, sc *scope) (v uint64, ct, ok bool) {
	names := ast.Names(e)
	allCT := true
	var signal *ast.Ident
	for _, id := range names {
		if _, isCT := sc.kind(id.Name); !isCT {
			allCT = false
			if signal == nil {
				signal = id
			}
		}
	}
	if allCT || !signalShaped(e) {
		if lit := intLit(e); lit != nil && signal != nil && c.t.byName[signal.Name] != nil {
			c.errorf("E023", lit.At, "'%s' is a bare integer, not a signal", lit.Text).
				WithHelp("an index that names a signal, '%s', picks at run time and is a signal expression: write 'd%d", signal.Name, lit.Value)
			return 0, false, false
		}
		v, ok := c.eval(e, sc)
		return v, true, ok
	}
	return 0, false, true
}

// signalShaped reports whether a compile-time expression could be a signal
// expression: names joined by + - and comparisons, with no number.
func signalShaped(e ast.Expr) bool {
	switch e := e.(type) {
	case *ast.Ident:
		return true
	case *ast.Paren:
		return signalShaped(e.X)
	case *ast.Binary:
		if _, ok := sigOpOf[e.Op]; !ok {
			return false
		}
		return signalShaped(e.X) && signalShaped(e.Y)
	}
	return false
}

// intLit returns the first integer literal of e, or nil.
func intLit(e ast.Expr) *ast.IntLit {
	switch e := e.(type) {
	case *ast.IntLit:
		return e
	case *ast.Paren:
		return intLit(e.X)
	case *ast.Binary:
		if l := intLit(e.X); l != nil {
			return l
		}
		return intLit(e.Y)
	case *ast.Call:
		for _, a := range e.Args {
			if l := intLit(a); l != nil {
				return l
			}
		}
	}
	return nil
}

var sigOpOf = map[ast.BinOp]ast.SigOp{
	ast.Add: ast.SigAdd, ast.Sub: ast.SigSub, ast.Lt: ast.SigLt, ast.Le: ast.SigLe,
	ast.Gt: ast.SigGt, ast.Ge: ast.SigGe, ast.Eq: ast.SigEq, ast.Ne: ast.SigNe,
}

// exprValue turns a signal-shaped expression into the signal expression it
// is.
func exprValue(e ast.Expr) ast.Value {
	switch e := e.(type) {
	case *ast.Ident:
		return &ast.Ref{At: e.At, Name: e}
	case *ast.Paren:
		return &ast.ParenValue{At: e.At, X: exprValue(e.X)}
	case *ast.Binary:
		return &ast.Operation{Op: sigOpOf[e.Op], OpAt: e.OpAt, X: exprValue(e.X), Y: exprValue(e.Y)}
	}
	panic("exprValue: not signal-shaped")
}

// picks returns the run-time indexes of a reference, for markUsed.
func (r rRef) picks() []rValue {
	var out []rValue
	if r.elem != nil && r.elem.pick != nil {
		out = append(out, *r.elem.pick)
	}
	if r.pick != nil {
		out = append(out, *r.pick.pick)
	}
	return out
}

// indexed reports whether a reference needs the array code: it has a
// run-time index or two brackets.
func (r rRef) indexed() bool { return r.elem != nil || r.pick != nil }

// --- pass 3: reads ---

// split returns the element index of a reference to an array, and whether
// the reference goes on into the element (a bit, a slice or a run-time bit,
// in rest). It reports a reference that names no element.
func (c *ctx) split(s *signal, r rRef) (el *rIndex, rest rRef, ok bool) {
	what := "an array of " + diag.Count(s.count, "element")
	example := s.name + "[0]"
	if s.kind == sigReg {
		what = "a register array of " + diag.Count(s.count, "cell")
	}
	if r.elem != nil {
		rest = r
		rest.elem = nil
		rest.name = r.name + "[" + r.elem.key + "]"
		return r.elem, rest, true
	}
	switch {
	case r.pick != nil:
		return r.pick, rRef{}, true
	case r.index && !r.slice:
		return &rIndex{at: r.hi, key: fmt.Sprint(r.hi), span: r.span}, rRef{}, true
	case r.slice:
		c.errorf("E021", r.span, "'%s' is %s, so '%s' takes no slice of it", s.name, what, r.text).
			WithHelp("a slice takes the bits of one element: %s[7..4]", example)
	default:
		c.errorf("E020", r.span, "'%s' is %s, not a signal", s.name, what).
			WithHelp("use one element, %s to %s[%d], or pick one at run time, as in %s[sel]", example, s.name, s.count-1, s.name)
	}
	return nil, rRef{}, false
}

// readIndexed reads a reference with a run-time index, or into an array.
func (c *ctx) readIndexed(s *signal, r rRef) (operand, bool) {
	fail := func() (operand, bool) {
		for _, p := range r.picks() {
			c.markUsed(p)
		}
		return operand{}, false
	}
	if s.count == 0 {
		if r.elem != nil {
			c.errorf("E021", r.span, "'%s' is not an array, so '%s' takes one index", s.name, r.text).
				WithHelp("'%s' is a bus of %s: %s[0] is one bit and %s[%d..0] a slice", s.name, diag.Count(s.width, "bit"), s.name, s.name, s.width-1)
			return fail()
		}
		return c.pickBit(operand{sig: s, width: s.width}, s.name, r)
	}
	el, rest, ok := c.split(s, r)
	if !ok {
		return fail()
	}
	elem, ok := c.element(s, el, r)
	if !ok {
		return fail()
	}
	switch {
	case rest.pick != nil:
		return c.pickBit(elem, rest.name, rest)
	case rest.index:
		lo, width, ok := c.bitsOf(rest, s.width)
		if !ok {
			return operand{}, false
		}
		return operand{sig: elem.sig, lo: elem.lo + lo, width: width, value: elem.value >> lo & builtin.Mask(width)}, true
	}
	return elem, true
}

// element reads one element of an array: a signal of a wire array, the
// output of an index chip, or a read port of a register array.
func (c *ctx) element(s *signal, el *rIndex, r rRef) (operand, bool) {
	text := s.name + "[" + el.key + "]"
	if el.pick == nil {
		if el.at >= uint64(s.count) {
			noun, first := "elements", s.name+"[0]"
			if s.kind == sigReg {
				noun = "cells"
			}
			c.errorf("E021", el.span, "'%s' has %d %s, so %s[%d] is outside it", s.name, s.count, noun, s.name, el.at).
				WithHelp("its %s are %s to %s[%d]", noun, first, s.name, s.count-1)
			return operand{}, false
		}
		if s.kind == sigReg {
			addr := operand{width: indexBits(s.count), value: el.at}
			return c.readPort(s.mem, el.key, addr, text, r.span), true
		}
		e := s.elems[el.at]
		e.used = true
		return operand{sig: e, width: e.width}, true
	}
	idx, ok := c.indexOperand(*el.pick, s.name, s.count, "elements")
	if !ok {
		return operand{}, false
	}
	if s.kind == sigReg {
		return c.readPort(s.mem, el.key, idx, text, r.span), true
	}
	if !c.allowedAs("the run-time index '"+text+"'", el.span, "Mux") {
		return operand{}, false
	}
	ins := []operand{idx}
	for _, e := range s.elems {
		e.used = true
		ins = append(ins, operand{sig: e, width: e.width})
	}
	spec := core.IndexSpec(s.count, text, s.name, "elements")
	return c.lower(text, r.span, spec, builtin.Params{"S": uint64(idx.width), "W": uint64(s.width)}, ins, s.width), true
}

// pickBit picks a bit of a bus at run time: x[sel]. name is the bus as
// messages write it.
func (c *ctx) pickBit(bus operand, name string, r rRef) (operand, bool) {
	text := name + "[" + r.pick.key + "]"
	if bus.width == 1 {
		c.errorf("E021", r.span, "'%s' is a single bit, so '%s' picks nothing", name, text).
			WithHelp("use '%s' without an index", name)
		c.markUsed(*r.pick.pick)
		return operand{}, false
	}
	idx, ok := c.indexOperand(*r.pick.pick, name, bus.width, "bits")
	if !ok || !c.allowedAs("the run-time index '"+text+"'", r.pick.span, "Mux") {
		return operand{}, false
	}
	ins := []operand{idx}
	for b := range bus.width {
		ins = append(ins, operand{sig: bus.sig, lo: bus.lo + b, width: 1, value: bus.value >> b & 1})
	}
	spec := core.IndexSpec(bus.width, text, name, "bits")
	return c.lower(text, r.span, spec, builtin.Params{"S": uint64(idx.width), "W": 1}, ins, 1), true
}

// indexOperand builds a run-time index of n elements (or bits): exactly
// clog2(n) bits wide (E020).
func (c *ctx) indexOperand(v rValue, name string, n int, noun string) (operand, bool) {
	need := indexBits(n)
	if n < 2 {
		c.errorf("E021", v.span, "'%s' has one %s, so it needs no index", name, strings.TrimSuffix(noun, "s")).
			WithHelp("write %s[0]", name)
		c.markUsed(v)
		return operand{}, false
	}
	if w := c.widthOf(v); w > 0 && w != need {
		d := c.errorf("E020", v.span, "the index '%s' has %s, but '%s' has %d %s: it needs %d", v.text, diag.Count(w, "bit"), name, n, noun, need)
		if v.kind == vRef && !v.ref.index && !v.ref.indexed() && w > need {
			as := fmt.Sprintf("%s[%d..0]", v.text, need-1)
			if need == 1 {
				as = v.text + "[0]"
			}
			d.WithHelp("use %s of it, as in '%s'", diag.Count(need, "bit"), as)
		} else {
			d.WithHelp("%d %s take an index of %s", n, noun, diag.Count(need, "bit"))
		}
		c.markUsed(v)
		return operand{}, false
	}
	return c.input(v, need, fmt.Sprintf("the index of '%s'", name))
}

// bitsOf checks a bit or a slice of an element w bits wide.
func (c *ctx) bitsOf(r rRef, w int) (lo, width int, ok bool) {
	return c.bits(&signal{name: r.name, width: w}, r)
}

// readPort returns the output of the read port of a register array for an
// index, made the first time that index is read.
func (c *ctx) readPort(a *regArray, key string, addr operand, text string, at source.Span) operand {
	if k, ok := a.byKey[key]; ok {
		return a.ports[k].out
	}
	out := c.hiddenSignal(text, a.s.width, at)
	a.byKey[key] = len(a.ports)
	a.ports = append(a.ports, readPort{addr: addr, out: out})
	return out
}

// widthOfIndexed is widthOf for a reference into an array or with a
// run-time index.
func (c *ctx) widthOfIndexed(s *signal, r rRef) int {
	if s.count == 0 {
		if r.elem == nil && r.pick != nil {
			return 1
		}
		return 0
	}
	if r.elem == nil {
		if r.pick != nil || (r.index && !r.slice) {
			return s.width
		}
		return 0
	}
	switch {
	case r.pick != nil:
		return 1
	case !r.index:
		return s.width
	case r.hi < r.lo || r.hi >= uint64(s.width):
		return 0
	}
	return int(r.hi - r.lo + 1)
}

// --- pass 3: targets ---

// targetIndexed resolves a target into an array or with a run-time index:
// only an element of a wire array, or a bit or slice of one, can be driven.
func (c *ctx) targetIndexed(s *signal, r rRef, w int, where, desc string, at source.Span) (operand, bool) {
	fail := func() (operand, bool) {
		for _, p := range r.picks() {
			c.markUsed(p)
		}
		return operand{}, false
	}
	switch {
	case r.pick != nil || (r.elem != nil && r.elem.pick != nil):
		c.errorf("E032", r.span, "'%s' picks at run time, so it cannot be driven", r.text).
			WithHelp("drive every element instead, as in 'for i = 0 .. N-1 { ... }', each with a select on the index")
		quiet(s) // its drivers are not checked: no E031 besides this error
		return fail()
	case s.count == 0:
		c.errorf("E021", r.span, "'%s' is not an array, so '%s' takes one index", s.name, r.text).
			WithHelp("'%s' is a bus of %s: %s[0] is one bit and %s[%d..0] a slice", s.name, diag.Count(s.width, "bit"), s.name, s.name, s.width-1)
		return fail()
	case s.kind == sigReg:
		s.bad = true
		s.mem.written = true
		if c.clock != nil {
			c.clock.used = true
		}
		c.errorf("E037", r.span, "'%s' is a register array: write it in an 'on rising %s' block", s.name, c.clockName()).
			WithHelp("a register array is written one cell per cycle: 'on rising %s { %s[INDEX] <- ...; }'", c.clockName(), s.name)
		return fail()
	}
	el, rest, ok := c.split(s, r)
	if !ok {
		return fail()
	}
	if el.at >= uint64(s.count) {
		c.errorf("E021", el.span, "'%s' has %s, so %s[%d] is outside it", s.name, diag.Count(s.count, "element"), s.name, el.at).
			WithHelp("its elements are %s[0] to %s[%d]", s.name, s.name, s.count-1)
		return fail()
	}
	e := s.elems[el.at]
	sub := rRef{name: e.name, text: r.text, span: r.span, index: rest.index, slice: rest.slice, hi: rest.hi, lo: rest.lo}
	return c.targetSignal(e, sub, w, where, desc, at)
}

// quiet marks a signal, and the elements of an array, as having had an
// error, so that no more is said about their drivers.
func quiet(s *signal) {
	s.bad = true
	for _, e := range s.elems {
		e.bad = true
	}
}

// --- pass 3: the write of a register array, and its memory ---

// buildArrayWrite builds the statement of a clock block that writes a
// register array: its write port. A hold arm names the cell written.
func (c *ctx) buildArrayWrite(pa *pendAssign, s *signal) {
	r := pa.target
	s.mem.written = true
	fail := func() {
		c.markUsed(pa.src)
		for _, p := range r.picks() {
			c.markUsed(p)
		}
	}
	var el *rIndex
	switch {
	case r.elem != nil:
		c.errorf("E037", r.span, "a clock block writes a whole cell of '%s', not '%s'", s.name, r.text).
			WithHelp("write all of the cell in one statement, joining its parts with a concatenation, as in '%s[...] <- {...};'", s.name)
	case r.pick != nil:
		el = r.pick
	case r.index && !r.slice:
		el = &rIndex{at: r.hi, key: fmt.Sprint(r.hi), span: r.span}
	default:
		c.errorf("E037", r.span, "'%s' is a register array: a clock block writes one cell of it", s.name).
			WithHelp("write the cell at an index: '%s[INDEX] <- ...;'", s.name)
	}
	if el == nil {
		s.written = pa.stmt
		fail()
		return
	}
	if s.written != nil {
		c.errorf("E037", r.nameSpan(), "'%s' is written twice, but a register array has one write port", s.name).
			WithHelp("write one cell per cycle, choosing its index and value with select; registers that all change at each edge are separate 'reg' lines")
		fail()
		return
	}
	s.written = pa.stmt
	if !pa.blockOK {
		fail()
		return
	}
	var addr operand
	if el.pick == nil {
		if el.at >= uint64(s.count) {
			c.errorf("E021", el.span, "'%s' has %s, so %s[%d] is outside it", s.name, diag.Count(s.count, "cell"), s.name, el.at).
				WithHelp("its cells are %s[0] to %s[%d]", s.name, s.name, s.count-1)
			fail()
			return
		}
		addr = operand{width: indexBits(s.count), value: el.at}
	} else {
		var ok bool
		if addr, ok = c.indexOperand(*el.pick, s.name, s.count, "cells"); !ok {
			fail()
			return
		}
	}
	// A hold arm is the cell being written: the same array, the same index.
	isHold := func(v rValue) bool {
		if v.kind != vRef || v.ref.name != s.name || v.ref.elem != nil {
			return false
		}
		switch {
		case v.ref.pick != nil:
			return v.ref.pick.key == el.key
		case v.ref.index && !v.ref.slice:
			return fmt.Sprint(v.ref.hi) == el.key
		}
		return false
	}
	where := fmt.Sprintf("the register array '%s'", s.name)
	data, en, hold := c.holds(pa.src, isHold)
	// As for a register, the enable and the data are both built, even when
	// one has an error.
	we, weOK := operand{width: 1, value: 1}, true
	if hold {
		we, weOK = c.input(en, 1, where)
	}
	d, dataOK := operand{width: s.width}, true
	if data != nil {
		d, dataOK = c.input(*data, s.width, where)
	}
	if !weOK {
		fail()
		return
	}
	if !dataOK {
		return
	}
	s.mem.write = &writePort{addr: addr, data: d, en: we}
}

// finishArrays adds the memory of each register array, with its ports: a
// RAM to --allow, or a ROM when nothing writes it.
func (c *ctx) finishArrays() {
	for _, s := range c.arrays {
		a := s.mem
		kind := "ROM"
		if a.written {
			kind = "RAM"
		}
		if c.d.allow != nil && !c.d.allow[kind] {
			c.errorf("E060", s.decl, "register array '%s' is a %s, which is not allowed in this exercise", s.name, kind).
				WithHelp("the built-in chips allowed here are: %s", c.d.allowList())
			continue
		}
		if s.bad {
			continue
		}
		var in, out []operand
		for _, p := range a.ports {
			in = append(in, p.addr)
			out = append(out, p.out)
		}
		clock := operand{}
		if a.write != nil {
			in = append(in, a.write.addr, a.write.data, a.write.en)
			if c.clock != nil {
				clock = operand{sig: c.clock, width: 1}
				c.clock.used = true
			}
		}
		params := builtin.Params{"S": uint64(indexBits(s.count)), "W": uint64(s.width), "DEPTH": uint64(s.count),
			"BASE": a.base, "STRIDE": a.stride}
		c.t.insts = append(c.t.insts, &inst{label: s.name, at: s.decl, spec: core.ArraySpec(len(a.ports), a.write != nil),
			params: params, inputs: in, outputs: out, clock: clock, hidden: true})
	}
}
