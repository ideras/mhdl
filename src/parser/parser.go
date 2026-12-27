// Package parser builds the syntax tree of Mini-HDL source files.
//
// The parser is hand-written recursive descent. It stops at the first syntax
// error (E001) in a file, as the language spec asks, since later messages
// would only be noise. It also reports a literal that does not fit (E022,
// found by the lexer), which does not stop it. A bare integer used as a
// signal is kept in the tree as an *ast.IntValue: the checker reports it
// (E023), since only it knows the width the value should have.
package parser

import (
	"fmt"
	"strings"

	"github.com/ideras/mhdl/ast"
	"github.com/ideras/mhdl/diag"
	"github.com/ideras/mhdl/lexer"
	"github.com/ideras/mhdl/source"
)

// ParseFile parses one source file. On a syntax error it returns what it
// parsed before the error, and the diagnostics include the error.
func ParseFile(f *source.File) (*ast.File, diag.List) {
	p := newParser(f)
	file := &ast.File{Source: f}
	p.run(func() {
		for p.tok.Kind != lexer.EOF {
			// 'enum' and 'struct' are words only here: a signal may be called enum.
			if p.tok.Kind == lexer.Ident && p.tok.Text == "enum" {
				file.Enums = append(file.Enums, p.enum())
				continue
			}
			if p.tok.Kind == lexer.Ident && p.tok.Text == "struct" {
				file.Structs = append(file.Structs, p.strct())
				continue
			}
			file.Chips = append(file.Chips, p.chip())
		}
	})
	return file, p.finish()
}

// ParseExpr parses a compile-time expression on its own, such as the pin
// width "clog2(NREGS)" of a built-in chip. The name is used in diagnostics.
// The expression is nil when there is a syntax error.
func ParseExpr(name, src string) (ast.Expr, diag.List) {
	p := newParser(source.NewFile(name, []byte(src)))
	var e ast.Expr
	p.run(func() {
		x := p.expr(false)
		if p.tok.Kind != lexer.EOF {
			p.fail(p.errHere("unexpected %s after the expression", p.tok.Describe()))
		}
		e = x
	})
	return e, p.finish()
}

type parser struct {
	file     *source.File
	toks     []lexer.Token
	lexDiags diag.List
	pos      int
	tok      lexer.Token // the current token
	prevEnd  int         // where the previous token ended
	diags    diag.List
	fatal    *diag.Diagnostic
	strs     bool // inside the braces of init or names: strings are cell names
	paths    bool // in the target of init or names, or a field: '.' joins names
}

// bailout unwinds the parser after the first syntax error.
type bailout struct{}

func newParser(f *source.File) *parser {
	toks, lexDiags := lexer.Tokenize(f)
	return &parser{file: f, toks: toks, lexDiags: lexDiags, tok: toks[0]}
}

func (p *parser) run(body func()) {
	defer func() {
		if r := recover(); r != nil {
			if _, ok := r.(bailout); !ok {
				panic(r)
			}
		}
	}()
	p.checkIllegal()
	body()
}

// finish returns every diagnostic in order. Lexer diagnostics past the
// syntax error are dropped, like everything else after it.
func (p *parser) finish() diag.List {
	var out diag.List
	for _, d := range p.lexDiags {
		if p.fatal == nil || d.Span.Start < p.fatal.Span.Start {
			out = append(out, d)
		}
	}
	out = append(out, p.diags...)
	out.Sort()
	return out
}

func (p *parser) next() {
	p.prevEnd = p.tok.Span.End
	if p.pos < len(p.toks)-1 {
		p.pos++
	}
	p.tok = p.toks[p.pos]
	p.checkIllegal()
}

func (p *parser) peek(n int) lexer.Token {
	return p.toks[min(p.pos+n, len(p.toks)-1)]
}

// checkIllegal stops at an Illegal token, and at a string or a '.' outside
// init and names, the only places they mean something.
func (p *parser) checkIllegal() {
	switch p.tok.Kind {
	case lexer.Illegal:
		d := p.errHere("%s", p.tok.Msg)
		if p.tok.Help != "" {
			d.WithHelp("%s", p.tok.Help)
		}
		p.fail(d)
	case lexer.String:
		if !p.strs {
			p.fail(p.errHere("a string names a memory cell, in 'names' or 'init'"))
		}
	case lexer.Dot:
		if !p.paths {
			p.fail(p.errHere("unexpected '.'").
				WithHelp("use '..' for a range, as in x[7..4]; dotted paths, such as top.alu.y, are for the command line and the target of 'init' and 'names'"))
		}
	}
}

func (p *parser) errAt(span source.Span, format string, args ...any) *diag.Diagnostic {
	return diag.Errorf("E001", span, format, args...)
}

func (p *parser) errHere(format string, args ...any) *diag.Diagnostic {
	return p.errAt(p.tok.Span, format, args...)
}

// afterPrev is the empty span just after the previous token: where missing
// punctuation such as ';' belongs.
func (p *parser) afterPrev() source.Span {
	return source.Span{File: p.file, Start: p.prevEnd, End: p.prevEnd}
}

func (p *parser) fail(d *diag.Diagnostic) {
	p.fatal = d
	p.diags = append(p.diags, d)
	panic(bailout{})
}

// textSince returns the source text from start to the end of the previous
// token, for messages such as "expected '(' after 'Mux<32> pcMux'".
func (p *parser) textSince(start source.Span) string {
	return string(p.file.Src[start.Start:p.prevEnd])
}

// expect consumes a token of kind k. If the token is missing, the error
// points just after the previous token: "expected ';' after connection list".
func (p *parser) expect(k lexer.Kind, context string) lexer.Token {
	if p.tok.Kind != k {
		p.fail(p.errAt(p.afterPrev(), "expected %s %s", k, context))
	}
	t := p.tok
	p.next()
	return t
}

