package elab

import (
	"fmt"
	"slices"
	"strings"

	"github.com/ideras/mhdl/ast"
	"github.com/ideras/mhdl/builtin"
	"github.com/ideras/mhdl/diag"
	"github.com/ideras/mhdl/source"
)

// Structs: "struct IfId { pc4[32], inst[32] }" names a bundle of fields. A
// signal of a struct has no bits of its own: each field is a signal, called
// ifid.pc4, with its own drivers, readers and, in a register, its own Reg.
// So a field is read and driven as any signal is, and only what names a
// struct whole is handled here: it takes a value of its type field by field.
//
// A struct of up to 64 bits is also a bus, its first field in the high bits.
// Where a bus is expected, its fields are joined; where the struct is, a bus
// of its width is split.

// MaxStruct is the most bits a struct may have, counting those of the
// structs inside it.
const MaxStruct = 4096

// Struct is a struct of the design.
type Struct struct {
	Name   string
	Width  int // the bits of all the fields
	Fields []Field
	decl   *ast.Struct
	state  layState
	bad    bool // its declaration had an error: say no more about it
}

// Field is one field of a struct: bits, or a value of an enum or a struct.
type Field struct {
	Name   string
	Width  int
	Enum   *Enum
	Struct *Struct
}

type layState uint8

const (
	notLaid layState = iota
	laying
	laid
)

// Field returns the field called name.
func (st *Struct) Field(name string) (Field, bool) {
	for _, f := range st.Fields {
		if f.Name == name {
			return f, true
		}
	}
	return Field{}, false
}

// Names returns the names of the fields, in the order they are written.
func (st *Struct) Names() []string {
	var names []string
	for _, f := range st.Fields {
		names = append(names, f.Name)
	}
	return names
}

// widths returns the width of every field that holds bits, those of the
// structs inside included, from the high bits down.
func (st *Struct) widths() []int {
	var ws []int
	for _, f := range st.Fields {
		if f.Struct != nil {
			ws = append(ws, f.Struct.widths()...)
		} else {
			ws = append(ws, f.Width)
		}
	}
	return ws
}

// example writes a value of the struct for a message, with its first field.
func (st *Struct) example() string {
	if len(st.Fields) == 1 {
		return fmt.Sprintf("%s { %s: ... }", st.Name, st.Fields[0].Name)
	}
	return fmt.Sprintf("%s { %s: ..., _: '0 }", st.Name, st.Fields[0].Name)
}

// sigType is what a signal is declared with, so that one declared by being
// driven takes it from what drives it. A signal of plain bits has neither an
// enum nor a struct.
type sigType struct {
	enum  *Enum
	strct *Struct
}

// constText writes a constant value of the struct for a diagram, by the
// fields that are not 0: "aluSrc, regWrite, aluOp = 2".
func (st *Struct) constText(v uint64) string {
	var parts []string
	lo := st.Width
	for _, f := range st.Fields {
		lo -= f.Width
		x := v >> lo & builtin.Mask(f.Width)
		switch {
		case x == 0:
		case f.Struct != nil:
			parts = append(parts, f.Name+" = {"+f.Struct.constText(x)+"}")
		case f.Enum != nil && f.Enum.NameOf(x) != "":
			parts = append(parts, f.Name+" = "+f.Enum.NameOf(x))
		case f.Width == 1:
			parts = append(parts, f.Name)
		case x < 10:
			parts = append(parts, fmt.Sprintf("%s = %d", f.Name, x))
		default:
			parts = append(parts, fmt.Sprintf("%s = 0x%X", f.Name, x))
		}
	}
	if len(parts) == 0 {
		return "0"
	}
	return strings.Join(parts, ", ")
}

// --- the declarations ---

// addStruct adds a struct to the design. Its fields are read later, by
// layOut, since their types may be declared after it.
func (d *Design) addStruct(a *ast.Struct) {
	if !d.define("struct", a.Name) {
		return
	}
	st := &Struct{Name: a.Name.Name, decl: a}
	d.structs[st.Name] = st
	d.structOrder = append(d.structOrder, st)
	if d.builtins[st.Name] != nil {
		d.errorf("E034", a.Name.At, "struct '%s' has the name of a built-in chip", st.Name).
			WithHelp("chips, enums and structs share one set of names: rename the struct")
		st.bad = true
	}
}

