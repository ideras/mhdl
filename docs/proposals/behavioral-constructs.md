# Mini-HDL Behavioral Constructs (Proposal)

Status: proposal, Nov 27, 2026, revised Nov 28. Every stage of the build order (§12) is built, the last on Nov 29; §12 lists what comes later. It refines the instructor's first draft (`select` as a multiplexer, `select` as a demultiplexer target, a chip `init` block with `@load` and `--define`) after a review, and adds operators on signals, registers and arrays. The instructor accepted the direction; §13 lists what he has decided and what is still **Open**.

**Revisions, at the instructor's request** (2 to 5 on Nov 27, 2026, and 6 on Nov 28):

- **Revision 2:**
  - no `?:` operator: `select` is the only behavioral multiplexer (§2);
  - no `<<` or `>>` on signals: a shift by a constant is a concatenation (§1);
  - new: cell names given on a memory instance, the instructor's idea (§6).
- **Revision 3:**
  - the instructor's decisions on the first eleven open points (§13);
  - constants are always written with `$` in a chip body, `select` labels included;
  - new: an explicit clock, the instructor's idea (§7).
- **Revision 4:**
  - the clock is an input, `in clock clk;`, connected with `<-` like any other, `reg` included (§3, §7);
  - no `reset` port: a reset is an ordinary input, and runs drive inputs over time, as a Verilog test bench does (§7);
  - `SIGNED` is `0` or `1` (§1);
  - the spelling of the unsized literal, `'d1` or `?'d1`, is discussed (§1).
- **Revision 5:**
  - unsized literals are `'d1`, `'h3F` and `'b101` (§1);
  - the instructor's readings of `$`, the form of `reg`, waveforms in specs and no `reset` port are settled (§13);
  - repeating waveforms were considered and dropped: the clock, the one signal that repeats, comes from `--period` (§7);
  - `period` stays a top-level spec key, and a waveform changes only at the start of a cycle (§7).
- **Revision 6:**
  - registers are declared at the chip level, `reg value[8];`, and written in clock blocks, `on rising clk { … }`, the instructor's idea; a hold names the register itself (§3);
  - new: arrays of signals, and register arrays, which are memories written in the language, the instructor's idea; an array that nothing writes is a ROM, so there is no `rom` word (§4);
  - a signal inside brackets is a run-time index, a multiplexer, on buses and arrays alike (§4);
  - `init` and `names` are statements that name their memory, and can reach a memory inside an instance (§5, §6);
  - the instructor accepted the recommendations on the five points this revision opened, and on how `STRIDE` gives cells their addresses (§4, §13).
- **Stage 1 (Nov 28), built:** operators, `select`, unsized literals, `Lt` and the `--allow` mapping (§12), with three more decisions: a `select` on more than one bit becomes a table multiplexer (§2), the constructs ignore `--lib` (§8), and an expression before `->` goes in parentheses (§1).
- **Stage 2 (Nov 28), built:** the explicit clock, `--period` and waveforms (§7), with five more decisions on traces, tables, chip tests, waveform order and JSON (§13, 38 to 42).
- **Stage 3 (Nov 28), built:** `reg` declarations and clock blocks (§3), with eight more decisions on the details (§13, 43 to 50).
- **Stage 4 (Nov 28), built:** `init` and `names` statements, with strings; `RegNames` removed; the worked CPU names its registers and presets `$gp` (§5, §6), with five more decisions (§13, 51 to 55). Register arrays as targets come with stage 5.
- **Stage 5 (Nov 29), built:** arrays of signals, run-time indexes and register arrays with `BASE` and `STRIDE` (§4), and the behavioral CPU, which runs the worked example's programs with the same results (§13, 56 to 64).

## Goals and principles

Today every piece of logic in Mini-HDL is a chip, and the only shorthand is for wiring: slices, concatenation and repetition "replace only the chips that are pure wiring (`SignExt`, `ZeroExt`, `ShiftL`), never logic, so a `--allow` exercise keeps its meaning" (language spec, *Slices, concatenation and repetition*). Behavioral constructs are logic, so they need a rule of their own:

1. **Every behavioral construct is shorthand for built-in chips.** The elaborator rewrites it into instances of built-in chips (`a & b` becomes an `And`, a `select` one or more `Mux`, a `reg` a `Reg`, a register array a generic memory chip) before the netlist is built. The simulator, the scheduler, loop detection (E040), traces, `--watch` and test specs see ordinary chips and signals; nothing in `sim` changes.
2. **`--allow` keeps its meaning.** A construct needs the chips it stands for (table in *`--allow`*). `--allow Nand` therefore forbids `a & b` and `select` with no new flag: an exercise that asks for an AND built from `Nand` cannot be solved with `&`.
3. **The language's rules stay.** One driver per bit (E030, E031); widths match exactly, with no implicit extension or truncation (E020); `$NAME` for compile-time values in signal context; `for` and `if` remain compile-time (they generate hardware). No construct introduces "last assignment wins" or run-time `if`. A clock block (§3) groups register writes, but it is not procedural: the order of its statements means nothing, and each register is written by one statement.
4. **Errors point at the source.** The hidden signals a construct creates are named after its text (as concatenation buses already are), so messages and traces say `count + 'd1`, not an internal name.

## 1. Operators on signals

### Syntax

| Operators | Meaning | Operands | Result width |
| --- | --- | --- | --- |
| `~a` | bitwise NOT | any width | width of `a` |
| `a & b`, `a \| b`, `a ^ b` | bitwise AND, OR, XOR | equal widths | that width |
| `a + b`, `a - b` | addition, subtraction modulo 2^W | equal widths | that width (no carry out) |
| `a == b`, `a != b` | equality | equal widths | 1 bit |
| `a < b`, `a <= b`, `a > b`, `a >= b` | unsigned comparison | equal widths | 1 bit |
| `( … )` | grouping | | |

Precedence, from tightest: `~`; `+` `-`; `<` `<=` `>` `>=`; `==` `!=`; `&`; `^`; `|`. The operators are the compile-time ones, which students already know from widths and `for` bounds, plus `~`, `&`, `|`, `^`. There are no `&&`, `||` or `!` on signals: on 1-bit signals `&`, `|` and `~` mean the same, and one spelling is easier to teach.

**Parentheses are required when `&`, `|` or `^` meet each other, a comparison, or arithmetic** (decided). `a & b == c` and `a | b & c` are E001, with the help "add parentheses: (a & b) == c". C's precedence makes `a & b == c` mean `a & (b == c)`, a classic trap, and the rule costs students nothing.

**Before `->`, an expression goes in parentheses** (decided at stage 1): `(a & b) -> y;` is the same as `y <- a & b;`, and `a & b -> y;` is E001 with that help. A name, a literal or a concatenation needs none, as today.

### No shift operators on signals

A shift by a constant moves wires and computes nothing, so it is written as wiring, with a concatenation, as `branchOff` is today (language spec, *Slices, concatenation and repetition*):

```mhdl
wire shl1[8] <- {a[6..0], 1'b0};        // a << 1
wire shr2[8] <- {2'b00, a[7..2]};       // a >> 2, logical
wire sra2[8] <- {{2{a[7]}}, a[7..2]};   // a >> 2, arithmetic: copies of the sign bit
```

The concatenation shows which bit goes where, which is what a student should see, and it needs no new rule. `ShiftL<N, K>` remains for a shift whose amount is a parameter. `<<` and `>>` stay compile-time operators (`1 << N` in a width); in signal context they are E001, with the help "shift with a concatenation, as in {a[6..0], 1'b0}". A shift by a run-time amount (`sllv`, `srlv`) is logic, a barrel shifter, and stays inside the `ALU` chip.

### Widths

