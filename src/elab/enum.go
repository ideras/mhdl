package elab

import (
	"fmt"

	"github.com/ideras/mhdl/ast"
	"github.com/ideras/mhdl/builtin"
	"github.com/ideras/mhdl/diag"
)

// Enum gives names to values of one width: "enum Light[2] { Green = 0, ...
// }". It adds nothing to the netlist: a member is a constant, and a signal
// declared with the enum is a bus whose values the tool shows by name.
type Enum struct {
	Name    string
	Width   int
	Members []Member // in the order they are written
	bad     bool     // its declaration had an error: say no more about it
}

// Member is a name and its value.
type Member struct {
	Name  string
	Value uint64
}

// Value returns the value of the member called name.
func (e *Enum) Value(name string) (uint64, bool) {
	for _, m := range e.Members {
		if m.Name == name {
			return m.Value, true
		}
	}
	return 0, false
}

// NameOf returns the name of v, or "" when v has none.
func (e *Enum) NameOf(v uint64) string {
	for _, m := range e.Members {
		if m.Value == v {
			return m.Name
		}
	}
	return ""
}

// Names returns the names of the members, in the order they are written.
func (e *Enum) Names() []string {
	var names []string
	for _, m := range e.Members {
		names = append(names, m.Name)
	}
	return names
}

// addEnum checks an enum and adds it to the design.
func (d *Design) addEnum(a *ast.Enum) {
	e := &Enum{Name: a.Name.Name}
	if !d.define("enum", a.Name) {
		return
	}
	d.enums[e.Name] = e
	if spec := d.builtins[e.Name]; spec != nil {
		d.errorf("E034", a.Name.At, "enum '%s' has the name of a built-in chip", e.Name).
			WithHelp("chips and enums share one set of names: rename the enum")
		e.bad = true
	}
	w, err := ast.Eval(a.Width, func(string) (uint64, bool) { return 0, false })
	switch {
	case err != nil:
		x := d.errorf(err.Code, err.Span, "%s", err.Msg)
		if err.Code == "E032" {
			x.WithHelp("the width of an enum is a number: an enum is outside the chips, so it sees no parameter or const")
		}
		e.bad = true
	case w < 1 || w > 64:
		d.errorf("E052", a.Width.Span(), "the width of enum '%s' is %d, but a signal has 1 to 64 bits", e.Name, w)
		e.bad = true
	}
	if e.bad {
		return
	}
	e.Width = int(w)
	names, values := map[string]bool{}, map[uint64]string{}
	for _, m := range a.Members {
		name := m.Name.Name
		var v uint64
		ok := true
		switch x := m.Value.(type) {
		case *ast.IntValue:
			v = x.Value
		case *ast.SizedLit:
			v = x.Value
			switch {
			case x.Width == 0: // reported by the lexer (E022)
				ok = false
			case x.Width != e.Width:
				d.errorf("E020", x.At, "'%s' has %s, but the values of %s have %d", x.Text, diag.Count(x.Width, "bit"), e.Name, e.Width).
					WithHelp("write it with %s, or as a number, %d", diag.Count(e.Width, "bit"), v)
				ok = false
			}
		}
		text := m.Value.Span().Text()
		switch {
		case !ok:
		case !builtin.Fits(v, e.Width):
			d.errorf("E022", m.Value.Span(), "'%s' does not fit in the %s of %s", text, diag.Count(e.Width, "bit"), e.Name).
				WithHelp("%s; %d needs %d bits", diag.Holds(e.Width), v, bitsFor(v))
			ok = false
		case names[name]:
			d.errorf("E055", m.Name.At, "'%s' is declared twice in %s", name, e.Name).
				WithHelp("each value has one name, and each name one value: rename one of them")
			ok = false
		case values[v] != "":
			d.errorf("E055", m.Value.Span(), "%s is both %s and %s", text, values[v], name).
				WithHelp("each value has one name; when several cases give one value, list them in the select that uses it, as in '0x20, 0x21: $%s.%s'", e.Name, values[v])
			ok = false
		}
		names[name] = true
		if !ok {
			e.bad = true // but keep the name, so that its uses report nothing more
		} else {
			values[v] = name
		}
		e.Members = append(e.Members, Member{name, v})
	}
}

// enumNames returns the names of the enums of the design, for suggestions.
func (d *Design) enumNames() []string {
	var names []string
	for n := range d.enums {
		names = append(names, n)
	}
	return names
}

// enumType returns the enum that the type of a declaration names, or nil
// after reporting that there is none.
func (c *ctx) enumType(typ, name *ast.Ident) *Enum {
	if e := c.d.enums[typ.Name]; e != nil {
		c.failed = c.failed || e.bad
		return e
	}
	d := c.errorf("E032", typ.At, "no enum named '%s'", typ.Name)
	if near := Suggest(typ.Name, c.d.enumNames()); near != "" {
		d.WithHelp("did you mean '%s'?", near)
	} else {
		d.WithHelp("two names in a row are a type and a signal, as in 'wire Light next;'; to declare two signals, separate them with a comma: '%s, %s'", typ.Name, name.Name)
	}
	return nil
}

// member evaluates $Light.Red, a constant with the width of its enum.
func (c *ctx) member(v *ast.CompValue, rv *rValue) {
	e := c.d.enums[v.Name.Name]
	if e == nil {
		d := c.errorf("E032", v.Name.At, "no enum named '%s'", v.Name.Name)
		if near := Suggest(v.Name.Name, c.d.enumNames()); near != "" {
			d.WithHelp("did you mean '%s'?", near)
		}
		return
	}
	val, ok := e.Value(v.Member.Name)
	switch {
	case e.bad:
		c.failed = true
	case !ok:
		c.errorf("E032", v.Member.At, "%s has no value named '%s'", e.Name, v.Member.Name).
			WithHelp("its values are %s", joinAnd(e.Names()))
	default:
		rv.kind, rv.value, rv.width, rv.enum = vComp, val, e.Width, e
	}
}

// enumOf returns the enum of a signal used whole, or nil.
func (c *ctx) enumOf(v rValue) *Enum {
	if v.kind != vRef || v.ref.index || v.ref.indexed() {
		return nil
	}
	if s := c.t.byName[v.ref.name]; s != nil {
		return s.enum
	}
	return nil
}

// valueText writes a value of e as a design does, $Light.Red, or as a
// number when e is nil or has no name for it.
func (e *Enum) valueText(v uint64) string {
	if e != nil {
		if name := e.NameOf(v); name != "" {
			return "$" + e.Name + "." + name
		}
	}
	return fmt.Sprint(v)
}
