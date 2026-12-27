package compile

import (
	"fmt"
	"strings"
	"testing"

	"github.com/ideras/mhdl/diag"
	"github.com/ideras/mhdl/sim"
	"github.com/ideras/mhdl/source"
)

const inverter = "chip Inv { in a; out y; impl { y <- ~a; } }\n"

// design compiles texts as the files a.hdl, b.hdl and so on.
func design(t *testing.T, lib string, texts ...string) *Design {
	t.Helper()
	b, err := Select(lib, nil)
	if err != nil {
		t.Fatal(err)
	}
	var files []*source.File
	for i, text := range texts {
		files = append(files, source.NewFile(string(rune('a'+i))+".hdl", []byte(text)))
	}
	std := source.NewFile("std/x.hdl", []byte("chip FromStd { in a; out y; impl { y <- a; } }"))
	return Files(files, b, []*source.File{std})
}

// codes lists the diagnostics as "a.hdl:1 E034".
func codes(d *Design) string {
	var out []string
	for _, x := range d.Diagnostics() {
		if x.Span.File == nil {
			out = append(out, x.Code)
			continue
		}
		out = append(out, fmt.Sprintf("%s:%d %s", x.Span.File.Name, x.Span.Position().Line, x.Code))
	}
	return strings.Join(out, ", ")
}

func TestBuild(t *testing.T) {
	d := design(t, "", inverter)
	s, err := d.Build("", sim.Options{})
	if err != nil || s == nil || s.Netlist().Top != "Inv" || codes(d) != "" {
		t.Fatalf("Inv: %v, %s", err, codes(d))
	}
	if g, err := d.Graph(""); err != nil || g == nil {
		t.Errorf("the diagram of Inv: %v", err)
	}
	if s, err := design(t, "").Build("ALU<32>", sim.Options{}); err != nil || s == nil {
		t.Errorf("a built-in top with no files: %v", err)
	}
}

// Every error stops Build and Graph, wherever it is, and Check finds it.
func TestErrorsStop(t *testing.T) {
	foo := "chip Foo { in a; out b; impl { b <- a; } }\n"
	for _, tt := range []struct {
		name, lib string
		texts     []string
		top, want string
	}{
		{"syntax", "", []string{inverter, "chip {"}, "Inv", "b.hdl:1 E001"},
		{"syntax, and nothing after it", "", []string{"chip {", foo + foo}, "", "a.hdl:1 E001"},
		{"a duplicate outside the top", "", []string{inverter + foo, foo}, "Inv", "b.hdl:1 E034"},
		{"in the top", "", []string{"chip Inv { in a; out y; impl { } }"}, "Inv", "a.hdl:1 E031"},
		{"when the chips are built", "", []string{"chip Inv { in a[2]; out y; impl {\nROM<AW = 2, DW = 1, DEPTH = 4> r(addr <- a, rd -> y);\ninit r { 9: 1 }\n} }"}, "Inv", "a.hdl:3 E053"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			d := design(t, tt.lib, tt.texts...)
			if s, err := d.Build(tt.top, sim.Options{}); s != nil || err != nil {
				t.Errorf("Build: %v, %v", s, err)
			}
			if got := codes(d); got != tt.want {
				t.Errorf("Build: %s; want %s", got, tt.want)
			}
			// Nothing is reported twice, however often it is found.
			if err := d.Check(tt.top); err != nil || codes(d) != tt.want {
				t.Errorf("Check after Build: %v, %s; want %s", err, codes(d), tt.want)
			}
			if g, err := d.Graph(tt.top); g != nil || err != nil {
				t.Errorf("Graph after Check: %v, %v", g, err)
			}
		})
	}
}

// A chip that several tops use reports a mistake once.
func TestCheckEveryTop(t *testing.T) {
	d := design(t, "", `chip T { in a[2]; out y; impl { ROM<AW = 2, DW = 1, DEPTH = 4> r(addr <- a, rd -> y); init r { 9: 1 } } }
chip A { in a[2]; out y; impl { T t(a <- a, y -> y); } }
chip B { in a[2]; out y; impl { T t(a <- a, y -> y); } }
`)
	if err := d.Check(""); err != nil || codes(d) != "a.hdl:1 E053" {
		t.Errorf("%v, %s", err, codes(d))
	}
}

func TestUsageErrors(t *testing.T) {
	d := design(t, "", inverter, "chip Two { in a; out y; impl { y <- a; } }")
	if _, err := d.Build("", sim.Options{}); err == nil || err.Error() != "--top is required: the files define Inv, Two" {
		t.Errorf("no top: %v", err)
	}
	if err := d.Check("Nope"); err == nil || !strings.Contains(err.Error(), "Nope") {
		t.Errorf("an unknown top: %v", err)
	}
	if _, err := Select("core,riscv", nil); err == nil || err.Error() != "unknown library 'riscv' in --lib; the libraries are core and mips" {
		t.Errorf("an unknown library: %v", err)
	}
	if _, err := Select("core", []string{"ALU"}); err == nil || err.Error() != "no built-in chip named 'ALU' in --allow" {
		t.Errorf("--allow with a chip of another library: %v", err)
	}
}

// Diagnostics are in the order of the files, not of their names, after
// those about no file. The help of E010 says where the chip is.
func TestDiagnosticsOrder(t *testing.T) {
	d := design(t, "core", "chip Z { in a; out y; impl {\nALU<1> x(a <- a);\ny <- a; } }", "chip Not { in a; out y; impl {\nFromStd f(a <- a, y -> y); } }")
	if err := d.Check(""); err != nil {
		t.Fatal(err)
	}
	d.Warn(diag.Warningf("W002", source.Span{}, "--watch 'x' not found"))
	if got := codes(d); got != "W002, a.hdl:2 E010, b.hdl:1 W003, b.hdl:2 E010" {
		t.Errorf("order: %s", got)
	}
	var help []string
	for _, x := range d.Diagnostics() {
		if x.Code == "E010" {
			help = append(help, x.Help)
		}
	}
	if len(help) != 2 || !strings.Contains(help[0], "the mips library, which --lib leaves out") || !strings.Contains(help[1], "std/x.hdl: name that file too") {
		t.Errorf("help: %q", help)
	}
}

func TestBuiltins(t *testing.T) {
	b, _ := Select("core", nil)
	if !b.Has("Add<8>") || b.Has("ALU<32>") || b.Has("") {
		t.Error("Has")
	}
	if LibraryOf("ALU") != "mips" || LibraryOf("Nope") != "" {
		t.Error("LibraryOf")
	}
}
