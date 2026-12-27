package elab

import (
	"strings"
	"testing"
)

// An enum is constants: the netlist is that of the same chip with bits.
func TestEnumNetlist(t *testing.T) {
	const chip = `chip L { in clock clk; in rst, tick; in $T a$W; out $T now$W; out red; reg $T state$W; impl {
		wire $T next$W <- select state { $G: $Y, $Y: $R, _: $G };
		on rising clk { state <- select {rst, tick} { 2'b00: state, 2'b01: next, _: a }; }
		now <- state;
		red <- state == $R;
	} }`
	typed := strings.NewReplacer("$T", "Light", "$W", "", "$G", "$Light.Green", "$Y", "$Light.Yellow", "$R", "$Light.Red").Replace(chip)
	bits := strings.NewReplacer("$T ", "", "$W", "[2]", "$G", "2'd0", "$Y", "2'd1", "$R", "2'd2").Replace(chip)
	a, diags := elabSrc(t, "enum Light[2] { Green = 0, Yellow = 1, Red = 2 }\n"+typed, "L", "Mux", "Reg", "Eq")
	if len(diags) > 0 {
		t.Fatal(render(diags))
	}
	b, diags := elabSrc(t, bits, "L")
	if len(diags) > 0 {
		t.Fatal(render(diags))
	}
	if len(a.Signals) != len(b.Signals) || len(a.Nodes) != len(b.Nodes) {
		t.Fatalf("%d signals and %d nodes, want %d and %d", len(a.Signals), len(a.Nodes), len(b.Signals), len(b.Nodes))
	}
	for i, s := range a.Signals {
		// The hidden bus of an expression is named after its text.
		if w := b.Signals[i]; !s.Hidden && s.Path != w.Path || s.Width != w.Width {
			t.Errorf("signal %s of %d bits, want %s of %d", s.Path, s.Width, w.Path, w.Width)
		}
	}
	for i, n := range a.Nodes {
		w := b.Nodes[i]
		if (n.Spec == nil) != (w.Spec == nil) || n.Spec != nil && n.Spec.Name != w.Spec.Name {
			t.Errorf("node %d differs", i)
		}
	}
}

func TestEnumErrors(t *testing.T) {
	const light = "enum Light[2] { Green = 0, Yellow = 1, Red = 2 }\n"
	for _, tt := range []struct{ name, src, code, msg, help string }{
		{"two enums", light + "enum Light[1] { A = 0 }\nchip A { impl { } }", "E034", "enum 'Light' is already defined at line 1", ""},
		{"a chip after an enum", light + "chip Light { impl { } }\nchip A { impl { } }", "E034", "chip 'Light' is already defined at line 1, as an enum", ""},
		{"an enum after a chip", "chip A { impl { } }\nenum A[1] { X = 0 }", "E034", "enum 'A' is already defined at line 1, as a chip", ""},
		{"a built-in chip", "enum Add[1] { X = 0 }\nchip A { impl { } }", "E034", "enum 'Add' has the name of a built-in chip", "rename the enum"},
		{"no width", "enum L[0] { X = 0 }\nchip A { impl { } }", "E052", "the width of enum 'L' is 0", ""},
		{"too wide", "enum L[65] { X = 0 }\nchip A { impl { } }", "E052", "the width of enum 'L' is 65", ""},
		{"a width that is a name", "enum L[N] { X = 0 }\nchip A { impl { } }", "E032", "N", "sees no parameter"},
		{"the enum as a value", light + "chip A { out Light y; impl { y <- $Light; } }", "E032", "Light", "name one of its values, as in $Light.Green"},
		{"no such enum", light + "chip A { out Light y; impl { y <- $Ligt.Red; } }", "E032", "no enum named 'Ligt'", "did you mean 'Light'?"},
		{"two signals without a comma", "chip A { in a b; out y; impl { y <- '0; } }", "E032", "no enum or struct named 'a'", "separate them with a comma: 'a, b'"},
		{"another width", light + "chip A { out y[3]; impl { y <- $Light.Red; } }", "E020", "expected 3 bits, got 2 ('$Light.Red')", "the values of Light have 2 bits"},
		{"a label twice", light + "chip A { in Light a; out y; impl { y <- select a { $Light.Red: '1, 2: '0, _: '0 }; } }", "E035", "2", ""},
	} {
		_, diags := elabSrc(t, tt.src, "A")
		if len(diags) == 0 || diags[0].Code != tt.code || !strings.Contains(diags[0].Message, tt.msg) || !strings.Contains(diags[0].Help, tt.help) {
			t.Errorf("%s:\n%swant %s %q, help %q", tt.name, render(diags), tt.code, tt.msg, tt.help)
		}
	}
	// An enum with an error is reported once, not at each use.
	_, diags := elabSrc(t, "enum L[2] { A = 0, B = 9 }\nchip A { in L a; out L y; impl { y <- select a { $L.A: $L.B, _: $L.C }; } }", "A")
	if codes(diags) != "E022" {
		t.Errorf("an enum with an error: %s", render(diags))
	}
}
