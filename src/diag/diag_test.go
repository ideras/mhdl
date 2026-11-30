package diag

import (
	"strings"
	"testing"

	"github.com/ideras/mhdl/source"
)

// The example from "Errors and diagnostics" in the language spec.
func TestWriteMatchesSpec(t *testing.T) {
	src := strings.Repeat("\n", 13) +
		"    ALU<32> alu(a <- rd1, b <- imm, shamt <- shamt, op <- aluCtl, y -> aluY, zero -> zero);\n"
	f := source.NewFile("cpu.hdl", []byte(src))
	start := strings.Index(src, "imm")
	d := Errorf("E020", source.Span{File: f, Start: start, End: start + 3},
		"width mismatch on pin 'b' of ALU<32>: expected 32 bits, got 16 (signal 'imm')").
		WithHelp("widen 'imm' with SignExt<16, 32>")

	want := "cpu.hdl:14:32: error[E020]: width mismatch on pin 'b' of ALU<32>: expected 32 bits, got 16 (signal 'imm')\n" +
		"   14 |     ALU<32> alu(a <- rd1, b <- imm, shamt <- shamt, op <- aluCtl, y -> aluY, zero -> zero);\n" +
		"      |                                ^^^\n" +
		"  help: widen 'imm' with SignExt<16, 32>\n"
	var b strings.Builder
	if err := Write(&b, d); err != nil {
		t.Fatal(err)
	}
	if b.String() != want {
		t.Errorf("got:\n%s\nwant:\n%s", b.String(), want)
	}
}

func TestWriteKeepsTabsAndClampsCarets(t *testing.T) {
	f := source.NewFile("a.hdl", []byte("\tx y;\n"))
	// An empty span still gets one caret; tabs before it are kept.
	d := Warningf("W001", source.Span{File: f, Start: 3, End: 3}, "wire 'y' is never used")
	var b strings.Builder
	Write(&b, d)
	want := "a.hdl:1:4: warning[W001]: wire 'y' is never used\n" +
		"    1 | \tx y;\n" +
		"      | \t  ^\n"
	if b.String() != want {
		t.Errorf("got:\n%q\nwant:\n%q", b.String(), want)
	}

	// A span that runs past the end of its line stops at the line's end.
	d = Errorf("E001", source.Span{File: f, Start: 1, End: 6}, "x")
	b.Reset()
	Write(&b, d)
	if !strings.Contains(b.String(), "      | \t^^^^\n") {
		t.Errorf("carets not clamped:\n%s", b.String())
	}
}

func TestListAndRecord(t *testing.T) {
	a := source.NewFile("a.hdl", []byte("abc\ndef\n"))
	b := source.NewFile("b.hdl", []byte("x\n"))
	l := List{
		Warningf("W001", source.Span{File: b, Start: 0, End: 1}, "w"),
		Errorf("E001", source.Span{File: a, Start: 5, End: 6}, "late"),
		Errorf("E002", source.Span{File: a, Start: 1, End: 2}, "early"),
	}
	l.Sort()
	if l[0].Code != "E002" || l[1].Code != "E001" || l[2].Code != "W001" {
		t.Errorf("sort order: %s %s %s", l[0].Code, l[1].Code, l[2].Code)
	}
	if !l.HasErrors() || (List{l[2]}).HasErrors() {
		t.Error("HasErrors")
	}
	r := l[1].Record()
	if r != (Record{Code: "E001", File: "a.hdl", Line: 2, Col: 2, EndLine: 2, EndCol: 3, Message: "late"}) {
		t.Errorf("record = %+v", r)
	}
}

// A diagnostic about the command line has no position.
func TestNoPosition(t *testing.T) {
	var b strings.Builder
	Write(&b, Warningf("W002", source.Span{}, "'top.alu.carry' not found"))
	if got := b.String(); got != "warning[W002]: 'top.alu.carry' not found\n" {
		t.Errorf("got %q", got)
	}
}

func TestCount(t *testing.T) {
	for _, tt := range []struct {
		n          int
		noun, want string
	}{
		{0, "bit", "0 bits"}, {1, "bit", "1 bit"}, {2, "bit", "2 bits"},
		{1, "cycle", "1 cycle"}, {1, "more error", "1 more error"}, {3, "more error", "3 more errors"},
	} {
		if got := Count(tt.n, tt.noun); got != tt.want {
			t.Errorf("Count(%d, %q) = %q, want %q", tt.n, tt.noun, got, tt.want)
		}
	}
}

func TestHolds(t *testing.T) {
	for _, tt := range []struct {
		n    int
		want string
	}{
		{1, "1 bit holds 0 to 1"}, {2, "2 bits hold 0 to 3"}, {8, "8 bits hold 0 to 255"},
		{64, "64 bits hold 0 to 18446744073709551615"},
	} {
		if got := Holds(tt.n); got != tt.want {
			t.Errorf("Holds(%d) = %q, want %q", tt.n, got, tt.want)
		}
	}
}
