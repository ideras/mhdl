// Package source holds Mini-HDL source files and the positions in them that
// diagnostics point at.
package source

import (
	"bytes"
	"fmt"
	"sort"
	"strings"
	"unicode/utf8"
)

// bom is the UTF-8 byte order mark, which Windows editors and PowerShell's
// Out-File write at the start of a file.
var bom = []byte("\xEF\xBB\xBF")

// TrimBOM returns src without a leading UTF-8 byte order mark. The lexer, the
// .hex reader and spec.Load use it, so every text file the tool reads may
// start with one.
func TrimBOM(src []byte) []byte { return bytes.TrimPrefix(src, bom) }

// File is one source file. Offsets into it are byte offsets.
type File struct {
	Name  string
	Src   []byte
	lines []int // byte offset at which each line starts
}

// NewFile returns a File for src. The name is what diagnostics print.
func NewFile(name string, src []byte) *File {
	f := &File{Name: name, Src: src, lines: []int{0}}
	for i, b := range src {
		if b == '\n' {
			f.lines = append(f.lines, i+1)
		}
	}
	return f
}

// Position is a place in a file as people read it. Line and Col start at 1,
// and Col counts characters, not bytes.
type Position struct {
	File string
	Line int
	Col  int
}

func (p Position) String() string {
	return fmt.Sprintf("%s:%d:%d", p.File, p.Line, p.Col)
}

// Position returns the line and column of byte offset off.
func (f *File) Position(off int) Position {
	off = max(0, min(off, len(f.Src)))
	line := sort.Search(len(f.lines), func(i int) bool { return f.lines[i] > off }) - 1
	col := utf8.RuneCount(f.Src[f.lines[line]:off]) + 1
	return Position{File: f.Name, Line: line + 1, Col: col}
}

// LineCount returns the number of lines in the file.
func (f *File) LineCount() int { return len(f.lines) }

// Line returns the text of line n (starting at 1), without its line ending.
func (f *File) Line(n int) string {
	if n < 1 || n > len(f.lines) {
		return ""
	}
	start, end := f.lines[n-1], len(f.Src)
	if n < len(f.lines) {
		end = f.lines[n] - 1
	}
	return strings.TrimSuffix(string(f.Src[start:end]), "\r")
}

// Span is the range of bytes [Start, End) in File. The zero Span points
// nowhere.
type Span struct {
	File       *File
	Start, End int
}

// IsValid reports whether the span points into a file.
func (s Span) IsValid() bool { return s.File != nil }

// Position returns where the span starts.
func (s Span) Position() Position {
	if s.File == nil {
		return Position{}
	}
	return s.File.Position(s.Start)
}

// EndPosition returns where the span ends: the place just after its last
// character.
func (s Span) EndPosition() Position {
	if s.File == nil {
		return Position{}
	}
	return s.File.Position(s.End)
}

// Text returns the source text the span covers.
func (s Span) Text() string {
	if s.File == nil {
		return ""
	}
	return string(s.File.Src[s.Start:s.End])
}

// To returns the span from the start of s to the end of t.
func (s Span) To(t Span) Span { return Span{File: s.File, Start: s.Start, End: t.End} }

func (s Span) String() string { return s.Position().String() }
