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

var expectLine = regexp.MustCompile(`(?m)^// expect: (\S+)`)

// Chips that come in step 2 of the build plan.
var later = []string{"RegFile", "RAM", "ROM", "InstrMem", "DataMem", "ALU"}

func needsLater(src string) bool {
	for _, c := range later {
		if regexp.MustCompile(`\b` + c + `\b[<\s(]`).MatchString(src) {
			return true
		}
	}
	return false
}

// Each file in examples/checks reports the code its first line expects, and
// the ok_ files report no errors.
func TestCheckExamples(t *testing.T) {
	files, _ := filepath.Glob("../examples/checks/*.hdl")
	if len(files) < 15 {
		t.Fatalf("found %d files", len(files))
	}
	for _, name := range files {
		src, _ := os.ReadFile(name)
		if needsLater(string(src)) {
			t.Logf("%s: skipped until step 2", filepath.Base(name))
			continue
		}
		m := expectLine.FindStringSubmatch(string(src))
		if m == nil {
			t.Errorf("%s: no expect line", name)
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

// The core examples and the reference control unit check cleanly.
func TestCoreExamples(t *testing.T) {
	sets := [][]string{
		{"../examples/core/gates/gates.hdl", "../examples/core/gates/gates_bench.hdl"},
		{"../examples/core/adders/adders.hdl"},
		{"../examples/core/parts/parts.hdl"},
		{"../examples/core/counter/counter.hdl"},
		{"../examples/core/shiftreg/shiftreg.hdl"},
		{"../examples/mips/common/control.hdl"},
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
