# Mini-HDL Behavioral Constructs (Proposal)

Status: proposal, Nov 27, 2026. Nothing here is implemented. It refines the instructor's first draft (`select` as a multiplexer, `select` as a demultiplexer target, a chip `init` block with `@load` and `--define`) after a review, and adds operators on signals and `reg`. The instructor accepted the direction; §12 lists what he has decided and what is still **Open**.

**Revisions (Nov 27, 2026), at the instructor's request:**

- **Revision 2:**
  - no `?:` operator: `select` is the only behavioral multiplexer (§2);
  - no `<<` or `>>` on signals: a shift by a constant is a concatenation (§1);
  - new: cell names given on a memory instance, the instructor's idea (§5).
- **Revision 3:**
  - the instructor's decisions on the first eleven open points (§12);
  - constants are always written with `$` in a chip body, `select` labels included;
  - new: an explicit clock, the instructor's idea (§6).
- **Revision 4:**
  - the clock is an input, `in clock clk;`, connected with `<-` like any other, `reg` included (§3, §6);
  - no `reset` port: a reset is an ordinary input, and runs drive inputs over time, as a Verilog test bench does (§6);
  - `SIGNED` is `0` or `1` (§1);
  - the spelling of the unsized literal, `'d1` or `?'d1`, is discussed (§1).
- **Revision 5:**
  - unsized literals are `'d1`, `'h3F` and `'b101` (§1);
  - the instructor's readings of `$`, the form of `reg`, waveforms in specs and no `reset` port are settled (§12);
  - repeating waveforms were considered and dropped: the clock, the one signal that repeats, comes from `--period` (§6);
  - `period` stays a top-level spec key, and a waveform changes only at the start of a cycle (§6).

## Goals and principles

Today every piece of logic in Mini-HDL is a chip, and the only shorthand is for wiring: slices, concatenation and repetition "replace only the chips that are pure wiring (`SignExt`, `ZeroExt`, `ShiftL`), never logic, so a `--allow` exercise keeps its meaning" (language spec, *Slices, concatenation and repetition*). Behavioral constructs are logic, so they need a rule of their own:

1. **Every behavioral construct is shorthand for built-in chips.** The elaborator rewrites it into instances of built-in chips (`a & b` becomes an `And`, a `select` one or more `Mux`, a `reg` a `Reg`) before the netlist is built. The simulator, the scheduler, loop detection (E040), traces, `--watch` and test specs see ordinary chips and signals; nothing in `sim` changes.
2. **`--allow` keeps its meaning.** A construct needs the chips it stands for (table in *`--allow`*). `--allow Nand` therefore forbids `a & b` and `select` with no new flag: an exercise that asks for an AND built from `Nand` cannot be solved with `&`.
3. **The language's rules stay.** One driver per bit (E030, E031); widths match exactly, with no implicit extension or truncation (E020); `$NAME` for compile-time values in signal context; `for` and `if` remain compile-time (they generate hardware). No construct introduces "last assignment wins", run-time `if`, or procedural blocks.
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
- **`--allow`:** a `select` counts as `Mux`, however the elaborator implements it (a `Mux` tree on the selector bits when the labels are dense, otherwise `Eq` and `Mux` chains; the policy is defined per construct, not per lowered node).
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
reg(clk <- clk) state[2] <- select {rst, tick} {
    2'b00: state,         // hold
    2'b01: next,          // the light has lasted long enough
    _:     $RED           // reset, whatever tick is
};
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

## 3. `reg`: a register in one line

```mhdl
reg(clk <- clk) pc[32] <- select rst { 1: 32'h00400000, 0: pcNext };
reg(clk <- clk, we <- en) count[N] <- count + 'd1;
```

