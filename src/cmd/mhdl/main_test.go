package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// TestMain points MHDL_STD at the repository's std folder: the test binary
// is not next to it.
func TestMain(m *testing.M) {
	if mode := os.Getenv("MHDL_TEST_FILTER"); mode != "" {
		testFilter(mode)
		return
	}
	std, err := filepath.Abs(filepath.Join("..", "..", "..", "std"))
	if err != nil {
		panic(err)
	}
	os.Setenv("MHDL_STD", std)
	os.Exit(m.Run())
}

// testFilter makes the test binary a --view program: "echo" answers each
// line with its words, "color" adds a GTKWave color, "die" stops at the
// first line, "hang" never answers.
func testFilter(mode string) {
	sc := bufio.NewScanner(os.Stdin)
	for sc.Scan() {
		w := append(strings.Fields(sc.Text()), "-", "-", "-")
		switch mode {
		case "die":
			fmt.Fprintln(os.Stderr, "oops")
			os.Exit(1)
		case "hang":
			continue
		case "color":
			fmt.Printf("?red?x%s\n", w[0])
		default:
			fmt.Printf("v=%s w=%s a=%s\n", w[0], w[1], w[2])
		}
	}
	if mode == "echo" {
		fmt.Fprintln(os.Stderr, "echo: done")
	}
	os.Exit(0)
}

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

const counter = `
chip Counter<N = 4> { in clock clk; in en; out count[N]; impl {
	const ONE = 1;
	Reg<N> r(clk <- clk, d <- next, we <- en, q -> count);
	Add<N> inc(a <- count, b <- $ONE, cin <- false, sum -> next, cout -> _);
} }
chip CountTo<N = 8, LIMIT = 3> { in clock clk; out count[N]; impl {
	${LIMIT:N} -> limit;
	Eq<N> atLimit(a <- count, b <- limit, y -> done);
	Not stop(x <- done, y -> en);
	Counter<N> c(clk <- clk, en <- en, count -> count);
	probe en;
} }`

func TestCheckOK(t *testing.T) {
	a := write(t, t.TempDir(), "c.hdl", counter)
	code, out, errOut := mhdl("check", a)
	if code != 0 || out != "" || errOut != "" {
		t.Errorf("exit %d, stdout %q, stderr %q", code, out, errOut)
	}
}

func TestCheckErrors(t *testing.T) {
	dir := t.TempDir()
	a := write(t, dir, "a.hdl", "chip A {\n    impl {\n        Nand(a <- x, y -> y)\n    }\n}\n")
	code, out, errOut := mhdl("check", a)
	want := a + ":3:29: error[E001]: expected ';' after connection list\n" +
		"    3 |         Nand(a <- x, y -> y)\n" +
		"      |                             ^\n"
	if code != 2 || out != "" || errOut != want {
		t.Errorf("exit %d, stdout %q\nstderr:\n%s\nwant:\n%s", code, out, errOut, want)
	}

	b := write(t, dir, "b.hdl", "chip B { in a[16]; out y[32]; impl { Add<32>(a <- a, b <- a, cin <- false, sum -> y, cout -> _); } }")
	code, out, _ = mhdl("check", "--json", b)
	var r struct {
		OK     bool
		Errors []struct {
			Code    string
			Line    int
			Col     int
			Message string
		}
	}
	if err := json.Unmarshal([]byte(out), &r); err != nil {
		t.Fatalf("bad JSON %q: %v", out, err)
	}
	if code != 2 || r.OK || len(r.Errors) != 2 || r.Errors[0].Code != "E020" || r.Errors[0].Col != 51 {
		t.Errorf("exit %d: %+v", code, r)
	}
}

