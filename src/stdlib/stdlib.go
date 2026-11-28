// Package stdlib finds the std folder, where the reference chips written in
// Mini-HDL live (std/core.hdl, std/mips.hdl). It works the way gcc finds its
// standard include folders: relative to its own executable, so that an
// installed mhdl can be moved, unless an environment variable says otherwise.
//
// A design names a std file explicitly, as "std/mips.hdl", on the command line
// or in a test spec's "files". A file of that name on disk wins; only when
// there is none is the name looked up in the std folder. Nothing in the std
// folder is used unless a file names it.
package stdlib

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Prefix starts the name of a std file: "std/mips.hdl".
const Prefix = "std/"

// EnvVar names the std folder, and overrides the places next to the
// executable.
const EnvVar = "MHDL_STD"

// Dir is where std names are looked up. The zero Dir has no std folder.
type Dir struct {
	Path  string   // the std folder; "" when none was found
	Tried []string // the places looked in, for messages
	Env   bool     // Path comes from $MHDL_STD
	Off   bool     // --no-std: std names are ordinary file names
}

// Find looks for the std folder: $MHDL_STD when it is set, else the first of
// <folder of the executable>/std and <folder of the executable>/../share/mhdl/std
// that is a folder. Links to the executable are followed first, so a link in
// ~/bin to a built mhdl finds the std folder next to the real file.
func Find() Dir {
	if env := os.Getenv(EnvVar); env != "" {
		return Dir{Path: env, Tried: []string{env}, Env: true}
	}
	exe, err := os.Executable()
	if err != nil {
		return Dir{}
	}
	if real, err := filepath.EvalSymlinks(exe); err == nil {
		exe = real
	}
	return FindNear(filepath.Dir(exe))
}

// FindNear looks for the std folder next to an executable in the folder bin.
func FindNear(bin string) Dir {
	var d Dir
	for _, p := range []string{filepath.Join(bin, "std"), filepath.Join(bin, "..", "share", "mhdl", "std")} {
		p = filepath.Clean(p)
		d.Tried = append(d.Tried, p)
		if isDir(p) {
			d.Path = p
			return d
		}
	}
	return d
}

func isDir(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.IsDir()
}

// IsStd reports whether name is a std name, such as "std/mips.hdl".
func IsStd(name string) bool {
	return strings.HasPrefix(filepath.ToSlash(filepath.Clean(name)), Prefix)
}

// Usable reports whether std names are looked up in a std folder: there is
// one, and --no-std was not given.
func (d Dir) Usable() bool { return d.Path != "" && !d.Off }

// Resolve returns the file of the std folder that a std name stands for.
func (d Dir) Resolve(name string) (string, error) {
	if d.Off {
		return "", fmt.Errorf("--no-std leaves out the std folder")
	}
	if d.Path == "" {
		return "", d.missing()
	}
	if d.Env && !isDir(d.Path) {
		return "", fmt.Errorf("%s is '%s', which is not a folder", EnvVar, d.Path)
	}
	rel := strings.TrimPrefix(filepath.ToSlash(filepath.Clean(name)), Prefix)
	p := filepath.Join(d.Path, filepath.FromSlash(rel))
	if _, err := os.Stat(p); err != nil {
		names, _ := d.Files()
		if len(names) == 0 {
			return "", fmt.Errorf("the std folder %s has no file '%s'", d.Path, rel)
		}
		return "", fmt.Errorf("the std folder %s has no file '%s'; its files are %s", d.Path, rel, and(names))
	}
	return p, nil
}

func (d Dir) missing() error {
	if len(d.Tried) == 0 {
		return fmt.Errorf("no std folder; set %s", EnvVar)
	}
	return fmt.Errorf("no std folder (looked in %s); set %s", and(d.Tried), EnvVar)
}

// Files returns the std names of the .hdl files in the std folder, sorted:
// "std/core.hdl", "std/mips.hdl".
func (d Dir) Files() ([]string, error) {
	if !d.Usable() {
		return nil, nil
	}
	entries, err := os.ReadDir(d.Path)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".hdl") {
			names = append(names, Prefix+e.Name())
		}
	}
	sort.Strings(names)
	return names, nil
}

// and joins items as "a, b and c".
func and(items []string) string {
	if len(items) < 2 {
		return strings.Join(items, "")
	}
	return strings.Join(items[:len(items)-1], ", ") + " and " + items[len(items)-1]
}
