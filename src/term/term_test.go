package term

import (
	"bytes"
	"os"
	"testing"
)

// always and never decide alone; auto colors only a terminal, and not with
// NO_COLOR or TERM=dumb.
func TestFor(t *testing.T) {
	var buf bytes.Buffer
	if !For(&buf, "always").Enabled() || For(&buf, "never").Enabled() || For(&buf, "auto").Enabled() {
		t.Error("always, never, or auto on a buffer")
	}
	f, err := os.CreateTemp(t.TempDir(), "out")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if For(f, "").Enabled() {
		t.Error("auto colors a file")
	}
	t.Setenv("NO_COLOR", "1")
	if !For(&buf, "always").Enabled() {
		t.Error("--color always loses to NO_COLOR")
	}
	if err := CheckMode("sometimes"); err == nil || CheckMode("never") != nil {
		t.Error("CheckMode")
	}
}

func TestPaint(t *testing.T) {
	if got := On().Paint("error", Bold, Red); got != "\x1b[1;31merror\x1b[0m" {
		t.Errorf("Paint = %q", got)
	}
	if got := (Painter{}).Paint("error", Bold, Red); got != "error" {
		t.Errorf("off: %q", got)
	}
	if got := On().Paint("", Bold); got != "" {
		t.Errorf("empty text: %q", got)
	}
}
