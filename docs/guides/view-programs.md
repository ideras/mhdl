# Writing a view program

A **view** prints a value another way, in a column next to its hex value. `mhdl` has three views of its own, `:hex` (the default), `:dec` and `:signed`. Any other view is a program: you give it a name with `--view`, and `mhdl` asks it for the text of each value. The reference MIPS disassembler, `mips-disasm`, is one; a disassembler for another processor, a seven-segment decoder or a state name is another.

```
$ mhdl run examples/core/sevenseg/sevenseg.hdl --top SevenSeg \
      --load top.table=examples/core/sevenseg/seg7.hex --set digit=0xA --cycles 0 \
      --view glyph='python3 examples/views/seg7.py' --watch seg:glyph --dump top.table:glyph@0:4
cycle   digit  seg   seg:glyph
0       0xa    0x77  A
mhdl run: settled the logic once (--cycles 0)

top.table: 4 of 16 cells of 7 bits
w[0]  0x3f  0
w[1]  0x06  1
w[2]  0x5b  2
w[3]  0x4f  3
```

`examples/views/seg7.py`, the program above, is a complete example in 30 lines; `src/cmd/mips-disasm` is a larger one, in Go.

## Using a view

| Option | Does |
| --- | --- |
| `--view NAME=COMMAND` | names a program. `NAME` has letters, digits, `_` and `-`, starts with a letter, and is not `hex`, `dec` or `signed`. `COMMAND` is split at spaces; quotes, `'...'` or `"..."`, keep spaces inside a word, and there are no escapes, so `C:\tools\view.exe` needs no doubling |
| `--watch PATH:NAME` | adds a column with the view of a signal, a pin or a memory cell, next to its hex column |
| `--dump PATH:NAME` | adds a column with the view of each cell of a memory dump |

`--view` is an option of `mhdl run`. `mhdl test` takes none, and `mhdl run --json` starts no view program: JSON and traces carry the bits.

Quote the whole option in the shell when the command has spaces: `--view glyph='python3 examples/views/seg7.py'`. On Windows, Python is usually `python` or `py`: `--view glyph="python examples\views\seg7.py"`.

## The protocol

`mhdl` starts the program before the run, if a column or a dump uses its view, and talks to it over its standard input and output, one line at a time.

**A request** is one line, three fields separated by one space:

```
VALUE WIDTH [ADDRESS]
```

| Field | Is | Example |
| --- | --- | --- |
| `VALUE` | the value, in lowercase hex digits with no `0x`, one digit for every 4 bits of `WIDTH` (leading zeros included) | `20080005`, `77`, `1` |
| `WIDTH` | its width in bits, 1 to 64, in decimal | `32`, `7`, `1` |
| `ADDRESS` | only for a cell of a `--dump`: the cell's address, in hex digits with no `0x`, at least 8 of them. It is the address the dump prints: `BASE` plus the cell's number times `STRIDE` | `00400000` |

```
20080005 32 00400000      a word of InstrMem in a dump
0040000c 32               the signal top.pc in a column
77 7                      a 7-bit seven-segment pattern
```

**The answer** is one line of text, for every request, written at once:

- **One line, every time.** A request the program cannot read still gets a line, such as `?`, or `mhdl` waits for it.
- **At once.** `mhdl` sends one request and waits for its answer before the next, so the program must **flush** its output after each line. Most languages buffer what they write to a pipe: in Python `print(..., flush=True)`, in C `fflush(stdout)`, in Go a `bufio.Writer` with `Flush()`.
- The text is shown as it is. A trailing `\r` is dropped, so a program on Windows may end its lines with `\r\n`. A GTKWave color prefix, such as `?red?` in `?red?xor`, is dropped too. A line may be up to 1 MiB; a table keeps 24 characters for it, and longer text pushes the rest of its row to the right.

**The same request gets the same answer.** `mhdl` keeps the answer to each request and does not ask twice, so the answer must depend only on the request line, not on what came before.

**The end.** After the run, `mhdl` closes the program's standard input. The program should exit when its input ends; after 2 seconds `mhdl` stops it.

**Standard error** is the program's own: `mhdl` keeps what it writes there and prints it after the run, under `mhdl run: the program of --view NAME wrote:`. Write messages for yourself there, never on standard output, where every line is an answer.

**What goes wrong:**

| Problem | What `mhdl` does |
| --- | --- |
| The program cannot start (not found, not executable) | stops before the run, exit code 4 |
| No answer within 5 seconds | stops the program, prints `?` for the rest of the view, and reports it after the run, with the request: exit code 4 |
| The program ends before it answers | the same |

## GTKWave

GTKWave's *Translate Filter Process* (in a trace's signal menu, *Data Format*, *Translate Filter Process*) talks the same way: one value per line in, one line of text out, with an optional `?color?` prefix. It sends only the value. A program that reads the first word of each line, and treats the width and the address as optional, serves both `mhdl` and GTKWave, on the traces `mhdl --trace` writes. `seg7.py` and `mips-disasm` do.

## Examples

**Python**, the core of `examples/views/seg7.py`:

```python
import sys

DIGITS = {0x3F: "0", 0x06: "1", 0x5B: "2", ...}

def answer(line):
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
```

**C**: a value in decimal, and as a character when it is printable ASCII.

```c
#include <ctype.h>
#include <stdio.h>
#include <stdlib.h>

int main(void) {
    char line[256];
    while (fgets(line, sizeof line, stdin)) {
        char *end;
        unsigned long long value = strtoull(line, &end, 16);
        if (end == line) {
            puts("?"); /* every request gets its line */
        } else if (value < 128 && isprint((int)value)) {
            printf("%llu '%c'\n", value, (char)value);
        } else {
            printf("%llu\n", value);
        }
        fflush(stdout); /* mhdl waits for each answer */
    }
    return 0;
}
```

```
$ cc -o ascii ascii.c
$ mhdl run examples/core/arrays/arrays.hdl --top DayName --set day=3 --cycles 0 \
      --view ch=./ascii --watch letter:ch --dump top.first:ch
cycle   day  letter  letter:ch
0       0x3  0x57    87 'W'
...
first[0]  0x53  83 'S'
first[1]  0x4d  77 'M'
```

**Go**: `src/cmd/mips-disasm` reads requests with a `bufio.Scanner`, answers each with `fmt.Fprintln` on a `bufio.Writer`, and flushes after every line. It also disassembles words given as arguments (`mips-disasm 20080005`), which makes it easy to try by hand.

## Trying a program by hand

Type requests, or pipe them in, and check that each line gets one line back:

```
$ printf '77 7\n3f 7 00000000\nzz 7\n' | python3 examples/views/seg7.py
A
0
?
```

Then run it in a table with `--watch PATH:NAME --table`, and on every cell of a memory with `--dump PATH:NAME`.
