package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func write(t *testing.T, dir, name, src string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func mhdl(args ...string) (code int, stdout, stderr string) {
	var out, errOut strings.Builder
	code = run(args, &out, &errOut)
	return code, out.String(), errOut.String()
}

func TestCheckOK(t *testing.T) {
	dir := t.TempDir()
	a := write(t, dir, "not.hdl", "chip Not2 { in a; out y; impl { Nand(a <- a, b <- a, y -> y); } }\n")
	code, out, errOut := mhdl("check", a)
	if code != 0 || out != "" || errOut != "" {
		t.Errorf("exit %d, stdout %q, stderr %q", code, out, errOut)
	}
}

func TestCheckSyntaxError(t *testing.T) {
	dir := t.TempDir()
	a := write(t, dir, "a.hdl", "chip A {\n    impl {\n        Nand(a <- x, y -> y)\n    }\n}\n")
	code, out, errOut := mhdl("check", a)
	want := a + ":3:29: error[E001]: expected ';' after connection list\n" +
		"    3 |         Nand(a <- x, y -> y)\n" +
		"      |                             ^\n"
	if code != 2 || out != "" || errOut != want {
		t.Errorf("exit %d, stdout %q\nstderr:\n%s\nwant:\n%s", code, out, errOut, want)
	}
}

func TestCheckJSON(t *testing.T) {
	dir := t.TempDir()
	a := write(t, dir, "a.hdl", "chip A { impl { Mux<8> m(a <- 0, b <- x, sel <- s, y -> y); } }")
	code, out, _ := mhdl("check", "--json", a)
	if code != 2 {
		t.Errorf("exit %d", code)
	}
	var r jsonResult
	if err := json.Unmarshal([]byte(out), &r); err != nil {
		t.Fatalf("bad JSON %q: %v", out, err)
	}
	if r.OK || len(r.Errors) != 1 || r.Errors[0].Code != "E023" || r.Errors[0].Line != 1 || r.Errors[0].Col != 31 {
		t.Errorf("result = %+v", r)
	}

	b := write(t, dir, "b.hdl", "chip B { impl { } }")
	code, out, _ = mhdl("check", b, "--json")
	if code != 0 || !strings.Contains(out, `"ok": true`) || !strings.Contains(out, `"errors": []`) {
		t.Errorf("exit %d, %s", code, out)
	}
}

func TestCheckLimitsErrors(t *testing.T) {
	dir := t.TempDir()
	var files []string
	for i := range 25 {
		files = append(files, write(t, dir, fmt.Sprintf("f%02d.hdl", i), "chip { }"))
	}
	code, _, errOut := mhdl(append([]string{"check"}, files...)...)
	if code != 2 || strings.Count(errOut, "error[E001]") != 20 || !strings.Contains(errOut, "5 more errors not shown") {
		t.Errorf("exit %d:\n%s", code, errOut)
	}
	// Errors are printed in the order of the files on the command line.
	if first := strings.Index(errOut, "f00.hdl"); first < 0 || first > strings.Index(errOut, "f01.hdl") {
		t.Errorf("wrong order:\n%s", errOut)
	}
}

func TestUsageErrors(t *testing.T) {
	dir := t.TempDir()
	a := write(t, dir, "a.hdl", "chip A { impl { } }")
	tests := []struct {
		args []string
		msg  string
	}{
		{nil, "usage: mhdl"},
		{[]string{"check"}, "no input files"},
		{[]string{"check", filepath.Join(dir, "missing.hdl")}, "cannot read"},
		{[]string{"check", a, "--frobnicate"}, "unknown flag '--frobnicate'"},
		{[]string{"check", a, "-Wno-E001"}, "only warnings can be hidden"},
		{[]string{"check", a, "--lib", "core"}, "'--lib' is not supported yet"},
		{[]string{"check", a, "--top=Cpu"}, "'--top' is not supported yet"},
		{[]string{"run", a}, "'run' is not implemented yet"},
		{[]string{"frob"}, "unknown command 'frob'"},
	}
	for _, tt := range tests {
		code, _, errOut := mhdl(tt.args...)
		if code != 4 || !strings.Contains(errOut, tt.msg) {
			t.Errorf("mhdl %v: exit %d, stderr %q; want 4 and %q", tt.args, code, errOut, tt.msg)
		}
	}
}

func TestFlags(t *testing.T) {
	opts, err := parseFlags([]string{"a.hdl", "-Wnone", "-Wno-W001", "-Wno-W003", "--json", "--", "-odd.hdl"})
	if err != nil {
		t.Fatal(err)
	}
	if !opts.json || !opts.noWarnings || !opts.hidden["W001"] || !opts.hidden["W003"] ||
		strings.Join(opts.files, " ") != "a.hdl -odd.hdl" {
		t.Errorf("opts = %+v", opts)
	}
	if code, out, _ := mhdl("help"); code != 0 || !strings.Contains(out, "check files...") {
		t.Errorf("help: exit %d", code)
	}
}
