package elab

import (
	"strings"

	"github.com/ideras/mhdl/builtin"
	"github.com/ideras/mhdl/diag"
)

// The width of a value. A value has a width of its own (a signal, 8'd1, a
// concatenation, a + b), or it takes the width of what it connects to ('0,
// 'd1, $N, and an operator on only such values).
//
// widthOf answers which, with no diagnostics, so any pass can ask. resolve
// builds the value. They are the only places that look at every kind of
// value, so a new kind is added here. What a missing or a wrong width means
// depends on the place, so each caller of resolve reports it in its words.

// widthOf returns the width a value has on its own, or 0 when it takes the
// width of what it connects to (or is not known yet).
func (c *ctx) widthOf(v rValue) int {
	switch v.kind {
	case vRef:
		if s := c.t.byName[v.ref.name]; s != nil {
			return refWidth(s, v.ref)
		}
	case vConst, vComp:
		return v.width
	case vCat:
		sum := 0
		for _, p := range v.parts {
			w := c.widthOf(p)
			if w == 0 {
				return 0
			}
			sum += w
		}
		return sum * v.repeat
	case vOp:
		if v.op.Compare() {
			return 1
		}
		return max(c.widthOf(v.parts[0]), c.widthOf(v.parts[1]))
	case vNot:
		return c.widthOf(v.parts[0])
	case vStruct:
		return v.strct.Width
	case vBuilt:
		return v.built.width
	case vSelect:
		for _, a := range v.sel.arms {
			if w := c.widthOf(a.value); w > 0 {
				return w
			}
		}
	}
	return 0
}

// refWidth returns the width of what r selects of the signal or array s, or
// 0 when r is an error, which reading it reports.
func refWidth(s *signal, r rRef) int {
	switch {
	case s.count == 0 && r.elem != nil: // two brackets on a bus
		return 0
	case s.count > 0 && r.elem == nil: // one bracket picks the element
		if r.pick == nil && (!r.index || r.slice) {
			return 0
		}
		return s.width
	case r.pick != nil:
		return 1
	case !r.index:
		return s.width
	case r.hi < r.lo || r.hi >= uint64(s.width):
		return 0
	}
	return int(r.hi - r.lo + 1)
}

// flexible reports whether v is a constant that takes the width of what it
// connects to: '0, 'd1, $N.
func (v rValue) flexible() bool {
	return v.kind == vFill || v.kind == vUnsized || v.kind == vComp && v.width == 0
}

// resolution is how resolve ended.
type resolution uint8

const (
	failed    resolution = iota // with an error, already reported
	widthless                   // nothing gives the value a width: the caller reports it
	resolved
)

// resolve builds a value. w is the width the context gives, or 0 when it
// gives none: a value that takes its width gets w, and one with a width of
// its own keeps it, which the caller compares with the width it needs.
func (c *ctx) resolve(v rValue, w int) (operand, resolution) {
	done := func(op operand, ok bool) (operand, resolution) {
		if !ok {
			return operand{}, failed
		}
		return op, resolved
	}
	if v.flexible() {
		switch {
		case w == 0:
			return operand{}, widthless
		case v.kind == vFill && v.value == 1:
			return operand{width: w, value: builtin.Mask(w), text: v.text}, resolved
		case !builtin.Fits(v.value, w):
			c.errorf("E022", v.span, "'%s' is %d, which does not fit in %s", v.text, v.value, diag.Count(w, "bit")).
				WithHelp("%s; %d needs %d bits", diag.Holds(w), v.value, bitsFor(v.value))
			return operand{}, failed
		}
		return operand{width: w, value: v.value, text: v.text}, resolved
	}
	switch v.kind {
	case vRef:
		return done(c.read(v.ref))
	case vConst, vComp:
		return operand{width: v.width, value: v.value, text: v.text}, resolved
	case vCat:
		return done(c.catValue(v, w))
	case vStruct:
		return done(c.literalBus(v))
	case vBuilt:
		return v.built, resolved
	case vOp, vNot, vSelect:
		if w == 0 && c.widthOf(v) == 0 {
			if c.unknownRefs(v) {
				return operand{}, failed
			}
			return operand{}, widthless
		}
		return done(c.expr(v, w))
	case vBare:
		c.bare(v, w, "")
	case vBad:
		c.markUsed(v)
	}
	return operand{}, failed
}

// input resolves a value that feeds something w bits wide, which where
// names in messages.
func (c *ctx) input(v rValue, w int, where string) (operand, bool) {
	if v.kind == vRef && strings.HasPrefix(where, "pin ") {
		if s := c.t.byName[v.ref.name]; s != nil && s.clock {
			s.used = true
			c.errorf("E036", v.span, "the clock '%s' drives %s, a data input", v.ref.name, where).
				WithHelp("the clock feeds only clock pins, as in 'clk <- %s'; to slow a circuit down, use an enable", v.ref.name)
			return operand{width: w}, false
		}
	}
	op, st := c.resolve(v, w)
	switch {
	case st != resolved:
		return operand{width: w}, false
	case op.width == w || v.kind == vRef && op.sig.bad: // the width of a bad signal is a guess
		return op, true
	}
	c.mismatch(v, op, w, where)
	return operand{width: w}, false
}

// mismatch reports a value whose own width is not the w bits of what it
// feeds (E020), with the help for its kind.
func (c *ctx) mismatch(v rValue, op operand, w int, where string) {
	what := "'" + v.short() + "'"
	switch v.kind {
	case vRef:
		what = "signal " + what
	case vConst:
		what = "literal " + what
	}
	d := c.errorf("E020", v.span, "width mismatch on %s: expected %s, got %d (%s)", where, diag.Count(w, "bit"), op.width, what)
	switch st := c.typeOf(v).strct; {
	case st != nil && v.kind == vRef:
		d.WithHelp("'%s' is %s, of %d bits: use one of its fields, such as %s", v.text, article(st.Name), st.Width, c.t.byName[v.ref.name].fields[0].name)
	case st != nil:
		d.WithHelp("%s has %d bits", article(st.Name), st.Width)
	case v.kind == vRef && op.width < w:
		d.WithHelp("widen '%s' with SignExt<%d, %d> or ZeroExt<%d, %d>", v.text, op.width, w, op.width, w)
	case v.kind == vRef && w == 1:
		d.WithHelp("use one of its bits, such as '%s[%d]'", v.ref.name, op.lo)
	case v.kind == vRef:
		d.WithHelp("use a slice of %d bits, such as '%s[%d..%d]'", w, v.ref.name, op.lo+w-1, op.lo)
	case v.kind == vConst:
		d.WithHelp("write a %d-bit literal, such as %d'd%d, or a fill literal ('0 or '1), which takes the pin's width", w, w, v.value&builtin.Mask(w))
	case v.kind == vComp && v.enum != nil:
		d.WithHelp("the values of %s have %s", v.enum.Name, diag.Count(v.width, "bit"))
	case v.kind == vComp:
		name := compName(v.text)
		d.WithHelp("write ${%s:%d}, or $%s, which takes the width of the pin", name, w, name)
	case v.kind == vOp && v.op.Compare():
		d.WithHelp("a comparison gives 1 bit")
	case v.kind == vCat && op.width < w:
		d.WithHelp("its parts add up to %s; add %d more, such as %d'd0 in front", diag.Count(op.width, "bit"), w-op.width, w-op.width)
	case v.kind == vCat:
		d.WithHelp("its parts add up to %d bits, %d too many", op.width, op.width-w)
	}
}
