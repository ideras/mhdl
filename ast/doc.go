package ast

import "strings"

// Doc returns the documentation of a chip: the block of '//' lines directly
// above its 'chip' keyword, with no blank line between them, as in Go. The
// comment markers and one space after each are removed; a line with only
// '//' separates paragraphs. A chip with no such block has no documentation.
func (c *Chip) Doc() string {
	f := c.At.File
	if f == nil {
		return ""
	}
	pos := f.Position(c.At.Start)
	if before := f.Line(pos.Line); strings.TrimSpace(before[:min(len(before), byteCol(before, pos.Col))]) != "" {
		return "" // something precedes 'chip' on its line
	}
	var lines []string
	for n := pos.Line - 1; n >= 1; n-- {
		text, ok := lineComment(f.Line(n))
		if !ok {
			break
		}
		lines = append(lines, text)
	}
	for i, j := 0, len(lines)-1; i < j; i, j = i+1, j-1 {
		lines[i], lines[j] = lines[j], lines[i]
	}
	return strings.TrimSpace(strings.Join(lines, "\n"))
}

// Doc returns the documentation of a port line: a '//' comment after its
// ';', on the same line, as in "out carry;  // a and b".
func (p *Port) Doc() string {
	f := p.At.File
	if f == nil {
		return ""
	}
	rest := string(f.Src[p.At.End:])
	if i := strings.IndexByte(rest, '\n'); i >= 0 {
		rest = rest[:i]
	}
	text, ok := lineComment(rest)
	if !ok {
		return ""
	}
	return strings.TrimSpace(text)
}

// Synopsis returns the first sentence of a documentation text: up to the
// first period followed by a space or the end of the first paragraph.
func Synopsis(doc string) string {
	para, _, _ := strings.Cut(doc, "\n\n")
	para = strings.Join(strings.Fields(para), " ")
	if i := strings.Index(para, ". "); i >= 0 {
		return para[:i+1]
	}
	return para
}

// lineComment returns the text of a line that holds only a '//' comment,
// without the marker and one space after it.
func lineComment(line string) (string, bool) {
	t := strings.TrimSpace(line)
	if !strings.HasPrefix(t, "//") {
		return "", false
	}
	t = strings.TrimPrefix(t, "//")
	return strings.TrimRight(strings.TrimPrefix(t, " "), " \t\r"), true
}

// byteCol returns the byte offset in line of the character column col
// (starting at 1).
func byteCol(line string, col int) int {
	n := 0
	for i := range line {
		n++
		if n == col {
			return i
		}
	}
	return len(line)
}
