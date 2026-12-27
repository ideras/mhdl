package spec

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ideras/mhdl/stdlib"
)

func write(t *testing.T, path, src string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// The layout of the examples: specs in a folder each, shared chips in
// common/, all under one root.
func TestPaths(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	write(t, filepath.Join(root, "mips/common/control.hdl"), "")
	write(t, filepath.Join(root, "mips/cpu/cpu.hdl"), "")
	write(t, filepath.Join(outside, "secret.hdl"), "")
	// Windows makes links only with Developer Mode or as an administrator.
	links := os.Symlink(filepath.Join(outside, "secret.hdl"), filepath.Join(root, "mips/cpu/link.hdl")) == nil
	spec := write(t, filepath.Join(root, "mips/cpu/sum.json"), `{ "kind": "run", "top": "Cpu" }`)
	t.Chdir(root)

	f, err := Load(spec, nil, stdlib.Dir{})
	if err != nil {
		t.Fatal(err)
	}
	ok := map[string]string{
		"cpu.hdl":                 "mips/cpu/cpu.hdl",
		"../common/control.hdl":   "mips/common/control.hdl", // inside the current directory
		"./../cpu/../cpu/cpu.hdl": "mips/cpu/cpu.hdl",
	}
	for p, want := range ok {
		got, err := f.Path(p)
		if err != nil || !strings.HasSuffix(got, filepath.FromSlash(want)) {
			t.Errorf("Path(%q) = %q, %v; want ...%s", p, got, err, want)
		}
	}
	bad := map[string]string{
		filepath.Join(outside, "secret.hdl"):                 "is an absolute path",
		"missing.hdl":                                        "cannot find",
		"../../../" + filepath.Base(outside) + "/secret.hdl": "",
	}
	if links {
		bad["link.hdl"] = "is outside" // a link that leads outside
	}
	for p, want := range bad {
		if _, err := f.Path(p); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("Path(%q) = %v; want an error containing %q", p, err, want)
		}
	}

	// From another directory, "../common" leaves every allowed directory...
	t.Chdir(filepath.Join(root, "mips/cpu"))
	f, _ = Load(spec, nil, stdlib.Dir{})
	if _, err := f.Path("../common/control.hdl"); err == nil || !strings.Contains(err.Error(), "is outside") {
		t.Errorf("../common from mips/cpu: %v", err)
	}
	// ... unless -I allows it; -I is also searched for plain names.
	f, _ = Load(spec, []string{filepath.Join(root, "mips/common")}, stdlib.Dir{})
	if _, err := f.Path("../common/control.hdl"); err != nil {
		t.Errorf("../common with -I: %v", err)
	}
	if got, err := f.Path("control.hdl"); err != nil || !strings.HasSuffix(got, filepath.FromSlash("mips/common/control.hdl")) {
		t.Errorf("control.hdl through -I: %q %v", got, err)
	}
	// "files" are checked when the spec is loaded.
	bad2 := write(t, filepath.Join(root, "mips/cpu/bad.json"), `{ "kind": "run", "top": "Cpu", "files": ["nope.hdl"] }`)
	if _, err := Load(bad2, nil, stdlib.Dir{}); err == nil || !strings.Contains(err.Error(), `cannot find "nope.hdl"`) {
		t.Errorf("Load: %v", err)
	}
}

