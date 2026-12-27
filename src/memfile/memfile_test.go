package memfile_test

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ideras/mhdl/builtin"
	"github.com/ideras/mhdl/builtin/state"
	"github.com/ideras/mhdl/builtin/testkit"
	"github.com/ideras/mhdl/memfile"
)

var (
	rom7    = builtin.Layout{Cell: "w", Width: 7, Depth: 16, Stride: 1}
	dataMem = builtin.Layout{Cell: "w", Width: 32, Depth: 1024, Base: 0x10010000, Stride: 4}
	regs    = builtin.Layout{Cell: "r", Width: 32, Depth: 32, Stride: 1,
		Names: []string{"$zero", "$at", "$v0", "$v1", "$a0", "$a1", "$a2", "$a3", "$t0", "$t1"}}
)

func newMem(t *testing.T, l builtin.Layout) *state.Array {
	t.Helper()
	a, err := state.New(l, &testkit.Env{}, 0)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func decode(t *testing.T, f memfile.Format, l builtin.Layout, src string) (memfile.Image, error) {
	t.Helper()
	return f.Decode(strings.NewReader(src), l, memfile.Options{})
}

func TestHexDecode(t *testing.T) {
	tests := []struct {
		name string
		l    builtin.Layout
		src  string
		want memfile.Image
	}{
		{"no @: from BASE; comments, 0x optional, separators", rom7,
			"// a comment\n0x3F    # 0\n06\n\n  5b // two\n0x0_7\n",
			memfile.Image{{0, []uint64{0x3F, 0x06, 0x5B, 0x07}}}},
		{"@ is a register number, decimal", regs,
			"@4\n0x00000005\n0x00000007\n@28\n0x10010000\n",
			memfile.Image{{4, []uint64{5, 7}}, {28, []uint64{0x10010000}}}},
		{"@ is a byte address; no @ starts at BASE", dataMem,
			"1\n2\n@0x10010010\n0x0000000b\n",
			memfile.Image{{0x10010000, []uint64{1, 2}}, {0x10010010, []uint64{0xB}}}},
		{"values are always hex", builtin.Layout{Width: 12, Depth: 4, Stride: 1}, "10\n0b1\n",
			memfile.Image{{0, []uint64{0x10, 0x0B1}}}},
		{"an empty file loads nothing", rom7, "// nothing\n", nil},
		{"a byte order mark, as Windows editors write", rom7, "\xEF\xBB\xBF3F\n06\n",
			memfile.Image{{0, []uint64{0x3F, 0x06}}}},
		{"a byte order mark before a comment", rom7, "\xEF\xBB\xBF// rom\n3F\n",
			memfile.Image{{0, []uint64{0x3F}}}},
	}
	for _, tt := range tests {
		got, err := decode(t, memfile.Hex{}, tt.l, tt.src)
		if err != nil || !equal(got, tt.want) {
			t.Errorf("%s: got %v, %v; want %v", tt.name, got, err, tt.want)
		}
	}
}

func TestHexErrors(t *testing.T) {
	tests := []struct {
		l         builtin.Layout
		src, want string
	}{
		{rom7, "0x3F\n0x06\n0xDB    # bit 7\n", "line 3: '0xDB' does not fit in a cell of 7 bits"},
		{rom7, "@15\n1\n2\n", "line 3: address 16 is outside the memory (0 to 15)"},
		{rom7, "@16\n", "line 1: address 16 is outside the memory (0 to 15)"},
		{dataMem, "@0x10011000\n1\n", "line 1: address 0x10011000 is outside the memory (0x10010000 to 0x10010ffc)"},
		{dataMem, "@0x00400000\n1\n", "is outside the memory"},
		{dataMem, "@0x10010002\n1\n", "line 1: address 0x10010002 is not the address of a cell: cells are 4 apart, from 0x10010000"},
		{dataMem, "@00400000\n1\n", "line 1: address 0x00061a80 is outside the memory"}, // decimal 400000
		{regs, "@0\n1\n2\n@1\n3\n", "line 5: the cell at address 1 was already given on line 3"},
		{rom7, "1 2\n", "line 1: 2 values on one line"},
		{rom7, ":10000000AABB\n", "line 1: this looks like Intel HEX"},
		{rom7, "\n\nxyz\n", "line 3: 'xyz' is not a hex value"},
		{rom7, "-1\n", "'-1' is not a hex value"},
		{rom7, "0x\n", "'0x' is not a hex value"},
		{rom7, "@zz\n", "line 1: '@zz' is not an address"},
		{dataMem, "0x1_0000_0000_0000_0000\n", "does not fit in a cell of 32 bits"},
	}
	for _, tt := range tests {
		_, err := decode(t, memfile.Hex{}, tt.l, tt.src)
		if err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%q: error %v, want %q", tt.src, err, tt.want)
		}
	}
}