func TestCheckWarningsAndAllow(t *testing.T) {
	dir := t.TempDir()
	a := write(t, dir, "a.hdl", "chip Not { in a; out y; impl { Nand(a <- a, b <- a, y -> y); } }\nchip W { out y; impl { wire spare; y <- '0; } }\n")
	_, _, errOut := mhdl("check", a)
	if !strings.Contains(errOut, "warning[W003]") || !strings.Contains(errOut, "warning[W001]") {
		t.Errorf("warnings missing:\n%s", errOut)
	}
	if _, _, errOut = mhdl("check", a, "-Wno-W003"); strings.Contains(errOut, "W003") || !strings.Contains(errOut, "W001") {
		t.Errorf("-Wno-W003:\n%s", errOut)
	}
	if code, _, errOut := mhdl("check", a, "-Wnone"); code != 0 || errOut != "" {
		t.Errorf("-Wnone: exit %d\n%s", code, errOut)
	}
	b := write(t, dir, "b.hdl", "chip B { in a; out y; impl { Not(x <- a, y -> y); } }")
	if code, _, errOut := mhdl("check", b, "--allow", "Nand"); code != 2 || !strings.Contains(errOut, "E060") {
		t.Errorf("--allow: exit %d\n%s", code, errOut)
	}
	if code, _, errOut := mhdl("check", b, "--top", "Missing"); code != 4 || !strings.Contains(errOut, "no chip named 'Missing'") {
		t.Errorf("--top Missing: exit %d\n%s", code, errOut)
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
	if first := strings.Index(errOut, "f00.hdl"); first < 0 || first > strings.Index(errOut, "f01.hdl") {
		t.Errorf("wrong order:\n%s", errOut)
	}
}

func TestRun(t *testing.T) {
	a := write(t, t.TempDir(), "c.hdl", counter)
	code, out, errOut := mhdl("run", a, "--top", "CountTo", "--table")
	want := "cycle   count  en\n" +
		"0       0x00   1\n" +
		"1       0x01   1\n" +
		"2       0x02   1\n" +
		"3       0x03   0\n"
	if code != 0 || out != want || !strings.Contains(errOut, "fixed point after 4 cycles") {
		t.Errorf("exit %d\nstdout:\n%s\nwant:\n%s\nstderr: %s", code, out, want, errOut)
	}
	// Without --table, only the last row.
	if _, out, _ := mhdl("run", a, "--top", "CountTo"); out != "cycle   count  en\n3       0x03   0\n" {
		t.Errorf("last row:\n%s", out)
	}
	// --set on an input, --until, and the cycle ceiling.
	code, out, errOut = mhdl("run", a, "--top", "Counter<4>", "--set", "en=1", "--until", "count==5")
	if code != 0 || !strings.HasSuffix(out, "5       1   0x5\n") || !strings.Contains(errOut, "count==5 after 6 cycles") {
		t.Errorf("until: exit %d\n%s%s", code, out, errOut)
	}
	if code, _, errOut = mhdl("run", a, "--top", "Counter<4>", "--set", "en=1", "--cycles", "7"); code != 3 || !strings.Contains(errOut, "cycle ceiling of 7") {
		t.Errorf("ceiling: exit %d %s", code, errOut)
	}
	// --set on a register cell.
	if _, out, _ = mhdl("run", a, "--top", "CountTo", "--set", "top.c.r=3"); !strings.Contains(out, "0       0x03   0") {
		t.Errorf("set cell:\n%s", out)
	}
	// --cycles 0 settles a combinational chip once.
	b := write(t, t.TempDir(), "x.hdl", "chip X { in a[4], b[4]; out y[4]; impl { Xor<4>(a <- a, b <- b, y -> y); } }")
	if code, out, _ = mhdl("run", b, "--cycles", "0", "--set", "a=0x3", "--set", "b=0x5"); code != 0 || !strings.Contains(out, "0       0x3  0x5  0x6") {
		t.Errorf("cycles 0: exit %d\n%s", code, out)
	}
	for _, args := range [][]string{
		{"run", a}, // two chips and no --top
		{"run", a, "--top", "CountTo", "--set", "nothing=1"}, // no such input
		{"run", a, "--top", "CountTo", "--until", "count=3"}, // bad --until
		{"run", b, "--set", "a=0x1F"},                        // does not fit
	} {
		if code, _, _ := mhdl(args...); code != 4 {
			t.Errorf("%v: exit %d, want 4", args, code)
		}
	}
}

// A count of one is not printed as a plural — 1 cycle, 1 bit — and a
// vector without a name is not reported as `vector "vector 1"`.
func TestSingularCounts(t *testing.T) {
	dir := t.TempDir()
	n := write(t, dir, "n.hdl", "chip N { in x; out y; impl { Not n(x <- x, y -> y); } }\n")
	if _, _, errOut := mhdl("run", n, "--set", "x=2"); !strings.Contains(errOut, "2 does not fit in 'x', which has 1 bit") {
		t.Errorf("one bit:\n%s", errOut)
	}
	c := write(t, dir, "c.hdl", counter)
	if _, _, errOut := mhdl("run", c, "--top", "Counter<4>", "--set", "en=0"); !strings.Contains(errOut, "stopped at a fixed point after 1 cycle (") {
		t.Errorf("one cycle:\n%s", errOut)
	}
	run := write(t, dir, "run.json", `{ "kind": "run", "top": "N", "files": ["n.hdl"],
		"expect": { "signals": { "y": 1 } } }`)
	if _, out, _ := mhdl("test", "--spec", run, "--json"); !strings.Contains(out, "stopped after 1 cycle (") {
		t.Errorf("run spec, one cycle:\n%s", out)
	}
	vec := write(t, dir, "vec.json", `{ "kind": "chip", "top": "N", "files": ["n.hdl"],
		"vectors": [ { "set": { "x": 2 } } ] }`)
	if _, _, errOut := mhdl("test", "--spec", vec); !strings.Contains(errOut, "vector 1: 2 does not fit in 'x', which has 1 bit") {
		t.Errorf("unnamed vector:\n%s", errOut)
	}
}

func TestTest(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "c.hdl", counter)
	pass := write(t, dir, "pass.json", `{
		"kind": "chip", "top": "Counter<4>", "files": ["c.hdl"], "lib": ["core"],
		"vectors": [
			{ "name": "starts at 0", "set": { "en": 1 }, "expect": { "count": 0 }, "tick": 15 },
			{ "name": "wraps", "expect": { "count": "0xF" }, "tick": 1 },
			{ "name": "zero again", "expect": { "count": "0b0000", "top.r.q": 0 } }
		] }`)
	if code, out, errOut := mhdl("test", "--spec", pass); code != 0 || out != "PASS  starts at 0\nPASS  wraps\nPASS  zero again\n3 passed, 0 failed\n" {
		t.Errorf("exit %d\n%s%s", code, out, errOut)
	}
	fail := write(t, dir, "fail.json", `{ "kind": "chip", "top": "Counter<4>", "files": ["c.hdl"],
		"vectors": [ { "name": "wrong", "set": { "en": 0 }, "expect": { "count": 1 } } ] }`)
	code, out, _ := mhdl("test", "--spec", fail, "--json")
	var r struct {
		OK      bool
		Passed  int
		Failed  int
		Results []struct {
			Name     string
			OK       bool
			Expected map[string]string
			Actual   map[string]string
		}
	}
	if err := json.Unmarshal([]byte(out), &r); err != nil {
		t.Fatal(err, out)
	}
	if code != 1 || r.OK || r.Failed != 1 || r.Results[0].Expected["count"] != "0x1" || r.Results[0].Actual["count"] != "0x0" {
		t.Errorf("exit %d: %+v", code, r)
	}
	runSpec := write(t, dir, "run.json", `{ "kind": "run", "top": "CountTo<8, 10>", "files": ["c.hdl"], "maxCycles": 100,
		"expect": { "state": { "top.c.r": 10 }, "signals": { "top.count": 10 } } }`)
	if code, out, _ := mhdl("test", "--spec", runSpec); code != 0 || !strings.Contains(out, "PASS  final state") {
		t.Errorf("run spec: exit %d\n%s", code, out)
	}
	ceiling := write(t, dir, "ceiling.json", `{ "kind": "run", "top": "CountTo<8, 200>", "files": ["c.hdl"], "maxCycles": 5,
		"init": { "top.c.r": 1 }, "expect": { "signals": { "count": 6 } } }`)
	if code, out, _ := mhdl("test", "--spec", ceiling); code != 1 || !strings.Contains(out, "did not stop within 5 cycles") {
		t.Errorf("ceiling: exit %d\n%s", code, out)
	}
	// -I: a spec that names a shared file without a path.
	shared := filepath.Join(dir, "shared")
	os.Mkdir(shared, 0o755)
	write(t, shared, "lib.hdl", counter)
	sub := filepath.Join(dir, "sub")
	os.Mkdir(sub, 0o755)
	incSpec := write(t, sub, "inc.json", `{ "kind": "run", "top": "CountTo<8, 2>", "files": ["lib.hdl"] }`)
	if code, _, errOut := mhdl("test", "--spec", incSpec); code != 4 || !strings.Contains(errOut, `cannot find "lib.hdl"`) {
		t.Errorf("without -I: exit %d %s", code, errOut)
	}
	if code, out, errOut := mhdl("test", "--spec", incSpec, "-I", shared); code != 0 {
		t.Errorf("-I DIR: exit %d %s%s", code, out, errOut)
	}
	if code, _, _ := mhdl("test", "--spec", incSpec, "-I"+shared); code != 0 {
		t.Errorf("-IDIR: exit %d", code)
	}
	if code, _, errOut := mhdl("check", "x.hdl", "-I", shared); code != 4 || !strings.Contains(errOut, "'-I' does not apply to mhdl check") {
		t.Errorf("-I on check: exit %d %s", code, errOut)
	}
	compileErr := write(t, dir, "err.json", `{ "kind": "chip", "top": "Missing<", "files": ["c.hdl"], "vectors": [] }`)
	write(t, dir, "bad.hdl", "chip Bad { out y; impl { } }")
	brokenSpec := write(t, dir, "broken.json", `{ "kind": "chip", "top": "Bad", "files": ["bad.hdl"], "vectors": [] }`)
	if code, out, _ := mhdl("test", "--spec", brokenSpec, "--json"); code != 2 || !strings.Contains(out, `"code": "E031"`) {
		t.Errorf("compile error: exit %d\n%s", code, out)
	}
	for _, s := range []string{
		compileErr,
		write(t, dir, "kind.json", `{ "kind": "program", "top": "Counter" }`),
		write(t, dir, "escape.json", `{ "kind": "chip", "top": "Counter", "files": ["../c.hdl"] }`),
		write(t, dir, "unknown.json", `{ "kind": "chip", "top": "Counter", "files": ["c.hdl"], "vector": [] }`),
		write(t, dir, "noinput.json", `{ "kind": "chip", "top": "Counter", "files": ["c.hdl"], "vectors": [ { "set": { "x": 1 } } ] }`),
		write(t, dir, "wide.json", `{ "kind": "chip", "top": "Counter<4>", "files": ["c.hdl"], "vectors": [ { "expect": { "count": 16 } } ] }`),
	} {
		if code, _, errOut := mhdl("test", "--spec", s); code != 4 {
			t.Errorf("%s: exit %d, want 4: %s", filepath.Base(s), code, errOut)
		}
	}
}

