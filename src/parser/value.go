package parser

import (
	"fmt"

	"github.com/ideras/mhdl/ast"
	"github.com/ideras/mhdl/lexer"
	"github.com/ideras/mhdl/source"
)

// Values: what drives a signal. A value is a reference, a literal, or an
// expression on signals built with the operators below and select.

var sigOps = map[lexer.Kind]ast.SigOp{
	lexer.Plus: ast.SigAdd, lexer.Minus: ast.SigSub, lexer.Lt: ast.SigLt, lexer.Le: ast.SigLe,
	lexer.Gt: ast.SigGt, lexer.Ge: ast.SigGe, lexer.EqEq: ast.SigEq, lexer.NotEq: ast.SigNe,
	lexer.Amp: ast.SigAnd, lexer.Caret: ast.SigXor, lexer.Pipe: ast.SigOr,
}

// value parses a value, operators included.
func (p *parser) value() ast.Value { return p.binaryValue(1) }

func (p *parser) binaryValue(minPrec int) ast.Value {
	return p.binaryRest(p.unaryValue(), minPrec)
}

// binaryRest parses the operators that follow x, of at least precedence
// minPrec, left to right.
func (p *parser) binaryRest(x ast.Value, minPrec int) ast.Value {
	for {
		p.notOnSignals()
		op, ok := sigOps[p.tok.Kind]
		if !ok || op.Precedence() < minPrec {
			return x
		}
		opAt := p.tok.Span
		p.next()
		y := p.binaryValue(op.Precedence() + 1)
		e := &ast.Operation{Op: op, OpAt: opAt, X: x, Y: y}
		p.checkMix(e)
		x = e
	}
}

// notOnSignals reports the compile-time operators that have no meaning on
// signals.
func (p *parser) notOnSignals() {
	t := p.tok
	switch t.Kind {
	case lexer.Shl, lexer.Shr:
		p.fail(p.errHere("'%s' is not an operator on signals", t.Text).
			WithHelp("shift with a concatenation, as in {a[6..0], 1'b0}"))
	case lexer.Star, lexer.Slash, lexer.Percent:
		p.fail(p.errHere("'%s' is not an operator on signals", t.Text).
			WithHelp("the operators on signals are ~ & | ^ + - == != < <= > >="))
	case lexer.AndAnd, lexer.OrOr:
		p.fail(p.errHere("'%s' is for compile-time expressions", t.Text).
			WithHelp("on signals, write '%s'", t.Text[:1]))
	}
}

// checkMix reports &, | and ^ meeting each other, a comparison or arithmetic
// without parentheses: C reads a & b == c as a & (b == c), a classic trap.
func (p *parser) checkMix(e *ast.Operation) {
	if x, ok := e.X.(*ast.Operation); ok && mixes(x.Op, e.Op) {
		p.fail(p.errAt(e.OpAt, "'%s' and '%s' need parentheses here", x.Op, e.Op).
			WithHelp("add parentheses: %s %s %s, or %s %s (%s %s %s)",
				mixText(x, e.Op), e.Op, mixText(e.Y, e.Op),
				mixText(x.X, x.Op), x.Op, mixText(x.Y, e.Op), e.Op, mixText(e.Y, e.Op)))
	}
	if y, ok := e.Y.(*ast.Operation); ok && mixes(e.Op, y.Op) {
		p.fail(p.errAt(y.OpAt, "'%s' and '%s' need parentheses here", e.Op, y.Op).
			WithHelp("add parentheses: (%s %s %s) %s %s, or %s %s (%s)",
				mixText(e.X, e.Op), e.Op, mixText(y.X, e.Op), y.Op, mixText(y.Y, y.Op),
				mixText(e.X, e.Op), e.Op, opText(y)))
	}
}

// mixes reports whether operators a and b need parentheses to meet: they
// differ, and one of them is &, | or ^.
func mixes(a, b ast.SigOp) bool { return a != b && (a.Bitwise() || b.Bitwise()) }

// mixText writes v as E001's help suggests it: an operand that is itself an
// operation whose operator mixes with op goes in parentheses too,
// recursively, so what the help suggests raises no E001.
func mixText(v ast.Value, op ast.SigOp) string {
	x, ok := v.(*ast.Operation)
	if !ok || !mixes(x.Op, op) {
		return v.Span().Text()
	}
	return "(" + opText(x) + ")"
}

