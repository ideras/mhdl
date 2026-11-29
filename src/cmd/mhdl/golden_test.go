package main

import (
	"flag"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

var update = flag.Bool("update", false, "rewrite the .golden files of examples/checks")

// commandLine is the command a check file documents, run from the
// repository root: "//   mhdl check examples/checks/e060_not_allowed.hdl --allow Nand".
var commandLine = regexp.MustCompile(`(?m)^//   mhdl (.+)$`)

// TestGolden runs the command of every file in examples/checks and compares
// what it prints on stderr, diagnostics with their source line, caret and
// help line, with the file's .golden file. A file that prints nothing has no
// .golden file. make golden rewrites them (in src/, go test ./cmd/mhdl
// -run TestGolden -update).
func TestGolden(t *testing.T) {
	t.Chdir("../../..")
	files, _ := filepath.Glob("examples/checks/*.hdl")
	if len(files) < 20 {
		t.Fatalf("found %d check files", len(files))
	}
	for _, name := range files {
		src, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		name = filepath.ToSlash(name) // as the command lines write it, on Windows too
		args := []string{"check", name}
		if m := commandLine.FindStringSubmatch(string(src)); m != nil {
			args = strings.Fields(m[1])
		}
		if !strings.Contains(strings.Join(args, " "), name) {
			t.Errorf("%s: its command does not name it: mhdl %s", name, strings.Join(args, " "))
			continue
		}
		_, _, errOut := mhdl(args...)
		golden := strings.TrimSuffix(name, ".hdl") + ".golden"
		if *update {
			if errOut == "" {
				os.Remove(golden)
			} else if err := os.WriteFile(golden, []byte(errOut), 0o644); err != nil {
				t.Fatal(err)
			}
			continue
		}
		want, err := os.ReadFile(golden)
		if err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		if errOut != string(want) {
			t.Errorf("mhdl %s:\n%s\nwant (%s):\n%s", strings.Join(args, " "), errOut, golden, want)
		}
	}
}

// A file saved with CRLF line ends, as Windows editors save it, gives the
// same diagnostics as with LF: the same lines, columns, carets and help.
func TestCRLF(t *testing.T) {
	t.Chdir("../../..")
	for _, name := range []string{"examples/checks/e032_unknown_name.hdl", "examples/checks/e001_missing_semicolon.hdl"} {
		src, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		crlf := filepath.Join(t.TempDir(), filepath.Base(name))
		os.WriteFile(crlf, []byte(strings.ReplaceAll(string(src), "\n", "\r\n")), 0o644)
		_, _, want := mhdl("check", name)
		_, _, got := mhdl("check", crlf)
		if got = strings.ReplaceAll(got, crlf, name); got != want {
			t.Errorf("%s with CRLF:\n%s\nwith LF:\n%s", name, got, want)
		}
	}
}
