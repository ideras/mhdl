package ast

import (
	"fmt"
	"math/bits"

	"github.com/ideras/mhdl/source"
)

// EvalError is an error in a compile-time expression.
type EvalError struct {
	Span source.Span
	Code string // "E032" for an unknown name, "E052" for an invalid value
	Msg  string
}

func (e *EvalError) Error() string { return e.Msg }

// Scope returns the value of a compile-time name: a parameter, a const or a
// loop variable.
type Scope func(name string) (uint64, bool)

// Eval computes a compile-time expression. Values are unsigned 64-bit
// integers. An operation that would leave that range is an error, and so are
// division by zero and unknown names or functions. Comparisons and the
// logical operators give 0 or 1, and && and || evaluate their right side only
// when they need it.
func Eval(e Expr, scope Scope) (uint64, *EvalError) {
	switch e := e.(type) {
	case *IntLit:
		return e.Value, nil
	case *Ident:
		if v, ok := scope(e.Name); ok {
			return v, nil
		}
		return 0, &EvalError{Span: e.At, Code: "E032", Msg: fmt.Sprintf("unknown name '%s'", e.Name)}
	case *Paren:
		return Eval(e.X, scope)
	case *Call:
		if e.Func.Name != "clog2" {
			return 0, invalid(e.Func.At, "unknown function '%s'; the only compile-time function is clog2", e.Func.Name)
		}
		if len(e.Args) != 1 {
			return 0, invalid(e.At, "clog2 takes one argument, got %d", len(e.Args))
		}
		x, err := Eval(e.Args[0], scope)
		if err != nil {
			return 0, err
		}
		return Clog2(x), nil
	case *Binary:
		return evalBinary(e, scope)
	}
	return 0, invalid(e.Span(), "not a compile-time expression")
}

func evalBinary(e *Binary, scope Scope) (uint64, *EvalError) {
	x, err := Eval(e.X, scope)
	if err != nil {
		return 0, err
	}
	switch e.Op {
	case LogAnd:
		if x == 0 {
			return 0, nil
		}
		y, err := Eval(e.Y, scope)
		return b2u(y != 0), err
	case LogOr:
		if x != 0 {
			return 1, nil
		}
		y, err := Eval(e.Y, scope)
		return b2u(y != 0), err
	}
	y, err := Eval(e.Y, scope)
	if err != nil {
		return 0, err
	}
	text := e.Span().Text()
	switch e.Op {
	case Add:
		s, carry := bits.Add64(x, y, 0)
		if carry != 0 {
			return 0, invalid(e.Span(), "'%s' does not fit in 64 bits", text)
		}
		return s, nil
	case Sub:
		if y > x {
			return 0, invalid(e.Span(), "'%s' is negative (%d - %d), but compile-time values are unsigned", text, x, y)
		}
		return x - y, nil
	case Mul:
		hi, lo := bits.Mul64(x, y)
		if hi != 0 {
			return 0, invalid(e.Span(), "'%s' does not fit in 64 bits", text)
		}
		return lo, nil
	case Div, Mod:
		if y == 0 {
			return 0, invalid(e.Span(), "division by zero in '%s'", text)
		}
		if e.Op == Div {
			return x / y, nil
		}
		return x % y, nil
	case Shl:
		if x == 0 {
			return 0, nil
		}
		if y >= 64 || (x<<y)>>y != x {
			return 0, invalid(e.Span(), "'%s' does not fit in 64 bits", text)
		}
		return x << y, nil
	case Shr:
		if y >= 64 {
			return 0, nil
		}
		return x >> y, nil
	case Lt:
		return b2u(x < y), nil
	case Le:
		return b2u(x <= y), nil
	case Gt:
		return b2u(x > y), nil
	case Ge:
		return b2u(x >= y), nil
	case Eq:
		return b2u(x == y), nil
	case Ne:
		return b2u(x != y), nil
	}
	return 0, invalid(e.Span(), "unknown operator")
}

// Clog2 returns the number of bits needed to index x items: the smallest k
// with 1 << k >= x. Clog2(0) and Clog2(1) are 0.
func Clog2(x uint64) uint64 {
	if x <= 1 {
		return 0
	}
	return uint64(64 - bits.LeadingZeros64(x-1))
}

func b2u(b bool) uint64 {
	if b {
		return 1
	}
	return 0
}

func invalid(span source.Span, format string, args ...any) *EvalError {
	return &EvalError{Span: span, Code: "E052", Msg: fmt.Sprintf(format, args...)}
}

// Names returns every name an expression refers to, in order. Function names
// are not included.
func Names(e Expr) []*Ident {
	var out []*Ident
	var walk func(Expr)
	walk = func(e Expr) {
		switch e := e.(type) {
		case *Ident:
			out = append(out, e)
		case *Paren:
			walk(e.X)
		case *Binary:
			walk(e.X)
			walk(e.Y)
		case *Call:
			for _, a := range e.Args {
				walk(a)
			}
		}
	}
	walk(e)
	return out
}