// opText writes the operation x as its operator joins its operands, each one
// parenthesized by mixText when it mixes with x's operator.
func opText(x *ast.Operation) string {
	return fmt.Sprintf("%s %s %s", mixText(x.X, x.Op), x.Op, mixText(x.Y, x.Op))
}

func (p *parser) unaryValue() ast.Value {
	if p.tok.Kind != lexer.Tilde {
		return p.primaryValue()
	}
	start := p.tok.Span
	p.next()
	x := p.unaryValue()
	return &ast.Not{At: start.To(x.Span()), X: x}
}

// primaryValue parses a value with no binary operator at its top: a
// reference, a literal, a concatenation, a value in parentheses or a select.
func (p *parser) primaryValue() ast.Value {
	t := p.tok
	switch t.Kind {
	case lexer.Ident:
		if p.structLitAhead() {
			return p.structLit()
		}
		return p.ref("a signal name")
	case lexer.Sized:
		p.next()
		return &ast.SizedLit{At: t.Span, Text: t.Text, Width: t.Width, Value: t.Value}
	case lexer.Fill:
		p.next()
		return &ast.FillLit{At: t.Span, Ones: t.Value == 1}
	case lexer.Unsized:
		p.next()
		return &ast.UnsizedLit{At: t.Span, Text: t.Text, Value: t.Value}
	case lexer.True, lexer.False:
		p.next()
		return &ast.BoolLit{At: t.Span, Value: t.Kind == lexer.True}
	case lexer.DollarName:
		v := &ast.CompValue{At: t.Span,
			Name: &ast.Ident{At: source.Span{File: p.file, Start: t.Span.Start + 1, End: t.Span.End}, Name: t.Text[1:]}}
		if p.peek(1).Kind != lexer.Dot {
			p.next()
			return v
		}
		paths := p.paths
		p.paths = true
		p.next()
		p.paths = paths
		p.next()
		v.Member = p.ident(fmt.Sprintf("a value of '%s' after '%s.'", v.Name.Name, t.Text))
		v.At = t.Span.To(v.Member.At)
		return v
	case lexer.DollarLBrace:
		p.next()
		v := &ast.CompValue{Name: p.ident("a name after '${'"), Braced: true}
		if p.tok.Kind == lexer.Colon {
			p.next()
			v.Width = p.expr(false)
		}
		end := p.expect(lexer.RBrace, "to close '${'")
		v.At = t.Span.To(end.Span)
		return v
	case lexer.Int:
		p.next() // a bare integer: the checker reports it (E023)
		return &ast.IntValue{At: t.Span, Text: t.Text, Value: t.Value}
	case lexer.LBrace:
		return p.braced()
	case lexer.LParen:
		p.next()
		x := p.value()
		end := p.expect(lexer.RParen, "to close the parenthesis")
		return &ast.ParenValue{At: t.Span.To(end.Span), X: x}
	case lexer.Select:
		return p.selectValue()
	case lexer.Discard:
		p.fail(p.errHere("'_' only discards an output pin, as in y -> _"))
	}
	p.fail(p.errHere("expected a signal or a literal, found %s", t.Describe()))
	return nil
}

// structLitAhead reports whether the next tokens start the value of a
// struct: a name, '{', and "FIELD:" or "_:".
func (p *parser) structLitAhead() bool {
	if p.tok.Kind != lexer.Ident || p.peek(1).Kind != lexer.LBrace {
		return false
	}
	switch first := p.peek(2).Kind; first {
	case lexer.RBrace:
		return true
	case lexer.Ident, lexer.Discard:
		return p.peek(3).Kind == lexer.Colon
	}
	return false
}

