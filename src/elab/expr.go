package elab

import (
	"fmt"
	"math"
	"strings"

	"github.com/ideras/mhdl/ast"
	"github.com/ideras/mhdl/builtin"
	"github.com/ideras/mhdl/diag"
	"github.com/ideras/mhdl/lib/core"
	"github.com/ideras/mhdl/source"
)

// Behavioral constructs: the operators on signals and select. Each becomes
// built-in chips before the netlist is built, as the language spec asks: a
// hidden instance of a core chip (And, Add, Lt, ...) for an operator, and a
// Mux for a select on one bit, or else a table multiplexer made for that
// select. The result is a hidden signal named after the construct, as a
// concatenation's bus is, so messages say 'count + 'd1'.
//
// The constructs always use the core library's own chips: --lib chooses the
// chips a design may name, and a user chip called And does not change '&'.
// Only --allow restricts them, by the chips they stand for.

// rSelect holds the arms of a select, with their labels evaluated.
type rSelect struct {
	arms []rArm
}

type rArm struct {
	labels []rLabel
	value  rValue
}

type rLabel struct {
	any   bool // '_': any other value
	value uint64
	width int // a sized label's width; 0 for an integer or $NAME
	text  string
	span  source.Span
}

// selectValue evaluates the compile-time parts of a select: its labels. The
// selector and the arm values are kept in rv.parts as well, so that markUsed
// reaches them.
func (c *ctx) selectValue(v *ast.Select, sc *scope, rv *rValue) {
	rv.kind, rv.sel = vSelect, &rSelect{}
	rv.parts = []rValue{c.value(v.Selector, sc)}
	bad := rv.parts[0].kind == vBad
	for _, a := range v.Arms {
		arm := rArm{value: c.value(a.Value, sc)}
		bad = bad || arm.value.kind == vBad
		rv.parts = append(rv.parts, arm.value)
		for _, l := range a.Labels {
			lb := rLabel{text: l.Span().Text(), span: l.Span()}
			switch l := l.(type) {
			case *ast.Discard:
				lb.any = true
			case *ast.IntValue:
				lb.value = l.Value
			case *ast.SizedLit:
				lb.value, lb.width = l.Value, l.Width
				bad = bad || l.Width == 0 // reported by the lexer (E022)
			case *ast.CompValue:
				cv := c.value(l, sc)
				lb.value, lb.width = cv.value, cv.width
				bad = bad || cv.kind != vComp
			}
			arm.labels = append(arm.labels, lb)
		}
		rv.sel.arms = append(rv.sel.arms, arm)
	}
	if bad {
		rv.kind = vBad
	}
}

// exprText is the canonical text of an expression, which names its hidden
// signal: one line, whatever the source's layout. A select is shortened to
// its selector, since its table can be long.
func exprText(v ast.Value) string {
	if s, ok := v.(*ast.Select); ok {
		return "select " + ast.ValueString(s.Selector) + " { … }"
	}
	return ast.ValueString(v)
}

// expr builds an operator or a select. w is the width the context needs, or
// 0 when it does not say; the result may still differ from w, and the
// caller reports that.
func (c *ctx) expr(v rValue, w int) (operand, bool) {
	var op operand
	ok := false
	switch {
	case v.kind == vNot:
		op, ok = c.notExpr(v, w)
	case v.kind == vOp && v.op.Compare():
		op, ok = c.compareExpr(v)
	case v.kind == vOp:
		op, ok = c.arithExpr(v, w)
	case v.kind == vSelect:
		op, ok = c.selectExpr(v, w)
	}
	if !ok {
		c.markUsed(v)
	}
	return op, ok
}

func (c *ctx) notExpr(v rValue, w int) (operand, bool) {
	r := c.widthOf(v)
	if r == 0 {
		r = w
	}
	allowed := c.allowed(v, "Not")
	if v.parts[0].kind == vBare {
		c.bare(v.parts[0], r, "")
		return operand{}, false
	}
	if r == 0 {
		return c.noWidth(v)
	}
	// The operand is built even when '~' is not allowed, so that what it
	// holds is checked too (E060 for each construct).
	x, ok := c.input(v.parts[0], r, "'"+v.text+"'")
	if !allowed || !ok {
		return operand{}, false
	}
	return c.lower(v.text, v.span, core.Not, builtin.Params{"N": uint64(r)}, []operand{x}, r), true
}