func TestUsageErrors(t *testing.T) {
	dir := t.TempDir()
	a := write(t, dir, "a.hdl", "chip A { out y; impl { y <- '0; } }")
	tests := []struct {
		args []string
		msg  string
	}{
		{nil, "usage: mhdl"},
		{[]string{"check"}, "no input files"},
		{[]string{"check", filepath.Join(dir, "missing.hdl")}, "cannot read"},
		{[]string{"check", a, "--frobnicate"}, "unknown flag '--frobnicate'"},
		{[]string{"check", a, "-Wno-E001"}, "only warnings can be hidden"},
		{[]string{"check", a, "--lib", "riscv"}, "unknown library 'riscv'"},
		{[]string{"check", a, "--allow", "Nnad"}, "no built-in chip named 'Nnad'"},
		{[]string{"check", a, "--table"}, "'--table' does not apply to mhdl check"},
		{[]string{"check", a, "--top"}, "'--top' needs a value"},
		{[]string{"run", a, "--cycles", "-1"}, "--cycles needs a number"},
		{[]string{"test", a}, "--spec is required"},
		{[]string{"chips", "Mux", "Not"}, "give at most one chip name"},
		{[]string{"chips", "--top", "X"}, "'--top' does not apply to mhdl chips"},
		{[]string{"frob"}, "unknown command 'frob'"},
	}
	for _, tt := range tests {
		code, _, errOut := mhdl(tt.args...)
		if code != 4 || !strings.Contains(errOut, tt.msg) {
			t.Errorf("mhdl %v: exit %d, stderr %q; want 4 and %q", tt.args, code, errOut, tt.msg)
		}
	}
	if code, out, _ := mhdl("help"); code != 0 || !strings.Contains(out, "test [files...] --spec FILE") {
		t.Errorf("help: exit %d", code)
	}
	// A test binary records no commit, so the version is "dev".
	for _, arg := range []string{"version", "--version"} {
		if code, out, _ := mhdl(arg); code != 0 || out != "mhdl dev\n" {
			t.Errorf("%s: exit %d, %q; want 0 and \"mhdl dev\\n\"", arg, code, out)
		}
	}
}

const memories = `
chip Table { in digit[4]; out seg[7]; impl {
	ROM<AW = 4, DW = 7, DEPTH = 16> table(addr <- digit, rd -> seg);
} }
chip TwoRAMs { in clock clk; in a[4]; out x[8], y[8]; impl {
	RAM<AW = 4, DW = 8, DEPTH = 16> m1(clk <- clk, addr <- a, re <- true, wd <- '0, we <- false, rd -> x);
	RAM<AW = 4, DW = 8, DEPTH = 16> m2(clk <- clk, addr <- a, re <- true, wd <- '0, we <- false, rd -> y);
} }
chip Cell { in clock clk; in a[8]; out y[8]; impl {
	RAM<AW = 8, DW = 8, DEPTH = 4, BASE = 0x10, STRIDE = 4> m(clk <- clk, addr <- a, re <- true, wd <- '0, we <- false, rd -> y);
} }`

func TestMemoryFlags(t *testing.T) {
	dir := t.TempDir()
	src := write(t, dir, "m.hdl", memories)
	hex := write(t, dir, "t.hex", "0x3F\n0x06\n@10\n0x77\n")
	code, out, errOut := mhdl("run", src, "--top", "Table", "--load", "top.table="+hex, "--set", "digit=10",
		"--cycles", "0", "--dump", "top.table@9:2")
	want := "cycle   digit  seg\n0       0xa    0x77\n\ntop.table: 2 of 16 cells of 7 bits\nw[9]   0x00\nw[10]  0x77\n"
	if code != 0 || out != want {
		t.Errorf("exit %d\nstdout:\n%s\nwant:\n%s\nstderr: %s", code, out, want, errOut)
	}
	// The address column, for a memory whose addresses are not cell numbers.
	bin := write(t, dir, "c.bin", "\x01\x02\x03\x04")
	_, out, _ = mhdl("run", src, "--top", "Cell", "--load", "top.m="+bin, "--cycles", "0", "--dump", "top.m")
	if !strings.HasSuffix(out, "top.m: 4 cells of 8 bits\n0x00000010  0x01\n0x00000014  0x02\n0x00000018  0x03\n0x0000001c  0x04\n") {
		t.Errorf("dump:\n%s", out)
	}
	// --dump PATH=FILE exports, in a form that loads back.
	exported := filepath.Join(dir, "out.hex")
	if code, _, errOut := mhdl("run", src, "--top", "Table", "--load", "top.table="+hex, "--cycles", "0", "--dump", "top.table@10:1="+exported); code != 0 {
		t.Fatalf("export: exit %d %s", code, errOut)
	}
	if got, _ := os.ReadFile(exported); string(got) != "@10\n0x77\n" {
		t.Errorf("exported:\n%s", got)
	}
	// --endian big.
	big := write(t, dir, "big.bin", "\x00\x00\x00\x2a")
	cpuish := write(t, dir, "w.hdl", `chip W { in clock clk; in a[32]; out y[32]; impl {
		DataMem<4, 0x100> m(clk <- clk, addr <- a, re <- true, wd <- '0, we <- false, rd -> y); } }`)
	if _, out, _ := mhdl("run", cpuish, "--load", "top.m="+big, "--endian", "big", "--cycles", "0", "--dump", "top.m@0x100:1"); !strings.HasSuffix(out, "0x00000100  0x0000002a\n") {
		t.Errorf("--endian big:\n%s", out)
	}

	for _, tt := range []struct {
		args []string
		msg  string
	}{
		{[]string{"--top", "Table", "--load", "top.table=" + write(t, dir, "bad.hex", "0x3F\n0xDB\n")},
			"--load top.table: " + filepath.Join(dir, "bad.hex") + ":2: '0xDB' does not fit in a cell of 7 bits"},
		{[]string{"--top", "Table", "--load", "top.nothing=" + hex},
			"--load top.nothing: 'top.nothing' is not a memory of Table (its memories: top.table (ROM))"},
		{[]string{"--top", "TwoRAMs", "--dump", "top.m3"},
			"--dump top.m3: 'top.m3' is not a memory of TwoRAMs (its memories: top.m1 (RAM), top.m2 (RAM))"},
		{[]string{"--top", "TwoRAMs", "--rom", hex}, "unknown flag '--rom'"},
		{[]string{"--top", "TwoRAMs", "--dump-regs"}, "unknown flag '--dump-regs'"},
		{[]string{"--top", "Table", "--dump", "top.table@14:3"}, "3 cells from address 14 go past the end of the memory (0 to 15)"},
		{[]string{"--top", "Table", "--dump", "top.table=out.txt"}, "unknown memory file format '.txt'"},
		{[]string{"--top", "Table", "--dump", "top.table:asm"}, "unknown view ':asm'; the views are :hex, :dec and :signed, and those of a program"},
		{[]string{"--top", "Table", "--dump", "top.table@3"}, "needs ADDR:COUNT"},
		{[]string{"--top", "Table", "--dump", "top.table@0:0"}, "COUNT must be a number of cells from 1"},
		{[]string{"--top", "Table", "--load", "top.table"}, "--load needs PATH=FILE"},
		{[]string{"--top", "Table", "--load", "top.table=" + filepath.Join(dir, "missing.hex")}, "cannot read"},
		{[]string{"--top", "Table", "--endian", "middle"}, "--endian is little or big"},
	} {
		args := append([]string{"run", src, "--cycles", "0"}, tt.args...)
		if code, _, errOut := mhdl(args...); code != 4 || !strings.Contains(errOut, tt.msg) {
			t.Errorf("%v: exit %d, stderr %q; want 4 and %q", tt.args, code, errOut, tt.msg)
		}
	}
}