// layOut checks the fields of a struct, and those of the structs inside it,
// and adds up its width.
func (d *Design) layOut(st *Struct) {
	if st.state != notLaid {
		return
	}
	st.state = laying
	defer func() { st.state = laid }()
	seen := map[string]bool{}
	for _, a := range st.decl.Fields {
		f := Field{Name: a.Name.Name, Width: 1}
		switch {
		case seen[f.Name]:
			d.errorf("E055", a.Name.At, "'%s' is declared twice in %s", f.Name, st.Name).
				WithHelp("each field needs a name of its own: rename one of them")
			st.bad = true
			continue
		case a.Type != nil:
			f = d.typedField(st, a)
		case a.Width != nil:
			w, err := ast.Eval(a.Width, func(string) (uint64, bool) { return 0, false })
			switch {
			case err != nil:
				x := d.errorf(err.Code, err.Span, "%s", err.Msg)
				if err.Code == "E032" {
					x.WithHelp("the width of a field is a number: a struct is outside the chips, so it sees no parameter or const")
				}
				st.bad = true
			case w < 1 || w > 64:
				d.errorf("E052", a.Width.Span(), "the width of '%s' is %d, but a field has 1 to 64 bits", f.Name, w)
				st.bad = true
			default:
				f.Width = int(w)
			}
		}
		seen[f.Name] = true
		st.Fields = append(st.Fields, f)
		st.Width += f.Width
	}
	if !st.bad && st.Width > MaxStruct {
		d.errorf("E052", st.decl.Name.At, "struct '%s' has %s bits, but a struct has at most %s", st.Name, thousands(st.Width), thousands(MaxStruct))
		st.bad = true
	}
}

// typedField reads a field declared with a type, "Control ctl".
func (d *Design) typedField(st *Struct, a *ast.Field) Field {
	f := Field{Name: a.Name.Name, Width: 1}
	name := a.Type.Name
	if e := d.enums[name]; e != nil {
		f.Enum, f.Width = e, max(e.Width, 1)
		st.bad = st.bad || e.bad
		return f
	}
	inner := d.structs[name]
	if inner == nil {
		d.noType(d.errorf, a.Type, fmt.Sprintf("two names in a row are a type and a field, as in 'Control ctl'; to declare two fields, separate them with a comma: '%s, %s'", name, f.Name))
		st.bad = true
		return f
	}
	if inner.state == laying {
		d.errorf("E051", a.Type.At, "struct '%s' holds itself, in its field '%s'", name, f.Name).
			WithHelp("a struct is a fixed number of bits, so it cannot hold a value of its own type")
		st.bad = true
		return f
	}
	d.layOut(inner)
	st.bad = st.bad || inner.bad
	f.Struct, f.Width = inner, inner.Width
	return f
}

// noType reports a type that is neither an enum nor a struct. help says what
// two names in a row mean there, when no type is close to it.
func (d *Design) noType(errorf reportFunc, typ *ast.Ident, help string) {
	x := errorf("E032", typ.At, "no enum or struct named '%s'", typ.Name)
	if near := Suggest(typ.Name, append(d.enumNames(), d.structNames()...)); near != "" {
		help = "did you mean '" + near + "'?"
	}
	x.WithHelp("%s", help)
}

func (d *Design) structNames() []string {
	var names []string
	for _, st := range d.structOrder {
		names = append(names, st.Name)
	}
	return names
}

// --- the signals ---

// setType gives a signal the enum or the struct it is declared with, and, for
// a struct, a signal for each of its fields.
func (c *ctx) setType(s *signal, t sigType) {
	s.enum = t.enum
	if t.strct == nil {
		return
	}
	s.strct, s.width = t.strct, t.strct.Width
	for _, f := range t.strct.Fields {
		fs := &signal{name: s.name + "." + f.Name, width: f.Width, kind: s.kind, decl: s.decl, bad: s.bad, fieldOf: s}
		s.fields = append(s.fields, fs)
		c.t.signals = append(c.t.signals, fs)
		c.t.byName[fs.name] = fs
		c.setType(fs, sigType{f.Enum, f.Struct})
	}
}