// ident consumes a name. what describes it for the error message.
func (p *parser) ident(what string) *ast.Ident {
	if p.tok.Kind != lexer.Ident {
		d := p.errHere("expected %s, found %s", what, p.tok.Describe())
		switch k := p.tok.Kind; {
		case k == lexer.In || k == lexer.Out:
			d.WithHelp("'in' and 'out' are keywords and cannot be names; built-in chips name their pins x, y, a, b and so on")
		case k.IsKeyword():
			d.WithHelp("'%s' is a keyword and cannot be a name", p.tok.Text)
		case k == lexer.Discard:
			d.WithHelp("'_' only discards an output pin, as in y -> _")
		}
		p.fail(d)
	}
	id := &ast.Ident{At: p.tok.Span, Name: p.tok.Text}
	p.next()
	return id
}

// enum parses "enum NAME[WIDTH] { MEMBER = VALUE, ... }". A comma may follow
// the last member.
func (p *parser) enum() *ast.Enum {
	start := p.tok.Span
	p.next()
	e := &ast.Enum{Name: p.ident("a name after 'enum'")}
	name := e.Name.Name
	if p.tok.Kind != lexer.LBrack {
		p.fail(p.errAt(p.afterPrev(), "expected the width of enum '%s', in brackets", name).
			WithHelp("write the bits its values have after the name, as in 'enum %s[2] { ... }'", name))
	}
	p.next()
	e.Width = p.expr(false)
	p.expect(lexer.RBrack, fmt.Sprintf("after the width of '%s'", name))
	p.expect(lexer.LBrace, fmt.Sprintf("after 'enum %s'", p.textSince(e.Name.At)))
	for p.tok.Kind != lexer.RBrace {
		m := &ast.Member{Name: p.ident("the name of a value")}
		if p.tok.Kind != lexer.Assign {
			p.fail(p.errAt(p.afterPrev(), "expected '=' and the value of '%s'", m.Name.Name).
				WithHelp("every value of an enum is written, since the hardware works with the codes: '%s = %d'", m.Name.Name, len(e.Members)))
		}
		p.next()
		switch t := p.tok; t.Kind {
		case lexer.Int, lexer.Sized:
			m.Value = p.primaryValue()
		default:
			p.fail(p.errHere("expected the value of '%s', found %s", m.Name.Name, t.Describe()).
				WithHelp("a value is a number or a sized literal, such as 2 or 4'b0010"))
		}
		e.Members = append(e.Members, m)
		if p.tok.Kind == lexer.Comma {
			p.next()
			continue
		}
		if p.tok.Kind != lexer.RBrace {
			p.fail(p.errAt(p.afterPrev(), "expected ',' or '}' after '%s'", p.textSince(m.Name.At)))
		}
	}
	if len(e.Members) == 0 {
		p.fail(p.errHere("enum '%s' has no values", name).
			WithHelp("give each value a name, as in 'enum Light[2] { Green = 0, Yellow = 1, Red = 2 }'"))
	}
	end := p.expect(lexer.RBrace, fmt.Sprintf("to close enum '%s'", name))
	e.At = start.To(end.Span)
	return e
}

// strct parses "struct NAME { FIELD, ... }". A comma may follow the last
// field.
func (p *parser) strct() *ast.Struct {
	start := p.tok.Span
	p.next()
	s := &ast.Struct{Name: p.ident("a name after 'struct'")}
	name := s.Name.Name
	p.expect(lexer.LBrace, fmt.Sprintf("after 'struct %s'", name))
	for p.tok.Kind != lexer.RBrace {
		from := p.tok.Span
		f := &ast.Field{}
		if p.tok.Kind == lexer.Ident && p.peek(1).Kind == lexer.Ident {
			f.Type = p.ident("")
		}
		f.Name = p.ident(fmt.Sprintf("a field of '%s'", name))
		if p.tok.Kind == lexer.LBrack {
			if f.Type != nil {
				p.fail(p.errHere("'%s' takes its width from %s, so it has no brackets", f.Name.Name, f.Type.Name).
					WithHelp("write '%s %s', or leave the type out", f.Type.Name, f.Name.Name))
			}
			p.next()
			f.Width = p.expr(false)
			p.expect(lexer.RBrack, fmt.Sprintf("after the width of '%s'", f.Name.Name))
			if p.tok.Kind == lexer.LBrack {
				p.fail(p.errHere("a field cannot be an array").
					WithHelp("give each element a field of its own"))
			}
		}
		s.Fields = append(s.Fields, f)
		if p.tok.Kind == lexer.Comma {
			p.next()
			continue
		}
		if p.tok.Kind != lexer.RBrace {
			d := p.errAt(p.afterPrev(), "expected ',' or '}' after '%s'", p.textSince(from))
			if p.tok.Kind == lexer.Semi {
				d.WithHelp("the fields of a struct are separated by commas")
			}
			p.fail(d)
		}
	}
	if len(s.Fields) == 0 {
		p.fail(p.errHere("struct '%s' has no fields", name).
			WithHelp("list its fields like ports, as in 'struct IfId { pc4[32], inst[32] }'"))
	}
	end := p.expect(lexer.RBrace, fmt.Sprintf("to close struct '%s'", name))
	s.At = start.To(end.Span)
	return s
}

