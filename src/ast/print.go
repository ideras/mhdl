package ast

import (
	"io"
	"strings"
)

// Fprint writes f in canonical form: one statement per line, four spaces of
// indentation per level, and a blank line between declarations: the enums,
// the structs, then the chips. Comments and blank lines are not kept. Parsing the output gives back the same tree.
func Fprint(w io.Writer, f *File) error {
	var p printer
	for i, e := range f.Enums {
		if i > 0 {
			p.b.WriteByte('\n')
		}
		p.enum(e)
	}
	for i, s := range f.Structs {
		if i > 0 || len(f.Enums) > 0 {
			p.b.WriteByte('\n')
		}
		p.strct(s)
	}
	for i, c := range f.Chips {
		if i > 0 || len(f.Enums)+len(f.Structs) > 0 {
			p.b.WriteByte('\n')
		}
		p.chip(c)
	}
	_, err := io.WriteString(w, p.b.String())
	return err
}

// String returns f in canonical form.
func (f *File) String() string {
	var b strings.Builder
	Fprint(&b, f)
	return b.String()
}

// ExprString returns e as source text.
func ExprString(e Expr) string { return expr(e, ctx{}) }

// ValueString returns v as source text.
func ValueString(v Value) string { return value(v) }

type printer struct {
	b      strings.Builder
	indent int
}

func (p *printer) line(parts ...string) {
	p.b.WriteString(strings.Repeat("    ", p.indent))
	for _, s := range parts {
		p.b.WriteString(s)
	}
	p.b.WriteByte('\n')
}

func (p *printer) enum(e *Enum) {
	p.line("enum ", e.Name.Name, "[", expr(e.Width, ctx{compact: true}), "] {")
	p.indent++
	for i, m := range e.Members {
		comma := ","
		if i == len(e.Members)-1 {
			comma = ""
		}
		p.line(m.Name.Name, " = ", value(m.Value), comma)
	}
	p.indent--
	p.line("}")
}

func (p *printer) strct(s *Struct) {
	p.line("struct ", s.Name.Name, " {")
	p.indent++
	for i, f := range s.Fields {
		text := f.Name.Name
		if f.Type != nil {
			text = f.Type.Name + " " + text
		}
		if f.Width != nil {
			text += "[" + expr(f.Width, ctx{compact: true}) + "]"
		}
		if i < len(s.Fields)-1 {
			text += ","
		}
		p.line(text)
	}
	p.indent--
	p.line("}")
}

func (p *printer) chip(c *Chip) {
	head := "chip " + c.Name.Name
	if len(c.Params) > 0 {
		var ps []string
		for _, prm := range c.Params {
			s := prm.Name.Name
			if prm.Default != nil {
				s += " = " + expr(prm.Default, ctx{generic: true})
			}
			ps = append(ps, s)
		}
		head += "<" + strings.Join(ps, ", ") + ">"
	}
	p.line(head, " {")
	p.indent++
	// The names line up after the longest keyword: "in clock " when the
	// chip has a clock.
	in, out, reg := "in  ", "out ", "reg "
	for _, port := range c.Ports {
		if port.Clock {
			in, out, reg = "in       ", "out      ", "reg      "
		}
	}
	for _, port := range c.Ports {
		switch {
		case port.Clock:
			p.line("in clock ", decls(port.Decls), ";")
		case port.Dir == Output:
			p.line(out, decls(port.Decls), ";")
		default:
			p.line(in, decls(port.Decls), ";")
		}
	}
	for _, r := range c.Regs {
		if len(r.Args) > 0 {
			p.line("reg", genericArgs(r.Args), " ", decls(r.Decls), ";")
			continue
		}
		p.line(reg, decls(r.Decls), ";")
	}
	p.line("impl {")
	p.block(c.Body)
	p.line("}")
	p.indent--
	p.line("}")
}

func (p *printer) block(stmts []Stmt) {
	p.indent++
	for _, s := range stmts {
		p.stmt(s)
	}
	p.indent--
}