- `reg(CONNECTIONS) NAME[W] <- VALUE;` declares the signal `NAME`, `W` bits wide (1 bit without brackets), and a register that takes `VALUE` at every clock edge. Like `wire`, a statement may declare several, which share the connections: `reg(clk <- clk) a[8] <- x, b <- y;`.
- **The connections are those of the `Reg` it becomes.** `clk` is required and is connected with `<-`, like any clock input (decided, §6). `we`, the `Reg`'s enable, is optional and defaults to `true`. With `we`, an enable needs no `select`, as in the counter above.
- `VALUE` is sampled at the edge, so it may read `NAME` itself, or anything that depends on it: `count + 'd1` is not a combinational loop, for the same reason `Reg`'s `d` is not today.
- **Power-on value: 0**, as `Reg`'s default `INIT`. A start value comes from a **reset**, as in real hardware: `select rst { 1: 32'h00400000, 0: pcNext }` is a synchronous reset. (The instructor chose a reset over a declared initial value such as `reg pc[32] = 0x00400000 <- pcNext;`, as more realistic and closer to hardware design.) A design that needs a non-zero value at power-on, without a reset, keeps using `Reg<32, 0x00400000>`; the worked example's `pcReg` stays valid.
- **Becomes** `Reg<W> NAME(clk <- CLOCK, d <- VALUE, we <- ENABLE, q -> NAME)`, with `CLOCK` and `ENABLE` from the connections: the instance's label is the signal's name.
- **Paths.** `top.pc` names both the signal and the register's one-cell memory, which today is E033 ("names both an instance and a signal"). For a `reg` they are one thing and always hold the same value when the tool looks, so the name is allowed: `--watch top.pc` and a spec's `signals` read the value; `--set top.pc=…`, `--dump top.pc` and `expect.state` use the cell.
- `--allow`: a `reg` counts as `Reg`.
- `reg` inside a `for` must have a distinct name per iteration, which a name without an index cannot have (E033). A row of registers is one wider `reg` with slices.
- **The form (decided):** the connections right after `reg`, as above. The alternatives were a list after each name (`reg count[8](clk <- clk) <- …`, harder to read), or a block (`on clk { reg … }`, which does not connect the clock with `<-`).
- A registered output port, `out count[N]` driven by a `reg`: later (decided). Meanwhile: `reg(…) value[N] <- …; count <- value;`.
- Decided: the worked-example CPU stays structural, and a behavioral CPU is a separate example.

## 4. Initial contents of a memory: `init` on an instance

The first draft proposed an `init` block in the chip with `table <- @load("file.hex")`, and `--define NAME="path"` with `$(NAME ?? default)` to choose the file from the command line. It splits into two cases:

- **Contents that are part of the design** (the seven-segment table, a microcode ROM, a register preset the design relies on): inline data on the instance, below.
- **A program or data image** is input to the design, not part of it: it stays on the command line (`--load top.imem=prog.hex`) and in test specs (`load`).

Not adopted: `@load("path")` in a design. A relative path is ambiguous (current directory or the `.hdl` file's folder); on the exam server a design that opens files is a sandbox problem (a submission could load any file into a ROM and print it with `--dump`), which the spec rules for `-I` would have to cover too; and `--define` with `??` adds a string-valued preprocessor beside the integer generics, under a `$` that already means "compile-time integer". `--load` already replaces a memory's contents at run time.

```mhdl
ROM<AW = 4, DW = 7, DEPTH = 16> table(addr <- digit, rd -> seg) init {
    0x3F, 0x06, 0x5B, 0x4F, 0x66, 0x6D, 0x7D, 0x07,
    0x7F, 0x6F, 0x77, 0x7C, 0x39, 0x5E, 0x79, 0x71
};

