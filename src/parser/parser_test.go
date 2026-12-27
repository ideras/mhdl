package parser

import (
	"strings"
	"testing"

	"github.com/ideras/mhdl/ast"
	"github.com/ideras/mhdl/diag"
	"github.com/ideras/mhdl/source"
)

func parse(t *testing.T, src string) (*ast.File, diag.List) {
	t.Helper()
	return ParseFile(source.NewFile("t.hdl", []byte(src)))
}

// Every construct of the grammar, written untidily, and its canonical form.
func TestCanonicalForm(t *testing.T) {
	src := `/* header */
chip Demo<N = 8, K, W = (N > 2)> {
  in a[N], b,
     sel;   // ports
  out y[N], z;
  impl {
    wire t[N], u;
    const H = N/2;
    t[N-1..0] <- a;
    '0 -> u;
    ${K:N} -> k;
    z <- $W;
    Mux<N, K = H + 1> m[0](a <- t, b <- ${K}, sel <- sel, y -> y);
    Nand(a <- true, b <- 1'b0, y -> _);
    wire hi <- a[N-1..H], lo <- a[H-1..0];
    swapped <- {lo, hi};
    for i = 0 .. N-1 {
      if (i == 0) { DFF ff[i](d <- b, q -> _); } else if (i < H) { } else { probe t[i]; }
    }
    probe y, z;
    wire s[N] <- {$N{b}}, w <- {a[1..0], 2'b10}, r <- {${K}{a[0], sel}};
    {4{true}} -> four;
    Not(x <- {{2{a[0]}}, a[N-3..0]}, y -> _);
  }
}

chip Empty { impl { } }
`
	want := `chip Demo<N = 8, K, W = (N > 2)> {
    in  a[N], b, sel;
    out y[N], z;
    impl {
        wire t[N], u;
        const H = N / 2;
        t[N-1..0] <- a;
        '0 -> u;
        ${K:N} -> k;
        z <- $W;
        Mux<N, K = H + 1> m[0](a <- t, b <- ${K}, sel <- sel, y -> y);
        Nand(a <- true, b <- 1'b0, y -> _);
        wire hi <- a[N-1..H], lo <- a[H-1..0];
        swapped <- {lo, hi};
        for i = 0 .. N - 1 {
            if (i == 0) {
                DFF ff[i](d <- b, q -> _);
            } else if (i < H) {
            } else {
                probe t[i];
            }
        }
        probe y, z;
        wire s[N] <- {$N{b}}, w <- {a[1..0], 2'b10}, r <- {${K}{a[0], sel}};
        {4{true}} -> four;
        Not(x <- {{2{a[0]}}, a[N-3..0]}, y -> _);
    }
}

chip Empty {
    impl {
    }
}
`
	f, diags := parse(t, src)
	if len(diags) > 0 {
		t.Fatalf("unexpected diagnostics: %v", diags)
	}
	if got := f.String(); got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}

	// Spans cover the source text of each node.
	body := f.Chips[0].Body
	if got := body[2].Span().Text(); got != "t[N-1..0] <- a;" {
		t.Errorf("assign span = %q", got)
	}
	inst := body[6].(*ast.InstanceStmt)
	if got := inst.Label.Span().Text(); got != "m[0]" {
		t.Errorf("label span = %q", got)
	}
	if got := inst.Conns[1].Span().Text(); got != "b <- ${K}" {
		t.Errorf("conn span = %q", got)
	}
	if got := f.Chips[1].Span().Text(); got != "chip Empty { impl { } }" {
		t.Errorf("chip span = %q", got)
	}
}

// sexpr prints an expression with every operation in parentheses.
func sexpr(e ast.Expr) string {
	switch e := e.(type) {
	case *ast.IntLit:
		return e.Text
	case *ast.Ident:
		return e.Name
	case *ast.Paren:
		return sexpr(e.X)
	case *ast.Call:
		parts := []string{e.Func.Name}
		for _, a := range e.Args {
			parts = append(parts, sexpr(a))
		}
		return "(" + strings.Join(parts, " ") + ")"
	case *ast.Binary:
		return "(" + e.Op.String() + " " + sexpr(e.X) + " " + sexpr(e.Y) + ")"
	}
	return "?"
}