// leaves returns the signals that hold the bits of s: its fields, those of
// the structs inside included, or s itself.
func (s *signal) leaves() []*signal {
	if s.strct == nil {
		return []*signal{s}
	}
	var out []*signal
	for _, f := range s.fields {
		out = append(out, f.leaves()...)
	}
	return out
}

// use marks a signal, and all of its fields, as read.
func (s *signal) use() {
	s.used = true
	for _, f := range s.fields {
		f.use()
	}
}

// root returns the signal that a field belongs to, or s itself.
func (s *signal) root() *signal {
	for s.fieldOf != nil {
		s = s.fieldOf
	}
	return s
}

// declAs writes a declaration like that of s, with another name and without
// its keyword: "x[8]", "Control ctl".
func (s *signal) declAs(name string) string {
	switch {
	case s.strct != nil:
		return s.strct.Name + " " + name
	case s.enum != nil:
		return s.enum.Name + " " + name
	}
	return fmt.Sprintf("%s[%d]", name, s.width)
}

// typeOf returns the enum or the struct of a value: that of a signal used
// whole, of $Light.Red, of Control { ... }, or of a select whose arms agree.
func (c *ctx) typeOf(v rValue) sigType {
	switch v.kind {
	case vRef:
		if v.ref.index || v.ref.indexed() {
			return sigType{}
		}
		if s := c.t.byName[v.ref.name]; s != nil {
			return sigType{s.enum, s.strct}
		}
	case vComp:
		return sigType{enum: v.enum}
	case vStruct:
		return sigType{strct: v.strct}
	case vSelect:
		var t sigType
		found := false
		for _, a := range v.sel.arms {
			switch at := c.typeOf(a.value); {
			case c.widthOf(a.value) == 0: // '0 takes any type
			case !found:
				t, found = at, true
			case at != t:
				return sigType{}
			}
		}
		return t
	}
	return sigType{}
}

// noField reports a reference to a field that does not exist: of a struct
// that has no such field (E025), of a signal that has none, or of a name
// that is no signal (E032).
func (c *ctx) noField(r rRef) {
	s := c.t.byName[r.fields[0].name]
	if s == nil {
		first := r.fields[0]
		if c.poisoned[first.name] {
			c.failed = true
			return
		}
		c.poisoned[first.name] = true
		d := c.errorf("E032", first.at, "unknown name '%s'", first.name)
		_, instance := c.labels[first.name]
		switch near := Suggest(first.name, c.signalNames()); {
		case instance:
			d.WithHelp("'%s' is an instance: connect its output pin to a signal, as in '%s -> x', and use the signal", first.name, r.fields[1].name)
		case first.name == "top":
			d.WithHelp("dotted paths, such as top.alu.y, are for the command line and the target of 'init' and 'names'")
		case near != "":
			d.WithHelp("did you mean '%s'?", near)
		default:
			d.WithHelp("declare it with its struct first, as in 'wire TYPE %s;'", first.name)
		}
		return
	}
	for _, f := range r.fields[1:] {
		s.root().used = true // no W001 for the same mistake
		next := c.t.byName[s.name+"."+f.name]
		if next != nil {
			s = next
			continue
		}
		switch {
		case s.bad:
			c.failed = true
		case s.count > 0:
			c.errorf("E025", f.at, "'%s' is an array, so it has no field '%s'", s.name, f.name)
		case s.strct == nil:
			c.errorf("E025", f.at, "'%s' is a signal of %s, so it has no field '%s'", s.name, diag.Count(s.width, "bit"), f.name).
				WithHelp("a signal declared with a struct has fields, as in 'wire Control ctl;' and ctl.regDst")
		default:
			d := c.errorf("E025", f.at, "'%s' has no field '%s'", s.strct.Name, f.name)
			if near := Suggest(f.name, s.strct.Names()); near != "" {
				d.WithHelp("did you mean '%s'?", near)
			} else {
				d.WithHelp("its fields are %s", joinAnd(s.strct.Names()))
			}
		}
		return
	}
}