func (p *printer) stmt(s Stmt) {
	switch s := s.(type) {
	case *WireStmt:
		p.line("wire ", decls(s.Decls), ";")
	case *ConstStmt:
		p.line("const ", s.Name.Name, " = ", expr(s.Value, ctx{}), ";")
	case *AssignStmt:
		if s.Reversed {
			p.line(value(s.Source), " -> ", ref(s.Target), ";")
		} else {
			p.line(ref(s.Target), " <- ", value(s.Source), ";")
		}
	case *InstanceStmt:
		head := s.Chip.Name + genericArgs(s.Args)
		if s.Label != nil {
			head += " " + s.Label.Name.Name
			if s.Label.Index != nil {
				head += "[" + expr(s.Label.Index, ctx{compact: true}) + "]"
			}
		}
		p.line(head, "(", conns(s.Conns), ");")
	case *ForStmt:
		p.line("for ", s.Var.Name, " = ", expr(s.From, ctx{}), " .. ", expr(s.To, ctx{}), " {")
		p.block(s.Body)
		p.line("}")
	case *IfStmt:
		p.line("if (", expr(s.Cond, ctx{}), ") {")
		p.block(s.Then)
		for s.Else != nil {
			if s.ElseIf {
				next := s.Else[0].(*IfStmt)
				p.line("} else if (", expr(next.Cond, ctx{}), ") {")
				p.block(next.Then)
				s = next
				continue
			}
			p.line("} else {")
			p.block(s.Else)
			break
		}
		p.line("}")
	case *ClockBlock:
		p.line("on rising ", s.Clock.Name, " {")
		p.indent++
		for _, a := range s.Body {
			p.stmt(a)
		}
		p.indent--
		p.line("}")
	case *MemStmt:
		head := s.Keyword() + " " + target(s.Target) + " {"
		var es []string
		for _, e := range s.Entries {
			t := value(e.Value)
			if e.Pos != nil {
				t = value(e.Pos) + ": " + t
			}
			es = append(es, t)
		}
		// A short list goes on one line; a longer one, eight entries a line.
		if len(es) <= 4 {
			p.line(head, " ", strings.Join(es, ", "), " }")
			break
		}
		p.line(head)
		p.indent++
		for i := 0; i < len(es); i += 8 {
			line := strings.Join(es[i:min(i+8, len(es))], ", ")
			if i+8 < len(es) {
				line += ","
			}
			p.line(line)
		}
		p.indent--
		p.line("}")
	case *ProbeStmt:
		var rs []string
		for _, r := range s.Refs {
			rs = append(rs, ref(r))
		}
		p.line("probe ", strings.Join(rs, ", "), ";")
	}
}

// target writes the target of init or names: cpu.rf, fa[2].
func target(ls []*Label) string {
	var parts []string
	for _, l := range ls {
		s := l.Name.Name
		if l.Index != nil {
			s += "[" + expr(l.Index, ctx{compact: true}) + "]"
		}
		parts = append(parts, s)
	}
	return strings.Join(parts, ".")
}

// genericArgs writes "<32, N = 4>", or nothing for no arguments.
func genericArgs(args []*GenericArg) string {
	if len(args) == 0 {
		return ""
	}
	var as []string
	for _, a := range args {
		v := expr(a.Value, ctx{generic: true})
		if a.Name != nil {
			v = a.Name.Name + " = " + v
		}
		as = append(as, v)
	}
	return "<" + strings.Join(as, ", ") + ">"
}

func decls(ds []*Decl) string {
	var parts []string
	for _, d := range ds {
		s := d.Name.Name
		if d.Count != nil {
			s += "[" + expr(d.Count, ctx{compact: true}) + "]"
		}
		if d.Width != nil {
			s += "[" + expr(d.Width, ctx{compact: true}) + "]"
		}
		if d.Init != nil {
			s += " <- " + value(d.Init)
		}
		parts = append(parts, s)
	}
	list := strings.Join(parts, ", ")
	if len(ds) > 0 && ds[0].Type != nil {
		return ds[0].Type.Name + " " + list
	}
	return list
}

func conns(cs []*Conn) string {
	var parts []string
	for _, c := range cs {
		arrow := " <- "
		if c.Out {
			arrow = " -> "
		}
		parts = append(parts, c.Pin.Name+arrow+value(c.Signal))
	}
	return strings.Join(parts, ", ")
}