func TestStrictAndBuiltinTop(t *testing.T) {
	// A built-in top needs no files; its memory is "top".
	code, out, errOut := mhdl("run", "--top", "RegFile<8, 24>", "--set", "ra1=3", "--set", "top.r[3]=0x2a", "--cycles", "0")
	if code != 0 || !strings.Contains(out, "0x2a") {
		t.Errorf("built-in top: exit %d\n%s%s", code, out, errOut)
	}
	// With 24 registers, a 5-bit read address can name a register that does
	// not exist: 0 without --strict, a runtime error with it.
	if code, _, _ := mhdl("run", "--top", "RegFile<8, 24>", "--set", "ra1=30", "--cycles", "0"); code != 0 {
		t.Errorf("without --strict: exit %d", code)
	}
	code, _, errOut = mhdl("run", "--top", "RegFile<8, 24>", "--set", "ra1=30", "--cycles", "0", "--strict")
	if code != 3 || !strings.Contains(errOut, "read of cell 30 is outside top (cells 0 to 23)") {
		t.Errorf("--strict: exit %d %s", code, errOut)
	}
	if code, _, errOut := mhdl("run", "--top", "Missing"); code != 4 || !strings.Contains(errOut, "no input files") {
		t.Errorf("no files: exit %d %s", code, errOut)
	}
}

// A hardwired cell takes only the value it holds, from every way to set it
// from outside, as from the design's own init (E053).
func TestHardwiredCell(t *testing.T) {
	dir := t.TempDir()
	a := write(t, dir, "r.hdl", `chip R { in clock clk; in a[5]; out q[32]; impl {
	RegFile<32, 32> rf(clk <- clk, ra1 <- a, ra2 <- a, wa <- a, wd <- 32'd0, we <- false, rd1 -> q, rd2 -> _);
} }`)
	bad, good := write(t, dir, "bad.hex", "5\n7\n"), write(t, dir, "good.hex", "0\n7\n")
	for _, tt := range []struct {
		args []string
		want string // "": accepted
	}{
		{[]string{"--set", "rf.r[0]=5"}, "--set rf.r[0]=5: 'rf.r[0]' is hardwired to 0, so it cannot be set to 5"},
		{[]string{"--set", "rf.r[0]=0"}, ""},
		{[]string{"--load", "rf=" + bad}, "bad.hex: the cell at address 0 is hardwired to 0, so it cannot take the value 0x5"},
		{[]string{"--load", "rf=" + good}, ""},
	} {
		code, _, errOut := mhdl(append([]string{"run", a, "--cycles", "1"}, tt.args...)...)
		if want := map[bool]int{true: 0, false: 4}[tt.want == ""]; code != want || !strings.Contains(errOut, tt.want) {
			t.Errorf("%v: exit %d %s\nwant %d %s", tt.args, code, errOut, want, tt.want)
		}
	}
	for _, tt := range []struct{ entry, want string }{
		{`"init": { "rf": { "0": 5 } }`, "init 'rf': 'top.rf.r[0]' is hardwired to 0, so it cannot be set to 5"},
		{`"init": { "rf": { "0": 0, "1": 7 } }`, ""},
		{`"load": { "rf": "bad.hex" }`, "the cell at address 0 is hardwired to 0"},
	} {
		p := write(t, dir, "s.json", `{ "kind": "chip", "top": "R", "files": ["r.hdl"], `+tt.entry+`, "vectors": [] }`)
		code, _, errOut := mhdl("test", "--spec", p)
		if want := map[bool]int{true: 0, false: 4}[tt.want == ""]; code != want || !strings.Contains(errOut, tt.want) {
			t.Errorf("%s: exit %d %s\nwant %d %s", tt.entry, code, errOut, want, tt.want)
		}
	}
}

// run --json prints its document after a syntax error too.
func TestRunJSONSyntaxError(t *testing.T) {
	a := write(t, t.TempDir(), "s.hdl", "chip {")
	code, out, errOut := mhdl("run", a, "--json")
	if code != 2 || errOut != "" || !strings.Contains(out, `"ok": false`) || !strings.Contains(out, `"code": "E001"`) {
		t.Errorf("exit %d\n%s%s", code, out, errOut)
	}
}

// An error outside the top chip stops every command.
func TestErrorOutsideTop(t *testing.T) {
	dir := t.TempDir()
	foo := "chip Foo { in a; out b; impl { b <- a; } }\n"
	a := write(t, dir, "d.hdl", counter+foo+foo)
	s := write(t, dir, "s.json", `{ "kind": "chip", "top": "Counter", "files": ["d.hdl"], "vectors": [] }`)
	for _, args := range [][]string{
		{"check", a}, {"check", a, "--top", "Counter"}, {"run", a, "--top", "Counter"},
		{"graph", a, "--top", "Counter"}, {"test", "--spec", s},
	} {
		code, out, errOut := mhdl(args...)
		if code != 2 || out != "" || strings.Count(errOut, "error[E034]") != 1 {
			t.Errorf("%v: exit %d, stdout %q, stderr %s", args, code, out, errOut)
		}
	}
	code, out, _ := mhdl("run", a, "--top", "Counter", "--json")
	var doc struct {
		OK     bool
		Errors []struct{ Code string }
	}
	if err := json.Unmarshal([]byte(out), &doc); err != nil || code != 2 || doc.OK || len(doc.Errors) != 1 || doc.Errors[0].Code != "E034" {
		t.Errorf("run --json: exit %d, %v\n%s", code, err, out)
	}
}

func TestSpecMemories(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "m.hdl", memories)
	write(t, dir, "t.hex", "0x3F\n0x06\n")
	write(t, dir, "bad.hex", "0x3F\n0xDB\n")
	pass := write(t, dir, "pass.json", `{ "kind": "chip", "top": "Table", "files": ["m.hdl"], "load": { "top.table": "t.hex" },
		"vectors": [ { "set": { "digit": 1 }, "expect": { "seg": 6 } } ] }`)
	if code, out, errOut := mhdl("test", "--spec", pass); code != 0 {
		t.Errorf("rom: exit %d\n%s%s", code, out, errOut)
	}
	outside := filepath.Join(t.TempDir(), "secret.hex")
	os.WriteFile(outside, []byte("0x01\n"), 0o644)
	for name, tt := range map[string]struct{ spec, msg string }{
		"bad file":  {`"load": { "top.table": "bad.hex" }`, "load 'top.table': " + filepath.Join(dir, "bad.hex") + ":2: '0xDB' does not fit in a cell of 7 bits"},
		"no memory": {`"load": { "top.nope": "t.hex" }`, "'top.nope' is not a memory of Table"},
		"outside":   {`"load": { "top.table": "../` + filepath.Base(filepath.Dir(outside)) + `/secret.hex" }`, "is outside the spec's directory"},
		"missing":   {`"load": { "top.table": "missing.hex" }`, `load 'top.table': cannot find "missing.hex"`},
		"old key":   {`"rom": "t.hex"`, `unknown field "rom"`},
	} {
		p := write(t, dir, "s.json", `{ "kind": "chip", "top": "Table", "files": ["m.hdl"], `+tt.spec+`, "vectors": [] }`)
		if code, _, errOut := mhdl("test", "--spec", p); code != 4 || !strings.Contains(errOut, tt.msg) {
			t.Errorf("%s: exit %d, stderr %q; want 4 and %q", name, code, errOut, tt.msg)
		}
	}
}