// badField reports a target that is a field that does not exist, and says no
// more about the drivers of its signal.
func (c *ctx) badField(r rRef) {
	c.noField(r)
	if s := c.t.byName[r.fields[0].name]; s != nil {
		quiet(s)
	}
}

// unknownField reports whether a value reads a field that does not exist,
// which reading it reports.
func (c *ctx) unknownField(v rValue) bool {
	if v.kind == vRef && v.ref.fields != nil && c.t.byName[v.ref.name] == nil {
		return true
	}
	return slices.ContainsFunc(v.parts, c.unknownField)
}

// noBits reports an index on a whole struct: its bits have names (E025).
func (c *ctx) noBits(s *signal, r rRef) {
	for _, p := range r.picks() {
		c.markUsed(p)
	}
	s.use()
	c.errorf("E025", r.span, "'%s' is %s, so its bits have names, not numbers", s.name, article(s.strct.Name)).
		WithHelp("use a field, such as %s", s.fields[0].name)
}

// --- a struct where a bus is expected ---

// bus reads all of a struct as one bus, its first field in the high bits.
func (c *ctx) bus(s *signal, at source.Span) (operand, bool) {
	s.use()
	if s.width > 64 {
		c.errorf("E052", at, "'%s' has %d bits, but a bus has at most 64", s.name, s.width).
			WithHelp("use its fields, such as %s, or connect it whole to another %s", s.fields[0].name, s.strct.Name)
		return operand{}, false
	}
	if s.joined.sig == nil {
		s.joined = c.join("{"+s.name+"}", s.operands(), at)
	}
	return s.joined, true
}

func (s *signal) operands() []operand {
	var ops []operand
	for _, l := range s.leaves() {
		ops = append(ops, operand{sig: l, width: l.width})
	}
	return ops
}

// join makes one bus of ops, from the high bits down, of at most 64 bits: a
// constant when all of them are, or a hidden signal called name.
func (c *ctx) join(name string, ops []operand, at source.Span) operand {
	total, constant := 0, true
	var val uint64
	for _, op := range ops {
		total += op.width
		constant = constant && op.sig == nil
		val = val<<op.width | op.value
	}
	switch {
	case constant:
		return operand{width: total, value: val}
	case len(ops) == 1:
		return ops[0]
	}
	bus := c.hiddenSignal(name, total, at).sig
	lo := total
	for _, op := range ops {
		lo -= op.width
		c.t.copies = append(c.t.copies, &copyOp{src: op, dst: operand{sig: bus, lo: lo, width: op.width}, span: at, name: name})
	}
	return operand{sig: bus, width: total}
}

// cut splits a bus into parts of the widths ws, from the high bits down.
func (o operand) cut(ws []int) []operand {
	var out []operand
	lo := o.width
	for _, w := range ws {
		lo -= w
		p := operand{sig: o.sig, lo: o.lo + lo, width: w}
		if o.sig == nil {
			p = operand{width: w, value: o.value >> lo & builtin.Mask(w)}
		}
		out = append(out, p)
	}
	return out
}

// --- a value where a struct is expected ---

