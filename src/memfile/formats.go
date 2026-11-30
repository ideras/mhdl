package memfile

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/ideras/mhdl/builtin"
	"github.com/ideras/mhdl/diag"
	"github.com/ideras/mhdl/source"
)

func init() {
	Register(".hex", Hex{})
	Register(".bin", Bin{})
}

// Hex is the .hex format: text with one cell per line.
//
//   - A value is always hex, with or without 0x (MARS writes none), and may
//     use '_' separators. So "10" is sixteen, and "0b101" is 0xb101.
//   - "@ADDR" sets the address of the next cell. ADDR is a number as the
//     tool reads it everywhere: decimal, or hex with 0x. For a word memory
//     it is a byte address (@0x10010000); for a register file, a register
//     number (@28).
//   - "//" and "#" start a comment, to the end of the line.
//   - Without an @ line, the file starts at the memory's BASE.
//
// A cell outside the memory, an address between two cells, a value wider
// than a cell, a cell given twice and two values on one line are errors.
type Hex struct{}

// maxLine is the longest line Hex reads, comments included.
const maxLine = 64 << 10

// Decode reads a .hex file.
func (Hex) Decode(r io.Reader, l builtin.Layout, _ Options) (Image, error) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 4096), maxLine)
	var img Image
	next, newRun := 0, true // the index of the next cell, and whether it starts a run
	seen := map[int]int{}   // cell index -> the line that gave it
	line := 0
	for sc.Scan() {
		line++
		text := sc.Text()
		if line == 1 { // a UTF-8 byte order mark, which Windows editors write
			text = string(source.TrimBOM([]byte(text)))
		}
		text = strings.TrimSpace(stripComment(text))
		switch {
		case text == "":
			continue
		case text[0] == ':':
			return nil, lineErr(line, "this looks like Intel HEX, which mhdl does not read: write one hex value per line")
		case text[0] == '@':
			arg := strings.TrimSpace(text[1:])
			addr, err := builtin.ParseUint(arg)
			if err != nil {
				return nil, lineErr(line, "'@%s' is not an address: write a number, such as @0x00400000 or @8", arg)
			}
			i, err := l.CellIndex(addr)
			if err != nil {
				return nil, lineErr(line, "%v", err)
			}
			next, newRun = i, true
			continue
		}
		if fields := strings.Fields(text); len(fields) > 1 {
			return nil, lineErr(line, "%d values on one line: a .hex file has one value per line", len(fields))
		}
		v, err := parseHex(text, l.Width)
		if err != nil {
			return nil, lineErr(line, "%v", err)
		}
		if next >= l.Depth {
			return nil, lineErr(line, "address %s is outside the memory (%s)", l.FormatAddr(l.Addr(next)), l.Bounds())
		}
		if prev, dup := seen[next]; dup {
			return nil, lineErr(line, "the cell at address %s was already given on line %d", l.FormatAddr(l.Addr(next)), prev)
		}
		seen[next] = line
		if newRun {
			img = append(img, Segment{Addr: l.Addr(next)})
			newRun = false
		}
		img[len(img)-1].Cells = append(img[len(img)-1].Cells, v)
		next++
	}
	if err := sc.Err(); err != nil {
		if errors.Is(err, bufio.ErrTooLong) {
			return nil, lineErr(line+1, "the line is longer than %d bytes", maxLine)
		}
		return nil, err
	}
	return img, nil
}

func stripComment(s string) string {
	if i := strings.Index(s, "//"); i >= 0 {
		s = s[:i]
	}
	if i := strings.IndexByte(s, '#'); i >= 0 {
		s = s[:i]
	}
	return s
}