func (p *parser) chip() *ast.Chip {
	start := p.tok.Span
	if p.tok.Kind != lexer.Chip {
		want := "'chip', 'enum' or 'struct'"
		if p.tok.Kind == lexer.Ident && strings.EqualFold(p.tok.Text, "chip") {
			want = "'chip'"
		}
		d := p.errHere("expected %s, found %s", want, p.tok.Describe())
		switch {
		case p.tok.Kind == lexer.Ident && strings.EqualFold(p.tok.Text, "chip"):
			d.WithHelp("keywords are lower case: write 'chip'")
		case p.tok.Kind == lexer.Ident && strings.EqualFold(p.tok.Text, "enum"):
			d.WithHelp("write it in lower case: 'enum'")
		case p.tok.Kind == lexer.Ident && strings.EqualFold(p.tok.Text, "struct"):
			d.WithHelp("write it in lower case: 'struct'")
		case p.tok.Kind == lexer.RBrace:
			d.WithHelp("this '}' has no matching '{'")
		}
		p.fail(d)
	}
	p.next()
	c := &ast.Chip{Name: p.ident("a chip name after 'chip'")}
	if p.tok.Kind == lexer.Lt {
		p.next()
		for {
			prm := &ast.Param{Name: p.ident("a parameter name")}
			if p.tok.Kind == lexer.Assign {
				p.next()
				prm.Default = p.expr(true)
			}
			c.Params = append(c.Params, prm)
			if p.tok.Kind != lexer.Comma {
				break
			}
			p.next()
		}
		p.closeGeneric(fmt.Sprintf("the parameters of chip '%s'", c.Name.Name))
	}
	p.expect(lexer.LBrace, fmt.Sprintf("after 'chip %s'", p.textSince(c.Name.At)))
	for p.tok.Kind == lexer.In || p.tok.Kind == lexer.Out {
		c.Ports = append(c.Ports, p.port())
	}
	for p.tok.Kind == lexer.Reg {
		c.Regs = append(c.Regs, p.regLine())
		if p.tok.Kind == lexer.In || p.tok.Kind == lexer.Out {
			p.fail(p.errHere("the ports are declared before the registers").
				WithHelp("move this line above the 'reg' lines: the ports say what goes in and out, the registers what the chip holds"))
		}
	}
	if p.tok.Kind != lexer.Impl {
		d := p.errHere("expected 'in', 'out', 'reg' or 'impl' in chip '%s', found %s", c.Name.Name, p.tok.Describe())
		switch t := p.tok; {
		case t.Kind == lexer.Ident && t.Text == "PARTS" && p.peek(1).Kind == lexer.Colon:
			d.WithHelp("Mini-HDL writes the parts inside 'impl { ... }' instead of after 'PARTS:'")
		case t.Kind == lexer.Ident && (strings.EqualFold(t.Text, "in") || strings.EqualFold(t.Text, "out") || strings.EqualFold(t.Text, "impl")):
			d.WithHelp("keywords are lower case: write '%s'", strings.ToLower(t.Text))
		case t.Kind != lexer.RBrace && t.Kind != lexer.EOF:
			d.WithHelp("statements go inside 'impl { ... }', after the ports")
		}
		p.fail(d)
	}
	p.next()
	p.expect(lexer.LBrace, "after 'impl'")
	c.Body = p.stmts()
	p.expect(lexer.RBrace, "to close 'impl'")
	if p.tok.Kind == lexer.In || p.tok.Kind == lexer.Out {
		p.fail(p.errHere("ports must be declared before 'impl'"))
	}
	end := p.expect(lexer.RBrace, fmt.Sprintf("to close chip '%s'", c.Name.Name))
	c.At = start.To(end.Span)
	return c
}

// closeGeneric consumes the '>' that ends a generic list.
func (p *parser) closeGeneric(context string) {
	if p.tok.Kind == lexer.Gt {
		p.next()
		return
	}
	d := p.errAt(p.afterPrev(), "expected '>' to close %s", context)
	switch p.tok.Kind {
	case lexer.Ge:
		d.WithHelp("a '>' inside '<...>' ends the list; put a comparison in parentheses, as in Foo<(N >= 2)>")
	case lexer.RArrow:
		d.WithHelp("a comparison of signals before '->' goes in parentheses, as in (a < b) -> y")
	}
	p.fail(d)
}

func (p *parser) port() *ast.Port {
	start := p.tok.Span
	dir := ast.Input
	if p.tok.Kind == lexer.Out {
		dir = ast.Output
	}
	p.next()
	// "in clock clk;": 'clock' is a word only between 'in' and a name, so
	// "in clock;" still declares an input called clock.
	if dir == ast.Input && p.tok.Kind == lexer.Ident && p.tok.Text == "clock" && p.peek(1).Kind == lexer.Ident {
		return p.clockPort(start)
	}
	decls := p.decls("a port name", declPort)
	if t := p.tok; dir == ast.Output && t.Kind == lexer.Ident && len(decls) > 0 && decls[len(decls)-1].Name.Name == "clock" {
		p.fail(p.errAt(p.afterPrev(), "expected %s after the port list", lexer.Semi).
			WithHelp("a clock is an input: in clock %s;", t.Text))
	}
	end := p.expect(lexer.Semi, "after the port list")
	return &ast.Port{At: start.To(end.Span), Dir: dir, Decls: decls}
}

// clockPort parses the rest of "in clock NAME;", the chip's clock: one name,
// 1 bit, on a line of its own.
func (p *parser) clockPort(start source.Span) *ast.Port {
	p.next()
	name := p.ident("the name of the clock")
	switch p.tok.Kind {
	case lexer.LBrack:
		p.fail(p.errHere("the clock is 1 bit, so it has no width").
			WithHelp("write 'in clock %s;'", name.Name))
	case lexer.Comma:
		other := "rst"
		if t := p.peek(1); t.Kind == lexer.Ident {
			other = t.Text
		}
		p.fail(p.errHere("the clock goes on a line of its own").
			WithHelp("write 'in clock %s;' and the other inputs on another line, as in 'in %s;'", name.Name, other))
	}
	end := p.expect(lexer.Semi, fmt.Sprintf("after 'in clock %s'", name.Name))
	return &ast.Port{At: start.To(end.Span), Dir: ast.Input, Clock: true, Decls: []*ast.Decl{{At: name.At, Name: name}}}
}

// What a list of declarations declares.
type declKind uint8

const (
	declPort declKind = iota
	declWire
	declReg
)

// regLine parses "reg value[N], ready;", and "reg<BASE = B, STRIDE = S>
// mem[DEPTH][W];" for register arrays with addresses.
func (p *parser) regLine() *ast.RegLine {
	start := p.tok.Span
	p.next()
	line := &ast.RegLine{Args: p.genericArgs("reg")}
	line.Decls = p.decls("a register name", declReg)
	end := p.expect(lexer.Semi, "after the register list")
	line.At = start.To(end.Span)
	return line
}