func TestWatch(t *testing.T) {
	a := write(t, t.TempDir(), "c.hdl", counter)
	code, out, errOut := mhdl("run", a, "--top", "CountTo", "--table", "--watch", "c.next:dec,count:signed", "--watch", "top.c.r")
	want := "cycle   count  en  c.next:dec  count:signed  c.r\n" +
		"0       0x00   1   1           0             0x00\n" +
		"1       0x01   1   2           1             0x01\n" +
		"2       0x02   1   3           2             0x02\n" +
		"3       0x03   0   4           3             0x03\n"
	if code != 0 || out != want {
		t.Errorf("exit %d\nstdout:\n%s\nwant:\n%s\nstderr: %s", code, out, want, errOut)
	}
	// A pattern; a path that matches nothing is W002, and the run goes on.
	code, out, errOut = mhdl("run", a, "--top", "CountTo", "--watch", "top.c.inc.*,top.nope")
	if code != 0 || !strings.Contains(out, "c.inc.a  c.inc.b  c.inc.cin  c.inc.sum") || strings.Contains(out, "cout") ||
		!strings.Contains(errOut, "warning[W002]: --watch 'top.nope' not found") {
		t.Errorf("exit %d\n%s%s", code, out, errOut)
	}
	if _, _, errOut := mhdl("run", a, "--top", "CountTo", "--watch", "top.nope", "-Wno-W002"); strings.Contains(errOut, "W002") {
		t.Errorf("-Wno-W002: %s", errOut)
	}
	for _, tt := range []struct {
		args []string
		msg  string
	}{
		{[]string{"run", a, "--top", "CountTo", "--watch", "count:asm"}, "unknown view ':asm'"},
		{[]string{"run", a, "--top", "CountTo", "--watch", "count:oct"}, "unknown view ':oct'"},
		{[]string{"run", a, "--top", "CountTo", "--trace-all"}, "--trace-all needs --trace FILE"},
		{[]string{"test", "--spec", "x.json", "--watch", "count"}, "--watch on mhdl test adds to the trace"},
		{[]string{"run", a, "--top", "CountTo", "--trace", filepath.Join(t.TempDir(), "no", "dir", "t.vcd")}, "--trace: cannot write"},
	} {
		if code, _, errOut := mhdl(tt.args...); code != 4 || !strings.Contains(errOut, tt.msg) {
			t.Errorf("%v: exit %d, stderr %q; want 4 and %q", tt.args, code, errOut, tt.msg)
		}
	}
}

func TestChanges(t *testing.T) {
	a := write(t, t.TempDir(), "c.hdl", counter)
	code, out, _ := mhdl("run", a, "--top", "CountTo", "--changes")
	want := "cycle 0  top.c.r  0x00 -> 0x01\ncycle 1  top.c.r  0x01 -> 0x02\ncycle 2  top.c.r  0x02 -> 0x03\n" +
		"cycle   count  en\n3       0x03   0\n"
	if code != 0 || out != want {
		t.Errorf("exit %d\n%s\nwant:\n%s", code, out, want)
	}
	// Cells: by name, by address in a word memory, by label otherwise. Loads
	// and --set are not changes.
	dir := t.TempDir()
	src := write(t, dir, "m.hdl", `chip M { in clock clk; in a[32]; out y[32]; impl {
		DataMem<4, 0x100> m(clk <- clk, addr <- a, re <- true, wd <- 32'd7, we <- true, rd -> y);
		RAM<AW = 2, DW = 4, DEPTH = 4> r(clk <- clk, addr <- a[1..0], re <- true, wd <- 4'd3, we <- true, rd -> _);
	} }`)
	_, out, _ = mhdl("run", src, "--set", "a=0x104", "--set", "top.r.w[0]=5", "--changes", "--cycles", "1")
	if !strings.HasPrefix(out, "cycle 0  top.m  0x00000104  0x00000000 -> 0x00000007\ncycle 0  top.r  w[0]  0x5 -> 0x3\n") {
		t.Errorf("changes:\n%s", out)
	}
}

func TestTrace(t *testing.T) {
	dir := t.TempDir()
	a := write(t, dir, "c.hdl", counter)
	vcd := filepath.Join(dir, "run.vcd")
	if code, _, errOut := mhdl("run", a, "--top", "CountTo", "--trace", vcd, "--watch", "c.next"); code != 0 {
		t.Fatalf("exit %d %s", code, errOut)
	}
	got, _ := os.ReadFile(vcd)
	for _, want := range []string{"$var wire 1 ! clk $end", "$var wire 8 \" count [7:0] $end", "$var wire 1 # en $end", "$scope module c $end",
		"$var wire 8 $ next [7:0] $end", "#30\n1!\nb11 \"\n0#\nb100 $\n#35\n0!\n#40\n"} {
		if !strings.Contains(string(got), want) {
			t.Errorf("no %q in:\n%s", want, got)
		}
	}
	// --trace-all records every signal and pin.
	if code, _, _ := mhdl("run", a, "--top", "CountTo", "--trace", vcd, "--trace-all"); code != 0 {
		t.Fatal(code)
	}
	if got, _ := os.ReadFile(vcd); !strings.Contains(string(got), "$scope module inc $end") || !strings.Contains(string(got), "$var wire 8 % limit [7:0] $end") {
		t.Errorf("--trace-all:\n%s", got)
	}
	// mhdl test: a time step for each vector and for each tick after the first.
	spec := write(t, dir, "s.json", `{ "kind": "chip", "top": "Counter<4>", "files": ["c.hdl"],
		"vectors": [ { "set": { "en": 1 }, "expect": { "count": 0 }, "tick": 2 }, { "expect": { "count": 2 } } ] }`)
	if code, out, errOut := mhdl("test", "--spec", spec, "--trace", vcd, "--watch", "r.d"); code != 0 {
		t.Fatalf("test: exit %d %s%s", code, out, errOut)
	}
	got, _ = os.ReadFile(vcd)
	for _, want := range []string{"$var wire 4 $ d [3:0] $end", "#0\n$dumpvars\n0!\n1\"\nb0 #\nb1 $\n$end\n#10\n1!\nb1 #\nb10 $\n#15\n0!\n#20\n1!\nb10 #\nb11 $\n#25\n0!\n#30\n"} {
		if !strings.Contains(string(got), want) {
			t.Errorf("no %q in:\n%s", want, got)
		}
	}
}

func TestRunJSON(t *testing.T) {
	dir := t.TempDir()
	a := write(t, dir, "c.hdl", counter)
	type doc struct {
		OK       bool
		Stop     string
		Cycles   int
		Period   string
		Time     string
		Error    string
		Errors   []struct{ Code string }
		Warnings []struct{ Code string }
		Signals  map[string]string
		State    map[string]any
		Rows     []struct {
			Cycle  int
			Values map[string]string
		}
		Changes []struct{ Cycle int }
	}
	parse := func(out string) doc {
		t.Helper()
		var d doc
		if err := json.Unmarshal([]byte(out), &d); err != nil {
			t.Fatalf("bad JSON %q: %v", out, err)
		}
		return d
	}
	code, out, errOut := mhdl("run", a, "--top", "CountTo", "--json", "--table", "--changes")
	d := parse(out)
	if code != 0 || errOut != "" || !d.OK || d.Stop != "fixed-point" || d.Cycles != 4 || d.Period != "10ns" || d.Time != "40ns" || d.Signals["count"] != "0x03" ||
		d.State["top.c.r"] != "0x03" || len(d.Rows) != 4 || d.Rows[2].Values["count"] != "0x02" || len(d.Changes) != 3 {
		t.Errorf("exit %d %s: %+v", code, errOut, d)
	}
	// Without --table or --watch, no rows; a runtime error is ok false.
	code, out, _ = mhdl("run", a, "--top", "CountTo<8, 200>", "--json", "--cycles", "5")
	if d := parse(out); code != 3 || d.OK || d.Stop != "cycle-limit" || d.Error != "reached the cycle ceiling of 5 (50 ns)" || d.Rows != nil {
		t.Errorf("exit %d: %+v", code, d)
	}
	// Compile errors, and warnings, as in check --json.
	b := write(t, dir, "b.hdl", "chip B { out y; impl { wire w; } }")
	code, out, _ = mhdl("run", b, "--json")
	if d := parse(out); code != 2 || d.OK || len(d.Errors) != 1 || d.Errors[0].Code != "E031" || len(d.Warnings) != 1 {
		t.Errorf("exit %d: %+v", code, d)
	}
	_, out, _ = mhdl("run", a, "--top", "CountTo", "--json", "--watch", "nope")
	if d := parse(out); len(d.Warnings) != 1 || d.Warnings[0].Code != "W002" || d.Rows == nil {
		t.Errorf("%+v", d)
	}
	// Only the memories the circuit can write, without the cells that hold 0;
	// --dump PATH goes in the document.
	src := write(t, dir, "m.hdl", memories)
	hex := write(t, dir, "t.hex", "0x3F\n0x06\n")
	_, out, _ = mhdl("run", src, "--top", "Table", "--load", "top.table="+hex, "--json", "--cycles", "0", "--dump", "top.table@0:3")
	if !strings.Contains(out, `"dumps": {
    "top.table": {
      "0": "0x3f",
      "1": "0x06",
      "2": "0x00"
    }
  }`) || strings.Contains(out, `"state"`) {
		t.Errorf("dumps:\n%s", out)
	}
}

