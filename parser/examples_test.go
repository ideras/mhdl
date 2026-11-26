package parser

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ideras/mhdl/source"
)

// Every example file in the repository parses. The only diagnostic allowed is
// the E023 that checks/e023_bare_integer.hdl exists to produce; every other
// expected error in examples/checks needs name lookup, so the checker reports
// it later. Printing a file and parsing the result gives the same text again.
func TestExamplesParse(t *testing.T) {
	var files []string
	for _, root := range []string{"../examples", "../vscode-extension"} {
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
		want := ""
		if filepath.Base(name) == "e023_bare_integer.hdl" {
			want = "E023"
		}
		if got := codesOf(diags); got != want {
			t.Errorf("%s: diagnostics %q, want %q: %v", name, got, want, diags)
			continue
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
