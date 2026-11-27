package stdlib

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The std folder of a built checkout is next to the executable, and that of
// an installed bin/mhdl is in ../share/mhdl/std.
func TestFindNear(t *testing.T) {
	root := t.TempDir()
	bin := filepath.Join(root, "bin")
	os.MkdirAll(bin, 0o755)
	if d := FindNear(bin); d.Path != "" || len(d.Tried) != 2 {
		t.Errorf("no std folder: %+v", d)
	}
	installed := filepath.Join(root, "share", "mhdl", "std")
	os.MkdirAll(installed, 0o755)
	if d := FindNear(bin); d.Path != installed {
		t.Errorf("installed: %q, want %q", d.Path, installed)
	}
	checkout := filepath.Join(bin, "std")
	os.MkdirAll(checkout, 0o755)
	if d := FindNear(bin); d.Path != checkout {
		t.Errorf("next to the executable: %q, want %q", d.Path, checkout)
	}
}

func TestFindEnv(t *testing.T) {
	t.Setenv(EnvVar, "/somewhere/std")
	if d := Find(); d.Path != "/somewhere/std" || !d.Env {
		t.Errorf("Find with %s: %+v", EnvVar, d)
	}
}

func TestResolve(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "mips.hdl"), nil, 0o644)
	os.WriteFile(filepath.Join(dir, "core.hdl"), nil, 0o644)
	os.WriteFile(filepath.Join(dir, "notes.txt"), nil, 0o644)
	d := Dir{Path: dir}
	if p, err := d.Resolve("std/mips.hdl"); err != nil || p != filepath.Join(dir, "mips.hdl") {
		t.Errorf("Resolve = %q, %v", p, err)
	}
	if files, _ := d.Files(); strings.Join(files, " ") != "std/core.hdl std/mips.hdl" {
		t.Errorf("Files = %v", files)
	}
	errs := map[string]Dir{
		"its files are std/core.hdl and std/mips.hdl":                          d,
		"no std folder (looked in /a/std and /b/std); set MHDL_STD":            {Tried: []string{"/a/std", "/b/std"}},
		"--no-std leaves out the std folder":                                   {Path: dir, Off: true},
		"MHDL_STD is '" + filepath.Join(dir, "x") + "', which is not a folder": {Path: filepath.Join(dir, "x"), Env: true},
	}
	for want, d := range errs {
		if _, err := d.Resolve("std/riscv.hdl"); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%+v: %v; want %q", d, err, want)
		}
	}
	for name, want := range map[string]bool{"std/mips.hdl": true, "./std/mips.hdl": true, "mips.hdl": false, "lib/std/x.hdl": false} {
		if IsStd(name) != want {
			t.Errorf("IsStd(%q) = %v", name, !want)
		}
	}
}