// A std name in "files" is found next to the spec first, then in the std
// folder, which the limits of Path do not cover.
func TestStdFiles(t *testing.T) {
	root := t.TempDir()
	stdDir := filepath.Join(t.TempDir(), "std") // outside every allowed directory
	write(t, filepath.Join(stdDir, "mips.hdl"), "")
	write(t, filepath.Join(stdDir, "core.hdl"), "")
	spec := write(t, filepath.Join(root, "cpu/sum.json"), `{ "kind": "run", "top": "Cpu", "files": ["std/mips.hdl"] }`)
	t.Chdir(root)
	std := stdlib.Dir{Path: stdDir}

	f, err := Load(spec, nil, std)
	if err != nil {
		t.Fatal(err)
	}
	name, path, err := f.Design("std/mips.hdl")
	if err != nil || name != "std/mips.hdl" || path != filepath.Join(stdDir, "mips.hdl") {
		t.Errorf("Design = %q, %q, %v", name, path, err)
	}
	if _, err := f.Path("std/mips.hdl"); err == nil {
		t.Errorf("Path found a std file: only design files come from the std folder")
	}
	if _, _, err := f.Design("std/riscv.hdl"); err == nil || !strings.Contains(err.Error(), "its files are std/core.hdl and std/mips.hdl") {
		t.Errorf("unknown std file: %v", err)
	}

	// A file next to the spec wins.
	write(t, filepath.Join(root, "cpu/std/mips.hdl"), "")
	if name, _, err := f.Design("std/mips.hdl"); err != nil || !strings.HasSuffix(name, filepath.Join("cpu", "std", "mips.hdl")) {
		t.Errorf("local std/mips.hdl: %q %v", name, err)
	}
	os.RemoveAll(filepath.Join(root, "cpu/std"))

	// No std folder, or --no-std: the spec does not load.
	if _, err := Load(spec, nil, stdlib.Dir{Tried: []string{"/opt/mhdl/std"}}); err == nil ||
		!strings.Contains(err.Error(), "no std folder (looked in /opt/mhdl/std); set MHDL_STD") {
		t.Errorf("no std folder: %v", err)
	}
	if _, err := Load(spec, nil, stdlib.Dir{Path: stdDir, Off: true}); err == nil || !strings.Contains(err.Error(), "--no-std") {
		t.Errorf("--no-std: %v", err)
	}
}

func TestValues(t *testing.T) {
	dir := t.TempDir()
	p := write(t, filepath.Join(dir, "v.json"), `{ "kind": "chip", "top": "X", "vectors": [
		{ "set": { "a": 10, "b": "0x0A", "c": "0b1010", "d": "1_0", "e": "0x_A" } } ] }`)
	f, err := Load(p, nil, stdlib.Dir{})
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range f.Vectors[0].Set {
		if v.One.V.N != 10 {
			t.Errorf("%s = %v", k, v.One.V)
		}
	}
	for _, src := range []string{`-1`, `1.5`, `"10x"`, `true`} {
		p := write(t, filepath.Join(dir, "bad.json"), `{ "kind": "chip", "top": "X", "vectors": [ { "set": { "a": `+src+` } } ] }`)
		if _, err := Load(p, nil, stdlib.Dir{}); err == nil {
			t.Errorf("%s accepted", src)
		}
	}
}

// A key given twice in an object is an error, not the last value.
func TestKeyGivenTwice(t *testing.T) {
	for _, src := range []string{
		`"vectors": [ { "set": { "a": 1, "a": 0 } } ]`,
		`"vectors": [ { "expect": { "m": { "a": 1, "a": 0 } } } ]`,
		`"init": { "a": 1, "a": 0 }`,
		`"load": { "a": "x.hex", "a": "y.hex" }`,
	} {
		p := write(t, filepath.Join(t.TempDir(), "s.json"), `{ "kind": "chip", "top": "X", `+src+` }`)
		if _, err := Load(p, nil, stdlib.Dir{}); err == nil || !strings.Contains(err.Error(), "'a' is given twice") {
			t.Errorf("%s: %v", src, err)
		}
	}
}

// A UTF-8 byte order mark, as Windows editors and PowerShell write it, does
// not stop a spec from loading: the lexer already skips one in .hdl files.
func TestBOM(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "not.hdl"), "chip Not { in x; out y; impl { Nand(a <- x, b <- x, y -> y); } }\n")
	p := write(t, filepath.Join(dir, "bom.json"),
		"\xEF\xBB\xBF{ \"kind\": \"chip\", \"top\": \"Not\", \"files\": [\"not.hdl\"], \"vectors\": [ { \"set\": { \"x\": 0 }, \"expect\": { \"y\": 1 } } ] }\n")
	f, err := Load(p, nil, stdlib.Dir{})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if f.Kind != "chip" || f.Top != "Not" || len(f.Vectors) != 1 {
		t.Errorf("loaded %+v", f)
	}
}
