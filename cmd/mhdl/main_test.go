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

const counter = `
chip Counter<N = 4> { in en; out count[N]; impl {
	const ONE = 1;
	Reg<N> r(d <- next, we <- en, q -> count);
	Add<N> inc(a <- count, b <- $ONE, cin <- false, sum -> next, cout -> _);
} }
chip CountTo<N = 8, LIMIT = 3> { out count[N]; impl {
	${LIMIT:N} -> limit;
	Eq<N> atLimit(a <- count, b <- limit, y -> done);
	Not stop(x <- done, y -> en);
	Counter<N> c(en <- en, count -> count);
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
		{[]string{"chips"}, "'chips' is not implemented yet"},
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
}

const memories = `
chip Table { in digit[4]; out seg[7]; impl {
	ROM<AW = 4, DW = 7, DEPTH = 16> table(addr <- digit, rd -> seg);
} }
chip TwoRAMs { in a[4]; out x[8], y[8]; impl {
	RAM<AW = 4, DW = 8, DEPTH = 16> m1(addr <- a, re <- true, wd <- '0, we <- false, rd -> x);
	RAM<AW = 4, DW = 8, DEPTH = 16> m2(addr <- a, re <- true, wd <- '0, we <- false, rd -> y);
} }
chip Cell { in a[8]; out y[8]; impl {
	RAM<AW = 8, DW = 8, DEPTH = 4, BASE = 0x10, STRIDE = 4> m(addr <- a, re <- true, wd <- '0, we <- false, rd -> y);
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
	if !strings.HasSuffix(out, "top.m: 4 cells of 8 bits\n0x00000010  w[0]  0x01\n0x00000014  w[1]  0x02\n0x00000018  w[2]  0x03\n0x0000001c  w[3]  0x04\n") {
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
	cpuish := write(t, dir, "w.hdl", `chip W { in a[32]; out y[32]; impl {
		DataMem<4, 0x100> m(addr <- a, re <- true, wd <- '0, we <- false, rd -> y); } }`)
	if _, out, _ := mhdl("run", cpuish, "--load", "top.m="+big, "--endian", "big", "--cycles", "0", "--dump", "top.m@0x100:1"); !strings.HasSuffix(out, "0x00000100  w[0]  0x0000002a\n") {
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
		{[]string{"--top", "Table", "--dump", "top.table:asm"}, "the :asm view is not implemented yet; the views are :hex, :dec and :signed"},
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
		{[]string{"run", a, "--top", "CountTo", "--watch", "count:asm"}, "the :asm view is not implemented yet"},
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
	src := write(t, dir, "m.hdl", `chip M { in a[32]; out y[32]; impl {
		DataMem<4, 0x100> m(addr <- a, re <- true, wd <- 32'd7, we <- true, rd -> y);
		RAM<AW = 2, DW = 4, DEPTH = 4> r(addr <- a[1..0], re <- true, wd <- 4'd3, we <- true, rd -> _);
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
	for _, want := range []string{"$var wire 8 ! count [7:0] $end", "$var wire 1 \" en $end", "$scope module c $end",
		"$var wire 8 # next [7:0] $end", "#30\n1$\nb11 !\n0\"\nb100 #\n#35\n0$\n#40\n"} {
		if !strings.Contains(string(got), want) {
			t.Errorf("no %q in:\n%s", want, got)
		}
	}
	// --trace-all records every signal and pin.
	if code, _, _ := mhdl("run", a, "--top", "CountTo", "--trace", vcd, "--trace-all"); code != 0 {
		t.Fatal(code)
	}
	if got, _ := os.ReadFile(vcd); !strings.Contains(string(got), "$scope module inc $end") || !strings.Contains(string(got), "$var wire 8 $ limit [7:0] $end") {
		t.Errorf("--trace-all:\n%s", got)
	}
	// mhdl test: a time step for each vector and for each tick after the first.
	spec := write(t, dir, "s.json", `{ "kind": "chip", "top": "Counter<4>", "files": ["c.hdl"],
		"vectors": [ { "set": { "en": 1 }, "expect": { "count": 0 }, "tick": 2 }, { "expect": { "count": 2 } } ] }`)
	if code, out, errOut := mhdl("test", "--spec", spec, "--trace", vcd, "--watch", "r.d"); code != 0 {
		t.Fatalf("test: exit %d %s%s", code, out, errOut)
	}
	got, _ = os.ReadFile(vcd)
	for _, want := range []string{"$var wire 4 # d [3:0] $end", "#0\n$dumpvars\n0$\n1!\nb0 \"\nb1 #\n$end\n#10\n1$\nb1 \"\nb10 #\n#15\n0$\n#20\n1$\nb10 \"\nb11 #\n#25\n0$\n#30\n"} {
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
	if code != 0 || errOut != "" || !d.OK || d.Stop != "fixed-point" || d.Cycles != 4 || d.Signals["count"] != "0x03" ||
		d.State["top.c.r"] != "0x03" || len(d.Rows) != 4 || d.Rows[2].Values["count"] != "0x02" || len(d.Changes) != 3 {
		t.Errorf("exit %d %s: %+v", code, errOut, d)
	}
	// Without --table or --watch, no rows; a runtime error is ok false.
	code, out, _ = mhdl("run", a, "--top", "CountTo<8, 200>", "--json", "--cycles", "5")
	if d := parse(out); code != 3 || d.OK || d.Stop != "cycle-limit" || d.Error != "reached the cycle ceiling of 5" || d.Rows != nil {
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
	if !strings.HasSuffix(out, "w[0]  63\nw[1]  -58\n") {
		t.Errorf("dump:\n%s", out)
	}
	if code, _, errOut := mhdl("run", src, "--top", "Table", "--dump", "top.table:dec=x.hex"); code != 4 || !strings.Contains(errOut, "a view sets how a table prints") {
		t.Errorf("exit %d %s", code, errOut)
	}
}