func (p *parser) decls(what string, kind declKind) []*ast.Decl {
	wire := kind == declWire
	var ds []*ast.Decl
	// Two names in a row: the first is the type of the line. "out clock clk"
	// keeps the message of a clock that is an output.
	var typ *ast.Ident
	if p.tok.Kind == lexer.Ident && p.peek(1).Kind == lexer.Ident && !(kind == declPort && p.tok.Text == "clock") {
		typ = p.ident("")
	}
	for {
		name := p.ident(what)
		d := &ast.Decl{At: name.At, Type: typ, Name: name}
		if typ != nil && p.tok.Kind == lexer.LBrack {
			d := p.errHere("'%s' takes its width from %s, so it has no brackets", name.Name, typ.Name)
			if len(ds) > 0 {
				d.WithHelp("a type is for every name of its line: declare '%s' on a line of its own", name.Name)
			} else {
				d.WithHelp("write '%s %s', or leave the type out; arrays of a type are not part of the language yet", typ.Name, name.Name)
			}
			p.fail(d)
		}
		if p.tok.Kind == lexer.LBrack {
			p.next()
			d.Width = p.expr(false)
			end := p.expect(lexer.RBrack, fmt.Sprintf("after the width of '%s'", name.Name))
			d.At = name.At.To(end.Span)
		}
		if p.tok.Kind == lexer.LBrack { // an array: the count first, then the width
			open := p.tok.Span
			p.next()
			d.Count, d.Width = d.Width, p.expr(false)
			end := p.expect(lexer.RBrack, fmt.Sprintf("after the width of the elements of '%s'", name.Name))
			d.At = name.At.To(end.Span)
			if kind == declPort {
				p.fail(p.errAt(open, "arrays as ports are not part of the language yet").
					WithHelp("declare the array inside the chip, as in 'wire %s;', and connect its elements", d.At.Text()))
			}
			switch p.tok.Kind {
			case lexer.LBrack:
				p.fail(p.errHere("an array has one count and one width").
					WithHelp("arrays of arrays are not part of the language: write '%s'", p.textSince(name.At)))
			case lexer.LArrow:
				p.fail(p.errHere("an array cannot be driven in its declaration").
					WithHelp("drive its elements, as in '%s[0] <- ...;', in a for to drive them all", name.Name))
			}
		}
		switch {
		case kind == declReg && p.tok.Kind == lexer.LArrow:
			p.fail(p.errHere("a register cannot be driven in its declaration").
				WithHelp("write it in a clock block: 'on rising clk { %s <- ...; }'", name.Name))
		case kind == declReg && p.tok.Kind == lexer.Assign:
			p.fail(p.errHere("a register cannot be given a start value").
				WithHelp("a register starts at 0; set it in its clock block when a reset is 1, or use Reg<N, INIT> for a value at power-on"))
		case p.tok.Kind == lexer.LArrow && wire:
			p.next()
			d.Init = p.value()
			d.At = name.At.To(d.Init.Span())
		case p.tok.Kind == lexer.LArrow:
			p.fail(p.errHere("a port cannot be driven in its declaration").
				WithHelp("drive it inside impl: '%s <- ...;'", name.Name))
		case p.tok.Kind == lexer.Assign && wire:
			p.fail(p.errHere("unexpected '=' after '%s'", p.textSince(name.At)).
				WithHelp("signals move along arrows: 'wire %s <- ...;'", p.textSince(name.At)))
		}
		ds = append(ds, d)
		if p.tok.Kind != lexer.Comma {
			return ds
		}
		p.next()
	}
}

func (p *parser) stmts() []ast.Stmt {
	var list []ast.Stmt
	for p.tok.Kind != lexer.RBrace && p.tok.Kind != lexer.EOF {
		list = append(list, p.stmt())
	}
	return list
}

func (p *parser) stmt() ast.Stmt {
	switch t := p.tok; t.Kind {
	case lexer.Wire:
		start := t.Span
		p.next()
		decls := p.decls("a wire name", declWire)
		end := p.expect(lexer.Semi, "after the wire list")
		return &ast.WireStmt{At: start.To(end.Span), Decls: decls}
	case lexer.Const:
		return p.constStmt()
	case lexer.For:
		return p.forStmt()
	case lexer.If:
		return p.ifStmt()
	case lexer.Probe:
		return p.probe()
	case lexer.Ident:
		next := p.peek(1)
		if (t.Text == "init" || t.Text == "names") && p.memStmtAhead() {
			return p.memStmt()
		}
		if t.Text == "on" && next.Kind == lexer.Ident && (next.Text == "rising" || next.Text == "falling") &&
			p.peek(2).Kind == lexer.Ident && p.peek(3).Kind == lexer.LBrace {
			return p.clockBlock()
		}
		switch next.Kind {
		case lexer.LArrow, lexer.RArrow, lexer.LBrack:
			return p.assignFromRef()
		case lexer.Dot:
			if next.Span.Start == t.Span.End { // not "init .rf"
				return p.assignFromRef()
			}
		case lexer.LBrace:
			if p.structLitAhead() {
				return p.assignFromValue()
			}
		case lexer.Assign:
			p.fail(p.errAt(next.Span, "unexpected '=' after '%s'", t.Text).
				WithHelp("connect signals with arrows: '%s <- signal;' drives %s from a signal", t.Text, t.Text))
		}
		// "a & b -> y;": an expression without its parentheses. A '<' may
		// start generic arguments, so "a < b -> y;" reaches instance().
		if _, op := sigOps[next.Kind]; op && next.Kind != lexer.Lt {
			return p.assignFromValue()
		}
		return p.instance()
	case lexer.Sized, lexer.Fill, lexer.Unsized, lexer.True, lexer.False, lexer.DollarName, lexer.DollarLBrace,
		lexer.Int, lexer.LBrace, lexer.LParen, lexer.Tilde, lexer.Select:
		return p.assignFromValue()
	case lexer.In, lexer.Out:
		p.fail(p.errHere("ports must be declared before 'impl'"))
	case lexer.Reg:
		p.fail(p.errHere("registers are declared before 'impl'").
			WithHelp("move 'reg' lines up, after the ports"))
	case lexer.Impl:
		p.fail(p.errHere("a chip has only one 'impl' block"))
	case lexer.Chip:
		p.fail(p.errHere("a chip cannot be defined inside another chip").
			WithHelp("close this chip's 'impl { ... }' block and its '}' first"))
	case lexer.Else:
		p.fail(p.errHere("'else' without a matching 'if'"))
	}
	p.fail(p.errHere("expected a statement, found %s", p.tok.Describe()))
	return nil
}

