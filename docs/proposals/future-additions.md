# Mini-HDL: Future Additions (Proposal)

Status: proposal, Nov 29, 2026; decisions taken Nov 30 (§11). **Built so far: the enums (§1) and the structs (§2), on Dec 27, 2026; the spec has their rules.** The rest is not built. Until the end of the Q4 2026 period the tool takes bug fixes only, as v0.2 releases (v0.2.1, then v0.2.2), the instructor's decision. These additions are for the next period, where each one is built, then tested with the course before it ships.

This document refines the instructor's first draft, `mini-hdl-zero-cost-abstractions-proposal.md` (structs for bits, and enums). It adds his bench chip, in the syntax he gave on Nov 30, and records his decision to keep one clock (§7). It also gathers what earlier proposals left for later:
- the timing check, wildcard cases and registered out ports from `behavioral-constructs.md`;
- the spec's open questions;
- the instructor's requests of Dec 8: memory cells in a chip test's `set` and `expect` (§8).

§11 lists the decisions, which the instructor took on Nov 30. None is open.

## Principles

1. **Zero cost.** An addition names bits or constants, tests a design, or measures it. It adds no new kind of hardware and no new simulation semantics:
   - an enum is constants;
   - a struct is signals, slices and concatenation;
   - a bench is a test;
   - the timing check is an analysis.

   Wildcard cases and registered out ports are shorthand for chips the language already makes: a `select` table and a `Reg`.
2. **`--allow` keeps its meaning.** Nothing here adds a chip to count. A wildcard case is part of its `select` (a `Mux`), and a registered out port is a `Reg`.
3. **The language's rules stay.** Widths stay exact, every bit has one driver, there is no procedural code, and a constant used as a value is written with `$`.
4. **No new reserved words.** `struct`, `enum` and `bench` are words only at the start of a declaration at the top level of a file, `drive` and `expect` only at the start of a statement of a bench, and `as` only after the path of a check, as `clock`, `on rising`, `init` and `names` are words only where they start their form. A signal may still be called `state` or `bench`.
5. **Every design that works today keeps its meaning.**

## Summary

| # | Addition | What it is | Becomes | Size | Course use |
| --- | --- | --- | --- | --- | --- |
| 1 | Enums | named constants with a width | constants | small | ALU op codes, the states of a machine; tables print names |
| 2 | Structs | named fields of a bus or a bundle | signals, slices, concatenation | medium | control signals; pipeline registers (Unit 5) |
| 3 | Wildcard cases | `6'b10?011:` in a `select` | the same table | small | decoders, reset arms |
| 4 | Registered out ports | `out reg count[N];` | a `Reg` driving the port | small | removes `reg value[N];` + `count <- value;` |
| 5 | Bench chips | tests written in Mini-HDL | a test, not hardware | large | students test their designs without JSON |
| 6 | Timing check | the longest path, with delays | an analysis | medium | the cycle time of deck 05; single-cycle against pipelined |
| 7 | One clock (decided) | slow parts and delays use enables | — | none | dividers and delays, in v0.2 today |
| 8 | Smaller items | memory cells in a chip test's `set` and `expect`, arrays as ports, two write ports, synchronous reads, byte access | — | — | as the course needs them |

## 1. Enums

Built on Dec 27, 2026: see *Enums* in the [language spec](../language-spec.md). Decided while building: `--set`, `--drive` and `--until` take names too, JSON keeps numbers, `--enums names|numbers` chooses, and `std/mips.hdl` has no enum, since it would clash with a student's own.

### Review of the draft

```
enum AluOp: [4] {
    Add = 4'b0010,     // lw, sw, addi: add
    Sub = 4'b0110,     // beq: sub
    Addu = 4'b0010,    // add, addu
    Sub = 4'b0110,     // sub, subu
    ...
```

