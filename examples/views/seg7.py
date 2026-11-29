#!/usr/bin/env python3
"""A view program for mhdl: a seven-segment pattern (7 bits, g f e d c b a,
active high) shown as the hex digit it displays.

    mhdl run examples/core/sevenseg/sevenseg.hdl --top SevenSeg \\
        --load top.table=examples/core/sevenseg/seg7.hex --set digit=0xA --cycles 0 \\
        --view glyph='python3 examples/views/seg7.py' --watch seg:glyph --dump top.table:glyph

mhdl writes one line for each value, "VALUE WIDTH [ADDRESS]": the value in
hex digits, its width in bits and, for a cell of a dump, the cell's address
in hex digits. This program answers each line with one line, at once. See
docs/guides/view-programs.md.
"""
import sys

# The patterns of seg7.hex: bit 0 is segment a.
DIGITS = {
    0x3F: "0", 0x06: "1", 0x5B: "2", 0x4F: "3", 0x66: "4", 0x6D: "5", 0x7D: "6", 0x07: "7",
    0x7F: "8", 0x6F: "9", 0x77: "A", 0x7C: "b", 0x39: "C", 0x5E: "d", 0x79: "E", 0x71: "F",
}


def answer(line):
    """The text of one request. Only the first word is needed, so the same
    program serves GTKWave, which sends only the value."""
    words = line.split()
    if not words:
        return "?"
    try:
        value = int(words[0], 16)
    except ValueError:
        return "?"
    return DIGITS.get(value, "not a digit")


for line in sys.stdin:
    print(answer(line), flush=True)  # flush: mhdl waits for each answer