// structInput resolves a value that feeds a struct of type t, which where
// names in messages, into the values of its fields (as Struct.widths orders
// them): a signal of the type, a literal, a select of them, '0 or '1, or a
// bus of its width.
func (c *ctx) structInput(v rValue, t *Struct, where string) ([]operand, bool) {
	if v.kind != vBad && c.otherStruct(v, t, where) {
		c.markUsed(v)
		return nil, false
	}
	ws := t.widths()
	switch {
	case v.kind == vFill:
		var out []operand
		for _, w := range ws {
			o := operand{width: w, text: v.text}
			if v.value == 1 {
				o.value = builtin.Mask(w)
			}
			out = append(out, o)
		}
		return out, true
	case v.kind == vStruct:
		return c.literal(v)
	case v.kind == vRef && c.typeOf(v).strct == t:
		s := c.t.byName[v.ref.name]
		s.use()
		return s.operands(), true
	case t.Width <= 64:
		op, ok := c.input(v, t.Width, where)
		if !ok {
			return nil, false
		}
		return op.cut(ws), true
	case v.kind == vSelect:
		return c.wideSelect(v, t)
	case v.kind == vBad:
		c.markUsed(v)
		return nil, false
	case v.kind == vRef && c.t.byName[v.ref.name] == nil:
		c.read(v.ref) // reports the unknown name
		return nil, false
	case v.kind == vBare:
		c.bares[v.span] = bareInt{v: v, reported: true}
	}
	c.markUsed(v)
	c.errorf("E020", v.span, "'%s' cannot give %s its %d bits", v.text, where, t.Width).
		WithHelp("a struct of more than 64 bits is no bus: give it another %s, or its fields, as in '%s'", t.Name, t.example())
	return nil, false
}

// otherStruct reports a value of a struct that is not t (E027), in any arm of
// a select, and says whether there was one.
func (c *ctx) otherStruct(v rValue, t *Struct, where string) bool {
	if v.kind == vSelect {
		found := false
		for _, a := range v.sel.arms {
			found = c.otherStruct(a.value, t, where) || found
		}
		return found
	}
	st := c.typeOf(v).strct
	if st == nil || st == t {
		return false
	}
	c.errorf("E027", v.span, "'%s' is %s, but %s takes %s", v.short(), article(st.Name), where, article(t.Name)).
		WithHelp("two structs are two types, even with the same fields: build the value it takes, as in '%s'", t.example())
	return true
}

// short is the text of a value for a message: a struct literal can be long.
func (v rValue) short() string {
	if v.kind == vStruct {
		return v.strct.Name + " { … }"
	}
	return v.text
}

// structValue evaluates "Control { regDst: '1, _: '0 }": rv.parts become the
// values of the fields, in the order of the struct, with '_' written out.
func (c *ctx) structValue(v *ast.StructLit, sc *scope, rv *rValue) {
	st := c.d.structs[v.Type.Name]
	given := map[string]rValue{}
	var rest *rValue
	var restAt source.Span
	bad := false
	for _, f := range v.Fields {
		val := c.value(f.Value, sc)
		bad = bad || val.kind == vBad
		rv.parts = append(rv.parts, val)
		switch {
		case st == nil || st.bad:
		case f.Name == nil && rest != nil:
			c.errorf("E026", f.At, "'_' is given twice").WithHelp("keep one '_'")
			bad = true
		case f.Name == nil:
			rest, restAt = &val, f.At
		default:
			name := f.Name.Name
			_, twice := given[name]
			_, known := st.Field(name)
			switch {
			case !known:
				d := c.errorf("E025", f.At, "'%s' has no field '%s'", st.Name, name)
				if near := Suggest(name, st.Names()); near != "" {
					d.WithHelp("did you mean '%s'?", near)
				} else {
					d.WithHelp("its fields are %s", joinAnd(st.Names()))
				}
				bad = true
			case twice:
				c.errorf("E026", f.At, "'%s' is given twice in '%s { … }'", name, st.Name).WithHelp("give each field one value")
				bad = true
			}
			given[name] = val
		}
	}
	switch {
	case st == nil:
		d := c.errorf("E032", v.Type.At, "no struct named '%s'", v.Type.Name)
		if near := Suggest(v.Type.Name, c.d.structNames()); near != "" {
			d.WithHelp("did you mean '%s'?", near)
		}
		return
	case st.bad:
		c.failed = true
		return
	case bad: // a misspelled field would also be a missing one
		return
	}
	var missing []string
	var fields []rValue
	for _, f := range st.Fields {
		val, ok := given[f.Name]
		if !ok && rest == nil {
			missing = append(missing, f.Name)
			continue
		}
		if !ok {
			val = *rest
			val.rest = true
		}
		fields = append(fields, val)
	}
	if len(missing) > 0 {
		c.errorf("E026", v.Type.At, "'%s { … }' does not give %s", st.Name, joinAnd(missing)).
			WithHelp("give every field a value, or add '_: '0' for the ones left out")
		return
	}
	if rest != nil && len(given) == len(st.Fields) {
		c.d.warnf("W004", restAt, "every field of '%s { … }' is given, so '_' gives nothing", st.Name).
			WithHelp("remove it")
	}
	rv.kind, rv.strct, rv.parts = vStruct, st, fields
}

