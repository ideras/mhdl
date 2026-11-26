package source

import "testing"

func TestPosition(t *testing.T) {
	f := NewFile("a.hdl", []byte("chip A {\r\n\t// é\n  impl\n"))
	tests := []struct {
		off       int
		line, col int
		lineText  string
	}{
		{0, 1, 1, "chip A {"},
		{5, 1, 6, "chip A {"},
		{10, 2, 1, "\t// é"},
		{16, 2, 6, "\t// é"}, // after 'é', which is two bytes
		{18, 3, 2, "  impl"},
		{100, 4, 1, ""}, // clamped to the end of the file
	}
	for _, tt := range tests {
		p := f.Position(tt.off)
		if p.Line != tt.line || p.Col != tt.col {
			t.Errorf("Position(%d) = %d:%d, want %d:%d", tt.off, p.Line, p.Col, tt.line, tt.col)
		}
		if got := f.Line(p.Line); got != tt.lineText {
			t.Errorf("Line(%d) = %q, want %q", p.Line, got, tt.lineText)
		}
	}
	if s := (Span{File: f, Start: 5, End: 6}); s.String() != "a.hdl:1:6" || s.Text() != "A" {
		t.Errorf("span = %s %q", s, s.Text())
	}
}