// clockBlock parses "on rising CLOCK { TARGET <- VALUE; ... }". The words
// 'on' and 'rising' mean this only at the start of a statement.
func (p *parser) clockBlock() *ast.ClockBlock {
	start := p.tok.Span
	p.next()
	if p.tok.Text == "falling" {
		p.fail(p.errHere("registers change at the rising edge: write 'on rising'").
			WithHelp("the design has one clock, and every register changes when it rises"))
	}
	p.next()
	b := &ast.ClockBlock{Clock: p.ident("the clock")}
	p.expect(lexer.LBrace, fmt.Sprintf("after 'on rising %s'", b.Clock.Name))
	for p.tok.Kind != lexer.RBrace && p.tok.Kind != lexer.EOF {
		t := p.tok
		switch {
		case t.Kind == lexer.Ident && t.Text == "on" && p.peek(1).Text == "rising":
			p.fail(p.errHere("clock blocks do not nest").
				WithHelp("close this block before opening another, or write both registers in one block"))
		case t.Kind == lexer.Ident && (p.peek(1).Kind == lexer.LArrow || p.peek(1).Kind == lexer.LBrack || p.peek(1).Kind == lexer.RArrow ||
			p.peek(1).Kind == lexer.Dot):
			b.Body = append(b.Body, p.assignFromRef())
		case t.Kind == lexer.LParen || t.Kind == lexer.Sized || t.Kind == lexer.Fill || t.Kind == lexer.Unsized ||
			t.Kind == lexer.True || t.Kind == lexer.False || t.Kind == lexer.DollarName || t.Kind == lexer.DollarLBrace ||
			t.Kind == lexer.LBrace || p.structLitAhead():
			b.Body = append(b.Body, p.assignFromValue())
		default:
			p.fail(p.errHere("a clock block holds only register writes, found %s", t.Describe()).
				WithHelp("write each register as 'value <- value + 'd1;', and put wires and instances outside the block"))
		}
	}
	end := p.expect(lexer.RBrace, fmt.Sprintf("to close 'on rising %s'", b.Clock.Name))
	b.At = start.To(end.Span)
	return b
}

// memStmtAhead reports whether the statement at 'init' or 'names' is one:
// the word, a path (rf, fa[i], cpu.rf) and anything but '(', which would make
// it an instance of a chip called init.
func (p *parser) memStmtAhead() bool {
	i := 1
	for {
		if p.peek(i).Kind != lexer.Ident {
			return false
		}
		i++
		if p.peek(i).Kind == lexer.LBrack {
			for depth := 0; ; i++ {
				switch p.peek(i).Kind {
				case lexer.LBrack:
					depth++
				case lexer.RBrack:
					depth--
				case lexer.EOF:
					return false
				}
				if depth == 0 {
					break
				}
			}
			i++
		}
		if p.peek(i).Kind != lexer.Dot {
			return p.peek(i).Kind != lexer.LParen
		}
		i++
	}
}

// memStmt parses "init TARGET { ENTRY, ... }" or "names TARGET { ENTRY, ...
// }". The words mean this only at the start of a statement.
func (p *parser) memStmt() *ast.MemStmt {
	start := p.tok.Span
	s := &ast.MemStmt{Names: p.tok.Text == "names"}
	kw := s.Keyword()
	p.paths = true
	p.next()
	for {
		l := &ast.Label{Name: p.ident(fmt.Sprintf("the label of a memory after '%s'", kw))}
		l.At = l.Name.At
		if p.tok.Kind == lexer.LBrack {
			p.next()
			l.Index = p.expr(false)
			end := p.expect(lexer.RBrack, "to close the label index")
			l.At = l.Name.At.To(end.Span)
		}
		s.Target = append(s.Target, l)
		if p.tok.Kind != lexer.Dot {
			break
		}
		p.next()
	}
	p.paths = false
	head := kw + " " + p.textSince(s.Target[0].At)
	if p.tok.Kind != lexer.LBrace {
		d := p.errAt(p.afterPrev(), "expected '{' after '%s'", head)
		if s.Names {
			d.WithHelp("list the names of the cells in braces, as in names rf { \"zero\", \"r1\" }")
		} else {
			d.WithHelp("list the values of the cells in braces, as in init table { 0x3F, 0x06 }")
		}
		p.fail(d)
	}
	p.strs = true
	p.next()
	for p.tok.Kind != lexer.RBrace {
		e := p.entry(s.Names)
		s.Entries = append(s.Entries, e)
		if p.tok.Kind == lexer.Comma {
			p.next()
			continue
		}
		if p.tok.Kind != lexer.RBrace {
			p.fail(p.errAt(p.afterPrev(), "expected ',' or '}' after '%s'", e.At.Text()))
		}
	}
	if len(s.Entries) == 0 {
		d := p.errHere("'%s' is empty", head)
		if s.Names {
			d.WithHelp("give the names of the cells, as in names rf { \"zero\", \"r1\" }, or leave the statement out")
		} else {
			d.WithHelp("give the values of the cells, as in init table { 0x3F, 0x06 }, or leave the statement out: every cell starts at 0")
		}
		p.fail(d)
	}
	p.strs = false
	end := p.tok.Span
	p.next()
	s.At = start.To(end)
	return s
}

// entry parses one entry of init or names: a value or a name, after an
// optional position and ':'.
func (p *parser) entry(names bool) *ast.Entry {
	e := &ast.Entry{Value: p.memItem(names)}
	if p.tok.Kind == lexer.Colon {
		e.Pos = e.Value
		switch pos := e.Pos.(type) {
		case *ast.SizedLit:
			p.fail(p.errAt(pos.At, "an address is a number, not a sized literal").
				WithHelp("write %d", pos.Value))
		case *ast.StringLit:
			if names {
				p.fail(p.errAt(pos.At, "a position in 'names' is an address").
					WithHelp("write the cell's number before the name, as in 0: \"zero\""))
			}
		}
		p.next()
		e.Value = p.memItem(names)
	}
	switch v := e.Value.(type) {
	case *ast.StringLit:
		if !names {
			p.fail(p.errAt(v.At, "'%s' is a cell name, not a value", v.At.Text()).
				WithHelp("write the cell's value after it, as in %s: 0x10010000", v.At.Text()))
		}
	default:
		if names {
			p.fail(p.errAt(v.Span(), "expected a cell name, found '%s'", v.Span().Text()).
				WithHelp("a name is a string, as in \"r%s\"", v.Span().Text()))
		}
	}
	e.At = e.Value.Span()
	if e.Pos != nil {
		e.At = e.Pos.Span().To(e.Value.Span())
	}
	return e
}