func TestImportChangesNothingOnError(t *testing.T) {
	dir := t.TempDir()
	m := newMem(t, rom7)
	m.Poke(0, 0x11)
	bad := write(t, dir, "bad.hex", "0x3F\n0x06\n0xDB\n")
	err := memfile.Import(m, bad, memfile.Options{})
	if err == nil || err.Error() != bad+":3: '0xDB' does not fit in a cell of 7 bits" {
		t.Errorf("Import: %v", err)
	}
	if m.Peek(0) != 0x11 || m.Peek(1) != 0 {
		t.Errorf("a bad file changed the memory: %#x %#x", m.Peek(0), m.Peek(1))
	}
	good := write(t, dir, "good.hex", "0x3F\n0x06\n")
	if err := memfile.Import(m, good, memfile.Options{}); err != nil || m.Peek(0) != 0x3F || m.Peek(1) != 6 {
		t.Errorf("Import: %v, cells %#x %#x", err, m.Peek(0), m.Peek(1))
	}
	for path, want := range map[string]string{
		filepath.Join(dir, "missing.hex"): "cannot read '" + filepath.Join(dir, "missing.hex") + "': no such file or directory",
		write(t, dir, "prog.txt", "1\n"):  "unknown memory file format '.txt': memory files are .bin or .hex",
		write(t, dir, "prog", "1\n"):      "has no extension",
	} {
		if err := memfile.Import(m, path, memfile.Options{}); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("Import(%s): %v, want %q", filepath.Base(path), err, want)
		}
	}
}

// wired is a memory whose cell 1 is hardwired to 0.
type wired struct{ *state.Array }

func (w wired) Poke(i int, v uint64) {
	if i != 1 {
		w.Array.Poke(i, v)
	}
}

func TestLoadHardwired(t *testing.T) {
	m := wired{newMem(t, rom7)}
	m.Poke(0, 0x11)
	err := memfile.Load(m, memfile.Image{{0, []uint64{0x3F, 6}}})
	if err == nil || err.Error() != "the cell at address 1 is hardwired to 0, so it cannot take the value 0x6" {
		t.Errorf("Load: %v", err)
	}
	if m.Peek(0) != 0x11 {
		t.Errorf("a failed load changed cell 0 to %#x", m.Peek(0))
	}
	if err := memfile.Load(m, memfile.Image{{0, []uint64{0x3F, 0}}}); err != nil || m.Peek(0) != 0x3F {
		t.Errorf("Load of the hardwired value: %v", err)
	}
}