func parseHex(s string, width int) (uint64, error) {
	t := s
	if len(t) > 2 && (t[:2] == "0x" || t[:2] == "0X") {
		t = t[2:]
	}
	t = strings.ReplaceAll(t, "_", "")
	v, err := strconv.ParseUint(t, 16, 64)
	switch {
	case t != "" && errors.Is(err, strconv.ErrRange):
		return 0, fmt.Errorf("'%s' does not fit in a cell of %s", s, diag.Count(width, "bit"))
	case err != nil:
		return 0, fmt.Errorf("'%s' is not a hex value", s)
	case !builtin.Fits(v, width):
		return 0, fmt.Errorf("'%s' does not fit in a cell of %s", s, diag.Count(width, "bit"))
	}
	return v, nil
}

// Encode writes a .hex file: one value per line, with as many hex digits as
// a cell needs, an @ line where a run does not continue from the one before
// (or, for the first, from BASE), and the cell's name, if it has one, as a
// comment. Decode reads the result back unchanged.
func (Hex) Encode(w io.Writer, img Image, l builtin.Layout, _ Options) error {
	bw := bufio.NewWriter(w)
	digits := (l.Width + 3) / 4
	next := l.Base
	for _, seg := range img {
		if seg.Addr != next {
			fmt.Fprintf(bw, "@%s\n", l.FormatAddr(seg.Addr))
		}
		for k, v := range seg.Cells {
			addr := seg.Addr + uint64(k)*stride(l)
			fmt.Fprintf(bw, "0x%0*x", digits, v)
			if i, ok := l.Index(addr); ok && i < len(l.Names) && l.Names[i] != "" {
				fmt.Fprintf(bw, "    # %s", l.Names[i])
			}
			bw.WriteByte('\n')
		}
		next = seg.Addr + uint64(len(seg.Cells))*stride(l)
	}
	return bw.Flush()
}

// Bin is the .bin format: raw bytes, each cell in whole bytes (4 for a
// 32-bit cell, 1 for a 7-bit one), little-endian unless Options.BigEndian.
// A .bin file has no addresses, so it loads at the memory's BASE.
type Bin struct{}

// Decode reads a .bin file.
func (Bin) Decode(r io.Reader, l builtin.Layout, opt Options) (Image, error) {
	size := (l.Width + 7) / 8
	limit := int64(l.Depth)*int64(size) + 1
	data, err := io.ReadAll(io.LimitReader(r, limit))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) == limit {
		return nil, lineErr(0, "the file is larger than the memory, which holds %s of %s", diag.Count(l.Depth, "cell"), diag.Count(size, "byte"))
	}
	if len(data)%size != 0 {
		return nil, lineErr(0, "the file has %s, which is not a whole number of %d-byte cells", diag.Count(len(data), "byte"), size)
	}
	if len(data) == 0 {
		return nil, nil
	}
	cells := make([]uint64, len(data)/size)
	for k := range cells {
		var v uint64
		for j := range size {
			b := data[k*size+j]
			if opt.BigEndian {
				v = v<<8 | uint64(b)
			} else {
				v |= uint64(b) << (8 * j)
			}
		}
		if !builtin.Fits(v, l.Width) {
			return nil, lineErr(0, "cell %d (byte %d) is 0x%x, which does not fit in a cell of %s", k, k*size, v, diag.Count(l.Width, "bit"))
		}
		cells[k] = v
	}
	return Image{{Addr: l.Base, Cells: cells}}, nil
}

// Encode writes a .bin file. The image must be one run of cells, since the
// file has no addresses.
func (Bin) Encode(w io.Writer, img Image, l builtin.Layout, opt Options) error {
	if len(img) > 1 {
		return lineErr(0, "a .bin file has no addresses, so it holds only one run of cells")
	}
	size := (l.Width + 7) / 8
	bw := bufio.NewWriter(w)
	for _, seg := range img {
		for _, v := range seg.Cells {
			for j := range size {
				shift := 8 * j
				if opt.BigEndian {
					shift = 8 * (size - 1 - j)
				}
				bw.WriteByte(byte(v >> shift))
			}
		}
	}
	return bw.Flush()
}