// memItem parses a position, a value or a name of an entry: an integer, a
// sized literal, a compile-time value with '$', or a string.
func (p *parser) memItem(names bool) ast.Value {
	t := p.tok
	switch t.Kind {
	case lexer.Int:
		p.next()
		return &ast.IntValue{At: t.Span, Text: t.Text, Value: t.Value}
	case lexer.Sized:
		p.next()
		return &ast.SizedLit{At: t.Span, Text: t.Text, Width: t.Width, Value: t.Value}
	case lexer.DollarName, lexer.DollarLBrace:
		return p.primaryValue()
	case lexer.String:
		p.next()
		return &ast.StringLit{At: t.Span, Value: t.Text[1 : len(t.Text)-1]}
	}
	if names {
		d := p.errHere("expected a cell name, found %s", t.Describe())
		if t.Kind == lexer.Ident {
			d.WithHelp("a name is a string: write \"%s\"", t.Text)
		}
		p.fail(d)
	}
	d := p.errHere("expected a value, found %s", t.Describe())
	switch t.Kind {
	case lexer.Ident:
		d.WithHelp("a constant is written with '$', as in $%s", t.Text)
	case lexer.Unsized, lexer.Fill, lexer.True, lexer.False:
		d.Message = fmt.Sprintf("'%s' cannot be a value of init", t.Text)
		d.WithHelp("a value is a number, a sized literal such as 8'hFF, or a constant such as $BASE")
	}
	p.fail(d)
	return nil
}

func (p *parser) constStmt() *ast.ConstStmt {
	start := p.tok.Span
	p.next()
	name := p.ident("a name after 'const'")
	p.expect(lexer.Assign, fmt.Sprintf("after 'const %s'", name.Name))
	value := p.expr(false)
	end := p.expect(lexer.Semi, "after the const value")
	return &ast.ConstStmt{At: start.To(end.Span), Name: name, Value: value}
}

func (p *parser) forStmt() *ast.ForStmt {
	start := p.tok.Span
	p.next()
	s := &ast.ForStmt{Var: p.ident("a loop variable after 'for'")}
	p.expect(lexer.Assign, fmt.Sprintf("after 'for %s'", s.Var.Name))
	s.From = p.expr(false)
	if p.tok.Kind != lexer.DotDot {
		p.fail(p.errAt(p.afterPrev(), "expected '..' between the bounds of the loop").
			WithHelp("for %s = 0 .. N-1 { ... } runs the body once per value, both ends included", s.Var.Name))
	}
	p.next()
	s.To = p.expr(false)
	p.expect(lexer.LBrace, "to start the loop body")
	s.Body = p.stmts()
	end := p.expect(lexer.RBrace, "to close the loop body")
	s.At = start.To(end.Span)
	return s
}

func (p *parser) ifStmt() *ast.IfStmt {
	start := p.tok.Span
	p.next()
	p.expect(lexer.LParen, "after 'if'")
	s := &ast.IfStmt{Cond: p.expr(false)}
	p.expect(lexer.RParen, "after the condition")
	p.expect(lexer.LBrace, "to start the 'if' body")
	s.Then = p.stmts()
	end := p.expect(lexer.RBrace, "to close the 'if' body").Span
	if p.tok.Kind == lexer.Else {
		p.next()
		if p.tok.Kind == lexer.If {
			nested := p.ifStmt()
			s.Else, s.ElseIf = []ast.Stmt{nested}, true
			end = nested.At
		} else {
			p.expect(lexer.LBrace, "after 'else'")
			s.Else = p.stmts()
			if s.Else == nil {
				s.Else = []ast.Stmt{}
			}
			end = p.expect(lexer.RBrace, "to close the 'else' body").Span
		}
	}
	s.At = start.To(end)
	return s
}

func (p *parser) probe() *ast.ProbeStmt {
	start := p.tok.Span
	p.next()
	s := &ast.ProbeStmt{}
	for {
		s.Refs = append(s.Refs, p.ref("a signal name after 'probe'"))
		if p.tok.Kind != lexer.Comma {
			break
		}
		p.next()
	}
	end := p.expect(lexer.Semi, "after the probe list")
	s.At = start.To(end.Span)
	return s
}

// assignFromRef parses "x <- value;" or "x -> y;".
func (p *parser) assignFromRef() *ast.AssignStmt {
	start := p.tok.Span
	r := p.ref("a signal name")
	switch p.tok.Kind {
	case lexer.LArrow:
		p.next()
		v := p.value()
		end := p.expect(lexer.Semi, "after the assignment")
		return &ast.AssignStmt{At: start.To(end.Span), Target: r, Source: v}
	case lexer.RArrow:
		p.next()
		target := p.assignTarget()
		end := p.expect(lexer.Semi, "after the assignment")
		return &ast.AssignStmt{At: start.To(end.Span), Target: target, Source: r, Reversed: true}
	}
	d := p.errHere("expected '<-' or '->' after '%s', found %s", r.At.Text(), p.tok.Describe())
	if _, op := sigOps[p.tok.Kind]; op {
		d.WithHelp("an expression before '->' goes in parentheses, as in (%s %s ...) -> y", r.At.Text(), p.tok.Text)
	}
	p.fail(d)
	return nil
}

// assignFromValue parses "literal -> x;" and "(a & b) -> x;".
func (p *parser) assignFromValue() *ast.AssignStmt {
	start := p.tok.Span
	v := p.value()
	text := v.Span().Text()
	if isExpression(v) {
		p.fail(p.errAt(v.Span(), "an expression before '->' goes in parentheses").
			WithHelp("write (%s) -> signal, or the signal first: signal <- %s", text, text))
	}
	switch p.tok.Kind {
	case lexer.RArrow:
		p.next()
	case lexer.LArrow:
		p.fail(p.errHere("'%s' cannot be driven", text).
			WithHelp("write the signal first, 'x <- %s;', or turn the arrow around, '%s -> x;'", text, text))
	default:
		p.fail(p.errAt(p.afterPrev(), "expected '->' after '%s'", text).
			WithHelp("a literal drives a signal like this: %s -> x;", text))
	}
	target := p.assignTarget()
	end := p.expect(lexer.Semi, "after the assignment")
	return &ast.AssignStmt{At: start.To(end.Span), Target: target, Source: v, Reversed: true}
}