// literal resolves the fields of a struct literal.
func (c *ctx) literal(v rValue) ([]operand, bool) {
	var out []operand
	good, restBad := true, false
	for i, f := range v.strct.Fields {
		p := v.parts[i]
		if p.rest && restBad {
			continue // one mistake in '_', one message
		}
		where := fmt.Sprintf("field '%s' of %s", f.Name, v.strct.Name)
		ok := false
		if f.Struct != nil {
			var ops []operand
			ops, ok = c.structInput(p, f.Struct, where)
			out = append(out, ops...)
		} else {
			var op operand
			op, ok = c.input(p, f.Width, where)
			out = append(out, op)
		}
		restBad = restBad || p.rest && !ok
		good = good && ok
	}
	return out, good
}

// literalBus is a struct literal where a bus is expected.
func (c *ctx) literalBus(v rValue) (operand, bool) {
	if v.strct.Width > 64 {
		c.markUsed(v)
		c.errorf("E052", v.span, "'%s' has %d bits, but a bus has at most 64", v.short(), v.strct.Width)
		return operand{}, false
	}
	ops, ok := c.literal(v)
	if !ok {
		return operand{}, false
	}
	return c.join(v.short(), ops, v.span), true
}

// wideSelect builds a select between structs of more than 64 bits: the arms
// and the selector once, and then a table for each field.
func (c *ctx) wideSelect(v rValue, t *Struct) ([]operand, bool) {
	var arms [][]operand
	good := true
	for _, a := range v.sel.arms {
		ops, ok := c.structInput(a.value, t, "an arm of '"+v.text+"'")
		arms = append(arms, ops)
		good = good && ok
	}
	sel, ok := c.selectorOperand(v.parts[0])
	if !good || !ok {
		return nil, false
	}
	built := func(op operand, like rValue) rValue {
		return rValue{kind: vBuilt, built: op, text: like.text, span: like.span, enum: c.enumOf(like)}
	}
	var out []operand
	for i, w := range t.widths() {
		fv := v
		fv.sel, fv.parts = &rSelect{}, []rValue{built(sel, v.parts[0])}
		for k, a := range v.sel.arms {
			val := built(arms[k][i], a.value)
			if val.built.sig == nil {
				val.text = constText(val.built)
			}
			fv.sel.arms = append(fv.sel.arms, rArm{labels: a.labels, value: val})
			fv.parts = append(fv.parts, val)
		}
		op, ok := c.expr(fv, w)
		if !ok {
			return nil, false // the labels are the same for every field
		}
		out = append(out, op)
	}
	return out, true
}

// --- a struct that is driven ---

// structTarget resolves a target when it, or what drives it, is a struct. t
// is the struct that drives it, or nil for a bus w bits wide (w < 0: the
// caller checks the value). It returns the operands that take the fields.
func (c *ctx) structTarget(r rRef, t *Struct, w int, where, desc string, at source.Span) ([]operand, bool) {
	s := c.t.byName[r.name]
	if r.bad || s == nil || s.strct == nil || r.index || r.indexed() {
		op, ok := c.target(r, w, where, desc, at)
		if !ok {
			return nil, false
		}
		return op.cut(t.widths()), true
	}
	if t != nil && t != s.strct {
		c.errorf("E027", r.span, "'%s' is %s, but %s gives %s", s.name, article(s.strct.Name), where, article(t.Name)).
			WithHelp("two structs are two types, even with the same fields: declare '%s %s'", t.Name, s.name)
		quiet(s)
		return nil, false
	}
	if s.kind == sigIn || s.kind == sigReg {
		_, ok := c.targetSignal(s, r, w, where, desc, at) // reports it
		quiet(s)
		return nil, ok
	}
	if w >= 0 && w != s.width && !s.bad {
		c.errorf("E020", r.span, "width mismatch on %s: expected %s, got %d (signal '%s')", where, diag.Count(w, "bit"), s.width, r.text).
			WithHelp("'%s' is %s, of %d bits", s.name, article(s.strct.Name), s.width)
		quiet(s)
		return nil, false
	}
	for _, l := range s.leaves() {
		l.drivers = append(l.drivers, driver{width: l.width, desc: desc, span: at})
	}
	return s.operands(), true
}