RegFile<32, 32> rf(clk <- clk, ra1 <- rs, ...) names { … } init {
    "$gp": 0x10010000,            // the base of DataMem
    "$sp": 0x7FFFEFFC
};
```

- `init { … }` follows the connection list of an instance of a memory chip (`ROM`, `RAM`, `InstrMem`, `DataMem`, `RegFile`, `Reg`, `DFF`); on any other chip it is an error (proposed **E053**).
- Values are integers or `$NAME`, as `select` labels are (an expression goes through a `const`), and must fit the cell width (E022). A list fills consecutive cells from the memory's first cell; `ADDR:` moves to an address and the following values continue from there, as `@` lines do in a `.hex` file. Addresses are as everywhere in the tool: byte addresses for `InstrMem` and `DataMem`, register numbers for `RegFile`.
- **A position may also be a cell name**, written as a string: `"$gp": 0x10010000`. The name must be one the instance gives in its `names` block (§5).
- A value outside the memory, a cell given twice, or a name the memory does not have is E053, with the nearest name as help (`did you mean '$gp'?`).
- **Order:** `init` is the power-on state; `--load`, a spec's `load`, `--set` and a spec's `init` apply after it, in that order, and override it.
- Decided: the worked-example CPU presets `$gp` with `init`, as above, and its tests stop presetting it.

## 5. Cell names: `names` on an instance

The instructor's idea: name the cells of a memory in the design. The tool already has cell names, but only the `mips` library's `RegFile` has any, `$zero` to `$ra`, written in Go (`RegNames` in `lib/mips`). Every part of the tool takes them:

- paths (`top.rf.r[$t0]`) and `--set`;
- a spec's `init` and `expect.state` keys;
- the name column of `--dump`, `--changes` and `run --json`;
- the comments of an exported `.hex`.

The component model made them data of the memory's `Layout` so that any memory could have them, but nothing in the language can set them.

They are also wrong for any other register file. `RegFile<16, 8>`, the register file of a toy 8-register CPU, dumps as `r[0] $zero` to `r[7] $a3` (checked with the current tool). `RegFile<32, 64>` names only its first 32 registers.

```mhdl
RegFile<32, 32> rf(clk <- clk, ra1 <- rs, ra2 <- rt, wa <- wa, wd <- wd, we <- regWrite,
                   rd1 -> rd1, rd2 -> rd2) names {
    "$zero", "$at", "$v0", "$v1", "$a0", "$a1", "$a2", "$a3",
    "$t0",   "$t1", "$t2", "$t3", "$t4", "$t5", "$t6", "$t7",
    "$s0",   "$s1", "$s2", "$s3", "$s4", "$s5", "$s6", "$s7",
    "$t8",   "$t9", "$k0", "$k1", "$gp", "$sp", "$fp", "$ra"
};

RegFile<16, 8> rf(clk <- clk, ...) names {
    "zero", "r1", "r2", "r3", "r4", "r5", "r6", "sp"
};
```

With the second block, the toy CPU's register is `top.rf.r[sp]` in a path and `"sp"` in a spec, and its dumps and `--changes` show `sp`.

- **Decided: names are given only where the memory is instantiated.** No built-in chip has names of its own: `lib/mips` drops `RegNames`, and `mhdl chips RegFile` no longer says "named $zero to $ra". The MIPS names live in the CPU's source, as in the first block.
- **Placement.** `names { … }` follows the connection list of an instance of a memory with more than one cell (`ROM`, `RAM`, `InstrMem`, `DataMem`, `RegFile`). It may come before or after `init`, and each block at most once.
- A one-cell memory (`Reg`, `DFF`) takes no names: its path is the instance itself. On those, or on any other chip, the block is an error (proposed **E054**).
- **The block has the shape of `init`.** A list of names fills consecutive cells from the first, and `ADDR:` moves to an address. `{ 0: "$zero", 1: "$at", … }`, as in the instructor's sketch, is the same block with an address on every entry. A cell the block leaves out has no name.
- **What a name looks like.** A name is a string: an optional `$`, then letters, digits and `_`. That keeps out the characters that paths and flags use (`.`, `[`, `]`, `*`, `:`, `@`, `=`, as in `--dump top.rf:VIEW@ADDR:COUNT`).
- A name must not read as a number (`"8"`, `"0x10"`), because a key such as `8` already means an address.
- Two cells cannot share a name. A name that breaks any of these rules is E054.
- **Where the names show.** Wherever the library's names show today. `sim`, `trace` and `memfile` need no change, because they read the `Layout`.
- `--allow`: nothing.

**Tests that use names.** A spec that says `"$v0"` now depends on the student's design naming its registers. When it does not, the error says so: `top.rf has no cell named '$v0': its cells have no names`, with the help "give the RegFile a 'names' block, or use the register number". An exam can give the `RegFile` line with its names in the starter file, or write its specs with register numbers.

**Strings.** Mini-HDL has no strings today: a `"` is an error whose help says so. The language spec also says "In source, `$` always starts a compile-time value: register names such as `$t0` appear only in paths and test specs, never in `.hdl` files". Quoting a cell name keeps that rule, now read as "outside a string". It also says what a name is: text for the tool, not a signal or a value. A string is valid only as a name in `names` and as a position in `init`. Anywhere else it is E001 ("a string names a memory cell, in 'names' or 'init'").

