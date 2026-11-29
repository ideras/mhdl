package parser

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ideras/mhdl/source"
)

// Every example file in the repository parses, and so do the std files. The
// only diagnostics allowed are those of the check files that exist to produce
// them (parseErrors); every other expected error in examples/checks needs
// name lookup, so the checker reports it later. Printing a file and parsing
// the result gives the same text again.
func TestExamplesParse(t *testing.T) {
	var files []string
	parseErrors := map[string]string{
		"e001_array_port.hdl":        "E001",
		"e001_clock_line.hdl":        "E001",
		"e001_expression_arrow.hdl":  "E001",
		"e001_missing_semicolon.hdl": "E001",
		"e001_mixed_operators.hdl":   "E001",
		"e001_shift_operator.hdl":    "E001",
		"e001_string_outside.hdl":    "E001",
		"e022_literal_too_big.hdl":   "E022",
		"e023_bare_integer.hdl":      "E023",
		"e023_bare_operand.hdl":      "E023",
	}
	for _, root := range []string{"../../examples", "../../std", "../../vscode-extension"} {
		filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err == nil && !d.IsDir() && strings.HasSuffix(path, ".hdl") {
				files = append(files, path)
			}
			return err
		})
	}
	if len(files) < 20 {
		t.Fatalf("found only %d example files", len(files))
	}
	for _, name := range files {
		src, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		f, diags := ParseFile(source.NewFile(name, src))
		want := parseErrors[filepath.Base(name)]
		if got := codesOf(diags); got != want {
			t.Errorf("%s: diagnostics %q, want %q: %v", name, got, want, diags)
			continue
		}
		if want == "E001" {
			continue // parsing stopped: there is no tree to print
		}
		if len(f.Chips) == 0 {
			t.Errorf("%s: no chips", name)
		}

		printed := f.String()
		f2, diags2 := ParseFile(source.NewFile(name+" (printed)", []byte(printed)))
		if got := codesOf(diags2); got != want {
			t.Errorf("%s: the printed form has diagnostics %v", name, diags2)
			continue
		}
		if again := f2.String(); again != printed {
			t.Errorf("%s: printing is not stable:\nfirst:\n%s\nsecond:\n%s", name, printed, again)
		}
	}
}