func TestPrecedence(t *testing.T) {
	tests := []struct{ src, tree, printed string }{
		{"1 + 2 * 3 << 1 == 14 && A || B", "(|| (&& (== (<< (+ 1 (* 2 3)) 1) 14) A) B)", ""},
		{"a - b - c", "(- (- a b) c)", ""},
		{"a - (b - c)", "(- a (- b c))", "a - (b - c)"},
		{"(a + b) * c", "(* (+ a b) c)", "(a + b) * c"},
		{"N % 4 / 2", "(/ (% N 4) 2)", ""},
		{"clog2(N + 1) * 2", "(* (clog2 (+ N 1)) 2)", ""},
		{"1 < 2 != 3 >= 4", "(!= (< 1 2) (>= 3 4))", ""},
		{"f()", "(f)", ""},
		{"0x10 >> 2 << 1", "(<< (>> 0x10 2) 1)", ""},
	}
	for _, tt := range tests {
		e, diags := ParseExpr("e", tt.src)
		if len(diags) > 0 {
			t.Errorf("%q: %v", tt.src, diags)
			continue
		}
		if got := sexpr(e); got != tt.tree {
			t.Errorf("%q = %s, want %s", tt.src, got, tt.tree)
		}
		printed := tt.printed
		if printed == "" {
			printed = tt.src
		}
		if got := ast.ExprString(e); got != printed {
			t.Errorf("%q printed as %q, want %q", tt.src, got, printed)
		}
	}
}

func TestGenericArgs(t *testing.T) {
	f, diags := parse(t, "chip A { impl { Foo<N >> 1, M << 2, (N > 2), N < 3, W = clog2(N)> f(); } }")
	if len(diags) > 0 {
		t.Fatal(diags)
	}
	inst := f.Chips[0].Body[0].(*ast.InstanceStmt)
	var got []string
	for _, a := range inst.Args {
		s := sexpr(a.Value)
		if a.Name != nil {
			s = a.Name.Name + "=" + s
		}
		got = append(got, s)
	}
	want := "(>> N 1) (<< M 2) (> N 2) (< N 3) W=(clog2 N)"
	if strings.Join(got, " ") != want {
		t.Errorf("args = %s, want %s", strings.Join(got, " "), want)
	}
}

func TestElseIf(t *testing.T) {
	f, diags := parse(t, "chip A { impl { if (A) { } else if (B) { x <- y; } else if (C) { } } }")
	if len(diags) > 0 {
		t.Fatal(diags)
	}
	s := f.Chips[0].Body[0].(*ast.IfStmt)
	if !s.ElseIf || len(s.Else) != 1 {
		t.Fatalf("else if not stored as a nested if: %+v", s)
	}
	inner := s.Else[0].(*ast.IfStmt)
	if sexpr(inner.Cond) != "B" || len(inner.Then) != 1 || !inner.ElseIf {
		t.Errorf("inner if = %+v", inner)
	}
	if last := inner.Else[0].(*ast.IfStmt); last.Else != nil {
		t.Errorf("last if has an else branch")
	}
	// An empty else branch is kept, so the printer writes it back.
	f, _ = parse(t, "chip A { impl { if (A) { } else { } } }")
	if s := f.Chips[0].Body[0].(*ast.IfStmt); s.Else == nil || s.ElseIf {
		t.Errorf("empty else lost")
	}
}

