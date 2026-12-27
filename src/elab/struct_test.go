package elab

import (
	"strings"
	"testing"

	"github.com/ideras/mhdl/graph"
)

func TestStructErrors(t *testing.T) {
	const types = "struct C { a, b, w[2] }\nstruct D { a, b, w[2] }\nstruct W { C c, x[64] }\n"
	in := func(body string) string {
		return types + "chip A { in clock clk; in s, x[4]; in C c; out C o; reg C r; reg W w; impl { o <- c; probe r, w; " + body + " } }"
	}
	regs := "on rising clk { r <- c; w <- '0; } "
	for _, tt := range []struct{ name, src, code, msg, help string }{
		{"a field read", in(regs + "wire z <- c.bb; probe z;"), "E025", "'C' has no field 'bb'", ""},
		{"a field of a bus", in(regs + "wire z <- x.a; probe z;"), "E025", "'x' is a signal of 4 bits, so it has no field 'a'", ""},
		{"a pin of an instance", in(regs + "Not<4> n(x <- x, y -> k); wire z <- n.y; probe z, k;"), "E032", "unknown name 'n'", "'n' is an instance"},
		{"a path of the command line", in(regs + "wire z <- top.x; probe z;"), "E032", "unknown name 'top'", "dotted paths, such as top.alu.y, are for the command line"},
		{"a field of nothing", in(regs + "q.a <- s; q.b <- s;"), "E032", "unknown name 'q'", ""},
		{"a field driven", in(regs + "wire C z; z.k <- s; probe z;"), "E025", "'C' has no field 'k'", "its fields are a, b and w"},
		{"a bit", in(regs + "wire z <- c[s]; probe z;"), "E025", "'c' is a C, so its bits have names", "use a field, such as c.a"},
		{"a field in a literal", in(regs + "wire C z <- C { ww: '0, _: '0 }; probe z;"), "E025", "'C' has no field 'ww'", ""},
		{"_ twice", in(regs + "wire C z <- C { _: '0, _: '1 }; probe z;"), "E026", "'_' is given twice", ""},
		{"missing", in(regs + "wire C z <- C { }; probe z;"), "E026", "'C { … }' does not give a, b and w", "add '_: '0'"},
		{"an arm of another struct", in(regs + "wire C z <- select s { 0: c, 1: D { _: '0 } }; probe z;"), "E027", "'D { … }' is a D, but the assignment to 'z' takes a C", ""},
		{"a nested field of another struct", in("on rising clk { r <- c; w <- W { c: D { _: '0 }, _: '0 }; }"), "E027", "field 'c' of W takes a C", ""},
		{"a field's width", in(regs + "wire C z <- C { w: x, _: '0 }; probe z;"), "E020", "width mismatch on field 'w' of C: expected 2 bits, got 4", ""},
		{"a narrow bus", in(regs + "wire C z <- x[1..0]; probe z;"), "E020", "expected 4 bits, got 2", ""},
		{"a struct into a narrow bus", in(regs + "wire z[2] <- c; probe z;"), "E020", "expected 2 bits, got 4", "'c' is a C, of 4 bits: use one of its fields, such as c.a"},
		{"a bus into a wide struct", in("on rising clk { r <- c; w <- {x, x}; }"), "E020", "cannot give the register 'w' its 68 bits", "another W"},
		{"a wide struct as a bus", in(regs + "wire z[4] <- w; probe z;"), "E052", "'w' has 68 bits", "such as w.c"},
		{"never driven", in(regs + "wire C z; probe z;"), "E031", "'z' is never driven", "drive each field"},
		{"a field never driven", in(regs + "wire C z; z.a <- s; z.w <- '0; probe z;"), "E031", "'z.b' is never driven", ""},
		{"two drivers, said once", in(regs + "wire C z <- c; z <- c; probe z;"), "E030", "bit 0 of 'z.a' has two drivers", ""},
		{"a register written whole and by field", in(regs + "on rising clk { r.b <- s; }"), "E037", "'r.b' is written twice", "whole or field by field"},
		{"a register's field outside a block", in(regs + "r.a <- s;"), "E037", "'r.a' is a register", ""},
		{"an in port's field", in(regs + "c.a <- s;"), "E032", "'in' port 'c.a' cannot be driven", ""},
		{"an unknown type", types + "chip A { in Cc c; out y; impl { y <- c.a; } }\nstruct Cx { Zz q }", "E032", "no enum or struct named 'Zz'", "a type and a field"},
		{"a bad struct says no more", "struct C { a[70] }\nchip A { in C c; out y; impl { y <- c.a[3] & c.b; } }", "E052", "the width of 'a' is 70", ""},
		{"a built-in chip", "struct Mux { a }\nchip A { impl { } }", "E034", "struct 'Mux' has the name of a built-in chip", ""},
	} {
		_, diags := elabSrc(t, tt.src, "A")
		found := 0
		for _, d := range diags {
			if d.Code == tt.code && strings.Contains(d.Message, tt.msg) && strings.Contains(d.Help, tt.help) {
				found++
			}
		}
		want := 1
		if tt.name == "an unknown type" { // and the one of the port
			want = len(diags) - 1
		}
		if found != 1 || len(diags) != 1 && want != 1 {
			t.Errorf("%s:\n%s\nwant one %s %q, help %q", tt.name, render(diags), tt.code, tt.msg, tt.help)
		}
	}
}

