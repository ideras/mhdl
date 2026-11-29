// Package term colors the text mhdl prints, for a terminal that shows it.
//
// Colors are on when the output is a terminal, unless the environment says
// otherwise: NO_COLOR set to anything (https://no-color.org) or TERM=dumb.
// --color always and --color never override both. On Windows, the console
// must be asked to read the escape sequences, which Windows 10 and later
// can; when it cannot, colors are off.
package term

import (
	"fmt"
	"io"
	"os"
	"strings"
)

// The styles are the eight basic ANSI colors and two attributes, which read
// well on dark and light themes alike.
const (
	Bold    = "1"
	Dim     = "2"
	Red     = "31"
	Green   = "32"
	Yellow  = "33"
	Blue    = "34"
	Magenta = "35"
	Cyan    = "36"
)

// Painter colors text, or leaves it as it is when colors are off. The zero
// Painter is off.
type Painter struct{ on bool }

// On returns a Painter that colors, whatever the output is.
func On() Painter { return Painter{on: true} }

// Enabled reports whether p colors.
func (p Painter) Enabled() bool { return p.on }

// Paint returns text in the styles: Paint("error", Bold, Red).
func (p Painter) Paint(text string, styles ...string) string {
	if !p.on || text == "" || len(styles) == 0 {
		return text
	}
	return "\x1b[" + strings.Join(styles, ";") + "m" + text + "\x1b[0m"
}

// Modes are the values of --color.
var Modes = []string{"auto", "always", "never"}

// For returns the Painter of output w for a --color mode: "always",
// "never", or "auto" (or ""), which colors only a terminal that shows it.
func For(w io.Writer, mode string) Painter {
	switch mode {
	case "always":
		return On()
	case "never":
		return Painter{}
	}
	if os.Getenv("NO_COLOR") != "" || os.Getenv("TERM") == "dumb" {
		return Painter{}
	}
	f, ok := w.(*os.File)
	if !ok || !isTerminal(f) || !enable(f) {
		return Painter{}
	}
	return On()
}

// CheckMode reports whether mode is a value of --color.
func CheckMode(mode string) error {
	for _, m := range Modes {
		if mode == m {
			return nil
		}
	}
	return fmt.Errorf("--color takes %s, not '%s'", strings.Join(Modes, ", "), mode)
}

// isTerminal reports whether f is a terminal, not a file or a pipe.
func isTerminal(f *os.File) bool {
	info, err := f.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
}