func TestDumpViews(t *testing.T) {
	dir := t.TempDir()
	src := write(t, dir, "m.hdl", memories)
	hex := write(t, dir, "t.hex", "0x3F\n0x46\n")
	_, out, _ := mhdl("run", src, "--top", "Table", "--load", "top.table="+hex, "--cycles", "0", "--dump", "top.table:signed@0:2")
	if !strings.HasSuffix(out, "w[0]  0x3f  63\nw[1]  0x46  -58\n") {
		t.Errorf("dump:\n%s", out)
	}
	if code, _, errOut := mhdl("run", src, "--top", "Table", "--dump", "top.table:dec=x.hex"); code != 4 || !strings.Contains(errOut, "a view sets how a table prints") {
		t.Errorf("exit %d %s", code, errOut)
	}
}

// std/NAME.hdl comes from the std folder when there is no such file on
// disk, from any directory; a file on disk wins, and --no-std leaves the
// folder out.
func TestStd(t *testing.T) {
	cpu, _ := filepath.Abs("../../../examples/mips/cpu/cpu.hdl")
	spec, _ := filepath.Abs("../../../examples/mips/cpu/sum.json")
	t.Chdir(t.TempDir())
	if code, _, errOut := mhdl("check", cpu, "std/mips.hdl"); code != 0 {
		t.Errorf("check with std/mips.hdl: exit %d\n%s", code, errOut)
	}
	if code, out, errOut := mhdl("test", "--spec", spec); code != 0 || !strings.Contains(out, "1 passed") {
		t.Errorf("spec with std/mips.hdl: exit %d\n%s%s", code, out, errOut)
	}
	if code, _, errOut := mhdl("check", cpu, "std/mips.hdl", "--no-std"); code != 4 ||
		!strings.Contains(errOut, "cannot read 'std/mips.hdl': no such file or directory (--no-std leaves out the std folder)") {
		t.Errorf("--no-std: exit %d %s", code, errOut)
	}
	if code, _, errOut := mhdl("test", "--spec", spec, "--no-std"); code != 4 || !strings.Contains(errOut, "--no-std") {
		t.Errorf("spec with --no-std: exit %d %s", code, errOut)
	}
	if code, _, errOut := mhdl("check", cpu, "std/riscv.hdl"); code != 4 || !strings.Contains(errOut, "has no file 'riscv.hdl'; its files are std/core.hdl and std/mips.hdl") {
		t.Errorf("unknown std file: exit %d %s", code, errOut)
	}

	// A std/mips.hdl of the current directory wins over the std folder.
	os.Mkdir("std", 0o755)
	write(t, "std", "mips.hdl", "chip MipsControl { in op[6], funct[6]; out x; impl { x <- '0; } }")
	if code, _, errOut := mhdl("check", cpu, "std/mips.hdl"); code != 2 || !strings.Contains(errOut, "its pins are op, funct and x") {
		t.Errorf("local std/mips.hdl: exit %d %s", code, errOut)
	}

	t.Setenv("MHDL_STD", filepath.Join(t.TempDir(), "nothing"))
	os.RemoveAll("std")
	if code, _, errOut := mhdl("check", cpu, "std/mips.hdl"); code != 4 || !strings.Contains(errOut, "MHDL_STD is '") {
		t.Errorf("MHDL_STD not a folder: exit %d %s", code, errOut)
	}
}

func TestChips(t *testing.T) {
	code, out, errOut := mhdl("chips")
	for _, want := range []string{"library core\n  Nand<N = 1>", "library mips\n", "  RegFile<N = 32, NREGS = 32>  two combinational",
		"std folder ", "  std/mips.hdl\n    ALUControl", "    MipsControl                The main control unit of the single-cycle CPU.\n",
		"  ROM<AW = 32, DW = 32, DEPTH = 1024, BASE = 0, STRIDE = 1>\n                               rd is"} {
		if code != 0 || !strings.Contains(out, want) {
			t.Errorf("chips: exit %d, want %q in\n%s%s", code, want, out, errOut)
		}
	}
	if _, out, _ := mhdl("chips", "--lib", "core"); strings.Contains(out, "library mips") || !strings.Contains(out, "std/core.hdl") {
		t.Errorf("--lib core:\n%s", out)
	}
	if _, out, _ := mhdl("chips", "--no-std"); !strings.HasSuffix(out, "std folder: left out by --no-std\n") {
		t.Errorf("--no-std:\n%s", out)
	}

	want := `RegFile<N = 32, NREGS = 32>                        library mips
  two combinational read ports, one write port at the edge; register 0 is hardwired to 0
  where 1 <= N <= 64, 2 <= NREGS <= 1024
  in   clock clk
  in   ra1[clog2(NREGS)], ra2[clog2(NREGS)]
  in   wa[clog2(NREGS)], wd[N], we                 sampled at the clock edge
  out  rd1[N], rd2[N]
  is   Clocked; Memory r[32] of 32 bits with the defaults; Loadable
  use  RegFile<32, 32> rf(clk <- clk, ra1 <- rs, ra2 <- rt, wa <- wa, wd <- wb, we <- regWrite, rd1 -> rd1, rd2 -> rd2);
`
	if _, out, _ := mhdl("chips", "RegFile"); out != want {
		t.Errorf("chips RegFile:\n%s\nwant:\n%s", out, want)
	}
	details := map[string]string{
		"DataMem":     "  is   Clocked; Memory w[1024] of 32 bits with the defaults, at 0x00000000 to 0x00000ffc; Loadable\n",
		"Reg":         "  is   Clocked; Memory: one cell of 32 bits with the defaults; Loadable\n",
		"Mux":         "  in   a[N], b[N], sel\n  out  y[N]\n  is   combinational\n",
		"MipsControl": "  out  memRead                                     the read enable of DataMem: 1 for lw only\n",
		// an MHDL chip's example is made from its ports; a std chip needs its file
		"HalfAdder": "  use  HalfAdder halfAdder(a <- a, b <- b, sum -> sum, carry -> carry);\n" +
			"       with std/core.hdl: name it on the command line, or in a spec's \"files\"\n",
	}
	for name, want := range details {
		if _, out, _ := mhdl("chips", name); !strings.Contains(out, want) {
			t.Errorf("chips %s:\n%s\nwant %q", name, out, want)
		}
	}
	// A parameter with no default is written as its name in the example.
	if _, out, _ := mhdl("chips", "../../../examples/core/adders/adders.hdl", "OrTree"); !strings.Contains(out, "use  OrTree<N> orTree(x <- x, y -> y);") {
		t.Errorf("chips OrTree:\n%s", out)
	}
	if _, out, _ := mhdl("chips", "Add", "--json"); !strings.Contains(out, `"example": "Add<32> pcInc(`) {
		t.Errorf("chips Add --json:\n%s", out)
	}
	errs := map[string][]string{
		"no chip named 'Regfile'; did you mean 'RegFile'?":         {"chips", "Regfile"},
		"'RegFile' is in the mips library, which --lib leaves out": {"chips", "RegFile", "--lib", "core"},
		"no chip named 'Frobnicator'; 'mhdl chips' lists them":     {"chips", "Frobnicator"},
	}
	for msg, args := range errs {
		if code, _, errOut := mhdl(args...); code != 4 || !strings.Contains(errOut, msg) {
			t.Errorf("mhdl %v: exit %d %s; want %q", args, code, errOut, msg)
		}
	}

	_, out, _ = mhdl("chips", "--json")
	var doc struct {
		Libraries []struct {
			Library string
			Chips   []struct {
				Name   string
				Memory *struct{ Depth, Width int }
			}
		}
		Std struct {
			Folder string
			Files  []struct{ File string }
		}
	}
	if err := json.Unmarshal([]byte(out), &doc); err != nil || len(doc.Libraries) != 2 || len(doc.Std.Files) != 2 || doc.Std.Folder == "" {
		t.Fatalf("chips --json: %v\n%s", err, out)
	}
	for _, c := range doc.Libraries[1].Chips {
		if c.Name == "RegFile" && (c.Memory == nil || c.Memory.Depth != 32 || c.Memory.Width != 32) {
			t.Errorf("RegFile memory: %+v", c.Memory)
		}
	}

	// The chips of a file, with their doc comments.
	dir := t.TempDir()
	f := write(t, dir, "my.hdl", `// Adds one. Wraps around.
chip Inc<N = 8> {
    in  x[N];  // the value
    out y[N];
    impl { Add<N> a(a <- x, b <- $N, cin <- false, sum -> y, cout -> _); }
}`)
	if _, out, _ := mhdl("chips", f); out != f+"\n  Inc<N = 8>  Adds one.\n" {
		t.Errorf("chips my.hdl:\n%s", out)
	}
	if _, out, _ := mhdl("chips", f, "Inc"); !strings.Contains(out, "  Adds one. Wraps around.\n  in   x[N]                                        the value\n  out  y[N]\n") {
		t.Errorf("chips my.hdl Inc:\n%s", out)
	}
	if code, _, errOut := mhdl("chips", write(t, dir, "bad.hdl", "chip {")); code != 2 || !strings.Contains(errOut, "E001") {
		t.Errorf("syntax error: exit %d %s", code, errOut)
	}
}