// --- the checks of a whole struct ---

// checkStructs checks what concerns a whole struct, reported once and not
// for each field: one that nothing reads (W001) or drives (E031). A field
// alone that nothing reads is not reported, since a design may carry fields
// it has no use for. It adds the fields it speaks for to quiet.
func (c *ctx) checkStructs(quiet map[*signal]bool) {
	for _, s := range c.t.signals {
		if s.strct == nil || s.fieldOf != nil {
			continue
		}
		driven, used, bad := false, s.used, s.bad
		for _, l := range s.leaves() {
			driven = driven || len(l.drivers) > 0
			used = used || l.used
			bad = bad || l.bad
		}
		if bad || s.kind == sigIn {
			continue
		}
		switch {
		case s.kind == sigReg:
			if !used && s.leafWritten() != nil {
				c.d.warnf("W001", s.decl, "register '%s' is never read", s.name).
					WithHelp("remove it if the chip does not need it, with its statements in the clock block")
			}
		case !driven && (used || s.kind == sigOut):
			for _, l := range s.leaves() {
				quiet[l] = true
			}
			c.errorf("E031", s.decl, "'%s' is never driven", s.name).
				WithHelp("give it a value, as in '%s <- %s;', or drive each field, as in '%s <- ...;'", s.name, s.strct.example(), s.leaves()[0].name)
		case !used && s.kind != sigOut:
			for _, l := range s.leaves() {
				quiet[l] = quiet[l] || !driven
			}
			c.unusedWire(s)
		}
	}
}

// leafWritten returns the statement that writes the first field of a register
// that has one, or nil.
func (s *signal) leafWritten() *ast.AssignStmt {
	for _, l := range s.leaves() {
		if l.written != nil {
			return l.written
		}
	}
	return nil
}

// fieldPath is a name of a reference and where it is written.
type fieldPath struct {
	name string
	at   source.Span
}

// fieldPaths returns the names of a reference to a field, the signal first,
// or nil for one with no '.'.
func fieldPaths(r *ast.Ref) []fieldPath {
	if len(r.Fields) == 0 {
		return nil
	}
	out := []fieldPath{{r.Name.Name, r.Name.At}}
	for _, f := range r.Fields {
		out = append(out, fieldPath{f.Name, f.At})
	}
	return out
}

// Struct returns the paths of the fields of the struct signal at path, those
// of the structs inside included: "top.ctl.regDst". It returns nil when path
// names no struct.
func (n *Netlist) Struct(path string) []string { return n.structs[FullPath(path)] }

// NoField says why a path into a struct names nothing: the struct has no
// such field. ok is false when the path goes into no struct.
func (n *Netlist) NoField(path string) (msg string, ok bool) {
	full := FullPath(path)
	dot := strings.LastIndexByte(full, '.')
	if dot < 0 {
		return "", false
	}
	fields := n.structs[full[:dot]]
	if fields == nil {
		return "", false
	}
	var names []string
	seen := map[string]bool{}
	for _, f := range fields {
		name, _, _ := strings.Cut(f[dot+1:], ".")
		if !seen[name] {
			seen[name] = true
			names = append(names, name)
		}
	}
	msg = fmt.Sprintf("'%s' has no field '%s'", full[:dot], full[dot+1:])
	if near := Suggest(full[dot+1:], names); near != "" {
		return msg + "; did you mean '" + near + "'?", true
	}
	return msg + ": its fields are " + joinAnd(names), true
}
