// Package memfile reads and writes memory files: the contents of any
// builtin.Memory, in a format chosen by the file's extension.
//
// Formats are written once, against builtin.Layout, so every format works
// with every memory: a .hex line holds one cell of Layout.Width bits, and a
// file with no @address line starts at Layout.Base. Import checks a whole
// file before it changes any cell, so a bad file changes nothing.
package memfile

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/ideras/mhdl/builtin"
	"github.com/ideras/mhdl/diag"
)

// Image is what a file holds: runs of consecutive cells, by address.
type Image []Segment

// Segment is a run of consecutive cells.
type Segment struct {
	Addr  uint64 // address of Cells[0]
	Cells []uint64
}

// Options configure the formats.
type Options struct {
	BigEndian bool // .bin only: --endian big
}

// A Format reads and writes one kind of file. It takes the cell width and
// the addresses from the memory's Layout. Decode checks everything it can
// name a line for: a cell outside the memory, a value wider than a cell, a
// cell given twice.
type Format interface {
	Decode(r io.Reader, l builtin.Layout, opt Options) (Image, error)
	Encode(w io.Writer, img Image, l builtin.Layout, opt Options) error
}

var formats = map[string]Format{}

// Register makes a format available for files with the extension ext, such
// as ".hex". It panics if the extension is taken.
func Register(ext string, f Format) {
	ext = strings.ToLower(ext)
	if _, dup := formats[ext]; dup {
		panic("memfile: format " + ext + " registered twice")
	}
	formats[ext] = f
}

// Extensions returns the extensions of every format, sorted.
func Extensions() []string {
	var exts []string
	for e := range formats {
		exts = append(exts, e)
	}
	sort.Strings(exts)
	return exts
}

// ForPath returns the format of a file, from its extension.
func ForPath(path string) (Format, error) {
	ext := strings.ToLower(filepath.Ext(path))
	if f, ok := formats[ext]; ok {
		return f, nil
	}
	known := strings.Join(Extensions(), " or ")
	if ext == "" {
		return nil, fmt.Errorf("'%s' has no extension: memory files are %s", path, known)
	}
	return nil, fmt.Errorf("'%s': unknown memory file format '%s': memory files are %s", path, ext, known)
}

// Error is a problem at a line of a memory file, or in the whole file when
// Line is 0.
type Error struct {
	Line int
	Msg  string
}

func (e *Error) Error() string {
	if e.Line == 0 {
		return e.Msg
	}
	return fmt.Sprintf("line %d: %s", e.Line, e.Msg)
}

func lineErr(line int, format string, args ...any) error {
	return &Error{Line: line, Msg: fmt.Sprintf(format, args...)}
}

// Import loads a file into a memory. It checks every cell of the file before
// it pokes any of them, so a file with an error changes nothing. Errors name
// the file and, where there is one, the line: "prog.hex:5: ...".
func Import(dst builtin.Loadable, path string, opt Options) error {
	f, err := ForPath(path)
	if err != nil {
		return err
	}
	file, err := os.Open(path)
	if err != nil {
		return ioError("read", path, err)
	}
	defer file.Close()
	img, err := f.Decode(file, dst.Layout(), opt)
	if err == nil {
		err = Load(dst, img)
	}
	if err != nil {
		return located(path, err)
	}
	return nil
}

// Export writes count cells of src, from the cell at address from, to a
// file in the format of its extension. count 0 means every cell from there
// to the end.
func Export(src builtin.Memory, path string, from uint64, count int, opt Options) error {
	f, err := ForPath(path)
	if err != nil {
		return err
	}
	img, err := Snapshot(src, from, count)
	if err != nil {
		return err
	}
	file, err := os.Create(path)
	if err != nil {
		return ioError("write", path, err)
	}
	if err := f.Encode(file, img, src.Layout(), opt); err != nil {
		file.Close()
		return located(path, err)
	}
	if err := file.Close(); err != nil {
		return ioError("write", path, err)
	}
	return nil
}

// Load checks every cell of an image against the memory, then pokes them. A
// value that a hardwired cell does not take is an error too, and undoes the
// pokes before it.
func Load(dst builtin.Loadable, img Image) error {
	l := dst.Layout()
	type poke struct {
		i int
		v uint64
	}
	var pokes []poke
	for _, seg := range img {
		for k, v := range seg.Cells {
			addr := seg.Addr + uint64(k)*stride(l)
			i, err := l.CellIndex(addr)
			if err != nil {
				return err
			}
			if !builtin.Fits(v, l.Width) {
				return fmt.Errorf("the value 0x%x at address %s does not fit in a cell of %s", v, l.FormatAddr(addr), diag.Count(l.Width, "bit"))
			}
			pokes = append(pokes, poke{i, v})
		}
	}
	old := make([]uint64, len(pokes))
	for k, p := range pokes {
		old[k] = dst.Peek(p.i)
		if !builtin.Put(dst, p.i, p.v) {
			for j := k - 1; j >= 0; j-- {
				dst.Poke(pokes[j].i, old[j])
			}
			return fmt.Errorf("the cell at address %s is hardwired to %d, so it cannot take the value 0x%x", l.FormatAddr(l.Addr(p.i)), old[k], p.v)
		}
	}
	return nil
}

// Snapshot returns count cells of a memory from the cell at address from;
// count 0 means every cell from there to the end.
func Snapshot(src builtin.Memory, from uint64, count int) (Image, error) {
	l := src.Layout()
	first, err := l.CellIndex(from)
	if err != nil {
		return nil, err
	}
	if count == 0 {
		count = l.Depth - first
	}
	if count < 0 || count > l.Depth-first {
		return nil, fmt.Errorf("%d cells from address %s go past the end of the memory (%s)", count, l.FormatAddr(from), l.Bounds())
	}
	cells := make([]uint64, count)
	for k := range cells {
		cells[k] = src.Peek(first + k)
	}
	return Image{{Addr: from, Cells: cells}}, nil
}

func stride(l builtin.Layout) uint64 {
	if l.Stride == 0 {
		return 1
	}
	return l.Stride
}

func located(path string, err error) error {
	var le *Error
	if errors.As(err, &le) && le.Line > 0 {
		return fmt.Errorf("%s:%d: %s", path, le.Line, le.Msg)
	}
	return fmt.Errorf("%s: %v", path, err)
}

func ioError(op, path string, err error) error {
	return fmt.Errorf("cannot %s '%s': %v", op, path, OSError(err))
}

// OSError is what a message says of an error of the system: the same words
// on every system for a missing file and a forbidden one, which Windows
// words its own way, and the error without its path otherwise.
func OSError(err error) error {
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return errors.New("no such file or directory")
	case errors.Is(err, fs.ErrPermission):
		return errors.New("permission denied")
	}
	var pe *os.PathError
	if errors.As(err, &pe) {
		return pe.Err
	}
	return err
}