**Not proposed: program labels.** Names for `DataMem` addresses (`count`, `total`) or `InstrMem` addresses (`loop`) belong to a program, not to the design, and change with each program. If they are wanted later, they should come with the program, for example as a `names` key in the test spec next to `load`.

## 6. The clock, and inputs over time

The instructor's ideas. Today the clock is implicit: every clocked built-in (`DFF`, `Reg`, `RAM`, `DataMem`, `RegFile`) changes at the one edge of each cycle, and no line of the design says so; only traces show a `clk`, which the tool adds. An explicit clock shows in the design what drives the registers, as a schematic and Verilog do, and says which input of a circuit is its system clock. A run, in turn, needs a way to say what its inputs do over time, as a Verilog test bench does: `rst` is 1 from time 0 and becomes 0 later.

```mhdl
chip Counter {
    in clock clk;                // the system clock
    in       rst, en;
    out      count[8];
    impl {
        reg(clk <- clk) value[8] <- select {rst, en} {
            2'b00: value,        // hold
            2'b01: value + 'd1,  // count
            _:     '0            // reset
        };
        count <- value;
    }
}
```

In a structural design, every clocked instance takes the clock with `<-`:

```mhdl
Reg<32, 0x00400000> pcReg(clk <- clk, d <- pcNext, we <- true, q -> pc);
Counter ticks(clk <- clk, rst <- rst, en <- go, count -> n);
```

### The clock (decided: explicit, an input, connected with `<-`)

- **Declaration.** `in clock NAME;` declares a chip's clock: a 1-bit input, on a line of its own. A chip has at most one: the design has a single clock domain, as today (the language spec leaves multiple clocks out of scope).
- **Connected like any input.** Every clocked built-in has a clock input `clk`. A user chip's clock is a pin under its declared name, and a `reg` takes its clock in its connections (§3). All of them are connected with `<-`, and a clock input left unconnected is E013, as any input is.
- **What a clock input takes.** Only a clock: the enclosing chip's clock input. In turn, a clock feeds only clock inputs: not a data input, an operator or a `select`. Both are E036. The reason is the simulator, which has one clock domain:
  - a clock made by logic, gated or divided, would be a second domain, which it cannot run;
  - a clock as data has no single value during a cycle.