func ref(r *Ref) string {
	s := r.Path()
	if r.Elem != nil {
		if r.Elem.Value != nil {
			s += "[" + value(r.Elem.Value) + "]"
		} else {
			s += "[" + expr(r.Elem.Expr, ctx{compact: true}) + "]"
		}
	}
	switch {
	case r.Pick != nil:
		s += "[" + value(r.Pick) + "]"
	case r.Hi != nil:
		s += "[" + expr(r.Hi, ctx{compact: true})
		if r.Lo != nil {
			s += ".." + expr(r.Lo, ctx{compact: true})
		}
		s += "]"
	}
	return s
}

func value(v Value) string {
	switch v := v.(type) {
	case *Ref:
		return ref(v)
	case *SizedLit:
		return v.Text
	case *FillLit:
		if v.Ones {
			return "'1"
		}
		return "'0"
	case *BoolLit:
		if v.Value {
			return "true"
		}
		return "false"
	case *CompValue:
		switch {
		case v.Width != nil:
			return "${" + v.Name.Name + ":" + expr(v.Width, ctx{compact: true}) + "}"
		case v.Braced:
			return "${" + v.Name.Name + "}"
		case v.Member != nil:
			return "$" + v.Name.Name + "." + v.Member.Name
		}
		return "$" + v.Name.Name
	case *StructLit:
		var fs []string
		for _, f := range v.Fields {
			name := "_"
			if f.Name != nil {
				name = f.Name.Name
			}
			fs = append(fs, name+": "+value(f.Value))
		}
		return v.Type.Name + " { " + strings.Join(fs, ", ") + " }"
	case *IntValue:
		return v.Text
	case *Discard:
		return "_"
	case *Concat:
		return "{" + values(v.Parts) + "}"
	case *Repeat:
		return "{" + value(v.Count) + "{" + values(v.Parts) + "}}"
	case *UnsizedLit:
		return v.Text
	case *StringLit:
		return `"` + v.Value + `"`
	case *Not:
		return "~" + value(v.X)
	case *Operation:
		return value(v.X) + " " + v.Op.String() + " " + value(v.Y)
	case *ParenValue:
		return "(" + value(v.X) + ")"
	case *Select:
		var arms []string
		for _, a := range v.Arms {
			arms = append(arms, values(a.Labels)+": "+value(a.Value))
		}
		return "select " + value(v.Selector) + " { " + strings.Join(arms, ", ") + " }"
	}
	return "?"
}

func values(vs []Value) string {
	var parts []string
	for _, v := range vs {
		parts = append(parts, value(v))
	}
	return strings.Join(parts, ", ")
}

// ctx says where an expression is printed. Inside brackets it is compact
// (N-1, not N - 1). Inside generic angle brackets a '>' would end the list,
// so comparisons with '>' and '>=' get parentheses.
type ctx struct {
	compact bool
	generic bool
}

func expr(e Expr, c ctx) string {
	switch e := e.(type) {
	case *IntLit:
		return e.Text
	case *Ident:
		return e.Name
	case *Paren:
		return "(" + expr(e.X, ctx{compact: c.compact}) + ")"
	case *Call:
		var args []string
		for _, a := range e.Args {
			args = append(args, expr(a, ctx{compact: c.compact}))
		}
		return e.Func.Name + "(" + strings.Join(args, ", ") + ")"
	case *Binary:
		if c.generic && (e.Op == Gt || e.Op == Ge) {
			return "(" + expr(e, ctx{compact: c.compact}) + ")"
		}
		sep := " "
		if c.compact {
			sep = ""
		}
		return operand(e.X, e.Op, false, c) + sep + e.Op.String() + sep + operand(e.Y, e.Op, true, c)
	}
	return "?"
}

// operand prints one side of a binary operation, adding parentheses when the
// tree needs them: a looser operator inside a tighter one, or an operator of
// the same precedence on the right (a - (b - c)).
func operand(x Expr, parent BinOp, right bool, c ctx) string {
	if b, ok := x.(*Binary); ok {
		pb, pp := b.Op.Precedence(), parent.Precedence()
		if pb < pp || (right && pb == pp) {
			return "(" + expr(x, ctx{compact: c.compact}) + ")"
		}
	}
	return expr(x, c)
}