// Syntax errors. The source marks where the caret must point with '¦'.
func TestSyntaxErrors(t *testing.T) {
	tests := []struct{ src, msg, help string }{
		{"chip A { impl { Nand(a <- x, y -> y)¦ } }", "expected ';' after connection list", ""},
		{"chip A { impl { Nand(a ¦= x, y -> y); } }", "expected '<-' or '->' after pin 'a', found '='", "connections use arrows"},
		{"chip A { in a; out y; ¦PARTS: Nand(a=a, b=a, out=y); }", "expected 'in', 'out', 'reg' or 'impl' in chip 'A', found 'PARTS'", "instead of after 'PARTS:'"},
		{"¦CHIP A { }", "expected 'chip', found 'CHIP'", "write 'chip'"},
		{"chip A { ¦IN a; }", "expected 'in', 'out', 'reg' or 'impl' in chip 'A', found 'IN'", "write 'in'"},
		{"chip A { in ¦in; impl { } }", "expected a port name, found keyword 'in'", "'in' and 'out' are keywords"},
		{"chip A { impl { Foo<N >¦ 2>(); } }", "expected '(' after 'Foo<N >'", "put a comparison in parentheses"},
		{"chip A { impl { Foo<N > M¦>(); } }", "expected '(' after 'Foo<N > M'", "put a comparison in parentheses"},
		{"chip A { impl { Foo<N¦ >= 2>(); } }", "expected '>' to close the generic arguments of 'Foo'", "(N >= 2)"},
		{"chip A { in a[¦$N]; impl { } }", "'$' makes a signal from a compile-time value; inside an expression, write the name alone", "write N instead of $N"},
		{"chip A { in a[¦8'd4]; impl { } }", "'8'd4' is a signal value, not a compile-time number", "plain integers"},
		{"chip A { ¦/* impl { } }", "unterminated block comment", "do not nest"},
		{"chip A { impl { ¦else { } } }", "'else' without a matching 'if'", ""},
		{"chip A { in a; ¦Nand(a <- a); }", "expected 'in', 'out', 'reg' or 'impl' in chip 'A', found 'Nand'", "statements go inside"},
		{"chip A { impl { } ¦in a; }", "ports must be declared before 'impl'", ""},
		{"chip A { impl { x <- y[7¦:0]; } }", "unexpected ':' in the index of 'y'", "y[7..4]"},
		{"chip A { impl { x -> ¦8'd0; } }", "expected a signal name after '->', found '8'd0'", ""},
		{"chip A { impl { '0 ¦<- x; } }", "''0' cannot be driven", "'0 -> x;"},
		{"chip A { impl { x -> ¦_; } }", "'_' cannot be the target of an assignment", ""},
		{"chip A { impl { x ¦= y; } }", "unexpected '=' after 'x'", "'x <- signal;'"},
		{"chip A { impl { for i = 0¦ to 7 { } } }", "expected '..' between the bounds of the loop", "for i = 0 .. N-1"},
		{"chip A { impl { Nand(a <- a, y -> y);¦", "expected '}' to close 'impl'", ""},
		{"chip A { impl { ¦chip B { } } }", "a chip cannot be defined inside another chip", ""},
		{"chip A { impl { Mux<¦>(); } }", "empty generic argument list", "Mux(...)"},
		{"chip A { impl { Nand(a <- ¦_); } }", "'_' only discards an output pin, as in y -> _", ""},
		{"chip A { impl { const X = ¦-1; } }", "compile-time values are unsigned, so there is no unary '-'", ""},
		{"chip A { impl { Nand(a <- x¦ b <- y); } }", "expected ',' or ')' in the connection list", ""},
		{"chip A { impl { } } ¦}", "expected 'chip', 'enum' or 'struct', found '}'", "no matching '{'"},
		{"chip A { impl { y -> ¦8'd0; } }", "expected a signal name after '->', found '8'd0'", ""},
		{"chip A { impl { Nand(y -> ¦8'd0); } }", "expected a signal name or '_' after '->', found '8'd0'", "'y -> _'"},
		{"chip A { impl { 8'd0¦ x; } }", "expected '->' after '8'd0'", "8'd0 -> x;"},
		{"chip A { impl { ¦+ } }", "expected a statement, found '+'", ""},
		{"chip A { in a[N]¦ impl { } }", "expected ';' after the port list", ""},
		{"chip A { impl { x <- a[0]¦.b; } }", "unexpected '.'", "x[7..4]"},
	}
	for _, tt := range tests {
		at := strings.Index(tt.src, "¦") // -1: only the message is checked
		src := strings.Replace(tt.src, "¦", "", 1)
		_, diags := parse(t, src)
		var errs diag.List
		for _, d := range diags {
			if d.Code == "E001" {
				errs = append(errs, d)
			}
		}
		if len(errs) != 1 {
			t.Errorf("%s\n  got %d syntax errors: %v", src, len(errs), diags)
			continue
		}
		d := errs[0]
		if d.Message != tt.msg {
			t.Errorf("%s\n  message %q\n     want %q", src, d.Message, tt.msg)
		}
		if !strings.Contains(d.Help, tt.help) {
			t.Errorf("%s\n  help %q, want it to contain %q", src, d.Help, tt.help)
		}
		if at >= 0 && d.Span.Start != at {
			t.Errorf("%s\n  caret at offset %d (%s), want %d", src, d.Span.Start, d.Span, at)
		}
	}
}