- **Slow circuits.** To run part of a circuit more slowly, use an enable, as `tick` does in the traffic light (§9). That is also the practice in real designs.
- **State needs a clock.** A chip that holds state therefore declares a clock: the `clk` of its registers must come from one. A clock input that nothing uses is W001, as an unused input is.
- **In the top chip, the tool drives the clock**, from the period. Chip-test vectors, `--set` and `--drive` don't take it, and `tick` in a chip test advances it. The cycle column of `--table` is the clock. Traces show it under its declared name, in place of the `clk` the tool adds today.
- **The simulation does not change.** There is one rising edge per cycle, and a cycle is still settle, sample, edge. The elaborator checks the clock wiring and then drops it, because no chip reads its clock during a cycle; `sim` and the scheduler see what they see today.
- **Words.** `clock` is a word only after `in`, so `in clock;` still declares an input called `clock`.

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
- **Values** are written as everywhere in a spec, and must fit the input. Before its first time an input is 0, as today. Times must increase.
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
- It also sets the time in the run's report, as in "stopped at a fixed point after 12 cycles (120 ns)"; `run --json` adds the time.
- With a period, a single-cycle and a multicycle CPU can be compared by the time a program takes, not only by its cycles.

**Later: a timing check.** A period tests a design only when the tool knows how long its logic takes. The pieces:

- a delay for each built-in chip, in a table that a spec can adjust;
- a static search for the longest path through the netlist.

With them, `mhdl check --period 600ps` could answer "the longest path, imem → rf → alu → dmem → wbMux → rf.wd, takes 800 ps, which does not fit in 600 ps": the single-cycle `lw` path of the textbook. The simulation stays zero-delay (the language spec keeps gate delays out of scope). This is a separate proposal.

### What it costs

- **Every design with state changes:** the worked example, the counter examples and their specs, and any exam already written. The std chips are combinational and do not change. A missing clock is E013, with a help that writes the fix: "declare 'in clock clk;' in chip Cpu and connect clk <- clk".
- **The lecture.** The lecture handoff (`CCC403…/Documents/HANDOFF_06-MiniHDL.md`) shows today's language. If this lands before the class, its demos and verified outputs must be produced again.

## 7. `--allow`

| Construct | Needs |
| --- | --- |
| `~` | `Not` |
| `&`, `\|`, `^` | `And`, `Or`, `Xor` |
| `+` | `Add` |
| `-` | `Add`, `Not` |
| `==`, `!=` | `Eq` (`!=` also `Not`) |
| `<`, `<=`, `>`, `>=` | `Lt` (`<=`, `>=` also `Not`) |
| `select` | `Mux` |
| `reg` | `Reg` |
| `init`, `names`, `in clock` | nothing |

The message names the construct: `error[E060]: '&' is an And, which is not allowed in this exercise`, with today's help line listing the allowed chips.

## 8. Diagnostics (proposed)

