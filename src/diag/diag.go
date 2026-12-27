// Package diag holds the errors and warnings that every stage of mhdl
// reports, and prints them in the format of the language spec:
//
//	cpu.hdl:14:32: error[E020]: width mismatch on pin 'b' of ALU<32>: expected 32 bits, got 16 (signal 'imm')
//	   14 |     ALU<32> alu(a <- rd1, b <- imm, shamt <- shamt, op <- aluCtl, y -> aluY, zero -> zero);
//	      |                                ^^^
//	  help: widen 'imm' with SignExt<16, 32>
package diag

import (
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/ideras/mhdl/source"
	"github.com/ideras/mhdl/term"
)

// Severity tells errors from warnings.
type Severity uint8

const (
	Error Severity = iota
	Warning
)

func (s Severity) String() string {
	if s == Warning {
		return "warning"
	}
	return "error"
}

// Diagnostic is one error or warning, with a stable code such as "E001".
type Diagnostic struct {
	Code     string
	Severity Severity
	Span     source.Span
	Message  string
	Help     string // optional: how to fix it
}

// Errorf returns an error diagnostic.
func Errorf(code string, span source.Span, format string, args ...any) *Diagnostic {
	return &Diagnostic{Code: code, Severity: Error, Span: span, Message: fmt.Sprintf(format, args...)}
}

// Warningf returns a warning diagnostic.
func Warningf(code string, span source.Span, format string, args ...any) *Diagnostic {
	return &Diagnostic{Code: code, Severity: Warning, Span: span, Message: fmt.Sprintf(format, args...)}
}

// WithHelp sets the help line and returns d.
func (d *Diagnostic) WithHelp(format string, args ...any) *Diagnostic {
	d.Help = fmt.Sprintf(format, args...)
	return d
}

// Error returns the first line of the printed form, so a Diagnostic can be
// used as an error.
func (d *Diagnostic) Error() string {
	if d.Span.File == nil { // about the command line, such as a --watch path
		return fmt.Sprintf("%s[%s]: %s", d.Severity, d.Code, d.Message)
	}
	return fmt.Sprintf("%s: %s[%s]: %s", d.Span.Position(), d.Severity, d.Code, d.Message)
}

// List is a list of diagnostics.
type List []*Diagnostic

// HasErrors reports whether the list holds at least one error.
func (l List) HasErrors() bool {
	for _, d := range l {
		if d.Severity == Error {
			return true
		}
	}
	return false
}

// Sort orders the list by file name, then by position.
func (l List) Sort() {
	sort.SliceStable(l, func(i, j int) bool {
		a, b := l[i].Span, l[j].Span
		an, bn := fileName(a), fileName(b)
		if an != bn {
			return an < bn
		}
		return a.Start < b.Start
	})
}

func fileName(s source.Span) string {
	if s.File == nil {
		return ""
	}
	return s.File.Name
}

// Write prints d in the format of the language spec: the message, the
// source line with a caret under the span, and the help line if there is one.
func Write(w io.Writer, d *Diagnostic) error {
	return WriteColor(w, d, term.Painter{})
}

// WriteColor is Write in colors, as gcc and Rust print diagnostics: the
// place in bold, "error" in red and "warning" in yellow, the message in
// bold, the line numbers in blue, the carets in the color of the severity,
// and "help:" in green. With the Painter off it is Write.
func WriteColor(w io.Writer, d *Diagnostic, p term.Painter) error {
	color := term.Red
	if d.Severity == Warning {
		color = term.Yellow
	}
	var b strings.Builder
	if d.Span.File != nil {
		b.WriteString(p.Paint(d.Span.Position().String()+":", term.Bold) + " ")
	}
	b.WriteString(p.Paint(fmt.Sprintf("%s[%s]:", d.Severity, d.Code), term.Bold, color) + " ")
	b.WriteString(p.Paint(d.Message, term.Bold))
	b.WriteByte('\n')
	if f := d.Span.File; f != nil {
		pos := d.Span.Position()
		text := f.Line(pos.Line)
		num := strconv.Itoa(pos.Line)
		width := max(5, len(num)+1)
		fmt.Fprintf(&b, "%s %s\n", p.Paint(fmt.Sprintf("%*s |", width, num), term.Blue), text)
		carets := strings.Repeat("^", caretLen(d.Span, text, pos.Col))
		fmt.Fprintf(&b, "%s %s%s\n", p.Paint(fmt.Sprintf("%*s |", width, ""), term.Blue), caretPad(text, pos.Col), p.Paint(carets, term.Bold, color))
	}
	if d.Help != "" {
		fmt.Fprintf(&b, "  %s %s\n", p.Paint("help:", term.Bold, term.Green), d.Help)
	}
	_, err := io.WriteString(w, b.String())
	return err
}

// caretPad returns the blanks that put a caret under column col of text.
// Tabs are kept, so the caret lines up however wide a tab is shown.
func caretPad(text string, col int) string {
	var b strings.Builder
	n := 0
	for _, r := range text {
		if n == col-1 {
			break
		}
		if r == '\t' {
			b.WriteByte('\t')
		} else {
			b.WriteByte(' ')
		}
		n++
	}
	for ; n < col-1; n++ {
		b.WriteByte(' ')
	}
	return b.String()
}

// caretLen returns how many carets to print: the characters of the span on
// its first line, and at least one.
func caretLen(s source.Span, text string, col int) int {
	rest := text
	for i := 1; i < col && rest != ""; i++ {
		_, size := utf8.DecodeRuneInString(rest)
		rest = rest[size:]
	}
	n := utf8.RuneCount(s.File.Src[s.Start:min(s.End, len(s.File.Src))])
	return max(1, min(n, utf8.RuneCountInString(rest)))
}

// Record is the JSON form of a diagnostic, as the spec's --json output
// defines it.
type Record struct {
	Code    string `json:"code"`
	File    string `json:"file"`
	Line    int    `json:"line"`
	Col     int    `json:"col"`
	EndLine int    `json:"endLine"` // where the span ends, just after its last character
	EndCol  int    `json:"endCol"`
	Message string `json:"message"`
	Help    string `json:"help"`
}

// Record returns the JSON form of d.
func (d *Diagnostic) Record() Record {
	pos, end := d.Span.Position(), d.Span.EndPosition()
	return Record{Code: d.Code, File: pos.File, Line: pos.Line, Col: pos.Col, EndLine: end.Line, EndCol: end.Col,
		Message: d.Message, Help: d.Help}
}

// Set is a list of diagnostics without duplicates: the same problem in the
// same place is reported once, however many ways lead to it.
type Set struct {
	List List
	seen map[string]bool
}

// Add adds d, unless the set has it, and returns the diagnostic to put a
// help line on. For a duplicate, that is one that reaches no list.
func (s *Set) Add(d *Diagnostic) *Diagnostic {
	key := fmt.Sprintf("%s|%p|%d|%d|%s", d.Code, d.Span.File, d.Span.Start, d.Span.End, d.Message)
	if s.seen[key] {
		return &Diagnostic{Code: d.Code, Severity: d.Severity, Span: d.Span, Message: d.Message}
	}
	if s.seen == nil {
		s.seen = map[string]bool{}
	}
	s.seen[key] = true
	s.List = append(s.List, d)
	return d
}
