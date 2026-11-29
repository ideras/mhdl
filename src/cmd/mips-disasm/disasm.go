package main

import (
	"fmt"
	"strings"
)

// Disasm returns the MIPS32 assembly of one instruction word, in the style
// of MARS, with register names: "addi $t0, $zero, 5". The mnemonic is padded
// so the operands line up in a column. When the address of the word is
// known (hasAddr), branches and jumps print their target address;
// otherwise a branch prints its offset in instructions, the number in the
// word, and a jump the address in the course's text segment (the top four
// bits of a jump's target come from the PC, and they are 0 there).
// Anything else is ".word 0x...".
func Disasm(w uint32, addr uint32, hasAddr bool) string {
	op := w >> 26
	rs, rt, rd := reg(w>>21), reg(w>>16), reg(w>>11)
	sh := (w >> 6) & 31
	imm := int32(int16(w))
	uimm := w & 0xffff
	branch := func() string {
		if !hasAddr {
			return fmt.Sprint(imm)
		}
		return fmt.Sprintf("0x%08x", addr+4+uint32(imm)*4)
	}
	switch op {
	case 0x00:
		return special(w, rs, rt, rd, sh)
	case 0x01:
		names := map[uint32]string{0x00: "bltz", 0x01: "bgez", 0x10: "bltzal", 0x11: "bgezal"}
		if name, ok := names[(w>>16)&31]; ok {
			return asm(name, rs, branch())
		}
	case 0x02, 0x03:
		target := (w & 0x03ffffff) << 2
		if hasAddr {
			target |= (addr + 4) & 0xf0000000
		}
		return asm(map[uint32]string{2: "j", 3: "jal"}[op], fmt.Sprintf("0x%08x", target))
	case 0x04, 0x05:
		return asm(map[uint32]string{4: "beq", 5: "bne"}[op], rs, rt, branch())
	case 0x06, 0x07:
		return asm(map[uint32]string{6: "blez", 7: "bgtz"}[op], rs, branch())
	case 0x08, 0x09, 0x0a, 0x0b:
		return asm(map[uint32]string{8: "addi", 9: "addiu", 0xa: "slti", 0xb: "sltiu"}[op], rt, rs, fmt.Sprint(imm))
	case 0x0c, 0x0d, 0x0e:
		return asm(map[uint32]string{0xc: "andi", 0xd: "ori", 0xe: "xori"}[op], rt, rs, fmt.Sprintf("0x%x", uimm))
	case 0x0f:
		return asm("lui", rt, fmt.Sprintf("0x%x", uimm))
	}
	mem := map[uint32]string{0x20: "lb", 0x21: "lh", 0x23: "lw", 0x24: "lbu", 0x25: "lhu", 0x28: "sb", 0x29: "sh", 0x2b: "sw"}
	if name, ok := mem[op]; ok {
		return asm(name, rt, fmt.Sprintf("%d(%s)", imm, rs))
	}
	return word(w)
}

// special decodes the R-type instructions, op 0, by their funct field.
func special(w uint32, rs, rt, rd string, sh uint32) string {
	if w == 0 {
		return "nop"
	}
	switch f := w & 63; f {
	case 0x00, 0x02, 0x03:
		return asm(map[uint32]string{0: "sll", 2: "srl", 3: "sra"}[f], rd, rt, fmt.Sprint(sh))
	case 0x04, 0x06, 0x07:
		return asm(map[uint32]string{4: "sllv", 6: "srlv", 7: "srav"}[f], rd, rt, rs)
	case 0x08:
		return asm("jr", rs)
	case 0x09:
		if rd == "$ra" {
			return asm("jalr", rs)
		}
		return asm("jalr", rd, rs)
	case 0x0c:
		return "syscall"
	case 0x0d:
		return "break"
	case 0x10, 0x12:
		return asm(map[uint32]string{0x10: "mfhi", 0x12: "mflo"}[f], rd)
	case 0x11, 0x13:
		return asm(map[uint32]string{0x11: "mthi", 0x13: "mtlo"}[f], rs)
	case 0x18, 0x19, 0x1a, 0x1b:
		return asm(map[uint32]string{0x18: "mult", 0x19: "multu", 0x1a: "div", 0x1b: "divu"}[f], rs, rt)
	}
	names := map[uint32]string{0x20: "add", 0x21: "addu", 0x22: "sub", 0x23: "subu", 0x24: "and",
		0x25: "or", 0x26: "xor", 0x27: "nor", 0x2a: "slt", 0x2b: "sltu"}
	if name, ok := names[w&63]; ok {
		return asm(name, rd, rs, rt)
	}
	return word(w)
}

// regNames are the assembler's names of the 32 MIPS registers. The mips
// library has none: a design names its register file with a names statement.
var regNames = [32]string{"$zero", "$at", "$v0", "$v1", "$a0", "$a1", "$a2", "$a3",
	"$t0", "$t1", "$t2", "$t3", "$t4", "$t5", "$t6", "$t7",
	"$s0", "$s1", "$s2", "$s3", "$s4", "$s5", "$s6", "$s7",
	"$t8", "$t9", "$k0", "$k1", "$gp", "$sp", "$fp", "$ra"}

func reg(field uint32) string { return regNames[field&31] }

// asm writes a mnemonic, padded to 4 characters, and its operands.
func asm(mnemonic string, operands ...string) string {
	return fmt.Sprintf("%-4s %s", mnemonic, strings.Join(operands, ", "))
}

func word(w uint32) string { return fmt.Sprintf(".word 0x%08x", w) }
