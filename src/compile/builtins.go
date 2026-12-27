package compile

import (
	"fmt"
	"sort"
	"strings"

	"github.com/ideras/mhdl/builtin"
	"github.com/ideras/mhdl/lib/core"
	"github.com/ideras/mhdl/lib/mips"
)

// libraries are the built-in libraries --lib can name: a new library is one
// more entry here. defaultLibs is the --lib of a command that gives none.
var libraries = map[string]*builtin.Library{"core": core.Library, "mips": mips.Library}

const defaultLibs = "core,mips"

// libraryNames returns the names of the libraries, sorted.
func libraryNames() []string {
	names := make([]string, 0, len(libraries))
	for n := range libraries {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

// LibraryOf returns the name of a library that has the built-in chip, used
// by the design or not, or "".
func LibraryOf(chip string) string {
	for _, name := range libraryNames() {
		if libraries[name].Lookup(chip) != nil {
			return name
		}
	}
	return ""
}

// Builtins are the built-in chips a design can use.
type Builtins struct {
	Libraries []*builtin.Library
	allow     []string // when not nil, the only chips allowed
}

// Select returns the built-in chips that --lib and --allow, or a spec's
// "lib" and "allow", ask for. lib is a list with commas, "" for every
// library; a nil allow allows every chip. A name that does not exist is a
// usage error.
func Select(lib string, allow []string) (*Builtins, error) {
	if lib == "" {
		lib = defaultLibs
	}
	b := &Builtins{allow: allow}
	known := map[string]bool{}
	for _, name := range strings.Split(lib, ",") {
		l, ok := libraries[strings.TrimSpace(name)]
		if !ok {
			names := libraryNames()
			list := strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1]
			return nil, fmt.Errorf("unknown library '%s' in --lib; the libraries are %s", name, list)
		}
		b.Libraries = append(b.Libraries, l)
		for _, n := range l.Names() {
			known[n] = true
		}
	}
	for _, n := range allow {
		if !known[n] {
			return nil, fmt.Errorf("no built-in chip named '%s' in --allow", n)
		}
	}
	return b, nil
}

// Has reports whether a --top such as "ALU<32>" names a built-in chip,
// which needs no design files.
func (b *Builtins) Has(top string) bool {
	name, _, _ := strings.Cut(top, "<")
	for _, l := range b.Libraries {
		if l.Lookup(strings.TrimSpace(name)) != nil {
			return true
		}
	}
	return false
}
