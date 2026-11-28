package parser

import (
	"fmt"

	"github.com/ideras/mhdl/ast"
	"github.com/ideras/mhdl/lexer"
)

var binOps = map[lexer.Kind]ast.BinOp{
	lexer.Plus: ast.Add, lexer.Minus: ast.Sub, lexer.Star: ast.Mul, lexer.Slash: ast.Div,
	lexer.Percent: ast.Mod, lexer.Shl: ast.Shl, lexer.Shr: ast.Shr, lexer.Lt: ast.Lt,
	lexer.Le: ast.Le, lexer.Gt: ast.Gt, lexer.Ge: ast.Ge, lexer.EqEq: ast.Eq,
	lexer.NotEq: ast.Ne, lexer.AndAnd: ast.LogAnd, lexer.OrOr: ast.LogOr,
}

// expr parses a compile-time expression. Inside generic angle brackets
// (generic is true) a '>' or '>=' ends the list instead of comparing; the
// spec asks for parentheses around such comparisons.
func (p *parser) expr(generic bool) ast.Expr { return p.binary(1, generic) }

// binary parses operators of at least precedence minPrec, left to right.
func (p *parser) binary(minPrec int, generic bool) ast.Expr {
	x := p.primary()
	for {
		switch t := p.tok; t.Kind {
		case lexer.Amp, lexer.Pipe:
			p.fail(p.errHere("'%s' is an operator on signals", t.Text).
				WithHelp("in a compile-time expression, write '%s%s'", t.Text, t.Text))
		case lexer.Caret:
			p.fail(p.errHere("'^' is an operator on signals; compile-time expressions have no '^'"))
		}
		op, ok := binOps[p.tok.Kind]
		if !ok || op.Precedence() < minPrec || (generic && (op == ast.Gt || op == ast.Ge)) {
			return x
		}
		opAt := p.tok.Span
		p.next()
		y := p.binary(op.Precedence()+1, generic)
		x = &ast.Binary{Op: op, OpAt: opAt, X: x, Y: y}
	}
}

func (p *parser) primary() ast.Expr {
	t := p.tok
	switch t.Kind {
	case lexer.Int:
		p.next()
		return &ast.IntLit{At: t.Span, Text: t.Text, Value: t.Value}
	case lexer.Ident:
		id := p.ident("")
		if p.tok.Kind != lexer.LParen {
			return id
		}
		p.next()
		call := &ast.Call{Func: id}
		if p.tok.Kind != lexer.RParen {
			for {
				call.Args = append(call.Args, p.expr(false))
				if p.tok.Kind != lexer.Comma {
					break
				}
				p.next()
			}
		}
		end := p.expect(lexer.RParen, fmt.Sprintf("to close the call of '%s'", id.Name))
		call.At = id.At.To(end.Span)
		return call
	case lexer.LParen:
		p.next()
		x := p.expr(false)
		end := p.expect(lexer.RParen, "to close the parenthesis")
		return &ast.Paren{At: t.Span.To(end.Span), X: x}
	case lexer.Sized, lexer.Fill, lexer.Unsized, lexer.True, lexer.False:
		p.fail(p.errHere("%s is a signal value, not a compile-time number", t.Describe()).
			WithHelp("compile-time expressions use plain integers, such as 4"))
	case lexer.DollarName:
		p.fail(p.errHere("'$' makes a signal from a compile-time value; inside an expression, write the name alone").
			WithHelp("write %s instead of %s", t.Text[1:], t.Text))
	case lexer.DollarLBrace:
		p.fail(p.errHere("'${...}' makes a signal from a compile-time value; inside an expression, write the name alone"))
	case lexer.Minus:
		p.fail(p.errHere("compile-time values are unsigned, so there is no unary '-'"))
	case lexer.Tilde:
		p.fail(p.errHere("'~' is an operator on signals; compile-time expressions have no '~'").
			WithHelp("compare with '== 0' instead"))
	}
	p.fail(p.errHere("expected an expression, found %s", t.Describe()))
	return nil
}