func (p *parser) assignTarget() *ast.Ref {
	if p.tok.Kind == lexer.Discard {
		p.fail(p.errHere("'_' cannot be the target of an assignment").
			WithHelp("'_' only discards an output pin of an instance, as in y -> _"))
	}
	return p.ref("a signal name after '->'")
}

func (p *parser) instance() *ast.InstanceStmt {
	start := p.tok.Span
	s := &ast.InstanceStmt{Chip: p.ident("a chip name")}
	s.Args = p.genericArgs(s.Chip.Name)
	if p.tok.Kind == lexer.Ident {
		l := &ast.Label{Name: p.ident("")}
		l.At = l.Name.At
		if p.tok.Kind == lexer.LBrack {
			p.next()
			l.Index = p.expr(false)
			end := p.expect(lexer.RBrack, "to close the label index")
			l.At = l.Name.At.To(end.Span)
		}
		s.Label = l
	}
	if p.tok.Kind != lexer.LParen {
		d := p.errAt(p.afterPrev(), "expected '(' after '%s'", p.textSince(start))
		if len(s.Args) > 0 && continuesExpr(p.tok.Kind) {
			d.WithHelp("a '>' inside '<...>' ends the list; put a comparison in parentheses, as in Foo<(N > 2)>")
		}
		if s.Chip.Name == "enum" || s.Chip.Name == "struct" {
			d.WithHelp("%s %s is declared at the top level of a file, outside the chips",
				map[string]string{"enum": "an", "struct": "a"}[s.Chip.Name], s.Chip.Name)
		}
		p.fail(d)
	}
	p.next()
	s.Conns = p.conns()
	end := p.expect(lexer.Semi, "after connection list")
	s.At = start.To(end.Span)
	return s
}

// genericArgs parses "<32, N = 4>" after a chip name, if it is there.
func (p *parser) genericArgs(chip string) []*ast.GenericArg {
	if p.tok.Kind != lexer.Lt {
		return nil
	}
	p.next()
	if p.tok.Kind == lexer.Gt {
		p.fail(p.errHere("empty generic argument list").
			WithHelp("leave out '<>' to use the defaults: %s(...)", chip))
	}
	var args []*ast.GenericArg
	for {
		a := &ast.GenericArg{}
		if p.tok.Kind == lexer.Ident && p.peek(1).Kind == lexer.Assign {
			a.Name = p.ident("")
			p.next()
		}
		a.Value = p.expr(true)
		args = append(args, a)
		if p.tok.Kind != lexer.Comma {
			break
		}
		p.next()
	}
	p.closeGeneric(fmt.Sprintf("the generic arguments of '%s'", chip))
	return args
}

// ParseChipRef parses a chip name with optional generic arguments, the way
// --top and the "top" key of a test spec give it: "Cpu", "RippleAdder<8>",
// "Mux<N = 4>". The name is used in diagnostics.
func ParseChipRef(name, src string) (*ast.Ident, []*ast.GenericArg, diag.List) {
	p := newParser(source.NewFile(name, []byte(src)))
	var chip *ast.Ident
	var args []*ast.GenericArg
	p.run(func() {
		c := p.ident("a chip name")
		a := p.genericArgs(c.Name)
		if p.tok.Kind != lexer.EOF {
			p.fail(p.errHere("unexpected %s after '%s'", p.tok.Describe(), p.textSince(c.At)))
		}
		chip, args = c, a
	})
	return chip, args, p.finish()
}

// continuesExpr reports whether a token of kind k could continue an
// expression: after a generic list, it means a '>' ended the list too early.
func continuesExpr(k lexer.Kind) bool {
	if _, ok := binOps[k]; ok {
		return true
	}
	return k == lexer.Int || k == lexer.Ident
}

// conns parses a connection list after its '(' and consumes the ')'.
func (p *parser) conns() []*ast.Conn {
	var cs []*ast.Conn
	if p.tok.Kind == lexer.RParen {
		p.next()
		return cs
	}
	for {
		cs = append(cs, p.conn())
		switch p.tok.Kind {
		case lexer.Comma:
			p.next()
		case lexer.RParen:
			p.next()
			return cs
		default:
			p.fail(p.errAt(p.afterPrev(), "expected ',' or ')' in the connection list"))
		}
	}
}

func (p *parser) conn() *ast.Conn {
	c := &ast.Conn{Pin: p.ident("a pin name")}
	pin := c.Pin.Name
	switch p.tok.Kind {
	case lexer.LArrow:
		p.next()
		c.Signal = p.value()
	case lexer.RArrow:
		p.next()
		c.Out = true
		switch p.tok.Kind {
		case lexer.Discard:
			c.Signal = &ast.Discard{At: p.tok.Span}
			p.next()
		case lexer.Ident:
			c.Signal = p.ref("")
		default:
			p.fail(p.errHere("expected a signal name or '_' after '->', found %s", p.tok.Describe()).
				WithHelp("an output pin drives a signal, '%s -> signal', or is discarded, '%s -> _'", pin, pin))
		}
	case lexer.Assign:
		p.fail(p.errHere("expected '<-' or '->' after pin '%s', found '='", pin).
			WithHelp("connections use arrows: '%s <- signal' feeds an input pin, '%s -> signal' takes an output pin", pin, pin))
	default:
		p.fail(p.errHere("expected '<-' or '->' after pin '%s', found %s", pin, p.tok.Describe()))
	}
	c.At = c.Pin.At.To(c.Signal.Span())
	return c
}

