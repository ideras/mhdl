package spec

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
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
	if err := os.Symlink(filepath.Join(outside, "secret.hdl"), filepath.Join(root, "mips/cpu/link.hdl")); err != nil {
		t.Fatal(err)
	}
	spec := write(t, filepath.Join(root, "mips/cpu/sum.json"), `{ "kind": "run", "top": "Cpu" }`)
	t.Chdir(root)

	f, err := Load(spec, nil)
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
		if err != nil || !strings.HasSuffix(got, want) {
			t.Errorf("Path(%q) = %q, %v; want ...%s", p, got, err, want)
		}
	}
	bad := map[string]string{
		"/etc/passwd": "is an absolute path",
		"missing.hdl": "cannot find",
		"link.hdl":    "is outside", // a link that leads outside
		"../../../" + filepath.Base(outside) + "/secret.hdl": "",
	}
	for p, want := range bad {
		if _, err := f.Path(p); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("Path(%q) = %v; want an error containing %q", p, err, want)
		}
	}

	// From another directory, "../common" leaves every allowed directory...
	t.Chdir(filepath.Join(root, "mips/cpu"))
	f, _ = Load(spec, nil)
	if _, err := f.Path("../common/control.hdl"); err == nil || !strings.Contains(err.Error(), "is outside") {
		t.Errorf("../common from mips/cpu: %v", err)
	}
	// ... unless -I allows it; -I is also searched for plain names.
	f, _ = Load(spec, []string{filepath.Join(root, "mips/common")})
	if _, err := f.Path("../common/control.hdl"); err != nil {
		t.Errorf("../common with -I: %v", err)
	}
	if got, err := f.Path("control.hdl"); err != nil || !strings.HasSuffix(got, "mips/common/control.hdl") {
		t.Errorf("control.hdl through -I: %q %v", got, err)
	}
	// "files" are checked when the spec is loaded.
	bad2 := write(t, filepath.Join(root, "mips/cpu/bad.json"), `{ "kind": "run", "top": "Cpu", "files": ["nope.hdl"] }`)
	if _, err := Load(bad2, nil); err == nil || !strings.Contains(err.Error(), `cannot find "nope.hdl"`) {
		t.Errorf("Load: %v", err)
	}
}

func TestValues(t *testing.T) {
	dir := t.TempDir()
	p := write(t, filepath.Join(dir, "v.json"), `{ "kind": "chip", "top": "X", "vectors": [
		{ "set": { "a": 10, "b": "0x0A", "c": "0b1010", "d": "1_0", "e": "0x_A" } } ] }`)
	f, err := Load(p, nil)
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range f.Vectors[0].Set {
		if v.V != 10 {
			t.Errorf("%s = %d", k, v.V)
		}
	}
	for _, src := range []string{`-1`, `1.5`, `"ten"`, `true`} {
		p := write(t, filepath.Join(dir, "bad.json"), `{ "kind": "chip", "top": "X", "vectors": [ { "set": { "a": `+src+` } } ] }`)
		if _, err := Load(p, nil); err == nil {
			t.Errorf("%s accepted", src)
		}
	}
}
