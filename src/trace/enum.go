package trace

import (
	"fmt"
	"strings"

	"github.com/ideras/mhdl/elab"
)

// EnumFilter returns a translate filter file of GTKWave for the values of e:
// a line for each value, as GTKWave shows it in hex, its default for a bus,
// and its name.
func EnumFilter(e *elab.Enum) string {
	var b strings.Builder
	for _, m := range e.Members {
		fmt.Fprintf(&b, "%0*X %s\n", (e.Width+3)/4, m.Value, m.Name)
	}
	return b.String()
}