// structLit parses "TYPE { FIELD: VALUE, ..., _: VALUE }".
func (p *parser) structLit() ast.Value {
	s := &ast.StructLit{Type: p.ident("")}
	p.next()
	for p.tok.Kind != lexer.RBrace {
		f := &ast.FieldValue{At: p.tok.Span}
		if p.tok.Kind == lexer.Discard {
			p.next()
		} else {
			f.Name = p.ident(fmt.Sprintf("a field of '%s' or '_'", s.Type.Name))
		}
		text := f.At.Text()
		if p.tok.Kind != lexer.Colon {
			p.fail(p.errAt(p.afterPrev(), "expected ':' and the value of '%s'", text).
				WithHelp("each field is written with its value, as in '%s: '0'", text))
		}
		p.next()
		f.Value = p.value()
		s.Fields = append(s.Fields, f)
		if p.tok.Kind == lexer.Comma {
			p.next()
			continue
		}
		if p.tok.Kind != lexer.RBrace {
			p.fail(p.errAt(p.afterPrev(), "expected ',' or '}' after the field '%s'", text))
		}
	}
	end := p.expect(lexer.RBrace, fmt.Sprintf("to close '%s {'", s.Type.Name))
	s.At = s.Type.At.To(end.Span)
	return s
}

// selectValue parses "select SELECTOR { LABELS: VALUE, ... }".
func (p *parser) selectValue() ast.Value {
	start := p.tok.Span
	p.next()
	s := &ast.Select{}
	switch p.tok.Kind {
	case lexer.Ident:
		s.Selector = p.ref("")
	case lexer.LBrace:
		s.Selector = p.braced()
	case lexer.LParen:
		s.Selector = p.primaryValue()
	default:
		p.fail(p.errHere("expected a selector after 'select', found %s", p.tok.Describe()).
			WithHelp("the selector is a signal, a slice or a concatenation, or an expression in parentheses, as in select (a == b) { ... }"))
	}
	sel := s.Selector.Span().Text()
	if p.tok.Kind != lexer.LBrace {
		d := p.errAt(p.afterPrev(), "expected '{' after 'select %s'", sel)
		if _, op := sigOps[p.tok.Kind]; op {
			d.WithHelp("an expression after 'select' goes in parentheses, as in select (%s ...) { ... }", sel)
		}
		p.fail(d)
	}
	p.next()
	for p.tok.Kind != lexer.RBrace {
		arm := &ast.Arm{}
		for {
			arm.Labels = append(arm.Labels, p.label())
			if p.tok.Kind != lexer.Comma {
				break
			}
			p.next()
		}
		if p.tok.Kind != lexer.Colon {
			last := arm.Labels[len(arm.Labels)-1].Span().Text()
			d := p.errAt(p.afterPrev(), "expected ':' after the label '%s'", last)
			if _, op := sigOps[p.tok.Kind]; op {
				d.WithHelp("a label is a constant: compute an expression in a const first, as in 'const LAST = N - 1;', then '$LAST:'")
			}
			p.fail(d)
		}
		p.next()
		arm.Value = p.value()
		arm.At = arm.Labels[0].Span().To(arm.Value.Span())
		s.Arms = append(s.Arms, arm)
		if p.tok.Kind == lexer.Comma {
			p.next()
			continue
		}
		if p.tok.Kind != lexer.RBrace {
			p.fail(p.errAt(p.afterPrev(), "expected ',' or '}' after the arm '%s'", arm.At.Text()))
		}
	}
	if len(s.Arms) == 0 {
		p.fail(p.errHere("'select %s' has no arms", sel).
			WithHelp("give each value of the selector an arm, as in { 0: a, 1: b }"))
	}
	end := p.tok.Span
	p.next()
	s.At = start.To(end)
	return s
}

// label parses one label of a select arm: an integer, a sized literal, a
// compile-time name with '$', or '_'.
func (p *parser) label() ast.Value {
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
	case lexer.Discard:
		p.next()
		return &ast.Discard{At: t.Span}
	case lexer.Ident:
		p.fail(p.errHere("expected a label, found '%s'", t.Text).
			WithHelp("a constant in a label is written with '$': $%s", t.Text))
	case lexer.Unsized:
		p.fail(p.errHere("'%s' cannot be a label", t.Text).
			WithHelp("a label is a position in the table: write the number alone, %d, or a sized literal", t.Value))
	}
	p.fail(p.errHere("expected a label, found %s", t.Describe()).
		WithHelp("a label is a number, a sized literal, a constant such as $IDLE, or '_' for any other value"))
	return nil
}

// isExpression reports whether v is an expression on signals, which needs
// parentheses before '->'.
func isExpression(v ast.Value) bool {
	switch v.(type) {
	case *ast.Operation, *ast.Not, *ast.Select:
		return true
	}
	return false
}
