package trace

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/ideras/mhdl/ast"
	"github.com/ideras/mhdl/builtin"
	"github.com/ideras/mhdl/elab"
	"github.com/ideras/mhdl/lib/core"
	"github.com/ideras/mhdl/parser"
	"github.com/ideras/mhdl/sim"
	"github.com/ideras/mhdl/source"
)

const counter = `chip C { out count[2]; impl {
	Reg<2> r(d <- next, we <- true, q -> count);
	Add<2> inc(a <- count, b <- 2'd1, cin <- false, sum -> next, cout -> _);
} }`

func build(t *testing.T, src, top string) *sim.Sim {
	t.Helper()
	f, diags := parser.ParseFile(source.NewFile("t.hdl", []byte(src)))
	if len(diags) > 0 {
		t.Fatal(diags)
	}
	d := elab.New([]*ast.File{f}, elab.Options{Libraries: []*builtin.Library{core.Library}})
	nl, err := d.Netlist(top)
	if err != nil || nl == nil {
		t.Fatalf("%v %v", err, d.Diagnostics())
	}
	s, bd := sim.Build(nl, sim.Options{})
	if len(bd) > 0 {
		t.Fatal(bd)
	}
	return s
}

func watch(t *testing.T, s *sim.Sim, paths ...string) []sim.Watch {
	t.Helper()
	var out []sim.Watch
	for _, p := range paths {
		ws, err := s.Resolve(p)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, ws...)
	}
	return out
}

func record(t *testing.T, s *sim.Sim, ws []sim.Watch, cycles int) string {
	t.Helper()
	var buf bytes.Buffer
	r := NewRecorder(&buf, s, ws)
	s.Run(sim.RunOptions{MaxCycles: cycles,
		Sample: func(int) { r.Sample() }, Edge: func(int) { r.Edge() }})
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.String()
}

func TestCounterTrace(t *testing.T) {
	s := build(t, counter, "C")
	got := record(t, s, watch(t, s, "count", "top.r.q", "top.r", "count"), 3)
	// count and r.q are the same bits: one waveform, two names. The register
	// r is a one-cell memory. Values change at each rising clk; the last edge
	// (#30) shows in full.
	want := `$version mhdl $end
$comment mhdl trace of C: one cycle is 10 ns; clk rises at each clock edge $end
$timescale 1ns $end
$scope module top $end
$var wire 2 ! count [1:0] $end
$var wire 2 " r [1:0] $end
$var wire 1 # clk $end
$scope module r $end
$var wire 2 ! q [1:0] $end
$upscope $end
$upscope $end
$enddefinitions $end
#0
$dumpvars
0#
b0 !
b0 "
$end
#10
1#
b1 !
b1 "
#15
0#
#20
1#
b10 !
b10 "
#25
0#
#30
1#
b11 !
b11 "
#35
0#
`
	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
	checkVCD(t, got)
}

// A memory cell changes at the edge that writes it; a run stopped by Until
// has no edge after its last sample; a design signal named clk keeps its name.
func TestCellsAndClockName(t *testing.T) {
	src := `chip M { in a[2]; out clk[4]; impl {
		RAM<AW = 2, DW = 4, DEPTH = 4> m(addr <- a, re <- true, wd <- 4'd9, we <- true, rd -> clk);
	} }`
	s := build(t, src, "M")
	op, _ := s.Netlist().Lookup("a")
	s.Set(op, 2)
	got := record(t, s, watch(t, s, "clk", "top.m.w[2]"), 1)
	for _, want := range []string{"$var wire 4 ! clk [3:0] $end", "$var wire 4 \" w[2] [3:0] $end", "$var wire 1 # clk_ $end",
		"#0\n$dumpvars\n0#\nb0 !\nb0 \"\n$end\n#10\n1#\nb1001 !\nb1001 \"\n#15\n0#\n"} {
		if !bytes.Contains([]byte(got), []byte(want)) {
			t.Errorf("no %q in:\n%s", want, got)
		}
	}
	checkVCD(t, got)

	s = build(t, counter, "C")
	var buf bytes.Buffer
	r := NewRecorder(&buf, s, watch(t, s, "count"))
	s.Run(sim.RunOptions{MaxCycles: 10, Until: func() bool { op, _ := s.Netlist().Lookup("count"); return s.Get(op) == 1 },
		Sample: func(int) { r.Sample() }, Edge: func(int) { r.Edge() }})
	r.Close()
	if !bytes.HasSuffix(buf.Bytes(), []byte("#10\n1\"\nb1 !\n#15\n0\"\n#20\n")) {
		t.Errorf("until:\n%s", buf.String())
	}
}

func TestIDCodes(t *testing.T) {
	for n, want := range map[int]string{0: "!", 93: "~", 94: "!!", 95: "\"!", 94 + 94*94: "!!!"} {
		if got := idCode(n); got != want {
			t.Errorf("idCode(%d) = %q, want %q", n, got, want)
		}
	}
	seen := map[string]bool{}
	for n := range 20000 {
		c := idCode(n)
		if seen[c] {
			t.Fatalf("idCode(%d) = %q repeats", n, c)
		}
		seen[c] = true
	}
}

// checkVCD checks a dump with GTKWave's vcd2fst when it is installed.
func checkVCD(t *testing.T, vcd string) {
	t.Helper()
	if _, err := exec.LookPath("vcd2fst"); err != nil {
		t.Log("vcd2fst not installed: not checked with GTKWave")
		return
	}
	dir := t.TempDir()
	in := filepath.Join(dir, "t.vcd")
	os.WriteFile(in, []byte(vcd), 0o644)
	if out, err := exec.Command("vcd2fst", in, filepath.Join(dir, "t.fst")).CombinedOutput(); err != nil {
		t.Errorf("vcd2fst: %v\n%s", err, out)
	}
	if out, err := exec.Command("fst2vcd", filepath.Join(dir, "t.fst")).CombinedOutput(); err != nil {
		t.Errorf("fst2vcd: %v\n%s", err, out)
	} else {
		t.Logf("fst2vcd:\n%s", out)
	}
}