- **The width.** The language writes widths in brackets after the name, `in a[8]`, `wire c[N]`, so `enum AluOp[4]` instead of `AluOp: [4]`.
- **The `=`.** It is right, since enum values are compile-time values, as a `const` is.
- **Names and values given twice.** `Sub` is declared twice, and `Add` and `Addu` have one value.
- **Two lists mixed.** The draft mixes the ALU's operations (and, or, add, sub, …) with the instructions that use them (addu, subu).
  - The `mips` ALU has 11 operations, the op-code table of the spec.
  - Which instruction uses which operation is `ALUControl`'s table: a `select` on `funct` with cases `0x20, 0x21:`.

  So the enum should name the 11 operations, once each.

### Proposed form

```
// The operations of the mips ALU, with its op codes (the spec's ALU table).
enum AluOp[4] {
    And  = 4'b0000,
    Or   = 4'b0001,
    Add  = 4'b0010,
    Xor  = 4'b0011,
    Sll  = 4'b0100,
    Srl  = 4'b0101,
    Sub  = 4'b0110,
    Slt  = 4'b0111,
    Sltu = 4'b1000,
    Sra  = 4'b1001,
    Nor  = 4'b1100
}
```

A member is a constant with the enum's width, written with `$` as every constant in a chip body is: `$AluOp.Add` is `4'b0010`. `ALUControl` then reads as its table:

```
wire AluOp aluCtl <- select aluOp {
    0: $AluOp.Add,                      // lw, sw, addi
    1: $AluOp.Sub,                      // beq
    2: select funct {
           0x20, 0x21: $AluOp.Add,      // add, addu
           0x22, 0x23: $AluOp.Sub,      // sub, subu
           0x25:       $AluOp.Or,
           0x2A:       $AluOp.Slt,
           _:          $AluOp.And       // and, and any other funct
       },
    3: $AluOp.And
};
```

The states of a machine get names the same way. The traffic light of `examples/core/behavioral/registers.hdl`, whose states are three `const` lines today:

```
enum Light[2] { Green = 0, Yellow = 1, Red = 2 }