- Both operands of a binary operator must have the same width (E020, with the help line of today's width mismatches).
- An operand with no width of its own takes the width of the other operand: a fill literal (`'0`, `'1`), an unsized literal (`'d1`, below) or a compile-time value (`$ONE`). If neither operand has one, the expression takes the width of what it connects to (a pin, a declared wire); if that is unknown too, it is E020 "cannot tell the width", as for `'0` today.
- **No bare integers as operands** (decided). `count + 1` is E023, as a bare integer is anywhere in signal context today. A number next to an operand is written as an **unsized literal**, a base and digits with no width. It takes the width of the other operand, zero-extended, and must fit (E022): `count + 'd1`, `sel == 'd2`. E023's help suggests it.
- An unsized literal is a value wherever `'0` and `$NAME` are: an operand, a pin, an assignment, a `select` arm. Inside a concatenation it is E020, as `'0` is, because it has no width of its own.
- A carry or a wider result is written with concatenation: `wire s9[9] <- {1'b0, a} + {1'b0, b};`, then `sum <- s9[7..0]; cout <- s9[8];`.
- A compile-time name inside an expression needs `$`, as in any signal context: `count == $LIMIT`.

**The spelling of the unsized literal (decided):** `'d` and decimal digits (`'d1`), `'h` and hex digits (`'h3F`), `'b` and binary digits (`'b101`). These are a sized literal's base and digits without the width, as in SystemVerilog.

- The missing width before the `'` already says "no size of its own", as it does in the fill literals `'0` and `'1`.
- `'1` itself could not be the number 1: it is the fill literal, every bit 1, so `count + '1` adds 0xFF to an 8-bit count, which subtracts 1.
- `?'d1` was considered and dropped. Verilog uses `?` as a don't-care digit, which is what wildcard labels would use later (`6'b1?1011`), and it adds a character to every number.
- The lexer already recognizes the form: today `'hFF` gets the help "a sized literal starts with its width: 8'hFF".
- **The real risk is `'1` (all ones) next to `'d1` (one).** A warning catches it: a `'1` that is an operand of `+`, `-` or a comparison is proposed **W005**, "'1 is all ones here (0xff), not the number 1".

### What each operator becomes

| Construct | Built-in chips | Note |
| --- | --- | --- |
| `~a` | `Not<W>` | |
| `a & b`, `a \| b`, `a ^ b` | `And<W>`, `Or<W>`, `Xor<W>` | |
| `a + b` | `Add<W>` (`cin <- false`, `cout -> _`) | |
| `a - b` | `Add<W>` and `Not<W>`: `a + ~b + 1` (`cin <- true`) | needs `Add` and `Not` under `--allow` |
| `a == b`, `a != b` | `Eq<W>`; `Not` for `!=` | |
| `a < b` (and `<=`, `>`, `>=`) | a new core chip `Lt<W>`, with swapped operands and `Not` for the others | `Lt` is also usable as a chip |

### Signed comparison: `Lt<N, SIGNED>`

Decided: the operators compare unsigned, and a signed comparison is the chip `Lt<N, SIGNED>`, where `SIGNED` is `0` (the default, unsigned) or `1`. It is an ordinary integer parameter with the range 0 to 1, so the language needs no new kind of parameter. The ALU's `slt` is an instance:

```mhdl
Lt<32, SIGNED = 1> less(a <- a, b <- b, y -> lt);
```

## 2. `select`: the multiplexer

```mhdl
aluCtl <- select aluOp {
    0: 4'b0010,                   // lw, sw, addi: add
    1: 4'b0110,                   // beq: sub
    2: select funct {
           0x20, 0x21: 4'b0010,   // add, addu
           0x22, 0x23: 4'b0110,   // sub, subu
           0x25: 4'b0001,         // or
           0x26: 4'b0011,         // xor
           0x27: 4'b1100,         // nor
           0x2A: 4'b0111,         // slt
           0x2B: 4'b1000,         // sltu
           0x00: 4'b0100,         // sll
           0x02: 4'b0101,         // srl
           0x03: 4'b1001,         // sra
           _: 4'b0000             // and (0x24), and any other funct
       },
    3: 4'b0000
};
```

This is the whole `ALUControl` of `std/mips.hdl`: 12 `Eq`, 4 `OrReduce` and a `Mux4` today. (Decided: `std/mips.hdl` stays structural; this is an example.)

- **A value, not a statement.** `select` can appear wherever a value can: an input pin, an assignment, a wire initializer, an arm of another `select`, an operand of an operator.
- **The selector** is a signal, a bit, a slice or a concatenation. Anything else, such as a comparison, goes in parentheses: `select (count == $LIMIT) { … }`. The rule keeps the end of the selector plain to see, as C's `switch (x)` does.
- **Labels are constants, written as in signal context:**
  - an integer (`0`, `0x2A`), a sized literal (`2'b10`), or a compile-time name with `$` (`$IDLE`, a `const`, parameter or loop variable);
  - an expression goes through a `const` first (`const LAST = N - 1;`, then `$LAST:`), as a repetition count does;
  - integers are allowed here, though not as operands, because a label is a position in a table, as a repetition count or an `init` address is, not a value that flows into logic;
  - each label must fit in the selector's width (E022), and a sized label must have exactly that width (E020).
- **Several labels per arm:** `0x20, 0x21: …`. A label given twice, in one arm or two, is an error (proposed **E035**).
- **Total:** every value of the selector must be covered by a label or by `_`. A missing value is an error (proposed **E024**, help listing up to four missing values and suggesting `_:`). A `_` arm when every value is already covered can never be taken: warning (proposed **W004**). The instructor's first example had all four values of a 2-bit selector plus `_`; it would get W004.
- `_` means "any other value", the same symbol as "discard" in a connection: both say "whatever". A trailing comma after the last arm is allowed.
- **Arm widths:** all arms have the same width, which is the result's width; an arm with no width of its own (`'0`, `'d5`, `$K`) takes it from the others or from the context (E020 otherwise).
- **`--allow`:** a `select` counts as `Mux`, however the elaborator implements it; the policy is defined per construct, not per lowered node.
- **What it becomes (decided at stage 1):** a select on one bit is one `Mux`. A wider one is a table multiplexer made for that select: one node, with the selector and one input per arm, whatever the labels are. It is a built-in chip that no design can name; the alternative, `Eq` and `Mux` chains, would have used only existing chips but needed a node per label.
- Wildcard labels such as `6'b1?1011` (both `lw` and `sw`), useful for decoders: later (decided).

### Two values: a 1-bit selector

There is no `?:` operator. A choice between two values is a `select` on one bit:

```mhdl
wire aluB[32] <- select aluSrc { 1: imm32, 0: rd2 };
```

- Both values of the bit need an arm, or one arm and `_` (`select sel { 1: x, _: '0 }`); otherwise E024.
- The order of the arms means nothing to the tool. The convention is `1:` first, the "then" of a condition.
- It becomes one `Mux<W>(a <- rd2, b <- imm32, sel <- aluSrc)` (the `Mux` gives `b` when `sel` is 1).
- Several conditions join into one selector with a concatenation, which reads better than nesting:

```mhdl
on rising clk {
    state <- select {rst, tick} {
        2'b00: state,     // hold
        2'b01: next,      // the light has lasted long enough
        _:     $RED       // reset, whatever tick is
    };
}
```

**Why one construct (the instructor's choice).** `?:` would be a second way to write the same `Mux`, with a precedence and an associativity of its own and a `?` token beside the `:` of `${NAME:WIDTH}`. One construct is one thing to teach and one to check. The cost is length in the 1-bit case: `select rst { 1: X, 0: Y }` against `rst ? X : Y`.

### The demultiplexer: no `select` target

The first draft wrote a demultiplexer with `select` as a target, and port initializers as default values:

```mhdl
out demuxOut0[4] <- 4'h0;
demuxInput -> select sel { 2'b00: demuxOut0, ... };
```

It is not adopted:

1. Each output would have two drivers, the default and the `select`, with "the last one wins". That is the procedural model of Verilog `always` blocks; Mini-HDL has exactly one driver per bit, and its checker (E030, E031, loops, schedule) depends on it.
2. A port cannot be driven in its declaration, and a `select` as a target is the same idea as a concatenation as a target, which the language rules out on purpose.

A demultiplexer is one multiplexer per output, so it is written as values:

```mhdl
chip Demux4 {
    in  x[4], sel[2];
    out y0[4], y1[4], y2[4], y3[4];
    impl {
        y0 <- select sel { 0: x, _: '0 };
        y1 <- select sel { 1: x, _: '0 };
        y2 <- select sel { 2: x, _: '0 };
        y3 <- select sel { 3: x, _: '0 };
    }
}
```

(`'0` takes the width of `x`.)

### A ROM as a table

A small ROM whose contents are part of the design becomes a `select`, with no file at all:

```mhdl
chip SevenSeg {
    in  digit[4];
    out seg[7];
    impl {
        seg <- select digit {
             0: 7'h3F,  1: 7'h06,  2: 7'h5B,  3: 7'h4F,
             4: 7'h66,  5: 7'h6D,  6: 7'h7D,  7: 7'h07,
             8: 7'h7F,  9: 7'h6F, 10: 7'h77, 11: 7'h7C,
            12: 7'h39, 13: 7'h5E, 14: 7'h79, 15: 7'h71
        };
    }
}
```

## 3. `reg`: registers and the clock block

```mhdl
chip Counter<N = 8> {
    in clock clk;
    in       rst, en;
    out      count[N];
    reg      value[N];               // the chip's state
    impl {
        on rising clk {
            value <- select {rst, en} {
                2'b00: value,        // hold
                2'b01: value + 'd1,  // count
                _:     '0            // reset, whatever en is
            };
        }
        count <- value;
    }
}
```

- **Declaring.** `reg NAME[W];` declares a register: a signal `NAME`, `W` bits wide (1 bit without brackets), that changes only at a clock edge. It goes at the chip level, after the ports, and like `wire` one line may declare several (`reg a[8], b;`). Generics may size it. The ports say what goes in and out of a chip, the `reg` lines what state it holds, and `impl` how it works.
- **Writing: the clock block.** `on rising CLOCK { … }`, in `impl`, holds the writes that happen at the rising edge of `CLOCK`, which must be the chip's `in clock` port (E036). Each statement is `NAME <- VALUE;`. A chip may have several clock blocks, all on its one clock: one block per register, or per part of the design, keeps a design organized.
- **The block is not procedural.** The order of its statements means nothing. Every `VALUE` is computed from the values before the edge, and every register takes its new value at the same edge. So `value + 'd1` reads the old value and is not a combinational loop, for the same reason `Reg`'s `d` is not today, and `a <- b; b <- a;` swaps two registers.
- **One statement per register.** Each register is written by exactly one statement, in a clock block. A second statement, a write to a register outside a clock block, or a clock block that writes a wire is proposed **E037**. A `reg` that no block writes keeps its power-on value, 0 (proposed warning **W006**); an array that nothing writes is a ROM (§4).
- **Hold: the register's own name** (decided). An arm whose value is the register itself, such as `2'b00: value` above, at any depth of nested `select`s, keeps the value. It becomes the `Reg`'s enable, so a hold costs no feedback multiplexer.
- **Power-on value: 0**, as `Reg`'s default `INIT`. A start value comes from a **reset**, as in real hardware: `pc <- select rst { 1: 32'h00400000, 0: pcNext };` is a synchronous reset. (The instructor chose a reset over a declared initial value such as `reg pc[32] = 0x00400000 <- pcNext;`, as more realistic and closer to hardware design.) A design that needs a non-zero value at power-on, without a reset, keeps using `Reg<32, 0x00400000>`; the worked example's `pcReg` stays valid.
- **Becomes** `Reg<W> NAME(clk <- CLOCK, d <- VALUE, we <- ENABLE, q -> NAME)`. `ENABLE` is 0 in the cycles where a hold arm is taken and 1 in the others (`true` when the value has no hold arm), and `VALUE` is the statement's value without its hold arms. The instance's label is the signal's name.
- **Paths.** `top.pc` names both the signal and the register's one-cell memory, which today is E033 ("names both an instance and a signal"). For a `reg` they are one thing and always hold the same value when the tool looks, so the name is allowed: `--watch top.pc` and a spec's `signals` read the value; `--set top.pc=…`, `--dump top.pc` and `expect.state` use the cell.
- `--allow`: a `reg` counts as `Reg`.
- **Registers that all change at each edge**, such as a shift register, are several `reg` lines, or a wire array driven by `Reg` instances in a `for` loop (§4). A register array (§4) is a memory, written in one cell per cycle.
- **The form (decided, revision 6):** a declaration at the chip level and a clock block, the instructor's idea. It separates what a chip holds from how it changes, as the ports and `impl` do, and the clock stays explicit, because the block names it. It replaces revision 5's `reg(clk <- clk, we <- en) count[N] <- count + 'd1;`, whose `we` is now a hold arm. A list of targets after the clock, `on rising clk (r) { … }`, was considered and dropped: the left side of each statement already names what the block writes.
- A registered output port, `out count[N]` driven by a `reg`: later (decided). Meanwhile, `reg value[N];` and `count <- value;`, as above.
- Decided: the worked-example CPU stays structural, and a behavioral CPU is a separate example.

## 4. Arrays: signals and memories

The instructor's idea: arrays of registers, so that memories can be written in the language. Today they cannot be, even from parts. A signal has at most 64 bits, and a `for` can index instance labels (`fa[i]`) but not signals, so a 32 × 32 register file cannot be built from `Reg` chips without 32 wires and a tree of multiplexers written by hand. Every memory is a chip written in Go.

### Arrays of signals

```mhdl
wire q[8][32];          // 8 signals of 32 bits
```

- **Count first, width last** (decided): the brackets come in the order they are used. `q[3]` is a 32-bit signal, `q[3][31..16]` a slice of it, `q[3][0]` one bit. One bracket is a bus, as today (`wire c[N]`), so an array always has two.
- **Each element is a bus**, with the bus rules: one driver per bit, at most 64 bits.
- **A compile-time index** has bare names, as slices do: `q[i]`, `q[N-1]`. An index outside the array is E021.
- **Elements only:** no assignment or comparison of whole arrays, and no arrays of arrays.
- **Paths and traces:** an element is a signal, `top.rf.q[3]`.

The textbook register file, from parts:

```mhdl
// 8 registers of 8 bits, from Decoder, And and Reg; the read is a Mux.
chip RegFile8 {
    in clock clk;
    in       ra[3], wa[3], wd[8], we;
    out      rd[8];
    impl {
        wire q[8][8];
        wire sel[8], load[8];
        Decoder<3> dec(x <- wa, y -> sel);
        for i = 0 .. 7 {
            And    en[i](a <- sel[i], b <- we, y -> load[i]);
            Reg<8> r[i](clk <- clk, d <- wd, we <- load[i], q -> q[i]);
        }
        rd <- q[ra];
    }
}
```

### A signal inside brackets: a run-time index (decided)

- **A signal inside brackets picks at run time:** `x[sel]` a bit of the bus `x`, `q[ra]` an element of the array `q`. Both are a multiplexer, so `--allow` counts them as `Mux`. On a register array, the read is a port of the memory (below).
- **The index has exactly the bits it needs** (E020): 3 bits for the 8 elements of `q`, 3 for the bits of an 8-bit bus. When the count is not a power of two, an index outside reads 0, and `--strict` stops the run.
- **Compile-time or run-time.** An index whose names are all compile-time is a compile-time index, as today. An index that names a signal is a signal expression: a name, a slice (`imem[pc[11..2]]`), or any expression (decided), with constants written with `$`, as in any signal context.
- **Slices stay compile-time:** `x[7..4]`.
- This replaces the language spec's "There is no run-time indexing: use `Mux` or `Decoder`".

### Register arrays: memories in the language (decided)

```mhdl
// The MIPS register file. $zero is never written, so it always reads 0.
chip MipsRegs {
    in clock clk;
    in       ra1[5], ra2[5], wa[5], wd[32], we;
    out      rd1[32], rd2[32];
    reg      r[32][32];
    impl {
        wire write <- we & (wa != 'd0);
        on rising clk {
            r[wa] <- select write { 1: wd, 0: r[wa] };
        }
        names r {
            "$zero", "$at", "$v0", "$v1", "$a0", "$a1", "$a2", "$a3",
            "$t0",   "$t1", "$t2", "$t3", "$t4", "$t5", "$t6", "$t7",
            "$s0",   "$s1", "$s2", "$s3", "$s4", "$s5", "$s6", "$s7",
            "$t8",   "$t9", "$k0", "$k1", "$gp", "$sp", "$fp", "$ra"
        }
        rd1 <- r[ra1];
        rd2 <- r[ra2];
    }
}
```

- **Declaring.** `reg NAME[DEPTH][W];`, at the chip level, declares `DEPTH` registers of `W` bits.
- **One memory.** The tool sees the array as one memory, as it sees a `RAM`. `top.rf.r` is its path, and `top.rf.r[5]` or `top.rf.r[$t0]` a cell. `--load`, `--dump`, `--set`, `--changes`, a spec's `load`, `init` and `expect.state`, and the `init` and `names` statements (§5, §6) all take it, and it counts toward the E051 limit. Traces show its cells only when watched, as for the built-ins.
- **One write port.** One statement in a clock block, `NAME[INDEX] <- VALUE;`, writes the array: it is the array's write port, and a second one is E037. The cell is written at the edge. A hold arm names the cell being written (`0: r[wa]`) and becomes the write enable, so it reads nothing.
- **Any number of read ports.** Each run-time read, such as `r[ra1]`, is a combinational read port, and sees a write after the edge, as with `RegFile` and `RAM`.
- **Power-on: every cell is 0.**
- **A ROM is an array that nothing writes.** The circuit only reads it, its contents come from `init`, `--load` or a spec, and it needs no clock. So the language has no `rom` word (decided).
- **Becomes** one generic built-in memory, with as many read ports as the design reads, not a `Reg` per cell. A `Reg` per cell would make a 1024-word memory 1024 registers, a tree of 1023 `Mux` for each read, and 1024 one-cell memories to the tool. `--allow` counts an array as `RAM`, or `ROM` when nothing writes it, so an exercise that allows only `Reg`, `Decoder` and `Mux` still asks for a register file built from parts.
- **Unlike the `RegFile` chip**, nothing hardwires `$zero` here: the circuit never writes it, but a test can still `--set` it.

### Addresses: base and stride (decided)

```mhdl
reg<BASE = 0x00400000, STRIDE = 4> imem[1024][32];   // nothing writes it: a ROM
...
wire inst[32] <- imem[pc[11..2]];
```

- **By default, a cell's address is its number.** `BASE` and `STRIDE`, the parameters of `ROM` and `RAM`, give each cell an address for the tool: `@` lines in `.hex` files, the addresses of `--dump`, and `--dump top.imem@0x00400000:4`. The worked example's programs then load into this array as they load into `InstrMem`. They are written as parameters after `reg` (decided).
- **`STRIDE` is the distance between the addresses of neighbouring cells,** so cell `i` is at `BASE + i × STRIDE`. It says whether the addresses count bytes or cells. MIPS addresses count bytes, and a word has 4, so `imem` needs `STRIDE = 4`: the words of `arraysum-data.hex` (`@0x10010000`, five words) are at `0x10010000`, `0x10010004` … `0x10010010`, as a MIPS program reads them.

  | | `STRIDE = 4` | `STRIDE = 1` |
  | --- | --- | --- |
  | Cell 1's address | `0x00400004` | `0x00400001` |
  | `@0x00400004` in a `.hex` file goes to | cell 1 | cell 4 |
  | `--dump top.imem@0x00400008:2` shows | cells 2 and 3 | cells 8 and 9 |
  | Dump addresses match the PC and MARS | yes | no |

  The cell width cannot give the stride: a word-addressed 32-bit memory has `STRIDE = 1`, a byte-addressed one `STRIDE = 4`, and the seven-segment ROM, 7-bit cells indexed by the digit, `STRIDE = 1`.
- **They do not change the circuit,** which reads and writes by cell number, so the address arithmetic, `pc[11..2]`, is in the design, where students see it: dropping the two low bits of `pc` is the circuit's division by the stride. The tool cannot check that the declaration and the index agree, but dump addresses show a mismatch. With `pc[11..2]` as the index, an address outside the memory lands on another cell, as in hardware with no address decoding; `InstrMem` reports such an access under `--strict` instead.

### Later

- Arrays as ports (decided: arrays are declared inside a chip first).
- Two write ports, which need a rule for a cell written twice in one cycle.
- A read that waits for the clock, as in real SRAM, perhaps with the pipeline unit.

## 5. Initial contents of a memory: `init`

The first draft proposed an `init` block in the chip with `table <- @load("file.hex")`, and `--define NAME="path"` with `$(NAME ?? default)` to choose the file from the command line. It splits into two cases:

- **Contents that are part of the design** (the seven-segment table, a microcode ROM, a register preset the design relies on): inline data in the design, in an `init` statement, below.
- **A program or data image** is input to the design, not part of it: it stays on the command line (`--load top.imem=prog.hex`) and in test specs (`load`).

Not adopted: `@load("path")` in a design. A relative path is ambiguous (current directory or the `.hdl` file's folder); on the exam server a design that opens files is a sandbox problem (a submission could load any file into a ROM and print it with `--dump`), which the spec rules for `-I` would have to cover too; and `--define` with `??` adds a string-valued preprocessor beside the integer generics, under a `$` that already means "compile-time integer". `--load` already replaces a memory's contents at run time.

```mhdl
ROM<AW = 4, DW = 7, DEPTH = 16> table(addr <- digit, rd -> seg);
init table {
    0x3F, 0x06, 0x5B, 0x4F, 0x66, 0x6D, 0x7D, 0x07,
    0x7F, 0x6F, 0x77, 0x7C, 0x39, 0x5E, 0x79, 0x71
}

RegFile<32, 32> rf(clk <- clk, ra1 <- rs, ...);
init rf {
    "$gp": 0x10010000,            // the base of DataMem
    "$sp": 0x7FFFEFFC
}
```

- **A statement (revision 6).** `init TARGET { … }`, in `impl`, names the memory it fills:
  - an instance of a memory chip (`ROM`, `RAM`, `InstrMem`, `DataMem`, `RegFile`, `Reg`, `DFF`), as `init rf` above;
  - a register array of the chip (§4): `init r { … }`;
  - a memory inside an instance, by its path from the chip: `init rf.r { … }` fills the array `r` of a `MipsRegs rf`.

  It replaces revision 5's block after an instance's connection list, so every memory takes its contents in one way, and a CPU can preset a register file that another chip declares. A target that is not a memory is an error (proposed **E053**).
- A `reg` that is not an array takes no `init`: it starts at 0, and a start value comes from a reset (decided, §3).
- Values are integers or `$NAME`, as `select` labels are (an expression goes through a `const`), and must fit the cell width (E022). A list fills consecutive cells from the memory's first cell; `ADDR:` moves to an address and the following values continue from there, as `@` lines do in a `.hex` file. Addresses are as everywhere in the tool: byte addresses for `InstrMem` and `DataMem`, register numbers for `RegFile`, cell numbers for a register array, or its addresses when it has a base and a stride (§4).
- **A position may also be a cell name**, written as a string: `"$gp": 0x10010000`. The name must be one the memory's `names` statement gives (§6).
- A value outside the memory, a cell given twice, or a name the memory does not have is E053, with the nearest name as help (`did you mean '$gp'?`).
- **Several chips.** A chip may `init` a memory once. An `init` in an enclosing chip applies after the inner chip's, cell by cell, so a CPU's `$gp` wins over a preset inside its register file (decided).
- **Order:** `init` is the power-on state; `--load`, a spec's `load`, `--set` and a spec's `init` apply after it, in that order, and override it.
- Decided: the worked-example CPU presets `$gp` with `init`, as above, and its tests stop presetting it.

## 6. Cell names: `names`

The instructor's idea: name the cells of a memory in the design. The tool already has cell names, but only the `mips` library's `RegFile` has any, `$zero` to `$ra`, written in Go (`RegNames` in `lib/mips`). Every part of the tool takes them:

- paths (`top.rf.r[$t0]`) and `--set`;
- a spec's `init` and `expect.state` keys;
- the name column of `--dump`, `--changes` and `run --json`;
- the comments of an exported `.hex`.

The component model made them data of the memory's `Layout` so that any memory could have them, but nothing in the language can set them.

They are also wrong for any other register file. `RegFile<16, 8>`, the register file of a toy 8-register CPU, dumps as `r[0] $zero` to `r[7] $a3` (checked with the current tool). `RegFile<32, 64>` names only its first 32 registers.

```mhdl
RegFile<32, 32> rf(clk <- clk, ra1 <- rs, ra2 <- rt, wa <- wa, wd <- wd, we <- regWrite,
                   rd1 -> rd1, rd2 -> rd2);
names rf {
    "$zero", "$at", "$v0", "$v1", "$a0", "$a1", "$a2", "$a3",
    "$t0",   "$t1", "$t2", "$t3", "$t4", "$t5", "$t6", "$t7",
    "$s0",   "$s1", "$s2", "$s3", "$s4", "$s5", "$s6", "$s7",
    "$t8",   "$t9", "$k0", "$k1", "$gp", "$sp", "$fp", "$ra"
}

RegFile<16, 8> rf(clk <- clk, ...);
names rf {
    "zero", "r1", "r2", "r3", "r4", "r5", "r6", "sp"
}
```

With the second block, the toy CPU's register is `top.rf.r[sp]` in a path and `"sp"` in a spec, and its dumps and `--changes` show `sp`.

- **Decided: names are given only in the design**, where the memory is declared or instantiated, or by a chip above it through a path (`names rf.r { … }`). No built-in chip has names of its own: `lib/mips` drops `RegNames`, and `mhdl chips RegFile` no longer says "named $zero to $ra". The MIPS names live in the CPU's source, as in the first block.
- **A statement (revision 6).** `names TARGET { … }` takes the targets of `init` (§5) that have more than one cell: an instance of `ROM`, `RAM`, `InstrMem`, `DataMem` or `RegFile`, a register array, or a memory inside an instance. A memory is named once in a design: a second `names` for it, in the same chip or another, is E054.
- A one-cell memory (`Reg`, `DFF`, a `reg` that is not an array) takes no names: its path is the instance or the register itself. On those, or on anything that is not a memory, `names` is an error (proposed **E054**).
- **The block has the shape of `init`.** A list of names fills consecutive cells from the first, and `ADDR:` moves to an address. `{ 0: "$zero", 1: "$at", … }`, as in the instructor's sketch, is the same block with an address on every entry. A cell the block leaves out has no name.
- **What a name looks like.** A name is a string: an optional `$`, then letters, digits and `_`. That keeps out the characters that paths and flags use (`.`, `[`, `]`, `*`, `:`, `@`, `=`, as in `--dump top.rf:VIEW@ADDR:COUNT`).
- A name must not read as a number (`"8"`, `"0x10"`), because a key such as `8` already means an address.
- Two cells cannot share a name. A name that breaks any of these rules is E054.
- **Where the names show.** Wherever the library's names show today. `sim`, `trace` and `memfile` need no change, because they read the `Layout`.
- `--allow`: nothing.

**Tests that use names.** A spec that says `"$v0"` now depends on the student's design naming its registers. When it does not, the error says so: `top.rf has no cell named '$v0': its cells have no names`, with the help "name the cells with a 'names' statement, or use the register number". An exam can give the `RegFile` line and its `names` statement in the starter file, or write its specs with register numbers.

**Strings.** Mini-HDL has no strings today: a `"` is an error whose help says so. The language spec also says "In source, `$` always starts a compile-time value: register names such as `$t0` appear only in paths and test specs, never in `.hdl` files". Quoting a cell name keeps that rule, now read as "outside a string". It also says what a name is: text for the tool, not a signal or a value. A string is valid only as a name in `names` and as a position in `init`. Anywhere else it is E001 ("a string names a memory cell, in 'names' or 'init'").

**Not proposed: program labels.** Names for `DataMem` addresses (`count`, `total`) or `InstrMem` addresses (`loop`) belong to a program, not to the design, and change with each program. If they are wanted later, they should come with the program, for example as a `names` key in the test spec next to `load`.

## 7. The clock, and inputs over time

The instructor's ideas. Today the clock is implicit: every clocked built-in (`DFF`, `Reg`, `RAM`, `DataMem`, `RegFile`) changes at the one edge of each cycle, and no line of the design says so; only traces show a `clk`, which the tool adds. An explicit clock shows in the design what drives the registers, as a schematic and Verilog do, and says which input of a circuit is its system clock. A run, in turn, needs a way to say what its inputs do over time, as a Verilog test bench does: `rst` is 1 from time 0 and becomes 0 later.

The counter of §3 declares its clock, `in clock clk;`, and its clock block names it, `on rising clk`. In a structural design, every clocked instance takes the clock with `<-`:

```mhdl
Reg<32, 0x00400000> pcReg(clk <- clk, d <- pcNext, we <- true, q -> pc);
Counter ticks(clk <- clk, rst <- rst, en <- go, count -> n);
```

### The clock (decided: explicit, an input, connected with `<-`)

- **Declaration.** `in clock NAME;` declares a chip's clock: a 1-bit input, on a line of its own. A chip has at most one: the design has a single clock domain, as today (the language spec leaves multiple clocks out of scope).
- **Connected like any input.** Every clocked built-in has a clock input `clk`, and a user chip's clock is a pin under its declared name. Both are connected with `<-`, and a clock input left unconnected is E013, as any input is. Inside the chip, a clock block names the clock: `on rising clk { … }` (§3).
- **What a clock input takes.** Only a clock: the enclosing chip's clock input. In turn, a clock feeds only clock inputs and clock blocks: not a data input, an operator or a `select`. A clock block names only the chip's clock. All are E036. The reason is the simulator, which has one clock domain:
  - a clock made by logic, gated or divided, would be a second domain, which it cannot run;
  - a clock as data has no single value during a cycle.
- **Slow circuits.** To run part of a circuit more slowly, use an enable, as `tick` does in the traffic light (§10). That is also the practice in real designs.
- **State needs a clock.** A chip whose state changes therefore declares a clock: its clock blocks and the `clk` of its clocked instances need one. A register array that nothing writes, a ROM, needs none. A clock input that nothing uses is W001 (an unused input gets no warning, but an unused clock is most likely a missing connection).
- **In the top chip, the tool drives the clock**, from the period. Chip-test vectors, `--set`, `--drive` and `--until` don't take it, and `tick` in a chip test advances it. The cycle column of `--table` is the clock, so tables and JSON rows leave it out (decided at stage 2). Traces show it under its declared name, in place of the `clk` the tool added before; a design without a clock has none in its trace (decided at stage 2).
- **The simulation does not change.** There is one rising edge per cycle, and a cycle is still settle, sample, edge. The elaborator checks the clock wiring and then drops it, because no chip reads its clock during a cycle; `sim` and the scheduler see what they see today.
- **Words.** `clock` is a word only after `in`, so `in clock;` still declares an input called `clock`; `on rising` starts a clock block only at the start of a statement.

### Inputs over time

A Verilog bench drives the reset with a process:

```verilog
initial begin
    rst = 1;
    #20 rst = 0;
end
```

Mini-HDL writes the same thing as data: a **waveform**, the times at which a top input changes and its value from each time on. It is a table, like `select` and `init`, and it goes where a run's inputs go today, in the test spec and on the command line:

```json
{
  "kind": "run",
  "top": "TrafficLight",
  "files": ["traffic.hdl"],
  "period": "10ns",
  "maxCycles": 50,
  "drive": {
    "rst":  { "0ns": 1, "10ns": 0 },
    "tick": { "0ns": 0, "40ns": 1, "50ns": 0, "90ns": 1, "100ns": 0 }
  },
  "expect": { "signals": { "top.yellow": 1 } }
}
```

```sh
mhdl run traffic.hdl --top TrafficLight --drive 'rst=0ns:1, 10ns:0' --table
```

- **Times.** A time with a unit (`20ns`, `500ps`, `1us`) counts from the start of the run. A plain number is a cycle (`"2": 0`), the numbers `--table` shows.
- **Values** are written as everywhere in a spec, and must fit the input. Before its first time an input is 0, as today. Times must increase in the order they are written; two times on one cycle, and a change at or after the cycle ceiling, are errors (decided at stage 2).
- **A change happens at the start of a cycle** (decided), just after an edge, where today's traces already put every change. A time that is not a multiple of the period is an error naming the two nearest cycle starts.
  - The reason is the simulator, which changes inputs only between cycles.
  - A change in the middle of a cycle would reach the registers at the same edge as one at its start, so the tool asks for the start rather than moving it silently.
  - The rule is about waveform times only, in `drive` and `--drive`. Chip-test vectors have no times, `--set` holds for the whole run, `init` and `load` set memories before it, and signals inside the design are computed by the circuit.
- **Other inputs.** `--set NAME=VALUE` remains, as a waveform with a single value. Giving both for one input is an error.
- **The fixed-point stop waits for the last change of every waveform.** A run whose state stops changing during reset, or while it waits for a `tick`, is not finished.
- **Chip tests keep their vectors**: in each vector `set` changes inputs and `tick` advances the clock. Waveforms are for runs, `mhdl run` and run tests.
- **No `reset` port (decided).** A reset is an ordinary input, in a chip and at the top, and the waveform drives it: `"rst": { "0": 1, "1": 0 }` holds it during cycle 0. This replaces both `--reset NAME[:CYCLES]` and the `reset` port of revision 3.
- **A bench chip later (decided).** If students should write benches in the language, the same tables could sit in a bench chip, with no ports, that instantiates the design (`drive rst { 0ns: 1, 10ns: 0 };`). The spec form comes first, because the exam platform already runs specs.

**Not proposed: repeating waveforms.** The instructor's sketch of a square wave (`"tick": { "initial": 0, "period": "10ns" }`) was meant to make the clock explicit. The clock already is: declared with `in clock`, wired with `<-`, timed by `--period` and drawn in traces under its own name. No other input needs to repeat: a slow enable such as `tick` comes from a counter inside the design, as in real hardware, and a test lists the changes that matter in a table.

### The period (decided)

- `--period TIME` (`10ns`, `500ps`; default 10 ns, today's fixed trace step) and the spec key `"period"` give the length of a cycle.
- The period belongs to the run, not to the design: in real flows it is a constraint given to the tools and the test bench, not a line of the circuit.
- It sets the time in traces: each cycle is one period, and the clock rises at its start and falls at its middle. Waveform times count in it.
- It also sets the time in the run's report, as in "stopped at a fixed point after 12 cycles (120 ns)"; `run --json` adds `"period": "10ns"` and `"time": "120ns"`, next to the number of cycles (decided at stage 2).
- A chip test may give a `period` too, for the time of its trace (decided at stage 2).
- With a period, a single-cycle and a multicycle CPU can be compared by the time a program takes, not only by its cycles.

**Later: a timing check.** A period tests a design only when the tool knows how long its logic takes. The pieces:

- a delay for each built-in chip, in a table that a spec can adjust;
- a static search for the longest path through the netlist.

With them, `mhdl check --period 600ps` could answer "the longest path, imem → rf → alu → dmem → wbMux → rf.wd, takes 800 ps, which does not fit in 600 ps": the single-cycle `lw` path of the textbook. The simulation stays zero-delay (the language spec keeps gate delays out of scope). This is a separate proposal.

### What it costs

- **Every design with state changes:** the worked example, the counter examples and their specs, and any exam already written. The std chips are combinational and do not change. A missing clock is E013, with a help that writes the fix: "declare 'in clock clk;' in chip Cpu and connect clk <- clk".
- **The lecture.** The lecture handoff (`CCC403…/Documents/HANDOFF_06-MiniHDL.md`) shows today's language. If this lands before the class, its demos and verified outputs must be produced again.

## 8. `--allow`

| Construct | Needs |
| --- | --- |
| `~` | `Not` |
| `&`, `\|`, `^` | `And`, `Or`, `Xor` |
| `+` | `Add` |
| `-` | `Add`, `Not` |
| `==`, `!=` | `Eq` (`!=` also `Not`) |
| `<`, `<=`, `>`, `>=` | `Lt` (`<=`, `>=` also `Not`) |
| `select`; a signal inside brackets, on a bus or a wire array | `Mux` |
| `reg` | `Reg` |
| a register array | `RAM`, or `ROM` when nothing writes it |
| arrays of signals, `init`, `names`, `in clock`, `on rising` | nothing |

The message names the construct: `error[E060]: '&' is an And, which is not allowed in this exercise`, with today's help line listing the allowed chips. Every construct that is not allowed is reported, the ones inside another one too (decision 65).

**`--lib` does not restrict the constructs** (decided at stage 1). `--lib` chooses the chips a design may name, and `&` is part of the language, so the constructs always use the `core` chips, even under `--lib mips` or with a user chip called `And` (W003). Only `--allow` restricts them.

## 9. Diagnostics (proposed)

| Code | Problem | Example message | Help |
| --- | --- | --- | --- |
| E001 | Operators mixed without parentheses; a shift on signals; a string outside `names` and `init` | `'&' and '==' need parentheses here`; `'<<' is not an operator on signals` | `write (a & b) == c`; `shift with a concatenation, as in {a[6..0], 1'b0}` |
| E013 | A clock input not connected (today's code) | `'clk' of pcReg is not connected` | `declare 'in clock clk;' in chip Cpu and connect clk <- clk` |
| E020 | Operand widths; arms of different widths; an index of the wrong width | `operands of '+' have 8 and 4 bits`; `the index 'ra' has 4 bits, but 'q' has 8 elements: it needs 3` | as today's E020 |
| E021 | A compile-time index outside an array (today's code) | `'q' has 8 elements, so q[8] is outside it` | `its elements are q[0] to q[7]` |
| E023 | A bare integer as an operand (today's code) | `a bare integer is not a signal` | `write 'd1, which takes the width of 'count', or 8'd1` |
| E024 | `select` does not cover every value | `select on 'state' does not cover 3` | `add a '_:' arm, or the missing values` |
| E035 | `select` label given twice | `label 0x20 is given twice` | `keep one arm for each label` |
| E036 | Clock wiring | `'en' is not a clock, so it cannot drive pin 'clk' of Reg<8>`; `the clock 'clk' drives pin 'a' of And, a data input`; `the clock 'clk' cannot be used as data`; `chip Cpu has two clocks, 'clk' and 'slow'`; (stage 3) `on rising en: 'en' is not the clock of chip Counter` | `connect the clock of chip Cpu: 'clk <- clk'`; `to slow a circuit down, use an enable` |
| E037 | A register written out of place | `'value' is a register: write it in an 'on rising clk' block`; `'count' is written twice, here and at line 12`; `'next' is a wire, and a clock block writes only registers`; `a clock block writes a whole register, not 'r[1..0]'`; (stage 5) `'r' is written twice, but a register array has one write port` | `write each register in one statement, and choose between its values with select` |
| E053 | Invalid `init` | `RegFile has no register 32`; `'$gq' is not a cell name of rf`; `Mux is not a memory, so it takes no init`; `a reg starts at 0, so 'pc' takes no init` | `did you mean '$gp'?` |
| E054 | Invalid `names` | `'8' cannot name a cell: it reads as an address`; `'$t0' names cells 8 and 9`; `Reg has one cell, so it takes no names`; `the cells of rf.r are named twice, in MipsRegs and in Cpu` | `a name is an optional '$', then letters, digits and '_'` |
| E060 | Construct not allowed | `'+' is an Add, which is not allowed in this exercise` | as today |
| W004 | Unreachable `_` arm | `every value of 'aluOp' has an arm, so '_' is never taken` | `remove it` |
| W005 | `'1` as an operand of `+`, `-` or a comparison | `'1 is all ones here (0xff), not the number 1` | `write 'd1 for the number 1` |
| W006 | A `reg` that no clock block writes | `register 'value' is never written, so it stays at 0` | `write it in a clock block: 'on rising clk { value <- ...; }'` |

Each new code gets a file in `examples/checks/` and a `.golden` file. Errors in a waveform are spec errors, reported as today's are: `'25ns' is inside cycle 2 (20 ns to 30 ns); a change happens at the start of a cycle`.

## 10. An example that uses everything

A traffic light, a Moore machine:

```mhdl
// A traffic light: green, yellow, red, green, ...  tick is 1 when the
// current light has lasted long enough.
chip TrafficLight {
    in clock clk;
    in       rst, tick;
    out      green, yellow, red;
    reg      state[2];
    impl {
        const GREEN = 0;
        const YELLOW = 1;
        const RED = 2;
        wire next[2] <- select state {
            $GREEN:  $YELLOW,
            $YELLOW: $RED,
            $RED:    $GREEN,
            _:       $RED            // the fourth value of a 2-bit state
        };
        on rising clk {
            state <- select {rst, tick} {
                2'b00: state,        // hold
                2'b01: next,         // the light has lasted long enough
                _:     $RED          // reset, whatever tick is
            };
        }
        green  <- state == $GREEN;
        yellow <- state == $YELLOW;
        red    <- state == $RED;
    }
}
```

With the spec of §7, reset holds in cycle 0 and the light is red from cycle 1. The two ticks, in cycles 4 and 9, turn it green from cycle 5 and yellow from cycle 10. After the last change of `tick`, nothing changes, and the run stops at the fixed point with `yellow` at 1.

- **Constants are written with `$` everywhere in the chip body:** in labels, in arms and in comparisons (`$GREEN`). That is the instructor's rule, so one constant has one spelling in a chip body.
- **Where `$` is not written (decided):** in every compile-time expression, where names are bare today and `$` is an error ("inside an expression, write the name alone"). These are generic arguments (`< … >`), the `const` line itself, widths (`[N]`), bit and slice indices (`a[i]`, `x[N-1..0]`), instance indices (`fa[i]`), and `for` and `if`. `$` marks a constant used as a value.
- `$YELLOW` in an arm takes the width of `next`, 2 bits.
- `tick` is a clock enable: the light changes only in cycles where it is 1, which is how a slow circuit runs on a fast clock.
- The state is declared next to the ports and changes only in the clock block, where `2'b00: state` holds it. Its selector joins two conditions, and reset wins through `_`.

## 11. What changes in the tool

- **Lexer:**
  - tokens `~`, `&`, `|`, `^` (`&&` and `||` exist for compile-time expressions);
  - unsized literals (`'d1`, `'h3F`, `'b101`) beside the fill literals;
  - strings (`"$t0"`: one line, no escapes);
  - keywords `select` and `reg`. No current example or std file uses `select` or `reg` as a name (checked).
  - `init` and `names` are words only at the start of a statement, before a memory's name; `on rising` only at the start of a statement; and `clock` only after `in`. So a signal may still be called `init`, `on` or `clock`.
- **Parser and AST:** signal expressions in the `Value` grammar with the precedence above; `select` as a value; `reg` lines at the chip level, arrays and parameters included; `on rising` clock blocks; `init` and `names` statements with a target path; arrays of signals and run-time indexes; `in clock` port lines. The canonical printer and its round-trip test cover them.
- **Elaborator:**
  - the rewrite into built-in chips, with hidden, named signals, and width inference from context;
  - clock blocks into `Reg`s, with a hold arm as the enable; register arrays into the generic memory, with a read port for each run-time read; run-time indexes on buses and wire arrays into `Mux` trees;
  - E024, E035, E036, E037, E053, E054, W004, W005, W006, E020 and E021 for indexes, and E013 for a clock input;
  - the `reg` path rule, `--allow` per construct, and `init` and `names` into the memory's `Layout`, through a path when the memory is inside an instance;
  - the clock check, after which the clock wiring is dropped.
- **`builtin` and `lib/core`:**
  - a clock pin kind: `clk` on `DFF`, `Reg`, `RAM`, `DataMem` and `RegFile`;
  - a new chip `Lt<N, SIGNED>`, `SIGNED` 0 or 1, with its `testkit` contract run; `mhdl chips` shows it;
  - a generic memory with any number of read ports, on `state.Array` as `RAM` is, which register arrays become. A design cannot name it, and `--allow` counts it as `RAM` or `ROM`.
- **`lib/mips`:** `RegNames` removed.
- **CLI and specs:**
  - `--drive NAME=TIME:VALUE, …` and `--period TIME` on `run`;
  - the spec keys `drive` and `period` for run tests;
  - the fixed-point stop after the last waveform change;
  - time in the run report and in `run --json`.
- **`trace`:** the clock under its declared name, and the period as the time step; the elements of wire arrays as signals, and the cells of register arrays when watched.
- **Unchanged:** the cycle and the scheduler of `sim`, which gained only the waveform inputs and the fixed-point hold of stage 2; `memfile`.
- **Examples:**
  - every design with state takes `in clock clk;` and connects it;
  - the worked CPU names its `RegFile` with `names rf { … }` and presets it with `init rf { "$gp": … }`, and its tests drop the `$gp` preset;
  - behavioral versions of the counter, `SevenSeg`, `ALUControl` and the traffic light go in `examples/`, next to the structural ones, which stay: they are the exercises;
  - `RegFile8` (from parts), `MipsRegs` and an instruction memory written as arrays;
  - `run_examples.sh` and the golden files.
- **Docs:**
  - a spec section "Behavioral shorthand" after *Slices, concatenation and repetition*, a section on the clock and waveforms, and the decisions in "Decisions to confirm";
  - the spec's sentence on `$` in source, now "outside a string";
  - the spec's *Signals, widths and sub-buses*, with arrays and run-time indexes in place of "There is no run-time indexing";
  - the `RegFile` row, which loses its names;
  - the component model (`Lt`, the clock pin, names set in the design, the generic memory that register arrays become);
  - the VS Code grammar (new keywords, operators, literals and strings);
  - the lecture handoff, if the clock lands first (§7).

## 12. Build order

1. Operators, `select`, unsized literals, `Lt`, the `--allow` mapping (all combinational, one step). **Done** (Nov 28).
2. The explicit clock, `--period` and waveforms (`--drive`, `drive`); every example moves to `in clock`. **Done** (Nov 28).
3. `reg` declarations and clock blocks. **Done** (Nov 28).
4. `init` and `names` statements, with strings; `RegNames` removed; the worked CPU's names and `$gp`. **Done** (Nov 28).
5. Arrays: arrays of signals, run-time indexes, and register arrays as memories, with a base and a stride; the behavioral CPU. **Done** (Nov 29).

Each step: discuss the open decisions first, then code, tests, golden files, docs, `run_examples.sh`. Step 2 is the largest change for existing designs, so it is better done before more examples and exams are written against the implicit clock.

Later, each a proposal of its own: the timing check (§7), a bench chip (§7), wildcard labels (§2), a `reg` driving an `out` port (§3), arrays as ports, two write ports and reads that wait for the clock (§4).

## 13. Decisions

**Decided by the instructor (1 to 17 on Nov 27, 2026, 18 to 55 on Nov 28, 56 to 66 on Nov 29):**

1. Parentheses are required when bitwise operators meet each other, comparisons or arithmetic (§1).
2. No bare integers as operands. A number next to an operand is an unsized literal, `'d1`, `'h3F` or `'b101`, which takes the other operand's width (§1).
3. Signed comparison through the chip `Lt<N, SIGNED>`, `SIGNED` `0` or `1`; the operators are unsigned (§1).
4. Wildcard `select` labels: later (§2).
5. A `reg` driving an `out` port: later (§3).
6. Inputs over time are `drive` waveform tables in run specs and `--drive` on the command line, with times or cycle numbers. A bench chip in the language comes later. There is no `reset` port: a reset is an ordinary input (§7).
7. The behavioral CPU is a separate example; the worked example stays structural (§3).
8. The worked-example CPU presets `$gp` with `init` (§5).
9. `std/mips.hdl` stays as it is (§2).
10. The word is `names` (§6).
11. Cell names are given in the design, where the memory is declared or instantiated, or by a chip above it through a path; no built-in has names of its own (§6).
12. `$` marks a constant used as a value in a chip body, `select` labels included. Every compile-time expression (`< … >`, widths, indices, `for`, `if`, `const`) keeps bare names (§10).
13. The clock is explicit, declared `in clock clk;` (§7).
14. The clock is connected with `<-` like any input. Inside a chip, clock blocks name it; decision 18 replaces revision 5's `reg(clk <- clk, we <- en) NAME[W] <- VALUE;` (§3, §7).
15. `--period TIME`, default 10 ns, and the spec key `"period"` (§7).
16. No repeating waveforms: the clock is the only signal that repeats, and the tool makes it from the period (§7).
17. A waveform, in `drive` or `--drive`, changes only at the start of a cycle; `period` stays a top-level spec key (§7).
18. Registers are declared at the chip level, next to the ports (`reg value[N];`), and written in clock blocks, `on rising clk { … }`, registers and register arrays alike (§3, §4).
19. A hold names the register itself (`2'b00: state`), with no new word (§3).
20. Arrays of signals and register arrays, declared inside a chip; arrays as ports later (§4).
21. A signal inside brackets is a run-time index, a multiplexer, on buses and arrays alike (§4).
22. A register array is one memory to the tool: a path, cells, `--load`, `--dump`, `--set`, `--changes`, `expect.state`, `init`, `names` and the E051 limit (§4).
23. Inside the tool, a register array becomes one generic built-in memory, not a register per cell; `--allow` counts it as `RAM`, or `ROM` when nothing writes it (§4, §8).
24. One write port per register array, any number of read ports (§4).
25. Reads are combinational, and writes happen at the clock edge (§4).
26. An index has exactly the bits it needs; outside the array it reads 0, and `--strict` stops the run (§4).
27. Cells are numbered; a base and a stride may give the tool their addresses (§4).
28. No `rom` word: a register array that nothing writes is a ROM (§4).
29. `init` and `names` are statements that name their memory (an instance, a register array, or a memory inside an instance), and replace revision 5's blocks after an instance's connections (§5, §6).
30. Arrays are declared count first, width last: `wire q[8][32]` (§4).
31. A base and a stride are parameters after `reg`: `reg<BASE = 0x00400000, STRIDE = 4> imem[1024][32];` (§4).
32. A run-time index may be any signal expression (§4).
33. A `reg` that no clock block writes is warning W006 (§3).
34. An `init` in an enclosing chip applies after the inner chip's, cell by cell (§5).
35. A `select` on more than one bit becomes a table multiplexer made for it, not `Eq` and `Mux` chains (§2).
36. The constructs use the `core` chips whatever `--lib` says; only `--allow` restricts them (§8).
37. An expression before `->` goes in parentheses, `(a & b) -> y;` (§1).
38. A design without a clock has no clock in its trace (§7).
39. Tables and JSON rows leave the clock out; watching only the clock without a trace is W002 (§7).
40. A chip test may give a `period`, for the time of its trace (§7).
41. Waveform times are written in the order they happen; two times on one cycle, and a change at or after the cycle ceiling, are errors (§7).
42. `mhdl run --json` gives `period` and `time` as times, `"10ns"` and `"120ns"`, next to `cycles` (§7).
43. The `reg` lines come after all the port lines; a port after a `reg` line is E001, whose help says to move it up (§3).
44. A statement of a clock block writes a whole register: a slice as its target is E037 (§3).
45. Clock blocks may sit inside `if` and `for`, as any statement, and take both arrow forms, `r <- v;` and `(v) -> r;` (§3).
46. A register that no block writes is still a `Reg` (with W006), so `--set` and `init` can give it a value it keeps (§3).
47. A register that nothing reads gets W001, as a wire does (§3).
48. Arrays of registers (`reg r[8][32];`) are E001 until stage 5 (§4).
49. `on falling` is E001: registers change at the rising edge (§3).
50. A hold arm leaves the data: the data is the `select` without its hold arms, and with one arm left it is that arm's value, with no multiplexer; the enable is a `select` on the same selector (§3).
51. A value in `init` is written as a `select` label is: an integer, a sized literal of the cell's width, or `$NAME` (§5).
52. An `init` of a cell that ignores writes, such as register 0 of `RegFile`, is E053, not a value silently dropped (§5).
53. `init` and `names` may sit anywhere a statement goes, inside `if` and `for` included. Their target is a path of instance labels from the chip (`rf`, `fa[2]`, `cpu.rf`); a `reg`, a signal and an instance of a user chip are not targets (§5, §6).
54. The elaborator checks what the source shows (the target, the form of each name, a statement written twice in a chip); what needs the built memory (its cells, their width and names, a memory named in two chips, a hardwired cell) is checked when the chips are built, which `mhdl check` does too. A chip used many times reports each mistake once (§5, §6).
55. The lecture follows the worked CPU: `sum.json` without `$gp`, and `cpu.hdl`'s `init rf` mentioned where the slides explain `$gp` (§5).
56. A wire array has 1 to 65,536 elements (E052); a register array is bounded by the cells of the design (E051) (§4).
57. The parser reads an index as an expression or a signal expression, and the names decide: an index whose names are all compile-time names is compile-time, one that names a signal picks at run time; a number next to a signal is E023 (`'d1`) (§4).
58. A run-time index is not a target (E032): a demultiplexer drives each element with a `select`; the one exception is the write of a register array (§4).
59. The reads of a register array at the same index share one read port; a compile-time index is a port with a fixed address (§4).
60. `reg<BASE = …, STRIDE = …>` gives every array of its line its addresses, by name only; on a single register it is E050 (§4).
61. A register array's cells take its own path (`top.rf.r[5]`), and dumps label them `r[5]`; `--watch top.q` and `probe q;` on a wire array show every element (§4).
62. A wire array that nothing drives (E031) or uses (W001) is reported once, not for each element; a register array that nothing reads is W001 (§4).
63. Arrays of arrays, arrays as ports and arrays driven in their declaration are E001 (§4).
64. The behavioral CPU comes with stage 5, in `examples/mips/cpu/behavioral.hdl`, next to the structural CPU: a reset in cycle 0, its memories at the structural CPU's paths, and the structural CPU's specs and results (§3, §4).
65. Under `--allow`, every construct that is not allowed is reported (E060), the ones inside another one too, each at its operator: one run lists every chip a design needs, as it does for instances (§8). Until then only the outermost construct of an expression was.
66. A bare integer is reported by the checker, not the parser, since only the checker knows the width it should have: E023's help writes the literal with that width, `'d1` or `4'd1` for a 4-bit operand (§1).

**Open:** none. Every stage of the build order (§12) is built. Later, each a proposal of its own: the timing check (§7), a bench chip (§7), wildcard labels (§2), a `reg` driving an `out` port (§3), arrays as ports, two write ports and reads that wait for the clock (§4).
