package main

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// listing is a program with its assembly: each word, its address and the
// source the word was assembled from, with labels.
type listing struct {
	name   string
	addrs  []uint32
	words  []uint32
	src    []string // "beq $t0, $zero, done", whitespace collapsed
	labels map[string]uint32
}

// want is what Disasm must print for word i: the source, with a label
// operand of a branch or jump replaced by its address or, without one, by
// what the word holds.
func (l *listing) want(i int, hasAddr bool) string {
	f := strings.Fields(l.src[i])
	last := f[len(f)-1]
	if target, ok := l.labels[last]; ok {
		switch f[0] {
		case "j", "jal":
			last = fmt.Sprintf("0x%08x", target)
		default:
			if hasAddr {
				last = fmt.Sprintf("0x%08x", target)
			} else {
				last = fmt.Sprint((int64(target) - int64(l.addrs[i]) - 4) / 4)
			}
		}
		f[len(f)-1] = last
	}
	return strings.Join(f, " ")
}

func (l *listing) check(t *testing.T) {
	t.Helper()
	if len(l.words) == 0 {
		t.Fatalf("%s: no instructions", l.name)
	}
	for i, w := range l.words {
		for _, hasAddr := range []bool{true, false} {
			got := strings.Join(strings.Fields(Disasm(w, l.addrs[i], hasAddr)), " ")
			if want := l.want(i, hasAddr); got != want {
				t.Errorf("%s: 0x%08x at 0x%08x (address known: %v) = %q; want %q", l.name, w, l.addrs[i], hasAddr, got, want)
			}
		}
	}
}

func parseHex(t *testing.T, s string) uint32 {
	t.Helper()
	v, err := strconv.ParseUint(strings.TrimPrefix(s, "0x"), 16, 32)
	if err != nil {
		t.Fatal(err)
	}
	return uint32(v)
}

// Every instruction, as MARS 4.5 assembles it.
func TestMARS(t *testing.T) {
	f, err := os.Open("testdata/mars.txt")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	l := &listing{name: "mars.txt", labels: map[string]uint32{}}
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := sc.Text()
		if strings.HasPrefix(line, "#") || strings.TrimSpace(line) == "" {
			continue
		}
		fields := strings.Fields(line)
		addr, word, src := parseHex(t, fields[0]), parseHex(t, fields[1]), fields[2:]
		if strings.HasSuffix(src[0], ":") {
			l.labels[strings.TrimSuffix(src[0], ":")] = addr
			src = src[1:]
		}
		l.addrs, l.words = append(l.addrs, addr), append(l.words, word)
		l.src = append(l.src, strings.Join(src, " "))
	}
	l.check(t)
}

// The programs of the worked example: each word has its assembly in a
// comment, "0x20080005    # 0x00400000  [label:] addi $t0, $zero, 5   remark".
// The assembly ends at the first operand not followed by a comma.
func TestPrograms(t *testing.T) {
	files, _ := filepath.Glob("../../../examples/mips/cpu/programs/*.hex")
	n := 0
	for _, path := range files {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		l := &listing{name: filepath.Base(path), labels: map[string]uint32{}}
		for _, line := range strings.Split(string(data), "\n") {
			word, comment, ok := strings.Cut(line, "#")
			f := strings.Fields(comment)
			if !ok || len(f) < 2 || !strings.HasPrefix(f[0], "0x") {
				continue // data, or a register image
			}
			addr := parseHex(t, f[0])
			f = f[1:]
			if strings.HasSuffix(f[0], ":") {
				l.labels[strings.TrimSuffix(f[0], ":")] = addr
				f = f[1:]
			}
			src := []string{f[0]}
			for _, op := range f[1:] {
				src = append(src, op)
				if !strings.HasSuffix(op, ",") {
					break
				}
			}
			l.addrs = append(l.addrs, addr)
			l.words = append(l.words, parseHex(t, strings.TrimSpace(word)))
			l.src = append(l.src, strings.Join(src, " "))
		}
		if len(l.words) > 0 {
			l.check(t)
			n++
		}
	}
	if n != 3 {
		t.Errorf("checked %d programs, want 3 (aluops, arraysum, sum)", n)
	}
}

func TestWords(t *testing.T) {
	tests := map[uint32]string{
		0xfc000000: ".word 0xfc000000", // op 0x3f
		0x0000003f: ".word 0x0000003f", // funct 0x3f
		0x04020000: ".word 0x04020000", // REGIMM rt 2
		0x00000000: "nop",
		0x1000ffff: "beq  $zero, $zero, -1",
	}
	for w, want := range tests {
		if got := Disasm(w, 0, false); got != want {
			t.Errorf("0x%08x = %q; want %q", w, got, want)
		}
	}
}

// The line protocol of --view, and GTKWave's one-word lines.
func TestFilter(t *testing.T) {
	in := strings.Join([]string{
		"20080005 32",                // mhdl, a watched signal
		"1000ffff 32 00400034",       // mhdl, a cell of a dump
		"0x2009000a",                 // GTKWave: the value only
		"3f 7",                       // not an instruction
		"zz 32",                      // not a number
		"",                           // nothing
		"08000009 32 10000000",       // j: the top bits come from the address
		"0000000000000005 64 000010", // 64 bits
	}, "\n") + "\n"
	var out strings.Builder
	filter(strings.NewReader(in), &out)
	want := strings.Join([]string{
		"addi $t0, $zero, 5",
		"beq  $zero, $zero, 0x00400034",
		"addi $t1, $zero, 10",
		"0x3f",
		"?",
		"?",
		"j    0x10000024",
		"0x0000000000000005",
	}, "\n") + "\n"
	if out.String() != want {
		t.Errorf("filter:\n%s\nwant:\n%s", out.String(), want)
	}
}
