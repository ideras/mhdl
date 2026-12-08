package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGraph(t *testing.T) {
	dir := t.TempDir()
	adders := write(t, dir, "adders.hdl", `
chip Half { in a, b; out sum, carry; impl { Xor x(a <- a, b <- b, y -> sum); And c(a <- a, b <- b, y -> carry); } }
chip Wide<N = 4> { in a[N], b[N]; out y[N]; impl { y <- a + b; } }`)
	count := write(t, dir, "count.hdl", `
chip Count { in clock clk; in en; out q[4]; reg n[4]; impl {
	wire unused;
	unused <- en;
	on rising clk { n <- select en { 1: n + 'd1, 0: n }; }
	q <- n;
} }`)
	bad := write(t, dir, "bad.hdl", "chip Bad { in a; out y; impl { y <- nope; } }")

	// The diagram goes to the standard output, and a warning to stderr.
	code, out, errOut := mhdl("graph", count)
	if code != 0 || !strings.HasPrefix(out, "// Count, drawn by mhdl graph.") || !strings.Contains(out, "digraph \"Count\" {") ||
		!strings.Contains(out, "<b>n + 'd1</b>") || !strings.HasSuffix(out, "}\n") {
		t.Errorf("graph count.hdl: exit %d\n%s", code, out)
	}
	if !strings.Contains(errOut, "[W001]") || strings.Contains(out, "W001") {
		t.Errorf("graph count.hdl: the warning is not on stderr only: %q", errOut)
	}
	if code, _, errOut := mhdl("graph", count, "-Wnone"); code != 0 || errOut != "" {
		t.Errorf("graph -Wnone: exit %d, %q", code, errOut)
	}

	// --top chooses a chip, with its generic arguments.
	if code, out, _ := mhdl("graph", adders, "--top", "Wide<8>"); code != 0 || !strings.Contains(out, `digraph "Wide<8>"`) ||
		!strings.Contains(out, "Add&lt;8&gt;") {
		t.Errorf("graph --top Wide<8>: exit %d\n%s", code, out)
	}
	// A std chip.
	if code, out, _ := mhdl("graph", "std/core.hdl", "--top", "FullAdder"); code != 0 || !strings.Contains(out, "HalfAdder") {
		t.Errorf("graph std/core.hdl: exit %d\n%s", code, out)
	}

	// -o writes the file, and nothing else.
	file := filepath.Join(dir, "half.dot")
	code, out, errOut = mhdl("graph", adders, "--top", "Half", "-o", file)
	dot, err := os.ReadFile(file)
	if code != 0 || out != "" || errOut != "" || err != nil || !strings.Contains(string(dot), `digraph "Half"`) {
		t.Errorf("graph -o: exit %d, %q %q, %v\n%s", code, out, errOut, err, dot)
	}

	// A compile error prints its diagnostics and no diagram.
	code, out, errOut = mhdl("graph", bad, "-o", filepath.Join(dir, "bad.dot"))
	if _, err := os.Stat(filepath.Join(dir, "bad.dot")); code != 2 || out != "" || !strings.Contains(errOut, "[E032]") || err == nil {
		t.Errorf("graph bad.hdl: exit %d, %q %q", code, out, errOut)
	}

	for _, tc := range []struct {
		args []string
		msg  string
	}{
		{[]string{"graph"}, "no input files"},
		{[]string{"graph", adders}, "--top is required: the files define Half, Wide"},
		{[]string{"graph", adders, "--top", "Add"}, "'Add' is a built-in chip, whose behavior is written in Go: it has no circuit to draw"},
		{[]string{"graph", adders, "--top", "Hlaf"}, "no chip named 'Hlaf'; did you mean 'Half'?"},
		{[]string{"graph", adders, "--top", "Half", "-o", filepath.Join(dir, "no", "such", "dir.dot")}, "cannot write"},
		{[]string{"graph", adders, "--top", "Half", "-o"}, "'-o' needs a value"},
		{[]string{"graph", adders, "--json"}, "'--json' does not apply to mhdl graph"},
		{[]string{"check", adders, "-o", "x.dot"}, "'-o' does not apply to mhdl check"},
	} {
		code, out, errOut := mhdl(tc.args...)
		if code != 4 || out != "" || !strings.Contains(errOut, tc.msg) {
			t.Errorf("mhdl %v: exit %d, stdout %q, stderr %q; want 4 and %q", tc.args, code, out, errOut, tc.msg)
		}
	}
	if code, out, _ := mhdl("help"); code != 0 || !strings.Contains(out, "graph files... [--top NAME]") || !strings.Contains(out, "-o FILE") {
		t.Errorf("help does not list graph: exit %d", code)
	}
}