| Code | Problem | Example message | Help |
| --- | --- | --- | --- |
| E001 | Operators mixed without parentheses; a shift on signals; a string outside `names` and `init` | `'&' and '==' need parentheses here`; `'<<' is not an operator on signals` | `write (a & b) == c`; `shift with a concatenation, as in {a[6..0], 1'b0}` |
| E013 | A clock input not connected (today's code) | `'clk' of pcReg is not connected` | `declare 'in clock clk;' in chip Cpu and connect clk <- clk` |
| E020 | Operand widths; arms of different widths | `operands of '+' have 8 and 4 bits` | as today's E020 |
| E023 | A bare integer as an operand (today's code) | `a bare integer is not a signal` | `write 'd1, which takes the width of 'count', or 8'd1` |
| E024 | `select` does not cover every value | `select on 'state' does not cover 3` | `add a '_:' arm, or the missing values` |
| E035 | `select` label given twice | `label 0x20 is given twice` | `keep one arm for each label` |
| E036 | Clock wiring | `'en' is not a clock, so it cannot drive 'clk'`; `the clock 'clk' drives 'a' of top.and1, a data input`; `chip Cpu has two clocks` | `slow a circuit down with an enable` |
| E053 | Invalid `init` | `RegFile has no register 32`; `'$gq' is not a cell name of rf`; `Mux is not a memory, so it takes no init` | `did you mean '$gp'?` |
| E054 | Invalid `names` | `'8' cannot name a cell: it reads as an address`; `'$t0' names cells 8 and 9`; `Reg has one cell, so it takes no names` | `a name is an optional '$', then letters, digits and '_'` |
| E060 | Construct not allowed | `'+' is an Add, which is not allowed in this exercise` | as today |
| W004 | Unreachable `_` arm | `every value of 'aluOp' has an arm, so '_' is never taken` | `remove it` |
| W005 | `'1` as an operand of `+`, `-` or a comparison | `'1 is all ones here (0xff), not the number 1` | `write 'd1 for the number 1` |

Each new code gets a file in `examples/checks/` and a `.golden` file. Errors in a waveform are spec errors, reported as today's are: `'25ns' is inside cycle 2 (20 ns to 30 ns); a change happens at the start of a cycle`.

## 9. An example that uses everything

A traffic light, a Moore machine:

```mhdl
// A traffic light: green, yellow, red, green, ...  tick is 1 when the
// current light has lasted long enough.
chip TrafficLight {
    in clock clk;
    in       rst, tick;
    out      green, yellow, red;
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
        reg(clk <- clk) state[2] <- select {rst, tick} {
            2'b00: state,            // hold
            2'b01: next,             // the light has lasted long enough
            _:     $RED              // reset, whatever tick is
        };
        green  <- state == $GREEN;
        yellow <- state == $YELLOW;
        red    <- state == $RED;
    }
}
```

With the spec of §6, reset holds in cycle 0 and the light is red from cycle 1. The two ticks, in cycles 4 and 9, turn it green from cycle 5 and yellow from cycle 10. After the last change of `tick`, nothing changes, and the run stops at the fixed point with `yellow` at 1.

- **Constants are written with `$` everywhere in the chip body:** in labels, in arms and in comparisons (`$GREEN`). That is the instructor's rule, so one constant has one spelling in a chip body.
- **Where `$` is not written (decided):** in every compile-time expression, where names are bare today and `$` is an error ("inside an expression, write the name alone"). These are generic arguments (`< … >`), the `const` line itself, widths (`[N]`), bit and slice indices (`a[i]`, `x[N-1..0]`), instance indices (`fa[i]`), and `for` and `if`. `$` marks a constant used as a value.
- `$YELLOW` in an arm takes the width of `next`, 2 bits.
- `tick` is a clock enable: the light changes only in cycles where it is 1, which is how a slow circuit runs on a fast clock.
- The state register's selector joins two conditions, and reset wins through `_`.

## 10. What changes in the tool

- **Lexer:**
  - tokens `~`, `&`, `|`, `^` (`&&` and `||` exist for compile-time expressions);
  - unsized literals (`'d1`, `'h3F`, `'b101`) beside the fill literals;
  - strings (`"$t0"`: one line, no escapes);
  - keywords `select` and `reg`. No current example or std file uses `select` or `reg` as a name (checked).
  - `init` and `names` are words only after an instance's connection list, and `clock` only after `in`. So a signal may still be called `init` or `clock`.
- **Parser and AST:** signal expressions in the `Value` grammar with the precedence above; `select` as a value; `reg(…)` as a statement; `init` and `names` after an instance's connections; `in clock` port lines. The canonical printer and its round-trip test cover them.
- **Elaborator:**
  - the rewrite into built-in chips, with hidden, named signals, and width inference from context;
  - E024, E035, E036, E053, E054, W004, W005, and E013 for a clock input;
  - the `reg` path rule, `--allow` per construct, and an instance's names into the memory's `Layout`;
  - the clock check, after which the clock wiring is dropped.
- **`builtin` and `lib/core`:**
  - a clock pin kind: `clk` on `DFF`, `Reg`, `RAM`, `DataMem` and `RegFile`;
  - a new chip `Lt<N, SIGNED>`, `SIGNED` 0 or 1, with its `testkit` contract run; `mhdl chips` shows it.
- **`lib/mips`:** `RegNames` removed.
- **CLI and specs:**
  - `--drive NAME=TIME:VALUE, …` and `--period TIME` on `run`;
  - the spec keys `drive` and `period` for run tests;
  - the fixed-point stop after the last waveform change;
  - time in the run report and in `run --json`.
- **`trace`:** the clock under its declared name, and the period as the time step.
- **Unchanged:** `sim` (the cycle and the scheduler), `memfile`, the netlist format.
- **Examples:**
  - every design with state takes `in clock clk;` and connects it;
  - the worked CPU's `RegFile` takes the 32 names and `init { "$gp": … }`, and its tests drop the `$gp` preset;
  - behavioral versions of the counter, `SevenSeg`, `ALUControl` and the traffic light go in `examples/`, next to the structural ones, which stay: they are the exercises;
  - `run_examples.sh` and the golden files.
- **Docs:**
  - a spec section "Behavioral shorthand" after *Slices, concatenation and repetition*, a section on the clock and waveforms, and the decisions in "Decisions to confirm";
  - the spec's sentence on `$` in source, now "outside a string";
  - the `RegFile` row, which loses its names;
  - the component model (`Lt`, the clock pin, names set on an instance);
  - the VS Code grammar (new keywords, operators, literals and strings);
  - the lecture handoff, if the clock lands first (§6).

## 11. Build order

1. Operators, `select`, unsized literals, `Lt`, the `--allow` mapping (all combinational, one step).
2. The explicit clock, `--period` and waveforms (`--drive`, `drive`); every example moves to `in clock`.
3. `reg`, which takes the clock in its connections.
4. `init` and `names` on instances, with strings; `RegNames` removed; the worked CPU's names and `$gp`.

Each step: discuss the open decisions first, then code, tests, golden files, docs, `run_examples.sh`. Step 2 is the largest change for existing designs, so it is better done before more examples and exams are written against the implicit clock.

Later, each a proposal of its own: the timing check (§6), a bench chip (§6), wildcard labels (§2), a `reg` driving an `out` port (§3).

## 12. Decisions

**Decided by the instructor (Nov 27, 2026):**

1. Parentheses are required when bitwise operators meet each other, comparisons or arithmetic (§1).
2. No bare integers as operands. A number next to an operand is an unsized literal, `'d1`, `'h3F` or `'b101`, which takes the other operand's width (§1).
3. Signed comparison through the chip `Lt<N, SIGNED>`, `SIGNED` `0` or `1`; the operators are unsigned (§1).
4. Wildcard `select` labels: later (§2).
5. A `reg` driving an `out` port: later (§3).
6. Inputs over time are `drive` waveform tables in run specs and `--drive` on the command line, with times or cycle numbers. A bench chip in the language comes later. There is no `reset` port: a reset is an ordinary input (§6).
7. The behavioral CPU is a separate example; the worked example stays structural (§3).
8. The worked-example CPU presets `$gp` with `init` (§4).
9. `std/mips.hdl` stays as it is (§2).
10. The word is `names` (§5).
11. Cell names are given where the memory is instantiated; no built-in has names of its own (§5).
12. `$` marks a constant used as a value in a chip body, `select` labels included. Every compile-time expression (`< … >`, widths, indices, `for`, `if`, `const`) keeps bare names (§9).
13. The clock is explicit, declared `in clock clk;` (§6).
14. The clock is connected with `<-` like any input. A `reg` takes it in its connections: `reg(clk <- clk, we <- en) NAME[W] <- VALUE;` (§3, §6).
15. `--period TIME`, default 10 ns, and the spec key `"period"` (§6).
16. No repeating waveforms: the clock is the only signal that repeats, and the tool makes it from the period (§6).

17. A waveform, in `drive` or `--drive`, changes only at the start of a cycle; `period` stays a top-level spec key (§6).

**Open:** none. The next step is the first stage of the build order (§11), after a discussion of how it will be built.