func TestExport(t *testing.T) {
	dir := t.TempDir()
	rf := newMem(t, regs)
	rf.Poke(8, 0xF)
	rf.Poke(9, 0xFFFFFFFB)
	rf.Poke(31, 0x00400008)
	path := filepath.Join(dir, "out.hex")
	if err := memfile.Export(rf, path, 8, 2, memfile.Options{}); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(path)
	if want := "@8\n0x0000000f    # $t0\n0xfffffffb    # $t1\n"; string(got) != want {
		t.Errorf("export:\n%s\nwant:\n%s", got, want)
	}
	// An export from BASE needs no @ line; every cell loads back.
	if err := memfile.Export(rf, path, 0, 0, memfile.Options{}); err != nil {
		t.Fatal(err)
	}
	if text, _ := os.ReadFile(path); !strings.HasPrefix(string(text), "0x00000000    # $zero\n") || strings.Count(string(text), "\n") != 32 {
		t.Errorf("export:\n%s", text)
	}
	back := newMem(t, regs)
	if err := memfile.Import(back, path, memfile.Options{}); err != nil || back.Peek(31) != 0x00400008 || back.Peek(9) != 0xFFFFFFFB {
		t.Errorf("round trip: %v", err)
	}
	dm := newMem(t, dataMem)
	dm.Poke(4, 0xB)
	if err := memfile.Export(dm, path, 0x10010010, 1, memfile.Options{}); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(path); string(got) != "@0x10010010\n0x0000000b\n" {
		t.Errorf("export:\n%s", got)
	}
	for _, tc := range []struct {
		from  uint64
		count int
		want  string
	}{
		{0x10010ffc, 2, "2 cells from address 0x10010ffc go past the end of the memory"},
		{0x10010001, 1, "is not the address of a cell"},
		{0x0, 1, "address 0x00000000 is outside the memory"},
	} {
		if err := memfile.Export(dm, path, tc.from, tc.count, memfile.Options{}); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("Export(%#x, %d): %v, want %q", tc.from, tc.count, err, tc.want)
		}
	}
}

func TestBin(t *testing.T) {
	word := builtin.Layout{Width: 32, Depth: 4, Base: 0x100, Stride: 4}
	data := []byte{0x78, 0x56, 0x34, 0x12, 0xEF, 0xBE, 0xAD, 0xDE}
	img, err := memfile.Bin{}.Decode(bytes.NewReader(data), word, memfile.Options{})
	if err != nil || !equal(img, memfile.Image{{0x100, []uint64{0x12345678, 0xDEADBEEF}}}) {
		t.Errorf("little-endian: %v %v", img, err)
	}
	img, err = memfile.Bin{}.Decode(bytes.NewReader(data), word, memfile.Options{BigEndian: true})
	if err != nil || !equal(img, memfile.Image{{0x100, []uint64{0x78563412, 0xEFBEADDE}}}) {
		t.Errorf("big-endian: %v %v", img, err)
	}
	for _, tc := range []struct {
		l    builtin.Layout
		data []byte
		want string
	}{
		{word, data[:7], "the file has 7 bytes, which is not a whole number of 4-byte cells"},
		{word, append(append(append([]byte{}, data...), data...), 0, 0, 0, 0), "the file is larger than the memory, which holds 4 cells of 4 bytes"},
		{rom7, []byte{0x3F, 0xDB}, "cell 1 (byte 1) is 0xdb, which does not fit in a cell of 7 bits"},
	} {
		if _, err := (memfile.Bin{}).Decode(bytes.NewReader(tc.data), tc.l, memfile.Options{}); err == nil || err.Error() != tc.want {
			t.Errorf("error %v, want %q", err, tc.want)
		}
	}
	// 12-bit cells take two bytes each.
	var buf bytes.Buffer
	twelve := builtin.Layout{Width: 12, Depth: 2, Stride: 1}
	if err := (memfile.Bin{}).Encode(&buf, memfile.Image{{0, []uint64{0xABC, 0x123}}}, twelve, memfile.Options{BigEndian: true}); err != nil ||
		!bytes.Equal(buf.Bytes(), []byte{0x0A, 0xBC, 0x01, 0x23}) {
		t.Errorf("encode: % x %v", buf.Bytes(), err)
	}
	if err := (memfile.Bin{}).Encode(&buf, memfile.Image{{0, []uint64{1}}, {5, []uint64{2}}}, twelve, memfile.Options{}); err == nil {
		t.Error("a .bin with two runs was written")
	}
}

func write(t *testing.T, dir, name, src string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func equal(a, b memfile.Image) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].Addr != b[i].Addr || !slices.Equal(a[i].Cells, b[i].Cells) {
			return false
		}
	}
	return true
}