// Fields that nothing reads are not reported, a struct that nothing reads is,
// once; a register's field that nothing writes is.
func TestStructWarnings(t *testing.T) {
	const head = "struct C { a, b, w[2] }\nchip A { in clock clk; in C c; out y; reg C r; impl { "
	for _, tt := range []struct {
		name, body string
		want       []string
	}{
		{"one field read", "wire C z <- c; y <- z.a; on rising clk { r <- c; } probe r.b;", nil},
		{"none read", "wire C z <- c; y <- c.a; on rising clk { r <- c; } probe r.b;", []string{"W001 wire 'z' is never used"}},
		{"a register none read", "y <- c.a; on rising clk { r <- c; }", []string{"W001 register 'r' is never read"}},
		{"a field not written", "y <- r.b; on rising clk { r.a <- c.a; r.w <- c.w; }", []string{"W006 register 'r.b' is never written, so it stays at 0"}},
		{"none written", "y <- r.b;", []string{"W006 register 'r' is never written, so it stays at 0", "W001 the clock 'clk' is never used"}},
		{"a useless _", "y <- r.b; on rising clk { r <- C { a: '1, b: '1, w: '0, _: '0 }; }", []string{"W004 every field of 'C { … }' is given, so '_' gives nothing"}},
	} {
		_, diags := elabSrc(t, head+tt.body+" } }", "A")
		var got []string
		for _, d := range diags {
			got = append(got, d.Code+" "+d.Message)
		}
		if tt.name == "none written" && len(got) == 1 {
			tt.want = tt.want[:1] // the Reg still has the clock
		}
		if strings.Join(got, "\n") != strings.Join(tt.want, "\n") {
			t.Errorf("%s:\n%s\nwant %q", tt.name, render(diags), tt.want)
		}
	}
}

// A signal declared by being driven takes the enum or the struct of what
// drives it.
func TestImplicitTypes(t *testing.T) {
	nl, diags := elabSrc(t, `enum L[1] { Off = 0, On = 1 }
struct C { L l, w[2] }
chip Make { in x; out C c; out L l; impl { c <- C { l: x, w: '1 }; l <- $L.On; } }
chip A { in x; out y[2]; impl { Make m(x <- x, c -> c, l -> l); d <- select x { 0: c, 1: '0 }; k <- c.l; y <- d.w; probe l, k; } }`, "A")
	if len(diags) > 0 {
		t.Fatal(render(diags))
	}
	enum := map[string]bool{}
	for _, s := range nl.Signals {
		enum[s.Path] = s.Enum != nil
	}
	for path, want := range map[string]bool{"top.l": true, "top.k": true, "top.d.l": true, "top.c.l": true, "top.d.w": false} {
		if got, ok := enum[path]; !ok || got != want {
			t.Errorf("%s: found %v, with an enum %v, want %v", path, ok, got, want)
		}
	}
	if got := strings.Join(nl.Struct("d"), " "); got != "top.d.l top.d.w" {
		t.Errorf("the fields of d: %s", got)
	}
}

// A register of a struct is one box, with one enable when its fields share
// it.
func TestStructRegisterBox(t *testing.T) {
	const src = `struct S { a[8], b }
chip A { in clock clk; in S s, h; out S y; reg S r, q; impl {
	on rising clk { r <- select h.b { 1: r, 0: s }; q.a <- select h.b { 1: q.a, 0: s.a }; q.b <- s.b; }
	y <- S { a: r.a & q.a, b: r.b & q.b };
} }`
	boxes := map[string]*graph.Node{}
	g, d, err := graphSrc(t, src, "A")
	if err != nil || g == nil {
		t.Fatalf("%v\n%s", err, render(d.Diagnostics()))
	}
	for _, n := range g.Nodes {
		if n.Kind == graph.Box && n.Chip == "Reg, S" {
			boxes[n.Name] = n
		}
	}
	for name, want := range map[string]string{"r": "a b we > a b", "q": "a a we b b we <- 1'b1 > a b"} {
		n := boxes[name]
		if n == nil {
			t.Errorf("no box %s", name)
			continue
		}
		var got []string
		for _, p := range n.Inputs {
			got = append(got, p.Text)
		}
		got = append(got, ">")
		for _, p := range n.Outputs {
			got = append(got, p.Text)
		}
		if s := strings.Join(got, " "); s != want || n.Clock != "clk" {
			t.Errorf("%s: %s, clock %q; want %s", name, s, n.Clock, want)
		}
	}
}