chip TrafficLight {
    in clock clk;
    in       rst, tick;
    out      green, yellow, red;
    reg      Light state;
    impl {
        wire Light next <- select state {
            $Light.Green:  $Light.Yellow,
            $Light.Yellow: $Light.Red,
            $Light.Red:    $Light.Green,
            _:             $Light.Red      // the fourth value of 2 bits
        };
        on rising clk {
            state <- select {rst, tick} { 2'b00: state, 2'b01: next, _: $Light.Red };
        }
        green <- state == $Light.Green;
        ...
```

**Enum names in tables, traces and dumps.** A signal declared with an enum (`wire AluOp aluCtl`, `reg Light state`, `in AluOp op`) shows its values by name. This sketch is not real output:

```
cycle   rst  tick  state
0       1    0     Green
1       0    0     Red
5       0    0     Green
```

- **Traces.** GTKWave reconstructs enums from a *translate filter file*, which the tool can write next to the trace (`cuenta.vcd` and `cuenta.vcd.Light.txt`).
- **Specs** may write the name: `"top.state": "Red"`.

### Rules

- **Declared at the top level of a file**, like a chip, and visible to the whole design. Chips, structs and enums share one namespace (E034 for a clash).
- **The width is required**, in brackets, and each value is written explicitly.
  - A value is a sized literal of that width, or an integer that fits, as `select` cases and `init` values are (E020, E022).
  - There is no automatic numbering: the codes are part of the hardware, and the course compares them with tables.
- **Names and values are unique** (E055). The mapping from several cases to one value belongs to the `select` that uses the enum, as `0x20, 0x21: $AluOp.Add` shows.
- **`$AluOp.Add` is a constant with its own width**, like `${NAME:W}`. It works as a value, as a `select` case, and as an `init` value.
- **A typed signal** (`wire`, `reg`, `in`, `out`) takes the enum's width.
  - Any value of that width can drive it: it is still a bus, and the type only names its values.
  - A value that is not a member shows in hex.
- **A `select` on a typed selector** must still cover every value of its width (E024): a 2-bit `Light` has four values, so it keeps its `_`.
- **Becomes:** constants. Nothing changes in the netlist.

## 2. Structs

Built on Dec 27, 2026: see *Structs* in the [language spec](../language-spec.md). Decided while building: a clock block also writes a register field by field, each field with its own hold; an undeclared signal takes the struct, or the enum, of the pin that drives it; `ctl[3]` is an error; a struct is reported as unused only when nothing reads any of its fields; tests give a struct by field or as an object of fields; and a register is one box in `mhdl graph`.

### Review of the draft

```
struct ControlOut {
    regDst, aluSrc, memToReg, regWrite, memRead, memWrite, branch,
    aluOp: [2]
}
ControlOut { regDst: 1'b1, aluSrc: 1'b0, ..., aluOp: 2'b10 } // 9'b1_0_0_1_0_0_0_10
```

- **The layout is right.** The first field goes in the high bits, which is how a concatenation (`{a, b}`) and the MIPS formats order fields. The literal above is exactly the R-type row of `behavioral.hdl`, `9'b1_0_0_1_0_0_0_10`.
- **The field width:** `aluOp[2]`, as for enums.
- **The literal is long:** nine fields for every row of a control table, most of them 0. The form below uses `_` for the fields a row leaves out, as `select` uses `_` for the values an arm leaves out.

### The 64-bit limit: a bus or a bundle

A signal has at most 64 bits. A control word fits, but a pipeline register does not: ID/EX holds `pc4`, `rd1`, `rd2` and `imm32` (128 bits) plus the control signals. Pipeline registers are the struct's main use in Unit 5, so this proposal makes a struct a **bundle of fields**: each field is a signal of its own, as each element of a wire array is.

- A struct of at most 64 bits is also a **bus**: the concatenation of its fields. It can then feed a pin, a `select` arm or a concatenation of its width.
- A bigger one is used field by field, or whole between signals of its own type.
- Both cases are only wiring.

### Proposed form

```
// The control signals of the single-cycle CPU, regDst in the high bit.
struct Control {
    regDst, aluSrc, memToReg, regWrite, memRead, memWrite, branch,
    aluOp[2]
}
```

A **literal** names its type and gives every field once. `_` gives every field the row leaves out:

```
wire Control ctl <- select op {
    6'h00: Control { regDst: '1, regWrite: '1, aluOp: 2'b10, _: '0 },             // R-type
    6'h08: Control { aluSrc: '1, regWrite: '1, _: '0 },                           // addi
    6'h23: Control { aluSrc: '1, memToReg: '1, regWrite: '1, memRead: '1, _: '0 }, // lw
    6'h2B: Control { aluSrc: '1, memWrite: '1, _: '0 },                           // sw
    6'h04: Control { branch: '1, aluOp: 2'b01, _: '0 },                           // beq
    _:     Control { _: '0 }                                                      // any other op
};
wire wa[5] <- select ctl.regDst { 1: rd, 0: rt };
```

This replaces `behavioral.hdl`'s 9-bit rows and the two lines that cut `control` into fields (lines 41–50). A field is read as `ctl.regDst`, and `ctl.aluOp[1]` is a bit of a field.

**Pipeline registers.** A stall holds the register, and a flush loads a bubble, both with the existing `select` and hold arm:

```
struct IfId { pc4[32], inst[32] }

chip Pipeline {
    in clock clk;
    ...
    reg IfId ifid;
    impl {
        on rising clk {
            ifid <- select {flush, stall} {
                2'b00: IfId { pc4: pc4, inst: inst },
                2'b01: ifid,                           // stall: hold
                _:     IfId { _: '0 }                  // flush: a bubble (a nop)
            };
        }
        wire rs <- ifid.inst[25..21];
        ...
```

### Rules

- **Declared at the top level of a file**, in the namespace of chips and enums.
- **Fields are written like ports:** a name, with a width in brackets, 1 bit without one. The first field is in the high bits.
  - A field may have a struct or enum type: `Control ctl`, `AluOp op`.
  - A struct with generic widths (`struct Pair<N> { hi[N], lo[N] }`) is later.
- **A typed signal**, `wire Control ctl`, `reg IfId ifid`, `in Control ctl`, `out Control ctl`, is its fields, each a signal with a path: `top.ctl.regDst`, `top.ifid.inst`.
  - `--watch top.ctl` and `probe ctl;` show every field, as for a wire array.
  - Traces group the fields under the signal.
- **Driving.** A typed signal is driven as a whole, by a literal, by a `select` of literals, or by another signal of its type, or field by field (`ctl.regDst <- x;`). Every bit still has one driver.
- **A literal gives every field once** (E026 for a field twice, or a field missing without `_`).
  - Its values are any signal values of the field's width: `'1`, `'d2`, `$NAME`, sized literals, signals and expressions.
  - A literal of constants is a constant; a literal of signals is a concatenation.
  - An unknown field is E025, with a did-you-mean.
- **Types match:** a typed signal takes a value of its own struct type (E027 for another struct type, even one of the same width, which catches an ID/EX register wired into EX/MEM). A struct of at most 64 bits also takes, and gives, a plain bus of its width.
- **A struct register** (`reg IfId ifid;`) is a `Reg` for each field, all with one enable. `--allow` counts it as `Reg`.
  - A register array of structs is later.
- **Becomes:** signals, slices and concatenation. Nothing changes in the netlist.

`std/mips.hdl` stays as it is: `MipsControl` keeps its eight output pins, since the course's material shows them. Whether a later `std` gives it a `Control` port is a decision for the course, not for this proposal.

## 3. Wildcard cases in `select`

Decided "later" in `behavioral-constructs.md` §2. A `?` digit in a binary case matches 0 and 1:

```
wire memAccess <- select op {
    6'b10?011: '1,      // lw (100011) and sw (101011)
    _:         '0
};
value <- select {rst, up, down} {
    3'b1??:   '0,       // rst, whatever up and down are
    3'b010:   value + 'd1,
    ...
```

- **Only in a case**, and only in a binary sized literal (`6'b10?011`). Anywhere else a `?` is E001.
- **One meaning per value.** A value that two arms cover is E035, as a case given twice is. There is no priority: a `select` stays a table, and its order means nothing.
- **Totality counts the values the cases cover** (E024, W004 as today).
- **Becomes:** the same table multiplexer, with an arm for each value the case covers.

## 4. Registered out ports

Decided "later" in `behavioral-constructs.md` §3. Today a register that drives an output takes two names and a line, `reg value[N];` and `count <- value;`. Writing the port in a clock block is the most common mistake (E037 in the deck 07 exercise).

```
chip Counter<N = 8> {
    in clock clk;
    in       rst, en;
    out reg  count[N];          // the port is a register
    impl {
        on rising clk {
            count <- select {rst, en} { 2'b00: count, 2'b01: count + 'd1, _: '0 };
        }
    }
}
```

- `out reg NAME[W];` declares an output port that is a register: it is written in a clock block, and read like a port.
- An `out reg` port is a `Reg` driving the port, which `--allow` counts as `Reg`. Its path names both the signal and the one-cell memory, as a `reg`'s does.
- E037's help for `count <- value;` inside a block can then offer `out reg`.
- **Alternative:** a `reg count;` line naming an `out` port, which keeps the ports free of state. It is less explicit, though: `reg count;` also reads as a new 1-bit register, which today is E033.

## 5. Bench chips

The instructor's idea, decided "later" in `behavioral-constructs.md` §7, in the syntax he gave on Nov 30. Students test their designs in the language, with no JSON. JSON specs stay as the format the exam platform grades.

```
// mhdl test counter_bench.hdl
bench CounterBench {
    in clock clk;
    impl {
        wire rst, en;
        RegCounter<4> dut(clk <- clk, rst <- rst, en <- en, count -> count);
        drive {
            @0ns: {
                rst <- 1'b1;
                en <- 1'b0;
            }
            @10ns: rst <- 1'b0;
            @20ns: en <- 1'b1;
            @70ns: en <- 1'b0;
        }
        expect {
            @always: count as u4 <= 5;
            @20ns: count == 0;
            @70ns: {
                count == 5;
                dut.value == 5;
            }
        }
    }
}
```

The bench reads as a timeline: `drive` holds the stimuli and `expect` the checks, each at its time. This form replaces the first sketch's `drive NAME { … }` per wire and `expect at TIME { … }` per time.

### The timeline

Times follow the rule of run specs and `--drive`, so a bench never races with the clock edge:

- A cycle lasts one period, 10 ns unless the bench sets another. A time has a unit (`@20ns`) or is a cycle number (`@2`), as in `--drive`.
- A `drive` change happens at the start of a cycle, just after an edge. A wire keeps its value until its next change, and is 0 before its first.
- A time that is not a multiple of the period is an error, as in `--drive`: `'25ns' is inside cycle 2, which runs from 20 ns to 30 ns: a change happens at the start of a cycle, so write 20ns or 30ns`.
- An `expect` checks the sample of its cycle, after the logic settles and before the edge: the row a table prints.

The example passes. With the same waveforms, v0.2 shows `count` at 0 in cycle 2 (20 ns) and at 5 in cycle 7 (70 ns):

```
$ mhdl run examples/core/behavioral/registers.hdl --lib core --top 'RegCounter<4>' \
      --drive 'rst=0ns:1, 10ns:0' --drive 'en=0ns:0, 20ns:1, 70ns:0' \
      --cycles 9 --table --watch top.value
cycle   rst  en  count  value
0       1    0   0x0    0x0
1       0    0   0x0    0x0
2       0    1   0x0    0x0
3       0    1   0x1    0x1
4       0    1   0x2    0x2
5       0    1   0x3    0x3
6       0    1   0x4    0x4
7       0    0   0x5    0x5
mhdl run: stopped at a fixed point after 8 cycles (80 ns)
```

### Rules

- **Declared** with `bench NAME { … }` at the top level of a file, like a chip.
- **Its only port is its clock**, `in clock clk;`, which the tool drives as it drives any top chip's.
- **Its `impl` holds** wires, instances, `drive`, `expect` and `init`, and no logic: no operators, `select` or `reg`. So a bench is a list of stimuli and checks, and `--allow` applies to the design alone.
- **`@TIME:`** takes one statement or a block, in `drive` and `expect` alike. A block ends with `}` and no `;`, as a clock block does: the draft's `drive { … };` loses its `;`.
- **`drive`** writes wires of the bench, `NAME <- VALUE;`.
  - A driven wire has no other driver (E030).
  - Its values are those of a chip's `impl`: `'1`, `1'b1`, `'d5`, `$NAME`, `$Light.Red`. A bare `5` is E023, as in a chip, since it drives a signal.
- **`expect`** holds checks, `PATH OP VALUE;`: one signal, a comparison and one value, with no expression.
  - The comparisons are the language's six: `==`, `!=`, `<`, `<=`, `>` and `>=`.
  - The path starts at the bench and may enter instances: `count`, `dut.value`, `dut.rf[2]`. A named cell is a string, `dut.rf["$v0"]`, since `$v0` in source is a compile-time value.
  - The value is written as a `select` case or an `init` value is: an integer, a sized literal, `$NAME` or an enum member. So `count == 5` is right in a bench. In a chip, `y <- count == 5;` stays E023, since there `5` is an operand.
- **Signedness is written, never assumed.** A check is not hardware, so it says how it reads the signal's bits, with Rust's `as`:
  - `count as u4 < 10` reads them unsigned, and `dut.rf["$t0"] as i32 < 0` signed, in two's complement.
  - The type's width is the signal's own: `as` names how to read the bits, and converts nothing. Another width is E020, whose help gives the right types: `count has 4 bits: write 'count as u4' or 'count as i4'`.
  - `<`, `<=`, `>` and `>=` need the type (E056 without it).
  - `==` and `!=` compare bits, so they need it only for a negative value: `dut.rf["$v0"] as i32 == -1`.
  - The value must fit the type (E022). A check that no value can pass, or that none can fail, is E056: `count as u4 < 0`, `count as u4 <= 15`.
- **`@always:`** checks in every cycle of the bench, after the logic settles, as a timed check does in its own cycle: `@always: count as u4 <= 5;` above.
  - It names no time, so it does not make the bench run longer.
  - It reports its first failure only.
- **A failure** names the time, the value and the expectation: `CounterBench @70ns: count is 0x4, expected 0x5`, and `CounterBench @always: count as u4 <= 5 fails at 80ns: count is 6`.
- **The period** goes on the clock line, `in clock clk period 1ms;`, so a bench is complete without the command line, as a spec with `period` is.
- **Programs** enter through `init` (decided). `init dut.imem { 0x20080005, … }` reaches a memory inside an instance already today.
- **Running.** `mhdl test counter_bench.hdl` runs every bench in its files, with a PASS or FAIL per check and exit code 1 on a failure. `mhdl run counter_bench.hdl --table` simulates a bench like any top chip.
- **Stopping.** At the end of the last cycle the bench names, or at the `--cycles` limit.
- **Mistakes in a bench** are E056 (proposed): logic in a bench, a path that names nothing, a time inside a cycle, an order comparison without `as`, and a check that cannot pass or cannot fail.

## 6. The timing check

Sketched in `behavioral-constructs.md` §7. The simulation stays zero-delay; the timing check is a static analysis that `mhdl check` runs on request.

- **A delay for each built-in chip,** with defaults from deck 05's cycle-time exercise:
  - instruction and data memory: 200 ps;
  - the `ALU` and `Add`: 200 ps;
  - a `RegFile` read: 100 ps, and its write (the setup of `wd`): 100 ps;
  - everything else: 0.

  A spec key or a file can change them.
- **The longest path** from a state output (a `Reg`'s `q`, a memory's read) to an input sampled at the edge, with each chip's share. The chips of constructs count too, named by their text (`pc + 'd4`).
- **`--period`.** Given with `--timing`, it says whether the path fits.

A sketch, not real output:

```
$ mhdl check cpu.hdl std/mips.hdl --timing
longest path: 800 ps
  pcReg.q -> imem (200 ps) -> rf.rd1 (100 ps) -> alu (200 ps) -> dmem.rd (200 ps) -> wbMux -> rf.wd (100 ps)
```

That is deck 05 slide 18's `lw` row: 200 + 100 + 200 + 200 + 100 = 800 ps, so a single-cycle clock cannot be shorter. With a pipelined CPU in Unit 5, the same check shows each stage's path and the shorter period that pipelining buys.

- **Later:** the path each instruction uses, found during a run (deck 05's table row by row), rather than the longest path of the circuit.

## 7. One clock

The instructor's question of Nov 30: could any signal act as a clock, for a clock divider or a delay? **Decided: no.** A design keeps one clock, as today.

A slow part or a delay uses an enable, as the spec's *Slow circuits* says, and v0.2 already does it. A counter is 1 in one cycle of every N, and the slow part's registers hold in the other cycles:

```
// One cycle of every N: tick is 1 in it, and the slow part of the circuit
// changes only then.
chip Prescaler<N> {
    in clock clk;
    in       rst;
    out      tick;
    reg      count[clog2(N)];
    impl {
        const LAST = N - 1;
        tick <- count == $LAST;
        on rising clk {
            count <- select {rst, tick} { 2'b00: count + 'd1, _: '0 };
        }
    }
}
```

The traffic light of the question runs this way. On a 1 kHz clock (`--period 1ms`), `Prescaler<1000>` ticks once a second, and a second counter, of those ticks, gives each light its time. v0.2 runs it with red for 2 s, green for 3 s and yellow for 1 s.

Why one clock:
- a clock made by logic can glitch on a board, which a zero-delay simulation never shows;
- a signal that crosses from one clock to another races with the clock edge;
- a second clock would be the one addition that changes the simulation (Principle 1).

FPGA designs use enables for the same reasons.

## 8. Smaller items

From `behavioral-constructs.md` §4, the spec's open questions and the course's requests, each to be taken when the course needs it:

- **Memory cells in a chip test's `set` and `expect`** (the instructor's requests, Dec 8). *Built on Dec 26, with objects of cells too, and cells in `--until`; the language spec has the rules.* A test of a single-cycle CPU checks the registers after each instruction, and sets them between instructions:

  ```json
  { "name": "Ciclo 1", "expect": { "top.pc": "0x400004", "top.rf.r[4]": 10 }, "tick": 1 },
  { "name": "Ciclo 2", "set": { "top.rf.r[8]": 10, "top.rf.r[9]": 20 }, "expect": { "top.pc": "0x400008" }, "tick": 1 }
  ```

  v0.2 stops both. A vector's `expect` takes signals only (`vector "Ciclo 1" expects 'top.rf.r[4]', which Mips32CpuSingleCycle does not have`), and its `set` takes inputs of the top chip only (`vector "Ciclo 2" sets 'top.rf.r[8]', which is not an input of Mips32CpuSingleCycle`). Today a cell is set only by `init`, once, before the first vector (`"init": { "top.rf": { "8": 10 } }`), and checked only in a run test's `expect.state`, once, at the end of the run.
  - A key of a vector's `set` or `expect` may name a cell, by the path `--set` and `--watch` already take: `top.rf.r[4]`, `top.rf.r[$a0]` when the design names its registers, `top.dmem.w[0x10010000]`, and `top.pcReg` for a one-cell memory.
  - A cell that a vector sets takes its value as an `init` value does: with the vector's inputs, before the logic settles, and not as a circuit write, so `--changes` does not show it. The circuit may write it again at the next edge. A memory that cannot be set from outside the circuit keeps today's message for `init`.
  - A cell is compared as a signal is, after the logic settles and before the vector's `tick`. So a register that an instruction writes shows its new value in the next vector.
  - A run test's `expect.signals` takes cells the same way.
  - A vector also takes memory objects in the shape of `init` and a run test's `expect.state` (`"top.rf": { "4": 10 }`), which set or check many cells of one memory in one key.
  - In v0.2, `init` sets the registers before the first vector; a chip test checks what an instruction writes, before its `tick` (`regWrite`, the write address and the write data); and a run test with `maxCycles` and `"allowCycleLimit": true` checks the registers after a given number of cycles, one spec for each point.
- **Arrays as ports** (`in d[8][8]`), so a register file's 8 outputs can leave the chip as one array.
- **Two write ports** in a register array, which need a rule for one cell written twice in a cycle.
- **Memories with a synchronous read,** as real SRAM, which a pipeline may want.
- **Byte and halfword access** in `DataMem` (`lb`, `lh`, `sb`, `sh`), with byte enables, if the course's programs use strings or bytes.
- **Signed overflow** in the `ALU` (`add` against `addu`), and **`import`** against command-line file lists: still open in the spec.

## 9. Diagnostics (proposed)

| Code | Problem | Example message |
| --- | --- | --- |
| E025 | No such field | `'Control' has no field 'regDest'; did you mean 'regDst'?` |
| E026 | A literal gives a field twice, or misses one with no `_` | `'Control { … }' does not give aluOp: add it, or '_: …'` |
| E027 | A value of another struct type | `'idex' is an IdEx, but 'exmem' is an ExMem` |
| E055 | An enum or a struct declares a name twice, or an enum a value twice | `'Sub' is declared twice in AluOp`; `4'b0010 is both Add and Addu` |
| E056 | A bench holds logic, names a path that does not exist or a time inside a cycle, compares order without `as`, or has a check that cannot pass or cannot fail | `a bench holds no logic: '&' builds an And`; `'dut.valu' names nothing in RegCounter<4>; did you mean 'dut.value'?`; `'25ns' is inside cycle 2, which runs from 20 ns to 30 ns`; `'<' needs a type: write 'count as u4 < 10' or 'count as i4 < 10'`; `'count as u4 < 0' can never pass` |

The other mistakes use today's codes:
- E001: syntax, a `?` outside a case;
- E020: widths;
- E020: the width of a type in `as`;
- E022: a value that does not fit, also in a check;
- E023: a bare integer in a `drive`;
- E024: totality;
- E030: a bench wire with a `drive` and another driver;
- E034: a name both a chip and a struct;
- E035: a value two cases cover.

## 10. What changes in the tool

| Part | Enums | Structs | Wildcards | `out reg` | Bench | Timing |
| --- | --- | --- | --- | --- | --- | --- |
| Lexer, parser | declaration, `$E.M` | declaration, literal, `a.b` in values | `?` in a case | `out reg` | `bench`, `drive`, `expect`, `@TIME`, `@always`, `as uN`/`as iN`, `period` | — |
| Checker | constants, typed signals | fields as signals, type checks | coverage | a `Reg` on the port | bench rules, paths into instances | — |
| Simulator | — | — | — | — | waveforms and checks from the bench, `@always` in every cycle | — |
| Output | names in tables, dumps, traces, specs | fields in tables, traces | — | — | PASS/FAIL per check | `--timing` report |
| VS Code grammar | yes | yes | yes | yes | yes | — |

Each needs its examples in `examples/`, its checks in `examples/checks/`, `run_examples.sh`, the spec, the component model where it applies, and the READMEs.

## 11. Decisions

The instructor took these decisions on Nov 30.

1. **Enums** (accepted)
   1. Syntax `enum AluOp[4] { Add = 4'b0010, … }`, with members written `$AluOp.Add`.
   2. Every value explicit.
   3. A name or a value given twice is an error.
   4. Tables, dumps and specs use the names of a typed signal's values, and traces come with a GTKWave filter file.
2. **Structs** (accepted)
   1. A struct is a bundle of field signals, and also a bus when it fits in 64 bits.
   2. Typed signals are written `wire Control ctl`.
   3. `_` in a literal gives the fields left out.
   4. A value of another struct type is an error, even at the same width.
   5. `MipsControl` keeps its eight output pins.
3. **Wildcard cases** (accepted): `?` digits in binary cases, with overlaps an error.
4. **Registered out ports** (accepted): `out reg count[N];`.
5. **Bench chips**
   1. Accepted: a bench is a chip with no ports but its clock, and no logic.
   2. Accepted: programs enter a bench through `init`.
   3. Accepted: JSON specs stay as the graded format.
   4. Accepted: the instructor's timeline, `drive { @TIME: … }` and `expect { @TIME: … }`.
   5. Accepted: `drive` values as in a chip, and `expect` values as `select` cases, so `count == 5`.
   6. Accepted: the period on the clock line, `in clock clk period 1ms;`.
   7. Accepted: a check is a path, a comparison and a value, with no expression.
   8. Accepted: the language's six comparisons, with the signedness written as in Rust, `x as u32 > 10` or `x as i32 > 10`.
   9. Accepted: `@always:` in `expect`, checked in every cycle.
   10. Accepted: the width in `as` is the signal's own, so `as` converts nothing.
   11. Accepted: `as` is required for `<`, `<=`, `>` and `>=`, and for `==` and `!=` only with a negative value.
6. **Timing check** (accepted): a static longest path with deck 05's default delays, on request with `--timing`; the path per instruction later.
7. **One clock** (decided): a design keeps one clock, and slow parts and delays use enables (§7).
8. **Order of work in the next period** (accepted):
   1. enums;
   2. structs;
   3. wildcard cases;
   4. `out reg`;
   5. the timing check;
   6. bench chips.