// operandWidths checks that the two operands of a binary operator have the
// same width, when both have one of their own, and returns it (0 when
// neither has one).
func (c *ctx) operandWidths(v rValue) (int, bool) {
	x, y := v.parts[0], v.parts[1]
	wx, wy := c.widthOf(x), c.widthOf(y)
	if wx > 0 && wy > 0 && wx != wy {
		narrow, wide := x, y
		if wx > wy {
			narrow, wide = y, x
		}
		d := c.errorf("E020", v.opAt, "operands of '%s' have %d and %d bits", v.op, wx, wy)
		d.WithHelp("give them one width: extend '%s', as in {%d'd0, %s}, or take a slice of '%s'",
			narrow.text, abs(wx-wy), narrow.text, wide.text)
		return 0, false
	}
	return max(wx, wy), true
}

// bareOperands reports the bare integers among the operands of a binary
// operator (E023), and says whether there were any. w is the width of the
// operands, or 0 when nothing gives one; the help names the other operand
// when its width is the one an unsized literal would take.
func (c *ctx) bareOperands(v rValue, w int) bool {
	found := false
	for i, p := range v.parts {
		if p.kind != vBare {
			continue
		}
		found = true
		other := v.parts[1-i]
		of := ""
		if other.kind != vBare && c.widthOf(other) > 0 {
			of = other.text
		}
		c.bare(p, w, of)
	}
	return found
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

// arithExpr builds &, |, ^, + and -: the result has the width of the
// operands.
func (c *ctx) arithExpr(v rValue, w int) (operand, bool) {
	r, ok := c.operandWidths(v)
	if !ok {
		return operand{}, false
	}
	if r == 0 {
		r = w
	}
	chips := map[ast.SigOp][]string{ast.SigAnd: {"And"}, ast.SigOr: {"Or"}, ast.SigXor: {"Xor"},
		ast.SigAdd: {"Add"}, ast.SigSub: {"Add", "Not"}}[v.op]
	allowed := c.allowed(v, chips...)
	if c.bareOperands(v, r) {
		c.markUsed(v)
		return operand{}, false
	}
	if r == 0 {
		return c.noWidth(v)
	}
	if allowed && (v.op == ast.SigAdd || v.op == ast.SigSub) {
		c.warnOnes(v, r)
	}
	// The operands are built even when the operator is not allowed, so that
	// what they hold is checked too (E060 for each construct).
	x, ok1 := c.input(v.parts[0], r, "'"+v.text+"'")
	y, ok2 := c.input(v.parts[1], r, "'"+v.text+"'")
	if !allowed || !ok1 || !ok2 {
		return operand{}, false
	}
	n := builtin.Params{"N": uint64(r)}
	switch v.op {
	case ast.SigAnd:
		return c.lower(v.text, v.span, core.And, n, []operand{x, y}, r), true
	case ast.SigOr:
		return c.lower(v.text, v.span, core.Or, n, []operand{x, y}, r), true
	case ast.SigXor:
		return c.lower(v.text, v.span, core.Xor, n, []operand{x, y}, r), true
	case ast.SigAdd:
		return c.lower(v.text, v.span, core.Add, n, []operand{x, y, {width: 1}}, r), true
	}
	// a - b is a + ~b + 1.
	notY := c.lower("~"+paren(v.parts[1]), v.span, core.Not, n, []operand{y}, r)
	return c.lower(v.text, v.span, core.Add, n, []operand{x, notY, {width: 1, value: 1}}, r), true
}

// paren returns the text of v, in parentheses unless it is a name or a
// literal.
func paren(v rValue) string {
	if v.kind == vOp || v.kind == vSelect {
		return "(" + v.text + ")"
	}
	return v.text
}

// compareExpr builds ==, !=, <, <=, > and >=: one bit, from operands of one
// width.
func (c *ctx) compareExpr(v rValue) (operand, bool) {
	r, ok := c.operandWidths(v)
	if !ok {
		return operand{}, false
	}
	chips := map[ast.SigOp][]string{ast.SigEq: {"Eq"}, ast.SigNe: {"Eq", "Not"}, ast.SigLt: {"Lt"},
		ast.SigGt: {"Lt"}, ast.SigLe: {"Lt", "Not"}, ast.SigGe: {"Lt", "Not"}}[v.op]
	allowed := c.allowed(v, chips...)
	if c.bareOperands(v, r) {
		c.markUsed(v)
		return operand{}, false
	}
	if r == 0 {
		if c.unknownRefs(v) {
			return operand{}, false
		}
		c.errorf("E020", v.opAt, "cannot tell the width of the operands of '%s'", v.op).
			WithHelp("give one of them a width of its own, such as 8'd1 instead of 'd1")
		return operand{}, false
	}
	if allowed {
		c.warnOnes(v, r)
	}
	// As in arithExpr, the operands are built even when the operator is not
	// allowed.
	x, ok1 := c.input(v.parts[0], r, "'"+v.text+"'")
	y, ok2 := c.input(v.parts[1], r, "'"+v.text+"'")
	if !allowed || !ok1 || !ok2 {
		return operand{}, false
	}
	xt, yt := paren(v.parts[0]), paren(v.parts[1])
	one := builtin.Params{"N": 1}
	lt := func(name string, a, b operand) operand {
		return c.lower(name, v.span, core.Lt, builtin.Params{"N": uint64(r), "SIGNED": 0}, []operand{a, b}, 1)
	}
	switch v.op {
	case ast.SigEq:
		return c.lower(v.text, v.span, core.Eq, builtin.Params{"N": uint64(r)}, []operand{x, y}, 1), true
	case ast.SigNe:
		eq := c.lower(xt+" == "+yt, v.span, core.Eq, builtin.Params{"N": uint64(r)}, []operand{x, y}, 1)
		return c.lower(v.text, v.span, core.Not, one, []operand{eq}, 1), true
	case ast.SigLt:
		return lt(v.text, x, y), true
	case ast.SigGt:
		return lt(v.text, y, x), true
	case ast.SigLe: // a <= b is not b < a
		return c.lower(v.text, v.span, core.Not, one, []operand{lt(yt+" < "+xt, y, x)}, 1), true
	}
	// a >= b is not a < b
	return c.lower(v.text, v.span, core.Not, one, []operand{lt(xt+" < "+yt, x, y)}, 1), true
}

// warnOnes warns about '1 next to + or a comparison: it is all ones, not the
// number 1, the likely meaning (W005).
func (c *ctx) warnOnes(v rValue, width int) {
	for _, p := range v.parts {
		if p.kind == vFill && p.value == 1 {
			c.d.warnf("W005", p.span, "'1 is all ones here (%#x), not the number 1", builtin.Mask(width)).
				WithHelp("write 'd1 for the number 1")
		}
	}
}

// noWidth reports an expression whose width nothing gives, unless the
// reason is a name that does not exist.
func (c *ctx) noWidth(v rValue) (operand, bool) {
	if !c.unknownRefs(v) {
		c.errorf("E020", v.span, "cannot tell the width of '%s'", v.text).
			WithHelp("give one of its operands a width of its own, such as 8'd1 instead of 'd1, or drive a declared signal with it")
	}
	return operand{}, false
}

// unknownRefs reports the names in v that are not signals, and says whether
// there were any.
func (c *ctx) unknownRefs(v rValue) bool {
	found := false
	if v.kind == vRef && c.t.byName[v.ref.name] == nil {
		c.read(v.ref)
		found = true
	}
	for _, p := range v.parts {
		found = c.unknownRefs(p) || found
	}
	return found
}

// selectExpr checks a select's labels and arms and builds it.
func (c *ctx) selectExpr(v rValue, w int) (operand, bool) {
	selector := v.parts[0]
	sel, ok := c.selectorOperand(selector)
	if !ok {
		return operand{}, false
	}
	s := sel.width
	armOf := map[uint64]int{} // label value: arm index
	byLabel := map[uint64]rLabel{}
	anyArm := -1
	good := true
	for ai, arm := range v.sel.arms {
		for _, lb := range arm.labels {
			switch prev, dup := byLabel[lb.value]; {
			case lb.any && anyArm >= 0:
				c.errorf("E035", lb.span, "'_' is given twice").WithHelp("keep one '_' arm")
				good = false
			case lb.any:
				anyArm = ai
			case lb.width > 0 && lb.width != s:
				c.errorf("E020", lb.span, "label '%s' has %s, but the selector '%s' has %d", lb.text, diag.Count(lb.width, "bit"), selector.text, s).
					WithHelp("write the label with %s, or as a number, %d", diag.Count(s, "bit"), lb.value)
				good = false
			case !builtin.Fits(lb.value, s):
				c.errorf("E022", lb.span, "label '%s' does not fit in the %s of '%s'", lb.text, diag.Count(s, "bit"), selector.text).
					WithHelp("%s", diag.Holds(s))
				good = false
			case dup:
				d := c.errorf("E035", lb.span, "label %s is given twice", lb.text)
				if prev.text != lb.text {
					d.Message = fmt.Sprintf("label %s is given twice, also as %s", lb.text, prev.text)
				}
				d.WithHelp("keep one arm for each label")
				good = false
			default:
				armOf[lb.value], byLabel[lb.value] = ai, lb
			}
		}
	}
	if !good {
		return operand{}, false
	}
	all := s < 64 && uint64(len(armOf)) == uint64(1)<<s
	switch {
	case anyArm < 0 && !all:
		var missing []string
		for x := uint64(0); len(missing) < 4 && (s == 64 || x < uint64(1)<<s); x++ {
			if _, ok := armOf[x]; !ok {
				missing = append(missing, c.enumOf(selector).valueText(x))
			}
			if x == math.MaxUint64 {
				break
			}
		}
		text := joinAnd(missing)
		if s < 64 {
			if more := uint64(1)<<s - uint64(len(armOf)) - uint64(len(missing)); more > 0 {
				text = strings.Join(missing, ", ") + fmt.Sprintf(" and %d more", more)
			}
		} else {
			text = strings.Join(missing, ", ") + " and more"
		}
		c.errorf("E024", selector.span, "select on '%s' does not cover %s", selector.text, text).
			WithHelp("add a '_:' arm, or the missing values")
		return operand{}, false
	case anyArm >= 0 && all:
		at := v.sel.arms[anyArm].labels[0].span
		for _, lb := range v.sel.arms[anyArm].labels {
			if lb.any {
				at = lb.span
			}
		}
		c.d.warnf("W004", at, "every value of '%s' has an arm, so '_' is never taken", selector.text).
			WithHelp("remove it")
	}
	// The arms have one width: their own, or the context's.
	r, first := 0, rValue{}
	for _, arm := range v.sel.arms {
		aw := c.widthOf(arm.value)
		switch {
		case aw == 0:
		case r == 0:
			r, first = aw, arm.value
		case aw != r:
			c.errorf("E020", arm.value.span, "the arms of '%s' have %d and %d bits ('%s' and '%s')", v.text, r, aw, first.text, arm.value.text).
				WithHelp("give every arm the width of the result")
			return operand{}, false
		}
	}
	if r == 0 {
		r = w
	}
	if r == 0 {
		return c.noWidth(v)
	}
	allowed := c.allowed(v, "Mux")
	// Every arm is built, even when select is not allowed or an arm has an
	// error, so that each construct and each mistake is reported.
	ins := []operand{sel}
	armsOK := true
	for _, arm := range v.sel.arms {
		op, ok := c.input(arm.value, r, "an arm of '"+v.text+"'")
		armsOK = armsOK && ok
		ins = append(ins, op)
	}
	if !allowed || !armsOK {
		return operand{}, false
	}
	arm := func(x uint64) int {
		if a, ok := armOf[x]; ok {
			return a
		}
		return anyArm
	}
	// A diagram names an arm's input by its labels, with the arm's value
	// when it is a constant: "6'h23: 9'b0_1_1_1_1_0_0_00".
	pin := func(labels string, a int) string {
		if ins[1+a].sig == nil {
			return labels + ": " + v.sel.arms[a].value.text
		}
		return labels
	}
	if s == 1 { // a Mux gives b when sel is 1
		return c.lower(v.text, v.span, core.Mux, builtin.Params{"N": uint64(r)},
			[]operand{ins[1+arm(0)], ins[1+arm(1)], sel}, r, pin("0", arm(0)), pin("1", arm(1)), "sel"), true
	}
	pins := []string{"sel"}
	for a, arm := range v.sel.arms {
		var labels []string
		for _, lb := range arm.labels {
			labels = append(labels, lb.text)
		}
		pins = append(pins, pin(strings.Join(labels, ", "), a))
	}
	spec := tableSpec(len(v.sel.arms), s, armOf, anyArm)
	return c.lower(v.text, v.span, spec, builtin.Params{"S": uint64(s), "W": uint64(r)}, ins, r, pins...), true
}

// selectorOperand resolves a selector, which needs a width of its own.
func (c *ctx) selectorOperand(v rValue) (operand, bool) {
	switch v.kind {
	case vRef:
		return c.read(v.ref)
	case vCat:
		return c.catValue(v, 0)
	case vConst:
		return operand{width: v.width, value: v.value}, true
	case vComp:
		if v.width > 0 {
			return operand{width: v.width, value: v.value}, true
		}
	case vOp, vNot, vSelect:
		if c.widthOf(v) > 0 {
			return c.expr(v, 0)
		}
		if c.unknownRefs(v) {
			return operand{}, false
		}
	case vBad:
		c.markUsed(v)
		return operand{}, false
	case vBare:
		c.bare(v, 0, "")
		return operand{}, false
	}
	c.errorf("E020", v.span, "cannot tell the width of the selector '%s'", v.text).
		WithHelp("a selector needs a width of its own: give its operands one, such as 8'd1 instead of 'd1")
	return operand{}, false
}

// tableSpec is the chip a select becomes when its selector has more than
// one bit: sel picks one of the arms a0, a1, ... by the select's labels. It
// is made for one select and has no name a design can use.
func tableSpec(arms, selWidth int, armOf map[uint64]int, anyArm int) *builtin.Spec {
	pins := []builtin.Pin{builtin.In("sel", "S")}
	for i := range arms {
		pins = append(pins, builtin.In(fmt.Sprintf("a%d", i), "W"))
	}
	pins = append(pins, builtin.Out("y", "W"))
	var pick func(sel uint64) int
	if selWidth <= 16 {
		table := make([]int32, 1<<selWidth)
		for x := range table {
			table[x] = int32(anyArm)
		}
		for x, a := range armOf {
			table[x] = int32(a)
		}
		pick = func(sel uint64) int { return int(table[sel]) }
	} else {
		pick = func(sel uint64) int {
			if a, ok := armOf[sel]; ok {
				return a
			}
			return anyArm
		}
	}
	return &builtin.Spec{
		Name:   "select",
		Doc:    "the table multiplexer of a select",
		Params: []builtin.Param{builtin.Req("S"), builtin.Req("W")},
		Pins:   pins,
		New: func(builtin.Params, builtin.Env) (builtin.Component, error) {
			return builtin.Func(func(in, out []uint64) { out[0] = in[1+pick(in[0])] }), nil
		},
	}
}

// lower adds a hidden instance of spec, whose first output is a new hidden
// signal named name, and returns that signal. Other outputs, such as Add's
// cout, are left unconnected. pins, when given, name the inputs in a
// diagram, in place of the chip's pins.
func (c *ctx) lower(name string, at source.Span, spec *builtin.Spec, params builtin.Params, in []operand, width int, pins ...string) operand {
	out := c.hiddenSignal(name, width, at)
	var outs []operand
	for _, p := range spec.Pins {
		if p.Dir == builtin.DirOut {
			outs = append(outs, operand{})
		}
	}
	outs[0] = out
	c.t.insts = append(c.t.insts, &inst{label: out.sig.name, at: at, spec: spec, params: params,
		inputs: in, outputs: outs, hidden: true, pins: pins})
	return out
}

// allowed checks a construct against --allow: it needs the chips it stands
// for (E060).
func (c *ctx) allowed(v rValue, chips ...string) bool {
	what := "'" + v.op.String() + "'"
	switch v.kind {
	case vNot:
		what = "'~'"
	case vSelect:
		what = "'select'"
	}
	return c.allowedAs(what, v.opAt, chips...)
}

// allowedAs checks a construct, as messages write it, against --allow.
func (c *ctx) allowedAs(what string, at source.Span, chips ...string) bool {
	if c.d.allow == nil {
		return true
	}
	var missing []string
	for _, ch := range chips {
		if !c.d.allow[ch] {
			missing = append(missing, article(ch))
		}
	}
	if len(missing) == 0 {
		return true
	}
	msg := fmt.Sprintf("%s is %s, which is not allowed in this exercise", what, missing[0])
	switch {
	case len(chips) > 1 && len(missing) == 1:
		msg = fmt.Sprintf("%s uses %s, which is not allowed in this exercise", what, missing[0])
	case len(missing) > 1:
		msg = fmt.Sprintf("%s uses %s, which are not allowed in this exercise", what, joinAnd(missing))
	}
	c.errorf("E060", at, "%s", msg).
		WithHelp("the built-in chips allowed here are: %s", c.d.allowList())
	return false
}

// article puts "a" or "an" before a chip name, by its sound: "an And", "a
// Mux", "an Lt".
func article(name string) string {
	if strings.ContainsRune("AEIOU", rune(name[0])) || name == "Lt" {
		return "an " + name
	}
	return "a " + name
}