// braced parses a concatenation, {a, b}, or a repetition, {$N{a}}: a count
// followed by '{' makes a repetition.
func (p *parser) braced() ast.Value {
	open := p.tok.Span
	p.next()
	var count ast.Value
	switch t := p.tok; {
	case t.Kind == lexer.Int && p.peek(1).Kind == lexer.LBrace:
		p.next()
		count = &ast.IntValue{At: t.Span, Text: t.Text, Value: t.Value}
	case t.Kind == lexer.DollarName && p.peek(1).Kind == lexer.LBrace:
		count = p.primaryValue()
	case t.Kind == lexer.DollarLBrace:
		v := p.primaryValue().(*ast.CompValue)
		if p.tok.Kind != lexer.LBrace {
			return p.concat(open, p.binaryRest(v, 1))
		}
		if v.Width != nil {
			p.fail(p.errAt(v.Width.Span(), "a repetition count has no width").
				WithHelp("write {${%s}{...}} or {$%s{...}}", v.Name.Name, v.Name.Name))
		}
		count = v
	case t.Kind == lexer.RBrace:
		p.fail(p.errHere("empty concatenation"))
	}
	if count == nil {
		return p.concat(open, nil)
	}
	p.next() // the '{' after the count
	parts := p.parts()
	p.expect(lexer.RBrace, "to close the repeated value")
	end := p.expect(lexer.RBrace, "to close the repetition")
	return &ast.Repeat{At: open.To(end.Span), Count: count, Parts: parts}
}

// concat parses the rest of a concatenation; first, if not nil, is its
// first part, already parsed.
func (p *parser) concat(open source.Span, first ast.Value) ast.Value {
	var parts []ast.Value
	if first != nil {
		parts = append(parts, first)
		if p.tok.Kind == lexer.Comma {
			p.next()
			parts = append(parts, p.parts()...)
		}
	} else {
		parts = p.parts()
	}
	end := p.expect(lexer.RBrace, "to close the concatenation")
	return &ast.Concat{At: open.To(end.Span), Parts: parts}
}

func (p *parser) parts() []ast.Value {
	var vs []ast.Value
	for {
		vs = append(vs, p.value())
		if p.tok.Kind != lexer.Comma {
			return vs
		}
		p.next()
	}
}

// ref parses a signal reference: a name, or the path of a field of a struct
// (ctl.aluOp), then up to two brackets, each an index, a slice (high..low) or
// a run-time index.
func (p *parser) ref(what string) *ast.Ref {
	paths := p.paths
	p.paths = paths || p.tok.Kind == lexer.Ident && p.peek(1).Kind == lexer.Dot
	name := p.ident(what)
	r := &ast.Ref{At: name.At, Name: name}
	for p.paths && p.tok.Kind == lexer.Dot {
		p.next()
		f := p.ident(fmt.Sprintf("a field after '%s.'", r.Path()))
		r.Fields = append(r.Fields, f)
		r.At = name.At.To(f.At)
	}
	p.paths = paths
	if len(r.Fields) > 0 { // messages about the brackets name the field
		name = &ast.Ident{At: r.At, Name: r.Path()}
	}
	if p.tok.Kind != lexer.LBrack {
		return r
	}
	first := p.bracket(name.Name)
	if p.tok.Kind == lexer.LBrack {
		if first.lo != nil {
			p.fail(p.errAt(first.at, "a slice of '%s' cannot take another index", name.Name).
				WithHelp("an element of an array comes first and its bits second, as in %s[3][7..4]", name.Name))
		}
		r.Elem = &ast.Index{At: first.at, Expr: first.hi, Value: first.pick}
		first = p.bracket(name.Name)
		if p.tok.Kind == lexer.LBrack {
			p.fail(p.errHere("'%s' takes two indexes at most", p.textSince(name.At)).
				WithHelp("an element of an array, then a bit or a slice of it, as in %s[3][7..4]", name.Name))
		}
	}
	r.Hi, r.Lo, r.Pick = first.hi, first.lo, first.pick
	r.At = name.At.To(first.at)
	return r
}

type bracket struct {
	at     source.Span // from '[' to ']'
	hi, lo ast.Expr
	pick   ast.Value
}

// bracket parses one index in brackets. An index that holds a name and
// something only a signal expression has (a literal of a signal, '$', '&',
// '|', '^', '~', braces, select, the '.' of a field, or a bracket of its own) is a signal
// expression: a run-time index. Anything else is a compile-time expression,
// which the elaborator may still find to name a signal (q[ra]).
func (p *parser) bracket(name string) bracket {
	open := p.tok.Span
	p.next()
	var b bracket
	if p.signalIndex() {
		b.pick = p.value()
		if p.tok.Kind == lexer.DotDot {
			p.fail(p.errHere("a slice has compile-time bounds").
				WithHelp("pick an element or a bit at run time, as in %s[sel], and slice it with numbers, as in %s[sel][7..4]", name, name))
		}
	} else {
		b.hi = p.expr(false)
		switch p.tok.Kind {
		case lexer.DotDot:
			p.next()
			b.lo = p.expr(false)
		case lexer.Colon:
			p.fail(p.errHere("unexpected ':' in the index of '%s'", name).
				WithHelp("a slice is written high..low, as in %s[7..4]", name))
		}
	}
	end := p.expect(lexer.RBrack, fmt.Sprintf("to close the index of '%s'", name))
	b.at = open.To(end.Span)
	return b
}

// signalIndex looks ahead, inside the brackets just opened, for what makes
// the index a signal expression (see bracket).
func (p *parser) signalIndex() bool {
	name, signal := false, false
	for i, depth := 0, 0; ; i++ {
		switch t := p.peek(i); t.Kind {
		case lexer.EOF, lexer.Semi:
			return name && signal
		case lexer.LBrack, lexer.LParen, lexer.LBrace:
			if t.Kind == lexer.LBrack || t.Kind == lexer.LBrace {
				signal = true
			}
			depth++
		case lexer.RBrack, lexer.RParen, lexer.RBrace:
			if depth == 0 {
				return name && signal
			}
			depth--
		case lexer.Ident:
			name = true
		case lexer.Sized, lexer.Fill, lexer.Unsized, lexer.DollarName, lexer.DollarLBrace, lexer.Tilde,
			lexer.Amp, lexer.Pipe, lexer.Caret, lexer.Select, lexer.True, lexer.False, lexer.Dot:
			signal = true
		}
	}
}