// --view NAME=COMMAND: a program prints the values of a column or a dump.
func TestView(t *testing.T) {
	dir := t.TempDir()
	c := write(t, dir, "c.hdl", counter)
	m := write(t, dir, "m.hdl", memories)
	hex := write(t, dir, "t.hex", "0x3F\n0x46\n")
	prog := "'" + os.Args[0] + "'"

	t.Setenv("MHDL_TEST_FILTER", "echo")
	code, out, errOut := mhdl("run", c, "--top", "CountTo", "--view", "v="+prog, "--watch", "count:v", "--table")
	if code != 0 || !strings.Contains(out, "count:v") || !strings.Contains(out, "v=03 w=8 a=-") {
		t.Errorf("watch: exit %d\n%s%s", code, out, errOut)
	}
	if !strings.Contains(errOut, "the program of --view v wrote:\necho: done\n") {
		t.Errorf("the program's stderr is not shown:\n%s", errOut)
	}
	_, out, _ = mhdl("run", m, "--top", "Table", "--load", "top.table="+hex, "--cycles", "0", "--view", "v="+prog, "--dump", "top.table:v@0:2")
	if !strings.HasSuffix(out, "w[0]  0x3f  v=3f w=7 a=00000000\nw[1]  0x46  v=46 w=7 a=00000001\n") {
		t.Errorf("dump:\n%s", out)
	}
	// --json prints bits, so it starts no program.
	if code, _, errOut := mhdl("run", c, "--top", "CountTo", "--view", "v=/nonexistent/prog", "--watch", "count:v", "--json"); code != 0 {
		t.Errorf("--json: exit %d %s", code, errOut)
	}

	t.Setenv("MHDL_TEST_FILTER", "color")
	if _, out, _ := mhdl("run", c, "--top", "CountTo", "--view", "v="+prog, "--watch", "count:v"); !strings.Contains(out, "x03") || strings.Contains(out, "?red?") {
		t.Errorf("color prefix:\n%s", out)
	}

	viewTimeout = 200 * time.Millisecond
	defer func() { viewTimeout = 5 * time.Second }()
	fails := map[string]string{
		"die":  "--view v: the program stopped before it answered '00 8'",
		"hang": "--view v: the program gave no answer to '00 8' in 200ms",
	}
	for mode, msg := range fails {
		t.Setenv("MHDL_TEST_FILTER", mode)
		code, _, errOut := mhdl("run", c, "--top", "CountTo", "--view", "v="+prog, "--watch", "count:v")
		if code != 4 || !strings.Contains(errOut, msg) {
			t.Errorf("%s: exit %d %s; want 4 and %q", mode, code, errOut, msg)
		}
		if mode == "die" && !strings.Contains(errOut, "wrote:\noops\n") {
			t.Errorf("die: stderr not shown: %s", errOut)
		}
	}

	errs := map[string][]string{
		"--view v: cannot start '/nonexistent/prog'": {"--view", "v=/nonexistent/prog", "--watch", "count:v"},
		"':dec' is a view of mhdl":                   {"--view", "dec=x", "--watch", "count"},
		"a view name has letters":                    {"--view", "1v=x", "--watch", "count"},
		"--view v: no command after '='":             {"--view", "v=", "--watch", "count"},
		"--view v: a ' is not closed":                {"--view", "v='x y", "--watch", "count"},
		"--view v is given twice":                    {"--view", "v=x", "--view", "v=y"},
		"--view needs NAME=COMMAND":                  {"--view", "v"},
	}
	for msg, args := range errs {
		args = append([]string{"run", c, "--top", "CountTo"}, args...)
		if code, _, errOut := mhdl(args...); code != 4 || !strings.Contains(errOut, msg) {
			t.Errorf("mhdl %v: exit %d %s; want %q", args, code, errOut, msg)
		}
	}
	if code, _, errOut := mhdl("test", "--spec", "x.json", "--watch", "count:v", "--trace", "t.vcd"); code != 4 ||
		!strings.Contains(errOut, "unknown view ':v'; the views are :hex, :dec and :signed\n") {
		t.Errorf("a view on test: exit %d %s", code, errOut)
	}
	if got, _ := splitCommand(`python3 "my disasm.py" -x C:\tools\a.exe`); strings.Join(got, "|") != `python3|my disasm.py|-x|C:\tools\a.exe` {
		t.Errorf("splitCommand: %q", got)
	}
}