func TestNonFatalDiagnostics(t *testing.T) {
	// A literal that does not fit (E022) does not stop the parser. A bare
	// integer is no error here: it stays in the tree, and the checker reports
	// it (E023) with the width it needs.
	f, diags := parse(t, "chip A { impl { Mux<8> m(a <- 0, b <- 8'd300, sel <- s, y -> y); x <- y; } }")
	if codes := codesOf(diags); codes != "E022" {
		t.Errorf("codes = %s, want E022", codes)
	}
	if len(f.Chips) != 1 || len(f.Chips[0].Body) != 2 {
		t.Errorf("parsing stopped early")
	}
	if inst, ok := f.Chips[0].Body[0].(*ast.InstanceStmt); !ok {
		t.Errorf("not an instance: %T", f.Chips[0].Body[0])
	} else if _, bare := inst.Conns[0].Signal.(*ast.IntValue); !bare {
		t.Errorf("pin a: %T, want *ast.IntValue", inst.Conns[0].Signal)
	}

	// Lexer problems past the syntax error are dropped; earlier ones stay.
	_, diags = parse(t, "chip A { impl { x <- 8'd300; Nand(a <- y) } } chip B { impl { x <- 8'd300; } }")
	if codes := codesOf(diags); codes != "E022 E001" {
		t.Errorf("codes = %s, want E022 E001", codes)
	}
	// The chips before a syntax error are returned.
	f, _ = parse(t, "chip A { impl { } } chip B { impl { Nand() } }")
	if len(f.Chips) != 1 || f.Chips[0].Name.Name != "A" {
		t.Errorf("chips = %d", len(f.Chips))
	}
}

func codesOf(l diag.List) string {
	var cs []string
	for _, d := range l {
		cs = append(cs, d.Code)
	}
	return strings.Join(cs, " ")
}

func TestParseExpr(t *testing.T) {
	e, diags := ParseExpr("RegFile.ra1", "clog2(NREGS)")
	if len(diags) > 0 || sexpr(e) != "(clog2 NREGS)" {
		t.Errorf("clog2(NREGS) = %s %v", sexpr(e), diags)
	}
	for src, msg := range map[string]string{
		"N +": "expected an expression, found end of file",
		"N M": "unexpected 'M' after the expression",
		"":    "expected an expression, found end of file",
	} {
		e, diags := ParseExpr("w", src)
		if e != nil || len(diags) != 1 || diags[0].Message != msg {
			t.Errorf("ParseExpr(%q) = %v, %v; want error %q", src, e, diags, msg)
		}
	}
}

func TestParseChipRef(t *testing.T) {
	for src, want := range map[string]string{
		"Cpu":              "Cpu",
		"RippleAdder<8>":   "RippleAdder 8",
		"Mux<N = 4, 2>":    "Mux N=4 2",
		" ALU < 32 > ":     "ALU 32",
		"CountTo<8, 1<<3>": "CountTo 8 (<< 1 3)",
	} {
		chip, args, diags := ParseChipRef("--top", src)
		if len(diags) > 0 {
			t.Errorf("%q: %v", src, diags)
			continue
		}
		got := chip.Name
		for _, a := range args {
			got += " "
			if a.Name != nil {
				got += a.Name.Name + "="
			}
			got += sexpr(a.Value)
		}
		if got != want {
			t.Errorf("%q = %q, want %q", src, got, want)
		}
	}
	for src, msg := range map[string]string{
		"":         "expected a chip name, found end of file",
		"Cpu Foo":  "unexpected 'Foo' after 'Cpu'",
		"Mux<8":    "expected '>' to close the generic arguments of 'Mux'",
		"Mux<8> x": "unexpected 'x' after 'Mux<8>'",
	} {
		chip, _, diags := ParseChipRef("--top", src)
		if chip != nil || len(diags) != 1 || diags[0].Message != msg {
			t.Errorf("%q: %v, want %q", src, diags, msg)
		}
	}
}
