package elab

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/ideras/mhdl/ast"
	"github.com/ideras/mhdl/builtin"
	"github.com/ideras/mhdl/diag"
	"github.com/ideras/mhdl/lib/core"
	"github.com/ideras/mhdl/lib/mips"
	"github.com/ideras/mhdl/parser"
	"github.com/ideras/mhdl/source"
)

// checkFiles parses and checks files the way `mhdl check` does without
// --top: every chip whose generics all have defaults.
func checkFiles(t *testing.T, names ...string) diag.List {
	t.Helper()
	var files []*ast.File
	var all diag.List
	for _, name := range names {
		src, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		f, diags := parser.ParseFile(source.NewFile(name, src))
		files = append(files, f)
		all = append(all, diags...)
	}
	if all.HasErrors() {
		return all
	}
	d := New(files, Options{Libraries: []*builtin.Library{core.Library, mips.Library}})
	for _, top := range d.DefaultTops() {
		if _, err := d.Netlist(top); err != nil {
			t.Fatal(err)
		}
	}
	return append(all, d.Diagnostics()...)
}

var (
	expectLine  = regexp.MustCompile(`(?m)^// expect: (\S+)`)
	commandLine = regexp.MustCompile(`(?m)^//   mhdl (.+)$`)
)

// Each file in examples/checks reports the code its first line expects, and
// the ok_ files report no errors.
func TestCheckExamples(t *testing.T) {
	files, _ := filepath.Glob("../../examples/checks/*.hdl")
	if len(files) < 15 {
		t.Fatalf("found %d files", len(files))
	}
	for _, name := range files {
		src, _ := os.ReadFile(name)
		m := expectLine.FindStringSubmatch(string(src))
		if m == nil {
			t.Errorf("%s: no expect line", name)
			continue
		}
		if m := commandLine.FindStringSubmatch(string(src)); m != nil && len(strings.Fields(m[1])) != 2 {
			// A command with flags or more files, such as --allow or
			// std/mips.hdl, or a problem found when the chips are built,
			// such as an init outside its memory: TestGolden in cmd/mhdl
			// runs it.
			continue
		}
		if strings.Contains(string(src), "memories need more than") {
			// The storage budget is checked when the chips are built, after
			// elaboration: TestStorageBudget in sim tests it.
			continue
		}
		diags := checkFiles(t, name)
		t.Logf("%s:\n%s", filepath.Base(name), render(diags))
		codes := codes(diags)
		switch want := m[1]; {
		case want == "ok":
			if diags.HasErrors() {
				t.Errorf("%s: want no errors, got:\n%s", name, render(diags))
			}
		case !strings.Contains(codes, want):
			t.Errorf("%s: want %s, got [%s]:\n%s", name, want, codes, render(diags))
		case strings.HasPrefix(want, "E") && strings.Count(codes, "E") != 1:
			t.Errorf("%s: want only %s, got [%s]:\n%s", name, want, codes, render(diags))
		}
	}
}

// The examples check cleanly, the CPU included.
func TestExamples(t *testing.T) {
	sets := [][]string{
		{"../../examples/core/gates/gates.hdl", "../../examples/core/gates/gates_bench.hdl"},
		{"../../examples/core/adders/adders.hdl"},
		{"../../examples/core/parts/parts.hdl"},
		{"../../examples/core/counter/counter.hdl"},
		{"../../examples/core/shiftreg/shiftreg.hdl"},
		{"../../std/core.hdl"},
		{"../../std/mips.hdl"},
		{"../../examples/core/sevenseg/sevenseg.hdl"},
		{"../../examples/core/memincrement/memincrement.hdl"},
		{"../../examples/core/behavioral/behavioral.hdl"},
		{"../../examples/mips/control/alucontrol.hdl"},
		{"../../examples/mips/cpu/cpu.hdl", "../../std/mips.hdl"},
		{"../../examples/mips/regfile/toy.hdl"},
		{"../../examples/mips/regfile/mipsregs.hdl"},
		{"../../examples/core/arrays/arrays.hdl"},
		{"../../examples/mips/cpu/behavioral.hdl"},
		{"../../examples/core/pipeline/pipeline.hdl"},
	}
	for _, set := range sets {
		if diags := checkFiles(t, set...); len(diags) > 0 {
			t.Errorf("%v:\n%s", set, render(diags))
		}
	}
}

func codes(l diag.List) string {
	var cs []string
	for _, d := range l {
		cs = append(cs, d.Code)
	}
	return strings.Join(cs, " ")
}

func render(l diag.List) string {
	var b strings.Builder
	for _, d := range l {
		diag.Write(&b, d)
	}
	return b.String()
}