// --drive changes inputs during a run, --period sets the time, and the clock
// is the tool's: --set, --drive and --until cannot name it, and tables
// leave it out.
func TestDriveAndPeriod(t *testing.T) {
	dir := t.TempDir()
	a := write(t, dir, "c.hdl", counter)
	code, out, errOut := mhdl("run", a, "--top", "Counter", "--drive", "en=0:1, 30ns:0", "--table")
	if code != 0 || !strings.HasPrefix(out, "cycle   en  count\n0       1   0x0\n") || !strings.Contains(out, "3       0   0x3\n") ||
		errOut != "mhdl run: stopped at a fixed point after 4 cycles (40 ns)\n" {
		t.Errorf("--drive: exit %d\n%s%s", code, out, errOut)
	}
	if _, _, errOut := mhdl("run", a, "--top", "Counter", "--drive", "en=0:1,4:0", "--period", "2.5ns"); errOut != "mhdl run: stopped at a fixed point after 5 cycles (12.5 ns)\n" {
		t.Errorf("--period: %s", errOut)
	}
	vcd := filepath.Join(dir, "p.vcd")
	if code, _, errOut := mhdl("run", a, "--top", "Counter", "--drive", "en=0:1,2:0", "--period", "500ps", "--trace", vcd, "--watch", "clk"); code != 0 || errOut != "mhdl run: stopped at a fixed point after 3 cycles (1.5 ns)\n" {
		t.Fatalf("trace: exit %d %s", code, errOut)
	}
	if got, _ := os.ReadFile(vcd); !strings.Contains(string(got), "$timescale 1ps $end") || !strings.Contains(string(got), "#500\n1!\n") {
		t.Errorf("trace with 500ps:\n%s", got)
	}
	_, out, _ = mhdl("run", a, "--top", "Counter", "--drive", "en=0:1,2:0", "--json", "--period", "1us")
	if !strings.Contains(out, `"period": "1us"`) || !strings.Contains(out, `"time": "3us"`) {
		t.Errorf("--json:\n%s", out)
	}
	// --until takes a cell as well as a signal.
	if code, _, errOut := mhdl("run", a, "--top", "Counter", "--set", "en=1", "--until", "r==5"); code != 0 || !strings.Contains(errOut, "after 6 cycles") {
		t.Errorf("--until with a cell: exit %d %s", code, errOut)
	}
	// Watching the clock: a warning without a trace, and no column.
	code, out, errOut = mhdl("run", a, "--top", "Counter", "--cycles", "1", "--watch", "clk,r.clk")
	if code != 0 || strings.Contains(out, "clk") || strings.Count(errOut, "warning[W002]: --watch '") != 2 || !strings.Contains(errOut, "is the clock, which has no value during a cycle") {
		t.Errorf("--watch clk: exit %d\n%s%s", code, out, errOut)
	}
	for _, tt := range []struct {
		args []string
		want string
	}{
		{[]string{"--set", "clk=1"}, "--set clk=1: 'clk' is the clock of Counter<4>: the tool drives it, one rising edge per cycle, and --period sets the length of a cycle"},
		{[]string{"--drive", "clk=0:1"}, "--drive clk: 'clk' is the clock of Counter<4>"},
		{[]string{"--until", "clk==1"}, "--until: 'clk' is the clock, which has no value during a cycle"},
		{[]string{"--until", "count==16"}, "--until: 16 does not fit in 'count', which has 4 bits"},
		{[]string{"--drive", "en=0:1", "--drive", "top.en=3:0"}, "--drive top.en: 'en' is driven twice"},
		{[]string{"--drive", "en=15ns:1"}, "--drive en: '15ns' is inside cycle 1, which runs from 10 ns to 20 ns"},
		{[]string{"--drive", "en=0:1", "--set", "en=1"}, "--drive en: --set also gives 'en'"},
		{[]string{"--drive", "en=0:1", "--drive", "en=3:0"}, "--drive en: 'en' is driven twice"},
		{[]string{"--drive", "count=0:1"}, "--drive count: 'count' is not an input of Counter<4>"},
		{[]string{"--drive", "en=0:1,20:0", "--cycles", "20"}, "--drive en: '20' is cycle 20, but the run stops at its ceiling of 20 cycles (--cycles)"},
		{[]string{"--drive", "en=0:1,1:0", "--cycles", "0"}, "--drive en: '1' is cycle 1, but a run of 0 cycles only settles the logic once (--cycles)"},
		{[]string{"--drive", "en"}, "--drive: needs NAME=TIME:VALUE"},
		{[]string{"--period", "10"}, "--period: '10' has no unit: write it as 10ns"},
		{[]string{"--until", "nope==1"}, "--until: 'nope' is neither a signal nor a memory cell of Counter<4>"},
		{[]string{"--set", "en=1", "--set", "top.en=0"}, "--set top.en=0: 'top.en' is given twice, also as 'en'"},
		{[]string{"--set", "r.we=1"}, "--set r.we=1: 'r.we' is neither an input of the top chip nor a memory cell"},
		{[]string{"--set", "inc.cout=1"}, "--set inc.cout=1: 'inc.cout' is neither an input of the top chip nor a memory cell"},
	} {
		code, _, errOut := mhdl(append([]string{"run", a, "--top", "Counter"}, tt.args...)...)
		if code != 4 || !strings.Contains(errOut, tt.want) {
			t.Errorf("%v: exit %d %s\nwant %s", tt.args, code, errOut, tt.want)
		}
	}
	// Without a clock, a pin connected to _ is not taken for one.
	noClock := write(t, dir, "n.hdl", "chip N { in a; out y; impl { Add<1> s(a <- a, b <- a, cin <- false, sum -> y, cout -> _); } }")
	if code, _, errOut := mhdl("run", noClock, "--set", "s.cout=1", "--cycles", "0"); code != 4 || strings.Contains(errOut, "clock") {
		t.Errorf("--set on a discarded pin: exit %d %s", code, errOut)
	}
	// A run test reports the time; a chip test cannot set the clock.
	spec := write(t, dir, "r.json", `{ "kind": "run", "top": "Counter", "files": ["c.hdl"], "period": "1ns",
		"drive": { "en": { "0": 1, "3ns": 0 } }, "expect": { "signals": { "count": 3 } } }`)
	if code, out, errOut := mhdl("test", "--spec", spec, "--json"); code != 0 || !strings.Contains(out, `"message": "stopped after 4 cycles (4 ns)"`) {
		t.Errorf("run test: exit %d\n%s%s", code, out, errOut)
	}
}

// --color always paints mhdl chips and the diagnostics, and changes nothing
// else: without its escape sequences the text is that of --color never, so
// every column lines up. Output that is not a terminal has no colors.
func TestColors(t *testing.T) {
	ansi := regexp.MustCompile("\x1b\\[[0-9;]*m")
	bad := "../../../examples/checks/e032_unknown_name.hdl"
	warn := "../../../examples/checks/w001_unused_wire.hdl"
	for _, args := range [][]string{
		{"chips"}, {"chips", "RegFile"}, {"chips", "Mux"}, {"chips", "MipsControl"}, {"chips", "HalfAdder"},
		{"chips", "../../../examples/core/adders/adders.hdl"}, {"check", bad, warn},
	} {
		_, plainOut, plainErr := mhdl(append(args, "--color", "never")...)
		_, colorOut, colorErr := mhdl(append(args, "--color", "always")...)
		if !strings.Contains(colorOut+colorErr, "\x1b[") {
			t.Errorf("mhdl %v --color always: no colors", args)
		}
		if got := ansi.ReplaceAllString(colorOut, ""); got != plainOut {
			t.Errorf("mhdl %v: the colored output reads otherwise:\n%s\nwant:\n%s", args, got, plainOut)
		}
		if got := ansi.ReplaceAllString(colorErr, ""); got != plainErr {
			t.Errorf("mhdl %v: the colored diagnostics read otherwise:\n%s\nwant:\n%s", args, got, plainErr)
		}
		if _, out, errOut := mhdl(args...); out != plainOut || errOut != plainErr {
			t.Errorf("mhdl %v: colors without a terminal", args)
		}
	}
	_, _, errOut := mhdl("check", bad, "--color", "always")
	for _, want := range []string{"\x1b[1;31merror[E032]:\x1b[0m", "\x1b[1;32mhelp:\x1b[0m"} {
		if !strings.Contains(errOut, want) {
			t.Errorf("colored diagnostic %q has no %q", errOut, want)
		}
	}
	if code, _, errOut := mhdl("chips", "--color", "sometimes"); code != 4 || !strings.Contains(errOut, "--color takes auto, always, never") {
		t.Errorf("--color sometimes: exit %d %s", code, errOut)
	}
}
