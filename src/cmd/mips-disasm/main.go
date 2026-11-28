// Command mips-disasm is the reference MIPS32 disassembler for mhdl's
// --view, and an example of a view program:
//
//	mhdl run cpu.hdl std/mips.hdl --top Cpu --load top.imem=prog.hex \
//	    --view asm=mips-disasm --watch top.inst:asm --dump top.imem:asm
//
// mhdl writes one line per value: the value in hex digits, its width in
// bits and, for a cell of a dump, the cell's address in hex digits, such as
// "20080005 32 00400000". mips-disasm answers each line with one line, at
// once: "addi $t0, $zero, 5". A value that is not 32 bits wide prints in
// hex. GTKWave's Translate Filter Process sends only the value, so the same
// program works there too.
//
// Given words as arguments, it disassembles them instead:
//
//	$ mips-disasm 20080005 0x1000ffff
//	addi $t0, $zero, 5
//	beq  $zero, $zero, -1
//
// mips-disasm is not part of mhdl itself: an instructor can leave it out, so
// that students write the disassembler of their own processor.
package main

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
)

func main() {
	if len(os.Args) > 1 {
		for _, a := range os.Args[1:] {
			if a == "-h" || a == "--help" {
				fmt.Fprintln(os.Stderr, "usage: mips-disasm [WORD...]   (without words: one 'VALUE [WIDTH [ADDRESS]]' line in, one line out)")
				os.Exit(2)
			}
			fmt.Println(answer(a))
		}
		return
	}
	filter(os.Stdin, os.Stdout)
}

// filter answers each line of in with one line on out, flushed at once,
// since the program on the other side waits for it.
func filter(in io.Reader, out io.Writer) {
	sc := bufio.NewScanner(in)
	w := bufio.NewWriter(out)
	for sc.Scan() {
		fmt.Fprintln(w, answer(sc.Text()))
		w.Flush()
	}
}

// answer decodes one request: "VALUE [WIDTH [ADDRESS]]", in hex digits,
// with or without 0x. A request it cannot read gets "?", so that every line
// still has its answer.
func answer(line string) string {
	f := strings.Fields(line)
	if len(f) == 0 {
		return "?"
	}
	v, err := hex(f[0])
	if err != nil {
		return "?"
	}
	width := 32
	if len(f) > 1 {
		if width, err = strconv.Atoi(f[1]); err != nil {
			return "?"
		}
	}
	if width != 32 {
		return fmt.Sprintf("0x%0*x", (width+3)/4, v)
	}
	var addr uint64
	hasAddr := len(f) > 2
	if hasAddr {
		if addr, err = hex(f[2]); err != nil {
			return "?"
		}
	}
	return Disasm(uint32(v), uint32(addr), hasAddr)
}

func hex(s string) (uint64, error) {
	s = strings.TrimPrefix(strings.TrimPrefix(s, "0x"), "0X")
	return strconv.ParseUint(s, 16, 64)
}
