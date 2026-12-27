# Mini-HDL Language Specification (Draft v0.1)

Nov 26, 2026 · @Ivan de Jesus Deras Tabora

## Overview and goals

Mini-HDL (MHDL for short) is a small structural hardware description language, plus a command-line simulator, for a Computer Organization course. Its first target is a single-cycle MIPS32 processor, built from generic parts. Source files use the extension `.hdl` and the tool is called `mhdl`.

It keeps the Nand2Tetris idea (define a chip by wiring other chips together) and changes the parts that get in the way of a 32-bit datapath.

**Design principles**

- **Structural at heart.** A user chip is a set of instances and wires, and behavior lives in built-in chips implemented in Go. Operators on signals, `select` and registers write logic and state in a few lines, but each is shorthand for built-in chips (see Behavioral shorthand).
- **Generic core.** Built-in chips come in libraries. The simulator, the command line and the test runner name no MIPS chip: `InstrMem`, `RegFile`, the ALU encoding and the MIPS register names come from the `mips` library, built on generic parts.
- **Direction is explicit.** `pin <- signal` feeds an input; `pin -> signal` takes an output. The compiler rejects the wrong arrow.
- **One clock, in sight.** A chip with state declares its clock, `in clock clk;`, and connects it to every chip with state inside it, `clk <- clk`, as a schematic draws it. The tool drives the top chip's clock, one rising edge per cycle (see The clock).
- **Widths everywhere.** Every signal has a width, and every connection is width-checked before simulation starts.
- **Generics.** Chips take compile-time integer parameters (`Mux<32>`), and `for` / `if` blocks handle repetitive wiring.
- **Observable.** Probes, VCD traces, and loading, setting and dumping any memory are built in.
- **Scriptable.** The tool uses defined exit codes and can print JSON, so an exam platform can grade a run without parsing text.

**Differences from Nand2Tetris HDL**

| Topic | Nand2Tetris HDL | MHDL |
| --- | --- | --- |
| Body keyword | `PARTS:` | `impl { ... }` |
| Connections | `pin=signal`, either direction | `pin <- signal` for inputs, `pin -> signal` for outputs |
| Widths | literal numbers only | any compile-time expression, plus generics |
| Repetition | none | `for` and `if` blocks |
| Reading an `out` port | not allowed | allowed |
| Slice order | `x[0..7]` (low..high) | `x[7..0]` (high..low), as in the MIPS manuals |
| Constants | `true` / `false` fill any width | sized literals (`32'd4`), fill literals (`'0`, `'1`) and compile-time values (`$LIMIT`, `${LIMIT:N}`) |
| Joining buses | sub-bus outputs (`out[0..7]=a`) | concatenation `{a, b}` and repetition `{$N{a}}` |
| Keywords | upper case | lower case |
| Logic in one line | none | operators on signals and `select`, shorthand for built-in chips |

**Out of scope for v0.1:** tri-state or X/Z values, gate delays, multiple clocks, procedural code in user chips, pipelining.

## Lexical structure

Source files are UTF-8 text with the extension `.hdl`, and whitespace (including newlines) only separates tokens.

| Element | Rule |
| --- | --- |
| Comments | `// to end of line` and `/* block, not nested */`. A block of `//` lines directly above `chip`, with no blank line between, is the chip's documentation, and a `//` comment after a port line's `;` documents the pins of that line; `mhdl chips` shows both |
| Identifiers | `[A-Za-z_][A-Za-z0-9_]*`, case-sensitive. Convention: chips in `PascalCase`, signals and labels in `camelCase` or `snake_case` |
| Keywords | `chip in out impl wire const for if else probe true false select reg` (reserved, never usable as names). `clock` after `in`, `on rising` at the start of a statement, and `init` and `names` at the start of a statement before a memory's path and `{`, are words only there; so are `enum` and `struct` at the start of a declaration at the top level of a file |
| Discard name | `_` means "unused output" in a connection |
| Integer literal | `42`, `0x2A`, `0b101010`; underscores allowed (`0x1000_0000`). It has no width, and is used only in compile-time expressions, generic arguments, repetition counts and `select` labels |
| Sized literal | `<width>'<base><digits>`: `32'd4`, `5'd31`, `8'hFF`, `1'b0`. The value must fit the width |
| Fill literal | `'0` or `'1`: every bit takes the width of the pin it connects to |
| Unsized literal | `'d1`, `'h3F`, `'b101`: a number with a base and no width, which takes the width of the other operand or of what it connects to, and must fit (E022). See Behavioral shorthand |
| Compile-time value | `$NAME`, or the same written `${NAME}`: the value of a parameter, `const` or loop variable, zero-extended to the width of the pin it connects to, such as `$LIMIT` or `${LIMIT}`. `${NAME:WIDTH}`: the same value with its own width, a compile-time expression such as `${LIMIT:8}` or `${LIMIT:N}`, which must then match the pin (E020). Either way the value must fit (E022) |
| Enum member | `$Light.Red`: a constant with the width of its enum (see Enums) |
| Struct value | `Control { regDst: '1, _: '0 }`: a value for each field of a struct (see Structs) |
| `true` / `false` | Aliases for `1'b1` and `1'b0` |
| String | `"$gp"`: the name of a memory cell, on one line, with no escapes. Valid only in `init` and `names` (see Memory contents and cell names), and E001 anywhere else |
| Punctuation | `<-  ->  ..  [ ]  ( )  { }  < >  ,  ;  :  =  $`, and `.` in the target of `init` and `names` (`cpu.rf`), in an enum member (`$Light.Red`) and before a field (`ctl.regDst`) |
| Compile-time operators | `+ - * / %  << >>  == != < <= > >=  && \|\|` |
| Operators on signals | `~ & \| ^  + -  == != < <= > >=` (see Behavioral shorthand) |
| Compile-time functions | `clog2(x)`: the number of bits needed to index `x` items, the smallest `k` with `1 << k >= x`; `clog2(1)` is 0 |

Four parsing notes. Because `in` and `out` are keywords, built-in chips name their pins `x`, `y`, `a`, `b` and so on, and user chips cannot declare a port called `in` or `out`. Inside generic arguments (`Name<...>`) a `>` ends the list, so wrap any comparison there in parentheses. In source, `$` always starts a compile-time value outside a string: a register name such as `$t0` appears in a `.hdl` file only as a string, in `names` and `init` (`"$t0"`), and otherwise in paths and test specs. `clock` is a word only between `in` and a name: `in clock clk;` declares the clock, and `in clock;` an input called `clock`.

## Chips, ports and impl blocks

A chip declares its ports, then wires other chips together inside an `impl` block, and every connection uses an arrow that points in the direction the data flows.

```
chip Not {
    in  a;
    out y;
    impl {
        Nand(a <- a, b <- a, y -> y);
    }
}
```

Data always flows the way the arrow points: `pin <- signal` drives an input pin from a signal, and `pin -> signal` drives a signal from an output pin. The pin name is always written first, then the arrow, then the signal.

A user chip may reuse the name of a built-in chip. This `Not` then replaces the built-in `Not` everywhere in the design, which is how the Nand-to-gates labs work, and the tool prints warning W003 so the replacement is never a surprise (`-Wno-W003` hides it). Two user chips with the same name are still error E034.

**Grammar** (EBNF, `{ }` = repeat, `[ ]` = optional)

```
file      = { chip } ;
chip      = "chip" ID [ "<" param { "," param } ">" ]
            "{" { port } { regline } "impl" "{" { stmt } "}" "}" ;
param     = ID [ "=" expr ] ;
port      = ( "in" | "out" ) decl { "," decl } ";"  |  "in" "clock" ID ";" ;
decl      = ID [ "[" expr "]" ] ;
regline   = "reg" decl { "," decl } ";" ;

stmt      = wire | const | assign | instance | for | if | probe | block ;
block     = "on" "rising" ID "{" { assign } "}" ;
wire      = "wire" wdecl { "," wdecl } ";" ;
wdecl     = decl [ "<-" value ] ;
const     = "const" ID "=" expr ";" ;
assign    = ref "<-" value ";"  |  value "->" ref ";" ;
instance  = ID [ "<" garg { "," garg } ">" ] [ label ]
            "(" [ conn { "," conn } ] ")" ";" ;
label     = ID [ "[" expr "]" ] ;
garg      = [ ID "=" ] expr ;
conn      = ID "<-" value  |  ID "->" ( ref | "_" ) ;
for       = "for" ID "=" expr ".." expr "{" { stmt } "}" ;
if        = "if" "(" expr ")" "{" { stmt } "}" [ "else" ( if | "{" { stmt } "}" ) ] ;
probe     = "probe" ref { "," ref } ";" ;
ref       = ID [ "[" expr [ ".." expr ] "]" ] ;
value     = ref | literal | "$" ID | "${" ID [ ":" expr ] "}" | concat | repeat ;
literal   = SIZED | FILL | "true" | "false" ;
concat    = "{" value { "," value } "}" ;
repeat    = "{" count "{" value { "," value } "}" "}" ;
count     = INT | "$" ID | "${" ID "}" ;

expr      = operand { binop operand } ;    (* precedence: see below *)
operand   = INT | ID | ID "(" [ expr { "," expr } ] ")" | "(" expr ")" ;
binop     = "*" | "/" | "%" | "+" | "-" | "<<" | ">>" | "<" | "<=" | ">" | ">="
          | "==" | "!=" | "&&" | "||" ;
```

**Compile-time expressions** use C's operator precedence, and every operator is left-associative. There are no unary operators, because compile-time values are unsigned. Inside `<...>`, a `>` or `>=` ends the list instead of comparing, so such a comparison needs parentheses.

| Binds | Operators |
| --- | --- |
| tightest | `*  /  %` |
| | `+  -` |
| | `<<  >>` |
| | `<  <=  >  >=` |
| | `==  !=` |
| | `&&` |
| loosest | `\|\|` |

**Rules for connections**

- Every input pin of an instance must be connected; unused outputs may be left out or written `pin -> _`.
- The arrow must match the pin: connecting an input with `->` is error E012.
- An output pin drives exactly one signal. To use it in two places, connect it to a wire and read the wire as often as needed.
- Names resolve across the whole `impl` block, so a signal can be used above the line that drives it.
- `in` ports are read-only inside the chip. `out` ports and wires may be read as well as driven.
- A name that appears on the right of `->` (or the left of `<-`) and was never declared is declared implicitly, with the width of the pin that drives it. Slices of an undeclared name are an error, so buses driven bit by bit need an explicit `wire`.
- An optional label names an instance (`Mux<32> pcMux(...)`). Labels appear in traces as `top.pcMux.y`. Without one, the tool names the instance `Mux_0`, `Mux_1`, and so on.
- `assign` statements connect signals directly: `cout <- c[N-1];` or `32'd0 -> zeroBus;`.
- A wire can be driven in its declaration: `wire s[N] <- {$N{sel}};` is `wire s[N]; s <- {$N{sel}};`. A width in brackets is checked against the value (E020); without brackets the wire takes the value's width, so `wire jump <- {...};` declares a wire as wide as the concatenation. Signals always move along arrows, so `wire s = x;` is a syntax error with a hint.

## Generics

A chip can take compile-time integer parameters, and the tool resolves them when it loads the design, before any simulation starts.

```
chip Adder<N = 32> {
    in  a[N], b[N], cin;
    out sum[N], cout;
    impl { ... }
}

Adder<8>    small(...);     // positional
Adder<N=8>  small2(...);    // named
Adder       full(...);      // uses the default, N = 32
```

A parameter without a default is required (error E050 if missing). Parameters are unsigned integers up to 64 bits, so `Reg<32, 0x00400000>` is legal.

**Where parameters can be used:** port and wire widths, slice bounds, generic arguments of other instances, `const` values, `for` bounds and `if` conditions.

**Expressions** use integer literals, parameters, `const` names and loop variables with the compile-time operators and the `clog2` function from the lexical section. A width must evaluate to at least 1.

**Repetition: `for`.** `for i = 0 .. N-1 { ... }` runs the body once per value of `i`, including both ends. An empty range (high < low) runs zero times. The loop variable is a compile-time integer, and instance labels may be indexed with it (`fa[i]`). A `const` declared inside a `for` or `if` body belongs to that body, and to each iteration of a `for`, so `const NEXT = i + 1;` followed by `$NEXT` works in a loop.

**Conditions: `if`.** The condition is a compile-time expression; only the taken branch is elaborated, so the other branch may use widths that would be invalid for this parameter value.

```
chip RippleAdder<N = 32> {
    in  a[N], b[N], cin;
    out sum[N], cout;
    impl {
        wire c[N];
        for i = 0 .. N-1 {
            if (i == 0) {
                FullAdder fa[i](a <- a[i], b <- b[i], cin <- cin,
                                sum -> sum[i], cout -> c[i]);
            } else {
                FullAdder fa[i](a <- a[i], b <- b[i], cin <- c[i-1],
                                sum -> sum[i], cout -> c[i]);
            }
        }
        cout <- c[N-1];
    }
}
```

**Limits.** A chip may instantiate itself with different parameters if an `if` stops the recursion. Elaboration stops with error E051 beyond a depth of 64 nested chips, 100,000 total instances or 4,194,304 memory cells in total (`RAM<DEPTH = 1 << 40>`, for example), so a mistake cannot hang or exhaust an exam machine.

## Signals, widths and sub-buses

Every signal is a bus of 1 to 64 bits, bit 0 is the least significant, and every connection must match widths exactly.

- **Declaring.** Ports and wires take a width in brackets: `in a[8]`, `wire c[N]`. No brackets means 1 bit.
- **Bits and slices.** `x[3]` is one bit; `x[7..4]` is a 4-bit slice, written high..low. The bounds of a slice are compile-time expressions, high must be at least low, and both must be inside the bus. An index that names a signal picks a bit at run time: `x[sel]` (see Arrays and run-time indexes).
- **No implicit resizing.** A 16-bit signal never connects to a 32-bit pin by itself. Use a slice, a concatenation, `ZeroExt` or `SignExt`, so the student sees every width change.
- **Literals.** A sized literal, and a compile-time value with its own width (`${LIMIT:N}`), must have exactly the pin's width. A fill literal (`'0`, `'1`), an unsized literal (`'d1`) and a plain compile-time value (`$LIMIT`) take the pin's width. A bare integer such as `0`, or a bare parameter such as `LIMIT`, is never a signal (error E023).
- **Drivers.** Every bit of a wire or `out` port has exactly one driver: an instance output, or an `assign`. Inputs of the chip are driven from outside. Different instances may drive different slices of one bus if the slices cover it with no overlap. A bit with no driver is error E031; a bit with two drivers is E030. A wire that is neither driven nor read is only warning W001.
- **Fan-out.** A signal can feed any number of input pins.
- **Width limit.** v0.1 stores each signal in one 64-bit machine word, so 64 bits is the maximum width. MIPS32 needs 32.

| Connection | Result |
| --- | --- |
| `Add<32>(a <- x, ...)` with `x` 32 bits wide | OK |
| The same with `x` 16 bits wide | E020: width mismatch, 16 vs 32 |
| `Mux<8>(a <- 8'd0, ...)` | OK: literal width matches |
| `Mux<8>(a <- 0, ...)` | E023: bare integer; write `8'd0` or `'0` |
| `Eq<N>(b <- $LIMIT, ...)` inside a generic chip | OK: the value is `N` bits wide; E022 if `LIMIT` does not fit |
| `Eq<N>(b <- LIMIT, ...)` | E023: `LIMIT` is a parameter; write `$LIMIT` |
| `${LIMIT:N} -> limit;` | OK: declares `limit` as an `N`-bit wire, which `$LIMIT` alone cannot do |
| `Eq<8>(b <- ${LIMIT:4}, ...)` | E020: width mismatch, 4 vs 8 |
| Two 16-bit outputs driving `r[31..16]` and `r[15..0]` | OK: together they cover `r` |
| Outputs driving `r[31..16]` and `r[20..0]` | E030: bits 20..16 have two drivers |

## Enums

An enum gives names to values of one width: the op codes of an ALU, the states of a machine. It is declared at the top level of a file, outside the chips, and is visible to the whole design.

```
enum Light[2] { Green = 0, Yellow = 1, Red = 2 }

chip TrafficLight {
    in clock clk;
    in  rst, tick;
    out green, yellow, red;
    reg Light state;
    impl {
        wire Light next <- select state {
            $Light.Green:  $Light.Yellow,
            $Light.Yellow: $Light.Red,
            _:             $Light.Green
        };
        on rising clk {
            state <- select {rst, tick} { 2'b00: state, 2'b01: next, _: $Light.Red };
        }
        green <- state == $Light.Green;
        // ...
    }
}
```

- **Declaration.** The width goes in brackets after the name, and every value is written: a sized literal of that width (E020), or an integer that fits (E022). There is no automatic numbering, since the codes are part of the hardware. A comma may follow the last value.
- **Names.** Chips, enums and structs share one set of names (E034), and an enum cannot have the name of a built-in chip. Inside an enum, names and values are unique (E055): several cases that give one value belong in the `select` that uses it, as in `0x20, 0x21: $AluOp.Add`.
- **Members.** `$Light.Red` is a constant with the enum's width, as `${NAME:WIDTH}` is. It is a value, a `select` label or a value of `init`. It is not part of compile-time expressions or generic arguments.
- **Typed signals.** `wire Light next`, `reg Light state;`, `in Light now;` and `out Light now;` take the width of the enum, with no brackets, and the type holds for every name of the line. An array cannot have a type. A signal declared by being driven takes the enum of what drives it, as it takes the width.
- **A typed signal is still a bus.** Any value of its width can drive it, and it connects to any pin of its width. A `select` on it covers every value of the width (E024), so a `Light`, with three names for four values, keeps its `_`.
- **Cost.** None: the netlist is that of the same chip with `[2]` and numbers, and `--allow` has nothing to count.

**What the tool shows.** Tables, dumps, `--changes` and the text results of tests show the values of a typed signal by name, and a value with no name in hex. `--watch state:hex` and the other views show the number. A dump has both: `state: 0x2  Red`. `--json` keeps numbers, which programs compare. `--enums names` makes JSON show names, and `--enums numbers` makes text show numbers.

**What the tool reads.** A test spec, `--set`, `--drive` and `--until` take the name of a value where the signal or the register is typed: `"top.state": "Red"`, `--until state==Red`.

**Traces.** A VCD file holds numbers. With `--trace run.vcd` the tool writes one more file for each enum of the traced signals, `run.vcd.Light.txt`, which GTKWave reads as a translate filter file: select the signal, then *Edit > Data Format > Translate Filter File > Enable and Select*. The filter matches the signal in hex, GTKWave's default. With `--enums numbers` these files are not written.

## Structs

A struct names a bundle of fields: the control signals of a CPU, or what a pipeline register holds. It is declared at the top level of a file, outside the chips, and is visible to the whole design.

```
struct Control {
    regDst, aluSrc, memToReg, regWrite, memRead, memWrite, branch,
    aluOp[2]
}
struct IfId { pc4[32], inst[32] }

chip Front {
    in clock clk;
    in  pc4[32], inst[32], stall, flush;
    out Control ctl;
    out rs[5];
    reg IfId ifid;
    impl {
        on rising clk {
            ifid <- select {flush, stall} {
                2'b00: IfId { pc4: pc4, inst: inst },
                2'b01: ifid,                             // a stall holds it
                _:     IfId { _: '0 }                    // a flush puts a bubble in it
            };
        }
        ctl <- select ifid.inst[31..26] {
            6'h00: Control { regDst: '1, regWrite: '1, aluOp: 2'b10, _: '0 },
            6'h04: Control { branch: '1, aluOp: 2'b01, _: '0 },
            _:     Control { _: '0 }
        };
        rs <- ifid.inst[25..21];
    }
}
```

- **Declaration.** Fields are written like ports and separated by commas: a name, with a width in brackets (a number), or 1 bit without one. A field may have an enum or another struct as its type, `AluOp op` or `Control ctl`, and that type is for this field only. A field name is unique in its struct (E055), a struct cannot hold itself (E051), and it has at most 4,096 bits (E052). A comma may follow the last field.
- **Typed signals.** `wire Control ctl`, `reg IfId ifid`, `in Control ctl` and `out Control ctl`; the type holds for every name of the line. An array cannot have a type. A signal declared by being driven takes the struct of what drives it, so in `Decode d(..., ctl -> ctl)` the new `ctl` is a `Control`.
- **Fields are signals.** `ctl.regDst` is read and driven as any signal is, with bits of its own (`ctl.aluOp[1]`, `ifid.inst[25..21]`), and `idex.ctl.aluOp` is a field of a field. The bits of the whole have names and not numbers, so `ctl[3]` is E025.
- **A value** names its struct and gives every field once (E026), in any order. `_` gives the fields left out. Each value is a signal, a constant or an expression of the field's width (E020). A field the struct does not have is E025.
- **Driving.** A signal of a struct is driven whole, by a value, by a signal of its type, by `'0` or `'1`, or by a `select` of these; or field by field. Every bit still has one driver (E030, E031).
- **Types match.** A struct takes no value of another struct (E027), even one with the same fields, which catches an ID/EX register wired to a stage that takes an EX/MEM.
- **A struct is also a bus** when it has at most 64 bits, its first field in the high bits: it takes and gives a bus of its width, as in `ctl <- raw`, `{ctl, x}` or `ctl == other`. A bigger one is used by field, or whole between signals of its type (E052).
- **Registers.** A clock block writes a register whole, or field by field with one statement for each (E037 for a field written twice). A hold names what the statement writes: `ifid`, or `ifid.pc4` for that field alone. A field that nothing writes is W006.
- **Unused fields** are not reported, since a stage of a pipeline may have no use for some. A struct with no field read is W001.
- **Ports.** A pin declared with a struct takes one connection, for all of its fields.
- **Cost.** None: the fields are signals, and whole values are wiring. A register is a `Reg` for each field, all with one enable when it is written whole, and `--allow` counts it as `Reg`. A `select` between structs of more than 64 bits is a multiplexer for each field.

**What the tool shows.** A table has a column for each field, `ctl.regDst`. `--watch top.ctl` and `probe ctl;` show every field, `--watch top.ctl.aluOp` one, and `--dump top.ifid` the cell of each field of a register. A trace groups the fields under the signal. In a diagram a register is one box with a pin for each field, and a constant row of a `select` names the fields that are not 0.

**What the tool reads.** `--set`, `--drive`, `--until` and a test spec take a field by its path, `"top.ifid.inst": 5`. A vector's `set` and `expect`, `init` and `expect.state` also take an object of fields, as they take cells: `"top.ifid": { "pc4": 4, "inst": 5 }`. A field of a struct inside is `"ctl.aluOp"`. One number for a whole struct is an error.

## Arrays and run-time indexes

```
// The textbook register file, from parts: a wire array, read at run time.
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

- **Wire arrays.** `wire q[8][32];` declares 8 signals of 32 bits, `q[0]` to `q[7]`: the count first, the width last. Each element is a bus, with the bus rules (one driver per bit, at most 64 bits), and a signal of its own, with its path, `top.q[3]`, in traces. `--watch top.q` and `probe q;` show every element.
- **A compile-time index** picks an element: `q[i]` in a `for`, `q[N-1]`. A second bracket takes a bit or a slice of it: `q[3][0]`, `q[3][31..16]`. An element outside the array is E021 (`'q' has 8 elements, so q[8] is outside it`).
- **Elements only.** An array as a whole is no value and no target (E020: `'q' is an array of 8 elements, not a signal`), and it cannot be driven in its declaration (E001). A wire array has 1 to 65,536 elements (E052). Arrays of arrays, and arrays as ports, are not part of the language (E001); declare the array inside the chip and connect its elements.
- **A run-time index.** An index that names a signal picks at run time: `x[sel]` a bit of a bus, `q[ra]` an element of a wire array, `r[ra]` a cell of a register array (see Registers and clock blocks). It may be any signal expression, `imem[pc[11..2]]` or `q[ra + 'd1]`, with constants written `$N` and numbers as unsized literals: `q[ra + 1]` is E023. An index whose names are all compile-time names is a compile-time index, as before. Slices keep compile-time bounds: `q[ra][7..4]` picks an element and slices it.
- **The index has exactly the bits it needs** (E020): 3 for the 8 elements of `q`, 3 for the bits of an 8-bit bus (`the index 'ra' has 4 bits, but 'q' has 8 elements: it needs 3`). When the count is not a power of two, an index past the last element reads 0, and under `--strict` it stops the run: `days[day]: the index is 7, but days has 7 elements`.
- **What it becomes.** A run-time index on a bus or a wire array is a multiplexer made for it, which `--allow` counts as a `Mux`; on a register array it is a read port of its memory.
- **It reads.** `q[ra] <- x;` is E032 (`'q[ra]' picks at run time, so it cannot be driven`): a demultiplexer drives each element with a `select` on the index. The one exception is the write of a register array, in a clock block.

## Slices, concatenation and repetition

A slice takes bits out of a bus, and concatenation and repetition join values into one. All three are pure wiring: the elaborator turns them into bit ranges and copies of signals.

**Naming fields.** A wire list with slices names the fields of a bus, with the bit ranges of the MIPS reference card. Each field is an ordinary wire, usable anywhere in the chip:

```
wire op <- inst[31..26], rs <- inst[25..21], rt <- inst[20..16],
     rd <- inst[15..11], shamt <- inst[10..6], funct <- inst[5..0];

Mux<5> dstMux(a <- rt, b <- rd, sel <- regDst, y -> wa);
```

Fields may overlap, as the MIPS formats do: `wire imm <- inst[15..0];` covers `rd`, `shamt` and `funct`.

**Concatenation.** `{a, b, c}` joins values into one bus, the first in the high bits, like a slice `x[7..4]`:

```
wire jumpAddr <- {pc4[31..28], inst[25..0], 2'b00};
```

**Repetition.** `{$N{v}}` repeats `v` `N` times, and `{$N{a, b}}` repeats a list. The count is `$NAME` or `${NAME}` (a parameter, `const` or loop variable) or an integer, and must be at least 1 (E052). An expression goes through a `const` first. Together with concatenation, repetition writes any width change by hand:

```
wire s[N] <- {$N{sel}};                         // fan one bit out to N
wire imm32 <- {{16{inst[15]}}, inst[15..0]};    // sign extension
wire branchOff <- {imm32[29..0], 2'b00};        // shift left by 2
```

- Every part needs a width of its own: a signal, bit or slice, a sized literal, `true` / `false`, `${NAME:WIDTH}`, or another concatenation or repetition. `'0`, `'1` and `$NAME` take the width of what they connect to, so they are E020 inside braces.
- The result is at most 64 bits wide (E052), and must match the pin or signal it connects to, as any value must (E020).
- Concatenation and repetition are values: they feed input pins and assignments, and cannot be driven. To cut a bus into parts, name its slices.
- A part's first token decides the form: a count followed by `{` starts a repetition, anything else a concatenation.
- They replace only the chips that are pure wiring (`SignExt`, `ZeroExt`, `ShiftL`), never logic, so a `--allow` exercise keeps its meaning.

**MIPS32 instruction formats**

| Format | Fields (high to low) | Slices |
| --- | --- | --- |
| R-type | op 6, rs 5, rt 5, rd 5, shamt 5, funct 6 | `inst[31..26]`, `inst[25..21]`, `inst[20..16]`, `inst[15..11]`, `inst[10..6]`, `inst[5..0]` |
| I-type | op 6, rs 5, rt 5, imm 16 | the R-type `op`, `rs` and `rt`, plus `inst[15..0]` |
| J-type | op 6, target 26 | the R-type `op`, plus `inst[25..0]` |

## Behavioral shorthand

Operators on signals and `select` write logic in one line, and registers with clock blocks write state. Each is shorthand for built-in chips, which the elaborator puts in its place before the netlist is built: `a & b` is an `And`, `count + 'd1` an `Add`, a `select` a multiplexer, a register a `Reg`, a register array a memory. The simulator, loop detection (E040), test specs and `mhdl check` see ordinary chips, and `--allow` counts each construct as the chips it stands for, so an exercise that asks for an AND built from `Nand` cannot be solved with `&`. The rules of the language stay: one driver per bit, exact widths, and `for` and `if` at compile time. There is no procedural code, no "last assignment wins" and no run-time `if`.

**Operators**

| Operators | Meaning | Operands | Result |
| --- | --- | --- | --- |
| `~a` | bitwise NOT | any width | the width of `a` |
| `a & b`, `a \| b`, `a ^ b` | bitwise AND, OR, XOR | one width | that width |
| `a + b`, `a - b` | addition, subtraction modulo 2^W | one width | that width, with no carry out |
| `a == b`, `a != b` | equality | one width | 1 bit |
| `a < b`, `a <= b`, `a > b`, `a >= b` | unsigned comparison | one width | 1 bit |
| `( … )` | grouping | | |

Precedence, from tightest: `~`; `+ -`; `< <= > >=`; `== !=`; `&`; `^`; `|`. **Parentheses are required where `&`, `|` or `^` meet each other, a comparison or arithmetic** (E001). C reads `a & b == c` as `a & (b == c)`, a classic trap, so Mini-HDL asks which one is meant, and its help writes both. There is no `&&`, `||` or `!` on signals: on one bit, `&`, `|` and `~` mean the same.

- **Widths.** Both operands of a binary operator have one width (E020); nothing extends by itself. A value with no width of its own (`'0`, `'1`, `$NAME`, or an unsized literal) takes the other operand's. When neither operand has one, the expression takes the width of what it drives, and otherwise it is E020 "cannot tell the width". A comparison is 1 bit wide.
- **Numbers next to signals are unsized literals** (no bare integers, E023): a base and digits with no width, `'d1`, `'h3F` or `'b101`. An unsized literal is zero-extended to the width of the other operand, or of what it drives, and must fit (E022). Inside a concatenation it has no width, so it is E020, as `'0` is. The help of E023 writes the number both ways, with the width it needs: `count + 1` for a 4-bit `count` gets `write 'd1, which takes the width of 'count', or 4'd1`.
- **`'1` is not the number 1.** It is the fill literal, every bit 1, so `count + '1` subtracts 1. As an operand of `+`, `-` or a comparison it gets warning W005.
- **A carry or a wider result** is written with concatenation: `wire s9[9] <- {1'b0, a} + {1'b0, b};`, then `sum <- s9[7..0]; cout <- s9[8];`.
- **No shifts on signals.** A shift by a constant is wiring, `{a[6..0], 1'b0}` (see Slices, concatenation and repetition), and `<<` or `>>` on signals is E001 with that help. A shift by a run-time amount is logic, and stays inside the `ALU`.
- **Signed comparison** is the chip `Lt<N, SIGNED = 1>`; the operators compare unsigned.
- **An expression drives a signal like any value:** `y <- a & b;`, a pin (`sel <- a < b`), a wire's declaration. Before `->` it goes in parentheses, `(a & b) -> y;` (E001 otherwise), so that a statement shows where its value ends; a name, a literal or a concatenation needs none.

**`select`: the multiplexer**

```
wire aluB[32] <- select aluSrc { 1: imm32, 0: rd2 };

aluCtl <- select aluOp {
    0: 4'b0010,                   // lw, sw, addi: add
    1: 4'b0110,                   // beq: sub
    2: select funct {
           0x20, 0x21: 4'b0010,   // add, addu
           0x22, 0x23: 4'b0110,   // sub, subu
           0x25: 4'b0001,         // or
           _: 4'b0000             // and, and any other funct
       },
    3: 4'b0000
};
```

- **A value**, wherever a value can be: an input pin, an assignment, a wire's declaration, an arm of another `select`, an operand.
- **The selector** is a signal, a bit, a slice or a concatenation, which joins several conditions: `select {rst, tick} { … }`. Anything else goes in parentheses: `select (count == $LIMIT) { … }`.
- **Labels are constants:** an integer (`0`, `0x2A`), a sized literal (`2'b10`), or a compile-time name with `$` (`$IDLE`); an expression goes through a `const` first (`const LAST = N - 1;`, then `$LAST:`). Integers are allowed here, though not as operands, because a label is a position in a table. A label must fit the selector (E022), a sized label must have its width (E020), and a label given twice, in one arm or two, is E035. An arm may have several labels: `0x20, 0x21: …`.
- **`_` is any other value.** A `select` is total: every value of the selector has a label, or there is a `_` arm (E024 otherwise, with up to four of the missing values). A `_` that no value reaches is warning W004.
- **The arms have one width,** the result's. An arm with no width of its own takes it from the others, or from what the `select` drives.
- **There is no `?:`.** A choice between two values is a `select` on one bit, which becomes one `Mux` (`b` when the selector is 1). A wider selector becomes a table multiplexer made for that `select`, which has no name a design can use. A demultiplexer is one `select` per output: `y0 <- select sel { 0: x, _: '0 };`.

**What a construct counts as**

| Construct | Needs under `--allow` |
| --- | --- |
| `~` | `Not` |
| `&`, `\|`, `^` | `And`, `Or`, `Xor` |
| `+` | `Add` |
| `-` | `Add` and `Not` (`a + ~b + 1`) |
| `==`, `!=` | `Eq` (`!=` also `Not`) |
| `<`, `>` | `Lt` |
| `<=`, `>=` | `Lt` and `Not` |
| `select` | `Mux` |
| A run-time index on a bus or a wire array (`x[sel]`, `q[ra]`) | `Mux` |
| `reg` | `Reg` |
| A register array (`reg r[32][32];`) | `RAM`, or `ROM` when nothing writes it |

- The message names the construct: `'&' is an And, which is not allowed in this exercise`, with the help line of E060. Every construct that is not allowed is reported, the ones inside another one too: `(a & b) | c` under `--allow Nand` gets an E060 for the `|` and one for the `&`, and a `select` whose arm is `value + 'd1` one for each. So one run lists every chip a design needs, as it does for instances.
- The constructs always use the `core` chips: `--lib` chooses the chips a design may name, and a user chip called `And` (W003) does not change `&`.
- Their chips and results are hidden. A result is a signal named after its text (`count + 'd1`), which messages and loop reports use (`combinational loop: t -> a + t -> t`), but which has no path for `--watch` and is not in traces. To watch a value, give it a name: `wire next <- count + 'd1;`.

**Registers and clock blocks**

```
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

- **Declaring.** `reg NAME[W];` declares a register: a signal that changes only at the clock edge, `W` bits wide (1 bit without brackets). The `reg` lines come after the ports (E001 otherwise), one line may declare several (`reg a[8], b;`), and generics may size them. The ports say what goes in and out of a chip, the `reg` lines what state it holds, and `impl` how it works. `reg r[32][32];` declares a register array (below).
- **Writing: the clock block.** `on rising CLOCK { … }`, in `impl` (also inside `if` and `for`), holds the writes that happen at the rising edge of the chip's clock: E036 when `CLOCK` is anything else. Each statement is `NAME <- VALUE;` (or `(VALUE) -> NAME;`). A chip may have several clock blocks, all on its one clock: one per register, or per part of the design.
- **The block is not procedural.** The order of its statements means nothing. Every value is computed from the values before the edge, and every register takes its new value at the same edge, so `value + 'd1` reads the old value and is no combinational loop, and `a <- b; b <- a;` swaps two registers.
- **One statement per register** (E037): a second statement, a write of a register outside a clock block, an instance output driving it, a bit or a slice of it, even with an index known only at run time, or a clock block that writes a wire or an `out` port. A register that no block writes keeps its power-on value, 0, with warning W006, and one that nothing reads gets W001.
- **Hold: the register's own name.** An arm of a `select` whose value is the register itself, at any depth of nested `select`s, keeps its value, as `2'b00: value` above does. It becomes the enable of the register's `Reg`, so a hold needs no feedback multiplexer. To make a register change less often, keep the clock and hold it: `select tick { 1: next, 0: state }`.
- **Power-on value: 0.** A start value comes from a reset, as in real hardware: `pc <- select rst { 1: 32'h00400000, 0: pcNext };` is a synchronous reset, and the reset is an ordinary input that a waveform drives (`--drive 'rst=0:1, 1:0'`). A register that must start at another value without a reset is a `Reg<32, 0x00400000>`, as the worked example's `pcReg` is.
- **What it becomes.** Each register is a `Reg<W> NAME(clk <- CLOCK, d <- VALUE, we <- ENABLE, q -> NAME)`, where `ENABLE` is 0 in the cycles where a hold arm is taken (1 when the value has none) and `VALUE` leaves the hold arms out. `--allow` counts a register as a `Reg`.
- **One name, two things.** `top.value` names both the signal and the register's one-cell memory, which always hold the same value when the tool looks: `--watch top.value` and a spec's `signals` read the signal, and `--set top.value=…`, `--dump top.value`, `init` and `expect.state` use the cell. The pins of its `Reg` are `top.value.d`, `top.value.we` and so on.
- **Later:** a `reg` driving an `out` port directly (see *docs/proposals/behavioral-constructs.md*). Meanwhile, `reg value[N];` and `count <- value;`, as above.

**Register arrays: memories in the language**

```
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
        names r { "$zero", "$at", "$v0", … }
        rd1 <- r[ra1];
        rd2 <- r[ra2];
    }
}
```

- **Declaring.** `reg NAME[DEPTH][W];` declares `DEPTH` registers of `W` bits, which together are one memory, as a `RAM` is. Its path is that of the array, `top.rf.r`, and its cells are `top.rf.r[5]` and, with names, `top.rf.r[$t0]`: `--load`, `--dump`, `--set`, `--watch`, `--changes`, a spec's `load`, `init` and `expect.state`, and the `init` and `names` statements all take it, and its cells count toward E051. Every cell starts at 0.
- **Addresses.** By default a cell's address is its number. `reg<BASE = 0x00400000, STRIDE = 4> imem[1024][32];` gives the cells of the arrays of its line addresses for the tool, as a `ROM`'s `BASE` and `STRIDE` do: cell `i` is at `BASE + i × STRIDE`, for `@` lines in `.hex` files, `init`, dumps and test specs. They do not change the circuit, which reads and writes cell numbers, so the address arithmetic is in the design: `imem[pc[11..2]]`. The parameters are given by name, and only to arrays (E050).
- **Reads.** Each read, `r[ra1]` or `r[3]`, is a combinational read port; reads with the same index share one. A read in the cycle of a write sees the old value, as with `RegFile` and `RAM`.
- **One write port.** One statement of a clock block, `NAME[INDEX] <- VALUE;`, writes the array: one cell per cycle. A second statement is E037 (`'r' is written twice, but a register array has one write port`), and so is a write of part of a cell or a write outside a clock block. A hold arm names the cell being written, with the same index (`0: r[wa]`), and becomes the write enable.
- **A ROM is an array that nothing writes.** The circuit only reads it, its contents come from `init`, `--load` or a spec, and it needs no clock. An array that nothing reads is W001.
- **What it becomes.** A memory made for the array, with a read port for each index it is read at, and the write port when it is written. `--allow` counts it as a `RAM`, or a `ROM` when nothing writes it. Nothing is hardwired: unlike `RegFile`, register 0 of an array is an ordinary cell, which a design leaves alone (as `MipsRegs` does) and a test may still set.

## Built-in chips

The tool ships 25 built-in chips implemented in Go, in two libraries: 21 generic chips in `core`, and 4 chips in `mips` that configure generic parts for the course. Together they are enough to assemble a complete single-cycle MIPS32 datapath without building an ALU from gates first. `--lib` chooses the libraries, and the default, `core,mips`, includes every chip below. Widths are generic: `N` defaults to 1 for gates and 32 for datapath chips. How a built-in is written in Go is described in [Mini-HDL Component Model](component-model.md).

**Pin timing.** Each input of a built-in is either *combinational*, read during the cycle, or *sampled at the edge*, read only when the clock ticks. The tables mark inputs sampled at the edge with †. The mark tells the scheduler which inputs a chip's outputs depend on within a cycle (see Simulation semantics). A chip with state also has a clock pin, `clk`, listed first, which is connected to the chip's clock (see The clock).

**`core`: gates and selection**

| Chip | Generics | Inputs | Outputs | Behavior |
| --- | --- | --- | --- | --- |
| `Nand` `Not` `And` `Or` `Xor` `Nor` | `N=1` | `a[N]`, `b[N]` (`Not`: `x[N]`) | `y[N]` | Bitwise gate |
| `OrReduce` `AndReduce` | `N` | `x[N]` | `y` | OR / AND of all bits of `x` |
| `Eq` | `N` | `a[N]`, `b[N]` | `y` | 1 when `a == b` |
| `Lt` | `N`, `SIGNED=0` (0 or 1) | `a[N]`, `b[N]` | `y` | 1 when `a < b`; with `SIGNED = 1`, as two's complement numbers (the ALU's `slt`) |
| `Mux` | `N=1` | `a[N]`, `b[N]`, `sel` | `y[N]` | `y = sel ? b : a` |
| `Mux4` | `N=1` | `a[N]`, `b[N]`, `c[N]`, `d[N]`, `sel[2]` | `y[N]` | Selects `a`, `b`, `c`, `d` for `sel` = 0..3 |
| `Decoder` | `K` (1 to 6) | `x[K]` | `y[1 << K]` | One-hot: bit `x` of `y` is 1 |

**`core`: arithmetic**

| Chip | Generics | Inputs | Outputs | Behavior |
| --- | --- | --- | --- | --- |
| `Add` | `N=32` | `a[N]`, `b[N]`, `cin` | `sum[N]`, `cout` | `a + b + cin`, carry out |
| `SignExt` | `IN`, `OUT` | `x[IN]` | `y[OUT]` | Replicates the top bit |
| `ZeroExt` | `IN`, `OUT` | `x[IN]` | `y[OUT]` | Pads with zeros |
| `ShiftL` | `N=32`, `K` | `x[N]` | `y[N]` | Constant shift left by `K`, zero fill (`K=2` for branch offsets) |

**`core`: state** (each takes the clock at `clk`; state starts at its initial value)

| Chip | Generics | Inputs | Outputs | Behavior |
| --- | --- | --- | --- | --- |
| `DFF` | `N=1` | `clk`, `d[N]`† | `q[N]` | `q` shows the value `d` had at the last clock edge; starts at 0 |
| `Reg` | `N=32`, `INIT=0` | `clk`, `d[N]`†, `we`† | `q[N]` | Loads `d` at the edge when `we` is 1; starts at `INIT` (use it for the PC) |
| `ROM` | `AW=32`, `DW=32`, `DEPTH=1024`, `BASE=0`, `STRIDE=1` | `addr[AW]` | `rd[DW]` | Read-only to the circuit: `rd` is the cell at `addr`. The contents come from the design's `init`, a file or a test. Nothing changes it during a run, so it has no clock |
| `RAM` | same as `ROM` | `clk`, `addr[AW]`, `re`, `wd[DW]`†, `we`† | `rd[DW]` | Combinational read while the read enable `re` is 1; `rd` is 0 while it is 0. A write lands at the clock edge when `we` is 1, so a read in the same cycle sees the old value |

`addr` must reach every cell: the last cell's address, `BASE + (DEPTH - 1) * STRIDE`, must fit in `AW` bits (E050). `RAM<AW = 8, DEPTH = 1024>` is an error, not a memory with 768 cells nobody can read.

**`mips`: course chips**

| Chip | Generics | Inputs | Outputs | Behavior |
| --- | --- | --- | --- | --- |
| `InstrMem` | `DEPTH=1024`, `BASE=0` | `addr[32]` | `instr[32]` | A `ROM` of 32-bit words at byte addresses (`STRIDE` 4). Loaded from a program file |
| `DataMem` | `DEPTH=1024`, `BASE=0` | `clk`, `addr[32]`, `re`, `wd[32]`†, `we`† | `rd[32]` | A `RAM` with the same addressing as `InstrMem`, read while `re` is 1; word access only in v0.1 |
| `RegFile` | `N=32`, `NREGS=32` | `clk`, `ra1`, `ra2`, `wa`† (each `clog2(NREGS)` bits), `wd[N]`†, `we`† | `rd1[N]`, `rd2[N]` | Reads are combinational. A write lands at the clock edge, so a read in the same cycle sees the old value. Register 0 always reads 0 and ignores writes. The registers have no names until the design gives them, with `names` (the worked example names them `$zero` to `$ra`) |
| `ALU` | `N=32` (2 to 64) | `a[N]`, `b[N]`, `shamt[clog2(N)]`, `op[4]` | `y[N]`, `zero` | See the ALU table; `zero` is 1 when `y == 0` |

`InstrMem` and `DataMem` hold words, so their `BASE` must be a multiple of 4, and their last word must fit in 32-bit addresses (E050).

**ALU operation codes.** This table is the `mips` library's encoding; the ALU engine itself is generic. The six codes marked \* match the textbook ALU-control encoding, so existing course material still applies. Shifts operate on `b`, the way MIPS `sll rd, rt, shamt` does.

| `op` | Name | `y` |
| --- | --- | --- |
| `0000`\* | AND | `a & b` |
| `0001`\* | OR | `a \| b` |
| `0010`\* | ADD | `a + b` |
| `0011` | XOR | `a ^ b` |
| `0100` | SLL | `b << shamt` |
| `0101` | SRL | `b >> shamt`, zero fill |
| `0110`\* | SUB | `a - b` |
| `0111`\* | SLT | 1 if `a < b` as signed numbers, else 0 |
| `1000` | SLTU | 1 if `a < b` as unsigned numbers, else 0 |
| `1001` | SRA | `b >> shamt`, sign fill |
| `1100`\* | NOR | `~(a \| b)` |
| others | reserved | 0 |

**Memories.** Every chip that holds state is also a memory the tool can see: an array of cells with a width, a depth, a base address and a stride.

| Chips | Cells | Address of cell `i` |
| --- | --- | --- |
| `ROM`, `RAM` | `w[i]`, `DW` bits | `BASE + i * STRIDE` |
| `InstrMem`, `DataMem` | `w[i]`, 32 bits | `BASE + 4 * i`, a byte address |
| `RegFile` | `r[i]`, `N` bits, named `$zero` to `$ra` | `i`, the register number |
| `Reg`, `DFF` | one cell of `N` bits | 0 |

- A read or write uses the cell `(addr - BASE) / STRIDE`, so `InstrMem` and `DataMem` ignore the low two address bits.
- An access outside the memory reads as 0, and a write there is ignored. With `--strict`, every access the circuit asks for must be inside the memory, or the run stops with a runtime error (exit code 3): a read of a `ROM`, `InstrMem` or `RegFile`, a read of a `RAM` or `DataMem` while `re` is 1, and a write while `we` is 1.
- So in the worked example, a `lw` from an address outside `DataMem` stops the run, but the ALU results that reach `dmem.addr` on every other instruction do not count, because `re` is 0. A PC that runs past the program stops it at `InstrMem`. A `RegFile` whose read addresses can name a register it does not have (only when `NREGS` is not a power of two) is a misconfigured circuit, and `--strict` reports it at the first such read.
- The tool can load, set, dump, watch and check any memory by its path, whatever chip it is (see Probes, tracing and memory loading). A `ROM` is read-only only to the circuit: the tool loads it like any other memory.
- A memory is always named by its path, on the command line and in test specs alike: `top.imem`, `top.rf`. There are no shortcuts such as "the only instruction memory", so a test spec fixes the labels of the memories it uses, as it fixes the names of the signals it checks.

**Reference chips written in MHDL** (the std folder): `std/core.hdl` has `HalfAdder` and `FullAdder`, and `std/mips.hdl` has `ALUControl` and `MipsControl` (decodes `op` and `funct` into the control signals and the 4-bit ALU code). A design uses them by naming the file, as C names a header with `#include <...>`: `mhdl run cpu.hdl std/mips.hdl ...`, or `"files": ["cpu.hdl", "std/mips.hdl"]` in a test spec.

- A name `std/NAME.hdl` is first looked up as any other file: in the current directory, or for a spec next to it and in the `-I` directories. A local copy wins. Only when there is none is it a file of the std folder.
- The std folder is found the way gcc finds its standard include folders, relative to the tool itself: the first of `$MHDL_STD`, the folder `std` next to the `mhdl` executable (a built checkout), and `../share/mhdl/std` from it (an installed `bin/mhdl`). Links to the executable are followed. `mhdl chips` shows the folder in use. With none, a std name is a usage error (exit code 4) that says where the tool looked.
- `--no-std` leaves the std folder out, like gcc's `-nostdinc`.
- Std chips are ordinary MHDL chips, and a design never gets them without naming their file. A student who writes `MipsControl` does not name `std/mips.hdl`; doing both is E034. A student who forgets their own file gets E010, whose help says that `MipsControl` is in `std/mips.hdl`, instead of passing with the reference.
- An instructor can leave `MipsControl` out of the std folder so students write their own.

**Restricting chips for an exercise.** `--allow Nand,DFF,Mux` makes any other built-in chip an error (E060), so a gate-level exercise cannot be solved by dropping in a built-in `ALU`. `--lib core` goes further and removes the `mips` library, for labs that come before the datapath.

## Memory contents and cell names: `init` and `names`

```
RegFile<32, 32> rf(clk <- clk, ra1 <- rs, ra2 <- rt, wa <- wa, wd <- wb, we <- regWrite,
                   rd1 -> rd1, rd2 -> rd2);
names rf {
    "$zero", "$at", "$v0", "$v1", "$a0", "$a1", "$a2", "$a3",
    "$t0",   "$t1", "$t2", "$t3", "$t4", "$t5", "$t6", "$t7",
    "$s0",   "$s1", "$s2", "$s3", "$s4", "$s5", "$s6", "$s7",
    "$t8",   "$t9", "$k0", "$k1", "$gp", "$sp", "$fp", "$ra"
}
init rf { "$gp": 0x10010000 }    // the base of DataMem

ROM<AW = 4, DW = 7, DEPTH = 16> table(addr <- digit, rd -> seg);
init table {
    0x3F, 0x06, 0x5B, 0x4F, 0x66, 0x6D, 0x7D, 0x07,
    0x7F, 0x6F, 0x77, 0x7C, 0x39, 0x5E, 0x79, 0x71
}
```

- **`init TARGET { … }`** gives a memory its power-on contents, and **`names TARGET { … }`** the names of its cells. Both are statements of `impl`, inside `if` and `for` too. `init` and `names` are words only at the start of a statement, before a path and `{`, so a signal may still be called `init`.
- **The target** is an instance of a memory chip by its label, `rf`, `t[2]` or `t[i]` in a `for`: `ROM`, `RAM`, `InstrMem`, `DataMem` or `RegFile`, and for `init` also `Reg` and `DFF`; or a register array of the chip, `init r { … }`. A memory inside an instance of a user chip is reached by its path from this chip: `init cpu.rf { … }`, `init regs.r { … }`. A register, a signal, an instance of a user chip and a chip that is not a memory are errors (E053 for `init`, E054 for `names`). A register starts at 0 and takes no `init`: its start value comes from a reset.
- **Entries.** A list fills consecutive cells from the first. `ADDR:` moves to an address, and the entries after it continue from there, as `@` lines do in a `.hex` file. Addresses are as everywhere in the tool: register numbers for `RegFile`, byte addresses for `InstrMem` and `DataMem`, `BASE + i × STRIDE` for `ROM` and `RAM`. A position is an integer or `$NAME`, and in `init` also a cell name, written as a string: `"$gp": 0x10010000`. A trailing comma is allowed.
- **Values** (`init`) are written as `select` labels are: an integer, a sized literal of the cell's width (E020), or `$NAME`; an expression goes through a `const`. A value must fit the cell (E022). A position outside the memory, a cell given twice, a name the memory does not have (with `did you mean '$gp'?`) and a cell that ignores writes, such as register 0 of `RegFile`, are E053.
- **Names** are strings: an optional `$`, then letters, digits and `_`. That keeps out the characters that paths and flags use. A name must not read as a number (`"8"`, `"0x10"`), because a key such as `8` already means an address, and two cells cannot share one (E054: `'$t0' names cells 8 and 9`). A cell the list leaves out has no name. A one-cell memory (`Reg`, `DFF`) takes no names: its path names its cell.
- **Strings** exist only here. Anywhere else a `"` is E001, `a string names a memory cell, in 'names' or 'init'`.
- **Several chips.** A chip writes one `init` and one `names` for a memory (E053, E054). A memory is named once in a whole design, by the chip that has it or by one above it (E054: `the cells of regs.rf are named twice, in Regs and in Cpu`). An `init` in an enclosing chip applies after the one inside, cell by cell, so a CPU's `$gp` wins over a preset in its register file.
- **No built-in names its cells.** A `RegFile`'s registers are `r[0]` to `r[31]` until the design names them. With names, every part of the tool takes them: paths (`top.rf.r[$t0]`), `--set` and `--watch`, a spec's `init` and `expect.state`, the name column of `--dump`, `--changes` and `run --json`, and the comments of an exported `.hex`. A test that uses a name the design does not give says so: `no cell is named '$v0': the cells of this memory have no names`. An exam can give the `RegFile` line and its `names` statement in the starter file, or write its specs with register numbers.
- **Order.** `init` is the power-on state. `--load`, a spec's `load`, `--set` and a spec's `init` apply after it, in that order, and replace the cells they give, so `--set 'top.rf.r[$gp]=0'` undoes the worked example's preset and keeps the rest.
- **When it is checked.** The elaborator checks the target and the form of each name. The cells, their width and their names are known when the chips are built, which `mhdl check` does too. A chip used many times reports each mistake once.
- **Program images stay out of the design.** A program or a data image is input to the design, not part of it: it is loaded from the command line (`--load top.imem=prog.hex`) or a test spec (`load`). A design never opens a file.

## The clock

A chip with state declares its clock, and every chip with state inside it takes the clock with `<-`, as it takes any input:

```
chip Counter<N = 8> {
    in clock clk;
    in       en;
    out      count[N];
    impl {
        const ONE = 1;
        Reg<N> r(clk <- clk, d <- next, we <- en, q -> count);
        Add<N> inc(a <- count, b <- $ONE, cin <- false, sum -> next, cout -> _);
    }
}
```

- **Declaring.** `in clock NAME;` declares the chip's clock: a 1-bit input, on a line of its own (E001 otherwise). A chip has at most one clock (E036), because a design runs on one clock.
- **Connecting.** `DFF`, `Reg`, `RAM`, `DataMem` and `RegFile` have a clock pin, `clk`, and a user chip's clock is a pin under the name it declares. Both are connected with `<-`, and an unconnected clock pin is E013, whose help writes the fix: `declare 'in clock clk;' in chip Cpu and connect clk <- clk`. A `ROM` and an `InstrMem` read combinationally and have no clock.
- **Only a clock.** A clock pin takes only the chip's own clock: `clk <- en` is E036. In turn, the clock feeds only clock pins: a data input, an operator, a `select`, a wire or an `out` port that reads it is E036. The reason is the simulator, which has one clock domain: a clock made by logic, gated or divided, would be a second one, and a clock read as data has no single value during a cycle.
- **Slow circuits.** To make part of a circuit change less often, keep the clock and use an enable, as `Reg`'s `we` is. Real designs do the same.
- **Unused.** A clock that nothing uses is warning W001, since it is most likely a missing connection.
- **In the top chip, the tool drives the clock**: one rising edge per cycle. Test vectors, `--set`, `--drive` and `--until` do not take it, and `tick` in a chip test advances it. Tables leave it out, since their cycle column counts its edges, and traces draw it under its own name. When the top chip is a built-in with a clock pin, such as `--top "RegFile<32, 32>"`, the tool drives that pin.
- **The simulation does not change.** No chip reads its clock during a cycle, so the checker verifies the clock's wiring and then leaves it out of the netlist. A cycle is still settle, sample, edge.

## Simulation semantics

One clock cycle settles all combinational logic from the current state, records the values, and then updates every sequential element at the same instant.

**From source to simulation**

1. **Parse and elaborate.** Resolve generics, expand `for` and `if`, and flatten the hierarchy into a netlist of built-in instances with hierarchical names such as `top.alu` or `top.fa[3]`.
2. **Check and build.** Widths, arrow directions, drivers and allowed chips. Then every built-in chip is built, which reserves its memory (E051 past the limit) without simulating anything, and the design's `names` and `init` statements are applied (E053, E054). Any error stops here with exit code 2, and `mhdl check` always stops here.
3. **Order.** Sort the chips so each runs after the signals its combinational inputs read. Inputs sampled at the edge (†) add no ordering, so `Reg` and `DFF`, whose inputs are all sampled at the edge, run first and break every loop that goes through them. A loop through combinational inputs only is error E040, reported as the path of instances. In the worked example, the write-back path into `rf.wd` is not a loop, because `wd` is sampled at the edge; `RegFile rf(ra1 <- rd1[4..0], ...)` would be one, because `ra1` is read in the same cycle.
4. **Run.** For every cycle: (a) *settle*, evaluating every chip once, in order, from the current contents of every memory; (b) *sample*, where traces and probes record the values; (c) *edge*, where every clocked chip (`DFF`, `Reg`, and the writes of `RAM`, `DataMem`, `RegFile` and register arrays) takes the values seen in step (a), all at once.

Because every write uses the values from step (a), the order of sequential chips never matters, and a register read in the same cycle as its write sees the old value.

**Values.** Signals are two-state (no X or Z) and have no delay: a signal holds its final value for the whole cycle. State starts at its initial value (0, `INIT`, or what the design's `init` gives), and unwritten memory reads as 0. Every run starts from freshly built chips, so runs and tests never share state.

**Single-cycle MIPS.** One cycle executes one instruction. The sample in step (b) shows the PC, instruction, control signals and ALU result of the instruction that is executing in that cycle; its register write shows up in the next cycle's sample.

**Stopping.** A run ends at the first of:

- the state reaches a fixed point: a cycle changes no cell of any memory, which includes every register and the PC. This catches the usual end-of-program loop (`j .` or `beq $zero, $zero, -1`). It waits for the last change of every waveform (see Inputs over time), so a run whose state stands still during a reset is not over. It is on by default and `--no-halt-on-loop` turns it off;
- a condition given with `--until PATH==VALUE`, where the path names a signal, a pin or a memory cell: `--until 'top.rf.r[$v0]==12'`;
- the cycle ceiling `--cycles N` (default 10,000), reported as runtime error exit code 3.

**Top chip.** `--top` names the chip to simulate: a user chip, or a built-in one such as `--top "ALU<32>"`. When the files define a single chip, `mhdl run` uses it without `--top`. The tool drives its clock. Its other `in` ports are driven by test vectors, by `--set name=value` or by waveforms (`--drive`, or a spec's `drive`), and its `out` ports can be read, traced and checked. When the top chip is a built-in with a memory, that memory's path is `top` itself (`top.r[8]`). A full CPU usually has no `in` port but its clock, because the memories are inside it. `--cycles 0` only settles the combinational logic, which is how a purely combinational chip is tested.

**Time.** A cycle lasts one period: 10 ns, unless `--period` or a spec's `period` sets it (`500ps`, `2.5ns`, `1us`). The period changes no result. It sets the time of traces and of waveforms, and the time in the report, `stopped at a fixed point after 12 cycles (120 ns)`, so a single-cycle and a multicycle CPU can be compared by the time a program takes, not only by its cycles. A period is a whole number of picoseconds, at least 2 ps.

## Probes, tracing and memory loading

Any signal can be observed without changing the design, and memories are loaded from files named on the command line.

**Hierarchical names.** Every signal and instance pin has a dotted path from the top chip: `top.pcReg.q`, `top.alu.y`, `top.fa[3].cout`. Every memory also exposes its cells: `top.rf.r[8]`, `top.dmem.w[0x10010004]`, and for a one-cell memory such as `top.pcReg`, the instance path itself. The cells of a register array take the array's own path: `top.rf[8]` for `reg rf[32][32];` in the top chip. The elements of a wire array are signals: `top.q[3]`. Brackets hold a cell's address, which for a register file is the register number, or a cell name that the design gives with `names`: `top.rf.r[$t0]` in the worked example. Patterns accept `*`, so `top.alu.*` means every pin of the ALU. On the command line, quote any path that contains `[`, `*` or `$` (`--watch 'top.rf.r[$t0]'`), because shells such as bash and zsh expand those characters.

**Probes in source.** `probe pc, inst, aluY;` marks signals of the current chip for the default trace. The default trace holds the top chip's ports plus every probed signal in the whole hierarchy, the same columns as `--table`. `--trace-all` records every internal signal and every pin of a built-in chip, and `--watch 'top.alu.y,top.rf.r[8]'` adds paths at run time.

**Watching.** `--watch PATHS` takes a comma-separated list and can repeat. On `mhdl run`, the watched values become columns of the table (and of the last row), JSON rows and the trace; on `mhdl test`, which has no table, they add to the trace (`--trace`).

- A path names a signal (`pc`, `top.fa[3].cout`), a pin of a built-in (`top.alu.y`), a memory cell (`top.rf.r[$t0]`, `top.dmem.w[0x10010004]`), or a memory: a one-cell memory such as `top.pcReg` is its cell, and a larger one such as `top.rf` is every cell.
- `*` matches any characters within one part of a path: `top.alu.*` is every pin of the ALU, `top.fa[*].cout` every carry. Memory cells match only a pattern for cells, such as `top.rf.r[*]` or `top.rf.r[$t*]`, so `top.dmem.*` is the pins of the memory, not its 1024 words.
- A path or pattern that matches nothing, or an output connected to `_` (which has no value), is warning W002 and the run goes on: watching never changes a result.
- The clock has no value during a cycle, so tables and JSON rows leave it out; on `mhdl run` without `--trace`, watching it is W002. A trace draws it.

| Flag | Output |
| --- | --- |
| `--trace out.vcd` | Value-change dump that opens in GTKWave, on `mhdl run` and `mhdl test`: the default trace, every signal with `--trace-all`, plus the watches. See Traces below |
| `--table` | Text table, one row per cycle, values in hex. Without it, `mhdl run` prints only the last row |
| `--json` | One JSON document at the end, with the final signals and state and, when `--table` or `--watch` is also given, every sampled row. See below |
| `--changes` | One line per memory cell the circuit changes, for example `cycle 2  top.rf  $t2  0x00000000 -> 0x0000000f`. With `--table`, each cycle's changes follow its row |
| `--dump PATH[:VIEW][@ADDR:COUNT][=FILE]` | Final cells of any memory: a table with cell names or, with `=FILE`, a file in any memory format. `@ADDR:COUNT` limits it to `COUNT` cells from address `ADDR`. Dumps come after the run stops, whatever stopped it, a runtime error included |

Samples are taken at step (b) of the cycle (after settling, before the clock edge), so a row shows what the datapath is doing during that instruction.

```
cycle  pc          inst        aluY        regWrite
0      0x00400000  0x20080005  0x00000005  1          # addi $t0, $zero, 5
1      0x00400004  0x2009000a  0x0000000a  1          # addi $t1, $zero, 10
2      0x00400008  0x01095020  0x0000000f  1          # add  $t2, $t0, $t1
```

A dump table has one row per cell: its label (`r[4]`), or its address when addresses are not cell numbers, its name when the memory names its cells, and its value.

```
top.rf: 32 cells of 32 bits             top.dmem: 6 of 1024 cells of 32 bits
r[0]   $zero  0x00000000                0x10010000  0x00000003
r[1]   $at    0x00000000                0x10010004  0x00000005
r[2]   $v0    0x0000000c                ...
```

**Views.** A path in `--watch` or `--dump` can end in a view that adds a column with the value printed another way: `:dec`, `:signed`, or a view that a program prints, given with `--view NAME=COMMAND`. `:hex` is the default and adds nothing. A view changes only text: a column `aluY:signed` sits next to `aluY`, and a dump keeps its hex column, while JSON and traces always carry the bits, and a `--dump` to a file is in the file's own format.

The tool knows no instruction set, so a disassembly is a program: `--view asm=mips-disasm --watch top.inst:asm` prints the comments of the table above, and `--dump top.imem:asm` adds the assembly of each word. `mips-disasm`, the reference MIPS32 disassembler, comes with the tool. An instructor can leave it out, so that students write the disassembler of their own processor, in any language. [Writing a view program](guides/view-programs.md) describes the protocol, with examples.

- mhdl starts the program before the run (a program it cannot start is exit code 4) and writes one line per value: the value in hex digits, its width in bits and, for a cell of a dump, the cell's address in hex digits, as in `20080005 32 00400000`. The program answers each line with one line of text, at once, so it must flush its output.
- GTKWave's Translate Filter Process sends the same first word, so a program that reads whole lines and decodes the first word works in both, on the traces mhdl writes. A GTKWave color prefix such as `?red?` is dropped.
- A value the program already answered is not sent again. An answer that takes more than 5 seconds, or a program that stops, is an error (exit code 4). What the program writes to its standard error is shown after the run.
- Without the address, `mips-disasm` prints a branch as its offset in instructions (`beq $t0, $zero, 5`); in a dump, as its target (`beq $t0, $zero, 0x00400024`). A value that is not 32 bits wide prints in hex.
- `mhdl run --json` starts no view program, and `mhdl test` takes no `--view`.

```
$ mhdl run cpu.hdl std/mips.hdl --top Cpu --load top.imem=arraysum.hex --view asm=mips-disasm --cycles 0 --dump top.imem:asm@0x00400000:4
top.imem: 4 of 1024 cells of 32 bits
0x00400000  0x20080005  addi $t0, $zero, 5
0x00400004  0x03804820  add  $t1, $gp, $zero
0x00400008  0x00001020  add  $v0, $zero, $zero
0x0040000c  0x11000005  beq  $t0, $zero, 0x00400024
```

**Changes.** `--changes` prints a line for every cell the circuit writes with a new value, at the edge of the cycle whose instruction wrote it. The cell is shown by its name (`$t2`), else by its address in a memory whose addresses are not cell numbers (`0x10010014`), else by its label (`w[3]`); a one-cell memory needs none, so the PC shows as `cycle 2  top.pcReg  0x00400008 -> 0x0040000c`, once a cycle. Loads, `--set` and `init` are not circuit writes and do not appear.

**Traces.** A trace is a VCD file with one scope per instance (`top`, `top.alu`, `top.fa[3]`). One cycle is one period of trace time, 10 ns unless the run sets it. The design's clock, under the name the top chip declares, rises at each clock edge and falls half a period later, so values change just after each rising edge, as in a real waveform; the last edge shows in full. Every clock pin, and the clock port of every chip inside, shares the clock's waveform, and a design without a clock has none in its trace. The time unit is 1 ns, or 1 ps when half a period is not a whole number of nanoseconds. A pin connected to a whole signal shares its waveform. Memory cells appear only when watched (`--watch top.rf`): `--trace-all` leaves them out, since the worked example's two memories alone hold 2048 cells. On `mhdl test`, a run test traces its run; a chip test has a time step for each vector and one for each `tick` after the first, and the clock rises only where a tick applied an edge.

```
mhdl run cpu.hdl std/mips.hdl --top Cpu --load top.imem=prog.hex --trace cpu.vcd --watch top.rf
mhdl test --spec tests/sum.json --trace sum.vcd --watch 'top.rf.r[$v0]'
gtkwave cpu.vcd
```

**JSON.** `mhdl run --json` prints one document and nothing else on standard output. `period` is the length of a cycle and `time` the time the run's cycles took, both as the tool reads times (`"10ns"`, `"30ns"`). `state` holds every memory the circuit can write (not a `ROM` or `InstrMem`, whose contents are the program) in the shape of a test spec's `expect.state`, without the cells that hold 0. `signals` is the last row. `rows` comes with `--table` or `--watch`, `changes` with `--changes`, and `dumps` with a `--dump` that has no `=FILE`. A runtime error sets `ok` to false, `stop` to `cycle-limit`, `timeout` or `fault`, and `error` to the message; the exit codes are the same as without `--json`, and compile errors come as in `mhdl check --json`.

```json
{
  "ok": true, "stop": "fixed-point", "cycles": 3, "period": "10ns", "time": "30ns",
  "errors": [], "warnings": [],
  "signals": { "pc_out": "0x00400008", "inst": "0x1000ffff", "regWrite": "0" },
  "state": {
    "top.pcReg": "0x00400008",
    "top.rf":   { "$v0": "0x0000000c", "$a0": "0x00000005", "$a1": "0x00000007", "$gp": "0x10010000" },
    "top.dmem": { "0x10010000": "0x0000000c" }
  },
  "changes": [ { "cycle": 0, "memory": "top.rf", "cell": "$v0", "from": "0x00000000", "to": "0x0000000c" } ]
}
```

**Loading, setting and exporting memory**

- `--load PATH=FILE` loads any memory: `--load top.imem=prog.hex`, `--load top.rf=regs.hex`.
- `--set NAME=VALUE` sets a top input or a memory cell. An input (`--set digit=0xA`) holds the value for the whole run; `--drive` changes an input during the run (see Inputs over time). A cell (`--set 'top.rf.r[$sp]=0x7fffeffc'`, `--set top.pcReg=0x00400100`) is set after loading and before the first cycle, and the circuit may change it later. A cell that ignores writes, such as register 0 of `RegFile`, takes only the value it holds: any other, from `--set`, `--load` or a spec's `init` or `load`, is an error (exit code 4), as it is E053 in the design's `init`.
- `--dump PATH=FILE` exports a memory at the end of the run, in the same formats: `--dump top.rf=final-regs.hex`.
- The format follows the extension. `.hex` is text with one cell per line, as wide as the memory's cells (32 bits for `InstrMem`, `DataMem` and `RegFile`), with `_` separators, `//` and `#` comments. Values are always hex, with or without `0x` (MARS writes none), so `10` is sixteen.
- A line `@ADDR` sets the address of the next cell: a byte address for `InstrMem` and `DataMem` (`@0x10010000`), a register number for `RegFile` (`@28`). `ADDR` is a number as the tool reads it everywhere else: decimal, or hex with `0x`. So `@00400000` is the decimal 400000, which is outside `InstrMem`, an error rather than a silent load.
- `.bin` is raw bytes, each cell in whole bytes (4 for a 32-bit cell, 1 for a 7-bit one), read as `--endian little` (default) or `--endian big`, on `mhdl run` and `mhdl test`. It has no addresses, so it loads at `BASE`, and its length must be a whole number of cells.
- A file without `@` lines fills the memory from its `BASE`. A cell outside the memory, an address between two cells, a value wider than the memory's cells, a cell given twice and two values on one line are errors (exit code 4) that name the line, not silently dropped or cut, and a file with an error changes nothing.
- An export writes values with as many hex digits as a cell needs, an `@` line when it does not start at `BASE`, and each cell's name as a comment (`0x0000000f    # $t0`), so it loads back unchanged.
- A name in `--load`, `--set` or `--dump` that matches nothing is a usage error (exit code 4). The message lists the memories of the design with their chips: `top.imem (InstrMem), top.rf (RegFile), ...`.
- A MIPS assembler that can dump its output as hex text feeds `--load top.imem=...` directly.

## Test specs and command line

The `mhdl` tool has five commands, and `mhdl test` reads a JSON spec and reports pass/fail through both JSON output and the exit code, so an exam platform can grade a submission without parsing text.

| Command | Purpose |
| --- | --- |
| `mhdl check files... [--top NAME]` | Parse, elaborate, check, and build the chips without simulating them. Without `--top`, every chip whose generics all have defaults is checked with those defaults. Prints errors and warnings |
| `mhdl run files... --top Cpu [flags]` | Simulate; print traces and dumps |
| `mhdl test [files...] --spec spec.json [--json] [--trace FILE]` | Run a test spec, with the spec's own `files`, and report results |
| `mhdl chips [files...] [name]` | List the chips a design can use: the built-ins by library, with their generics and documentation, and the std chips of the std folder. Given files, list their chips; given a name, describe that chip: its generics and their limits, its pins (marking those sampled at the edge, with the pin documentation of an MHDL chip), and for a built-in what it is (`Clocked`, `Memory`, `Loadable`). `--lib` limits the libraries, and `--json` gives the same data to tools such as the VS Code extension |
| `mhdl graph files... [--top NAME] [-o FILE]` | Draw one chip as a diagram for Graphviz (see *Diagrams* below) |

```
$ mhdl chips RegFile
RegFile<N = 32, NREGS = 32>                        library mips
  two combinational read ports, one write port at the edge; register 0 is hardwired to 0
  where 1 <= N <= 64, 2 <= NREGS <= 1024
  in   clock clk
  in   ra1[clog2(NREGS)], ra2[clog2(NREGS)]
  in   wa[clog2(NREGS)], wd[N], we                 sampled at the clock edge
  out  rd1[N], rd2[N]
  is   Clocked; Memory r[32] of 32 bits with the defaults; Loadable
  use  RegFile<32, 32> rf(clk <- clk, ra1 <- rs, ra2 <- rt, wa <- wa, wd <- wb, we <- regWrite, rd1 -> rd1, rd2 -> rd2);
```

The `is` line describes the instance with the default parameters, where a required parameter takes its smallest value. The `use` line is an instance to copy: for a built-in, a line from the course's designs; for a chip written in MHDL, its ports connected to signals of their names (a parameter with no default is written as its name), with the file a std chip needs. In a terminal, names, parameters, pin directions and the example are in colors (see *Colors*). An unknown name is exit code 4, with "did you mean" or the library that `--lib` leaves out.

**Diagrams.** `mhdl graph` draws one chip as a diagram, in the DOT language of [Graphviz](https://graphviz.org), which turns it into a picture:

```
mhdl graph cpu.hdl std/mips.hdl --top Cpu -o cpu.dot
dot -Tsvg cpu.dot -o cpu.svg
```

Without `-o` the diagram goes to the standard output. `-o` is the safer way on Windows, where the `>` of PowerShell 5.1 writes UTF-16, which Graphviz cannot read. Without `--top`, the files must define one chip, as for `mhdl run`. The diagram is one level of the design, drawn left to right:

- **Ports** are at the edges: `in` ports at the left in green, `out` ports at the right in blue, the clock in yellow. A port or wire shows its width as its declaration does, `a[8]`. An element of a wire array shows only its name, `q[3]`, since `q[3][8]` would read as a bit of it.
- **Instances** are boxes with their label and chip, `alu` and `ALU<32>` (a chip's parameters are written in order, leaving out the defaults at the end but the first), with the inputs on the left side and the outputs on the right. A user chip is not opened: `mhdl graph` with that chip as `--top` draws its inside.
- **Colors** say what family of hardware a box is: multiplexers amber (`Mux`, `Mux4`, a `select`, a run-time index), arithmetic and comparison salmon (`Add`, `Eq`, `Lt`, `ALU`), logic teal (the gates, `AndReduce`, `OrReduce`, `Decoder`), storage purple (`Reg`, `DFF`, `RegFile`, the memories, a register array) and wiring gray (`SignExt`, `ZeroExt`, `ShiftL`). A user chip is white, even when it has a built-in's name. A legend under the title shows the families the diagram uses.
- **Constructs** are boxes with a dashed border, of the chips they become, which `--allow` counts too. An operator is its `core` chip, named after its expression: `pc + 'd4` is an `Add<32>`. A `select` is a multiplexer whose inputs are its labels, with the value of a constant arm (`6'h23: 9'b0_1_1_1_1_0_0_00`). A run-time index is a multiplexer as well. A register is the `Reg` named after it, and a hold arm becomes its enable. A register array is its memory (`RAM, 32 × 32 bits`, or `ROM` when nothing writes it), with a read port for each index it is read at. The constants the tool supplies show too, such as a register's `we <- 1'b1` and an adder's `cin <- 1'b0`.
- **Signals.** A wire is its name in a dotted lavender ellipse. A concatenation is a dashed peach box, and each signal it takes parts from reaches it once. A constant tied to a pin is written in the pin, as the source writes it (`b <- 'd4`); a constant that drives a wire is a node of its own.
- **Edges** go from what drives bits to what reads them. An edge of more than one bit is thicker, and one that carries part of a signal says which bits: `[11..2]` for the bits it reads, `→ [3]` for the bits it drives.
- **The clock** is a mark, `▷ clk`, on each box it drives, with no edge.

A design with errors draws nothing and exits with code 2, as `mhdl check` does. A combinational loop (E040) is not an error here, since the diagram helps find it. A built-in chip has no circuit to draw: exit code 4, as for a `--top` that names no chip.

`mhdl help` prints every command and flag, and `mhdl version` (or `mhdl --version`) prints the version of the build. The Makefile stamps it with `git describe`: `mhdl v0.2.0-3-g1a2b3c4` (the third commit after the tag `v0.2.0`), or the commit alone while the repository has no tag. A plain `go build` gives the commit (`mhdl 1a2b3c4`). Either way, `-dirty` marks a build with uncommitted changes.

All files named on the command line form one design, and chip names are global. `--top` may carry generic arguments: `--top "RippleAdder<8>"`. A built-in top chip needs no files: `mhdl run --top "ALU<32>" --set op=2 ... --cycles 0`.

**Common flags:** `--color auto|always|never` (see *Colors*), `--top NAME`, `--allow LIST`, `--lib LIST` (default `core,mips`), `-I DIR` (for `mhdl test`), `--cycles N` (default 10,000), `--timeout DURATION` (wall-clock limit, default 10s), `--strict` (memory violations become errors), `--enums names|numbers` (how `run` and `test` show the values of an enum; names in text and numbers in JSON by default), `--endian little|big` (`.bin` files), `--watch PATHS`, `--trace FILE` and `--trace-all` (for `mhdl run` and `mhdl test`), `--view NAME=COMMAND`, `--period TIME` and `--drive NAME=TIME:VALUE,...` (for `mhdl run`), `-o FILE` (for `mhdl graph`), `--no-std`, `--json`, `-Wnone` and `-Wno-CODE` (hide warnings).

**Chip test.** Each vector sets inputs, lets the logic settle, and compares outputs. An optional `tick` applies that many clock edges after the comparison, which is how sequential chips are tested. An input that a vector leaves out keeps its value from the previous vector; before the first vector, every input is 0. A vector cannot set the clock: `tick` advances it.

```json
{
  "kind": "chip",
  "top": "RippleAdder<8>",
  "vectors": [
    { "name": "1 + 2",     "set": { "a": "0x01", "b": "0x02", "cin": 0 }, "expect": { "sum": "0x03", "cout": 0 } },
    { "name": "carry out", "set": { "a": "0xFF", "b": "0x01", "cin": 0 }, "expect": { "sum": "0x00", "cout": 1 } }
  ]
}
```

A vector's `set` and `expect` also take cells of memories, so the test of a single-cycle CPU can set and check registers between instructions. One cell goes by its path, and several cells of one memory in an object, as in `init`:

```json
"vectors": [
  { "set":    { "top.rf": { "$a0": 5, "$a1": 7 } },
    "expect": { "top.pc": "0x00400000" }, "tick": 1 },
  { "expect": { "top.pc": "0x00400004", "top.rf.r[$v0]": 12 } }
]
```

- **When.** A cell is set with the vector's inputs, before the logic settles, and the circuit may change it at the next edge. A cell is compared as a signal is, before the vector's `tick`, so what an instruction writes shows in the next vector.
- **Names.** A register `value` is both a signal and a one-cell memory: `"set": { "top.value": 5 }` sets the cell, and `expect` reads the signal, which holds the same value.
- An output connected to `_` has no value, so expecting one is an error.

**Run test.** Runs the design until it stops, as `mhdl run` does, and checks the final state. A CPU test usually loads a program. This one calls a function with its arguments in registers:

```json
{
  "kind": "run",
  "top": "Cpu",
  "load": { "top.imem": "sum.hex", "top.dmem": "data.hex" },
  "init": { "top.rf": { "$a0": 5, "$a1": 7 } },
  "maxCycles": 1000,
  "expect": {
    "state": {
      "top.rf":   { "$v0": 12 },
      "top.dmem": { "0x10010000": "0x0000000c" }
    },
    "signals": { "top.pc": "0x0040000c" }
  }
}
```

- `load` loads memories by path, like `--load`. `init` sets cells after loading and before the first cycle, like `--set`. Both apply after the design's own `init` statements, and replace the cells they give. `drive` gives inputs their waveforms (see Inputs over time). `expect.state` checks the final cells of any memory by path, and `expect.signals` takes what a vector's `expect` takes.
- Inside a memory, a key is a cell name that the design gives (`$v0`) or a number read as an address (`0x10010000`; for a register file, the register number).

**Keys for both kinds.**

- `files` lists `.hdl` files that are added to the files on the command line, so a spec can carry its own design: `"files": ["cpu.hdl", "std/mips.hdl"]`. Every path in a spec (`files`, `load`) is looked up first next to the spec, then in each `-I DIR` given to `mhdl test`, in order, as `#include "x.h"` is in gcc. `..` is allowed, but the file must be inside the spec's directory, the current directory or an `-I` directory, and absolute paths are rejected. A std name in `files` that is found nowhere else is a file of the std folder, which is part of the tool, so these limits do not apply to it.
- `top`, `lib` and `allow` work like the flags of the same name (`"lib": ["core"]`, `"allow": ["Nand", "DFF"]`). A flag given on the command line overrides them.
- `load` and `init` apply before the first cycle of a run test and before the first vector of a chip test.
- `period` is the length of a cycle, `"500ps"` or `"10ns"` (the default). In a chip test it sets only the time of a trace.

**A value given twice.** A top input or a cell takes one value in each list: in all the `--set` flags of a command, in the `set` of one vector, in `init`. Two values are an error (exit code 4), also under two names, such as `4` and `$a0`, or `en` and `top.en`; and so is a key written twice in any object of a spec. A list still replaces what an earlier one gave: `--set` replaces a cell that `--load` filled.

Values are numbers, or strings in decimal, hex (`0x`) or binary (`0b`) with optional `_` separators; for a signal or register declared with an enum, also the name of a value (`"Red"`); for one declared with a struct, an object of its fields (see *Structs*). They are compared as unsigned values of the signal's or cell's width. The final state is checked when the run stops at a fixed point or at `until`. Reaching the cycle ceiling is a failure unless the spec sets `"allowCycleLimit": true`.

**Inputs over time.** A Verilog test bench drives a reset with a process (`rst = 1; #20 rst = 0;`). Mini-HDL writes the same thing as data: a *waveform*, the times at which a top input changes and its value from each time on. A run test gives it in `drive`, and `mhdl run` in `--drive`, once for each input:

```json
{
  "kind": "run",
  "top": "Counter<8>",
  "files": ["counter.hdl"],
  "period": "10ns",
  "drive": { "en": { "0ns": 1, "50ns": 0, "80ns": 1, "100ns": 0 } },
  "expect": { "signals": { "top.count": 7 } }
}
```

```
mhdl run counter.hdl --top Counter --drive 'en=0:1, 50ns:0' --table
```

- **Times.** A time with a unit (`20ns`, `500ps`, `1us`) counts from the start of the run. A plain number is a cycle, as the cycle column of `--table` numbers them (`"2": 0`).
- **A change happens at the start of a cycle**, just after an edge, where traces show every change. The simulator changes inputs only between cycles, and a change in the middle of a cycle would reach the registers at the same edge as one at its start, so a time that is not a multiple of the period is an error that names the cycle starts around it: `'25ns' is inside cycle 2, which runs from 20 ns to 30 ns: a change happens at the start of a cycle, so write 20ns or 30ns`.
- **Values** are written as everywhere in a spec and must fit the input. Before its first time an input is 0.
- **Order.** The times are written in the order they happen, and two times on one cycle (`"10ns"` and `"1"`) are an error. A change at or after the cycle ceiling would never happen, so it is an error too.
- **Only top inputs**, and not the clock, which the tool drives. `--set` on an input is a waveform with one value, so giving both for one input is an error.
- **The fixed-point stop waits for the last change of every waveform.** A run whose state stops changing during a reset, or while it waits for an enable, is not finished.
- **Chip tests keep their vectors**: in each vector `set` changes inputs and `tick` advances the clock, so a chip test has no `drive`.
- A reset is an ordinary input that a waveform drives: `"rst": { "0": 1, "1": 0 }` holds it during cycle 0. There is no reset port and no repeating waveform: the clock is the only signal that repeats, and the tool makes it from the period.

**Result with `--json`**

```json
{
  "ok": false,
  "passed": 1,
  "failed": 1,
  "errors": [],
  "results": [
    { "name": "carry out", "ok": false,
      "expected": { "sum": "0x00", "cout": "1" },
      "actual":   { "sum": "0x00", "cout": "0" } }
  ]
}
```

Compile errors appear in `errors` as `{ "code", "file", "line", "col", "endLine", "endCol", "message", "help" }` (`endLine` and `endCol` are just after the text the error marks), with `ok` false and an empty `results`.

**Exit codes**

| Code | Meaning |
| --- | --- |
| 0 | Success: the run finished, or every test passed |
| 1 | One or more tests failed |
| 2 | Compile error: syntax, elaboration or check failed |
| 3 | Runtime error: cycle ceiling reached, `--strict` memory violation, or timeout |
| 4 | Usage or I/O error: bad flag, missing file, bad memory file, unknown memory path |

**Use from other programs.** An exam platform runs the `mhdl` program: `--json` gives it the results, and the exit code says how the run ended. The Go packages of the tool are its own, and no other program imports them.

**Running untrusted submissions.** The tool reads only the files named by flags and the spec. The files a spec names must be inside the spec's directory, the current directory or an `-I` directory, after symbolic links are resolved. A spec names memory files whose contents results can show, so the exam platform runs `mhdl` in the exam folder and passes only the `-I` folders it trusts. It never opens the network, and it starts a process only for a `--view`, which `mhdl test` does not take. The files of the std folder are part of the tool. The cycle ceiling, wall-clock timeout and elaboration limits (E051, including the total memory size) bound every run.

## Errors and diagnostics

Every problem is reported with a stable code, a source position and, where a standard fix exists, a `help:` line, because students read these messages more than they read the manual.

```
cpu.hdl:14:32: error[E020]: width mismatch on pin 'b' of ALU<32>: expected 32 bits, got 16 (signal 'imm')
   14 |     ALU<32> alu(a <- rd1, b <- imm, shamt <- shamt, op <- aluCtl, y -> aluY, zero -> zero);
      |                                ^^^
  help: widen 'imm' with SignExt<16, 32> or ZeroExt<16, 32>
```

**Colors.** In a terminal, diagnostics are in colors, as gcc and Rust print them: the place in bold, `error` in red and `warning` in yellow, the message in bold, the line numbers in blue, the carets in the color of the severity and `help:` in green; `mhdl chips` colors names, parameters and pin directions. Colors are off when the output is a file or a pipe, when the environment variable `NO_COLOR` is set (to anything), and when `TERM` is `dumb`. `--color always` and `--color never` override all three; `--color auto` is the default. Windows 10 and later show them in the console. The text is the same with or without colors.

| Code | Problem | Example message | Example help |
| --- | --- | --- | --- |
| E001 | Syntax error, including `&`, `\|` or `^` mixed without parentheses, a shift on signals, an expression before `->` without parentheses, a clock line with more than one name or a width, a `reg` line after a port, anything but a register write in a clock block, a string outside `names` and `init`, an array as a port, an array of arrays and an array driven in its declaration | `expected ';' after the port list`; `'&' and '==' need parentheses here` | set where a usual mistake is recognized: `keywords are lower case: write 'chip'`; `add parentheses: (a & b) == c, or a & (b == c)` |
| E010 | Unknown chip | `no chip named 'Alu'; did you mean 'ALU'?` | `RegFile is in the mips library, which --lib leaves out`; `MipsControl is in std/mips.hdl: name that file too, ...` |
| E011 | Unknown pin | `chip Mux<8> has no pin 'c'` | `its pins are a, b, sel and y; 'b' is not connected` |
| E012 | Arrow does not match pin direction | `pin 'a' of Nand is an input; use '<-'` | `an input pin is fed from a signal: a <- signal` |
| E013 | Input pin not connected | `pin 'sel' of Mux<32> is not connected`; `pin 'clk' of Reg<8> is not connected` | `connect it, as in 'sel <- signal', or tie it to a constant, as in 'sel <- false'`; `declare 'in clock clk;' in chip Cpu and connect clk <- clk` |
| E014 | Pin connected twice | `pin 'a' of Nand is connected twice` | `keep one connection for each pin` |
| E020 | Width mismatch, including the width of a run-time index, and an array used as a whole | `expected 32 bits, got 16`; `the index 'ra' has 4 bits, but 'q' has 8 elements: it needs 3` | `widen 'imm' with SignExt<16, 32> or ZeroExt<16, 32>`; `use 3 bits of it, as in 'ra[2..0]'` |
| E021 | Slice or index out of range | `'inst[31..26]' used but 'inst' has 16 bits`; `'q' has 8 elements, so q[8] is outside it` | `the bits of 'inst' are 15..0`; `its elements are q[0] to q[7]` |
| E022 | Literal does not fit | `'8'd300' does not fit in 8 bits` | `8 bits hold 0 to 255; 300 needs 9 bits, as in 9'd300` |
| E023 | Bare integer or parameter used as a signal | `'1' is a bare integer, not a signal`; `'LIMIT' is a parameter, not a signal` | `write 'd1, which takes the width of 'count', or 8'd1`; `use '$LIMIT' to make a signal from its value` |
| E024 | `select` does not cover every value of its selector | `select on 'op' does not cover 2 and 3` | `add a '_:' arm, or the missing values` |
| E025 | No such field, or the bits of a struct used by number | `'Control' has no field 'regDest'`; `'ctl' is a Control, so its bits have names, not numbers` | `did you mean 'regDst'?`; `use a field, such as ctl.regDst` |
| E026 | A struct value gives a field twice, or misses one with no `_` | `'regDst' is given twice in 'Control { … }'`; `'Control { … }' does not give aluSrc and aluOp` | `give every field a value, or add '_: '0' for the ones left out` |
| E027 | A value of another struct | `'idex' is an IdEx, but pin 'exmem' of Memory takes an ExMem` | `two structs are two types, even with the same fields: build the value it takes, as in 'ExMem { aluY: ..., _: '0 }'` |
| E030 | Bit has two drivers | `bit 3 of 'z' has two drivers: 'u1.y' and 'u2.y'` | `drive each bit from one place, or choose between the values with a Mux` |
| E031 | Bit has no driver | `bits 15..0 of 'r' are never driven` | `drive them too, as in 'r[15..0] <- ...;'` |
| E032 | Unknown name, or a target that cannot be driven: an `in` port, a run-time index | `unknown name 'bb'`; `'in' port 'a' cannot be driven inside the chip`; `'q[sel]' picks at run time, so it cannot be driven` | `did you mean 'b'?` |
| E033 | Duplicate signal or instance name | `'rt' is already declared at line 7` | `each signal of a chip needs a name of its own: rename one of them` |
| E034 | Duplicate name of a chip, an enum or a struct | `chip 'Half' is already defined at line 3`; `chip 'Light' is already defined at line 3, as an enum`; `chip 'MipsControl' is also defined in std/mips.hdl` | `leave std/mips.hdl out to use your own MipsControl, or rename yours` |
| E035 | `select` label given twice | `label 0x20 is given twice, also as 32` | `keep one arm for each label` |
| E036 | The clock's wiring | `'tick' is not a clock, so it cannot drive pin 'clk' of Reg<8>`; `the clock 'clk' drives pin 'a' of And, a data input`; `the clock 'clk' cannot be used as data`; `chip Cpu has two clocks, 'clk' and 'slow'`; `on rising tick: 'tick' is not the clock of chip SlowCounter` | `connect the clock of chip SlowRegister: 'clk <- clk'`; `the clock feeds only clock pins, as in 'clk <- clk'; to slow a circuit down, use an enable` |
| E037 | A register written out of place | `'pc' is a register: write it in an 'on rising clk' block`; `'count' is written twice, here and at line 12`; `'next' is a wire, and a clock block writes only registers`; `'r' is written twice, but a register array has one write port` | `a register changes only at the clock edge: 'on rising clk { pc <- ...; }'`; `write each register in one statement, and choose between its values with select` |
| E040 | Combinational loop (through inputs not sampled at the edge) | `combinational loop: alu -> mux1 -> alu` | `every loop must pass through a register (Reg or DFF), or through an input that is sampled at the edge` |
| E050 | Generic argument missing or invalid, including the `BASE` and `STRIDE` of a `reg` line | `chip Eq needs a value for 'N'`; `'reg' has no parameter 'STRDE'` | `the chip is Eq<N>; give 'N' a value, such as Eq<N = 8>` |
| E051 | Elaboration limit exceeded, or a struct that holds itself | `more than 100,000 instances`, `memories need more than 4,194,304 cells` | `the memories of a design may hold 4,194,304 cells in all; give this one a smaller DEPTH` |
| E052 | Invalid compile-time value, including the size of an array | `division by zero in 'N / M'`, `the width of 'w' is 0, but a signal has 1 to 64 bits`; `'q' has 100000 elements, but a wire array has at most 65,536` | for a repetition count of 0: `... choose the value with an 'if'` |
| E053 | Invalid `init` | `a reg starts at 0, so 'pc' takes no init`; `table has no cell 16: its cells are 0 to 15`; `'$gq' is not a cell name of rf`; `Not is not a memory, so 'n' takes no init`; `register 0 of rf is hardwired to 0, so it takes no init` | `did you mean '$gp'?` |
| E054 | Invalid `names` | `'8' cannot name a cell: it reads as an address`; `'$t0' names cells 8 and 9`; `Reg has one cell, so 'pc' takes no names`; `the cells of regs.rf are named twice, in Regs and in Cpu` | `a name is an optional '$', then letters, digits and '_'` |
| E055 | An enum declares a name or a value twice, or a struct a field | `'Sub' is declared twice in AluOp`; `4'b0010 is both Add and Addu` | `each value has one name, and each name one value: rename one of them` |
| E060 | Chip or construct not allowed by `--allow` | `'And' is not allowed in this exercise`; `'&' is an And, which is not allowed in this exercise` | `the built-in chips allowed here are: Nand` |
| W001 | Wire, implicit signal, register or clock never read | `wire 'tmp' is never used`; `register 'spare' is never read`; `the clock 'clk' is never used` | `remove it if the chip does not need it` |
| W002 | Watch path matches nothing, or only the clock outside a trace | `--watch 'top.add.carry' not found`; `--watch 'clk' is the clock, which has no value during a cycle` | `the pins of top.add are a, b, cin, sum and cout` |
| W003 | User chip replaces a built-in chip | `chip 'Not' in gates.hdl replaces the built-in Not` | `rename it to keep the built-in, or hide this warning with -Wno-W003` |
| W004 | A `_` that stands for nothing: in a `select`, or in a struct value | `every value of 'sel' has an arm, so '_' is never taken`; `every field of 'Control { … }' is given, so '_' gives nothing` | `remove it` |
| W005 | `'1` as an operand of `+`, `-` or a comparison | `'1 is all ones here (0xff), not the number 1` | `write 'd1 for the number 1` |
| W006 | A register that no clock block writes | `register 'state' is never written, so it stays at 0` | `write it in a clock block: 'on rising clk { state <- ...; }'` |

Each code has an example in `examples/checks/`, one file per code or case, whose comment names the command that shows it. Next to it, a `.golden` file holds the exact text the tool prints, caret and help line included, and a test compares the two, so the messages stay stable (`make golden` rewrites them after a deliberate change). A misspelled pin (E011) hides the E013 of the input pin it most likely stands for.

Warnings never change the exit code. `-Wnone` hides every warning. `-Wno-CODE` hides one code and can be repeated, for example `-Wno-W003` in a lab where students replace the built-in gates on purpose. Hidden warnings are left out of `--json` output too. The first 20 errors are shown, and checking stops early after a syntax error, since later messages would only be noise.

## Worked example: single-cycle MIPS32 datapath

This chip runs the R-type `add`, `addu`, `sub`, `subu`, `and`, `or`, `xor`, `nor`, `slt`, `sltu`, `sll`, `srl` and `sra`, plus `addi`, `lw`, `sw` and `beq`. It uses only the built-in chips and the reference `MipsControl`, in about 50 lines.

```
chip Cpu {
    in clock clk;
    out      pc_out[32];
    impl {
        // ---- fetch ----
        wire pc[32], pc4[32], pcNext[32], inst[32];
        Reg<32, 0x00400000>        pcReg(clk <- clk, d <- pcNext, we <- true, q -> pc);
        InstrMem<1024, 0x00400000> imem(addr <- pc, instr -> inst);
        Add<32>                    pcInc(a <- pc, b <- 32'd4, cin <- false, sum -> pc4, cout -> _);
        pc_out <- pc;

        // ---- decode ----
        wire op <- inst[31..26], rs <- inst[25..21], rt <- inst[20..16],
             rd <- inst[15..11], shamt <- inst[10..6], funct <- inst[5..0];
        MipsControl ctl(op <- op, funct <- funct,
                        regDst -> regDst, aluSrc -> aluSrc, memToReg -> memToReg,
                        regWrite -> regWrite, memRead -> memRead, memWrite -> memWrite,
                        branch -> branch, aluCtl -> aluCtl);
        Mux<5>          dstMux(a <- rt, b <- rd, sel <- regDst, y -> wa);
        RegFile<32, 32> rf(clk <- clk, ra1 <- rs, ra2 <- rt, wa <- wa, wd <- wb, we <- regWrite,
                           rd1 -> rd1, rd2 -> rd2);
        names rf {
            "$zero", "$at", "$v0", "$v1", "$a0", "$a1", "$a2", "$a3",
            "$t0",   "$t1", "$t2", "$t3", "$t4", "$t5", "$t6", "$t7",
            "$s0",   "$s1", "$s2", "$s3", "$s4", "$s5", "$s6", "$s7",
            "$t8",   "$t9", "$k0", "$k1", "$gp", "$sp", "$fp", "$ra"
        }
        init rf { "$gp": 0x10010000 }   // the base of DataMem
        SignExt<16, 32> sx(x <- inst[15..0], y -> imm32);

        // ---- execute ----
        Mux<32> srcB(a <- rd2, b <- imm32, sel <- aluSrc, y -> aluB);
        ALU<32> alu(a <- rd1, b <- aluB, shamt <- shamt, op <- aluCtl, y -> aluY, zero -> zero);

        // ---- memory and write-back ----
        DataMem<1024, 0x10010000> dmem(clk <- clk, addr <- aluY, re <- memRead, wd <- rd2, we <- memWrite,
                                       rd -> memData);
        Mux<32>                   wbMux(a <- aluY, b <- memData, sel <- memToReg, y -> wb);

        // ---- next PC ----
        And           takeBr(a <- branch, b <- zero, y -> take);
        ShiftL<32, 2> brShift(x <- imm32, y -> brOff);
        Add<32>       brAdd(a <- pc4, b <- brOff, cin <- false, sum -> brTarget, cout -> _);
        Mux<32>       pcMux(a <- pc4, b <- brTarget, sel <- take, y -> pcNext);

        probe pc, inst, aluY, regWrite;
    }
}
```

The clock, `clk`, goes to the three chips with state, `pcReg`, `rf` and `dmem`; the instruction memory is read-only and needs none. `MipsControl` takes `op[6]` and `funct[6]` and returns `regDst`, `aluSrc`, `memToReg`, `regWrite`, `memRead`, `memWrite`, `branch` and the 4-bit `aluCtl`, the control signals of the textbook datapath. `memRead` is 1 only for `lw`. In class, students write it themselves from `Decoder`, gates and `Mux` chips, and the instructor's `--allow` list keeps the rest of the datapath fixed.

**Register names.** `names rf` gives the registers their MIPS names, so a test, a dump and `--changes` say `$gp`, not `r[28]`. The names are in the design, not in `RegFile`, so the register file of another processor takes names of its own.

**Reaching data memory.** The datapath has no `lui`, so a program cannot build a `DataMem` address such as `0x10010000` by itself. `init rf` presets `$gp` with the base of `DataMem` at power-on, and the program addresses data relative to it (`lw $t0, 0($gp)`). Tests need no preset of their own. A test can still change it, with `--set 'top.rf.r[$gp]=...'` or a spec's `init`, which apply after the design's.

```
mhdl run cpu.hdl std/mips.hdl --top Cpu --load top.imem=prog.hex --table --dump top.rf
mhdl test cpu.hdl std/mips.hdl --top Cpu --spec tests/sum.json --json
```

**Left out on purpose, as exercises:** `j`, `jal` and `jr` (a concatenation for the jump address plus a three-way PC `Mux4`), `lui` (the immediate concatenated with 16 zero bits, and one more write-back `Mux`), and `andi` / `ori` (a `ZeroExt` and one more control signal). Once students add `lui` and `ori`, the code an assembler such as MARS generates for data labels and `la` runs as is, and the `$gp` preset is no longer needed: remove `init rf`.

**The behavioral version.** `examples/mips/cpu/behavioral.hdl` is the same CPU written with the behavioral constructs: `reg pc[32]` with a reset, the register file and both memories as register arrays (`reg<BASE = 0x00400000, STRIDE = 4> imem[1024][32];`, read at `imem[pc[11..2]]`), the control unit as `select` tables, and the operators. Only the shifts stay in a chip, the `ALU`. Its memories have the same paths as the structural CPU's (`top.imem`, `top.rf`, `top.dmem`), so its specs are the structural ones with another top chip and a reset in cycle 0, and they expect the same results. The worked example stays structural: it is what students build.

## Decisions, open questions and build plan

This draft makes fifty choices on your behalf, and each is easy to reverse before any code exists.

**Decisions to confirm**

- `in` and `out` are reserved words, so built-in pins are named `x`, `y`, `a`, `b`.
- Slices are written high..low (`x[31..26]`), the opposite of Nand2Tetris.
- A chip may read its own `out` ports.
- Signals are at most 64 bits wide.
- `InstrMem` and `DataMem` are word memories at byte addresses: low two bits ignored, no byte or halfword access.
- A `.bin` program file is little-endian unless `--endian big` is given.
- A run stops by default when the state reaches a fixed point.
- All files on the command line form one design; there is no `import` statement.
- `RegFile` and `ALU` exist only in the `mips` library, and `core` has only single-port `ROM` and `RAM`, so a lab with `--lib core` has no register file.
- `Reg` and `DFF` are one-cell memories, so the tool can set and check them like any other memory (`--set top.pcReg=...`).
- In a cell's path, a number in brackets is the cell's address (`top.dmem.w[0x10010004]`), as in `@` ranges, `.hex` `@` lines and test-spec keys. For a register file it is the register number. Inside a design, an index is the number of the element: `imem[1]` reads the second register of the array, whatever `BASE` and `STRIDE` are.
- Each chip has at most one memory. A chip with two arrays, such as a cache with tags and data, would need a later extension.
- A user chip with a built-in's name replaces the built-in in the whole design, with warning W003, rather than being error E034.
- Constants that depend on parameters are written as compile-time values, `$LIMIT` (also `${LIMIT}`) or `${LIMIT:N}`, rather than with a `Const<N, V>` chip. An expression goes through a `const` first: `const LAST = N - 1;`, then `$LAST`.
- The worked example has no `lui`, which is left as an exercise, so the CPU presets `$gp` with the base of `DataMem`, with `init`.
- In a chip test, an input left out of a vector keeps its previous value.
- A test spec's `top`, `lib` and `allow` are defaults that command-line flags override, and its `files` are added to the command line's.
- There is no `Split` or `Merge`: a wire list of slices names the fields of a bus, and concatenation joins values. Concatenation and repetition are values only and cannot be driven.
- A wire is driven in its declaration with an arrow, `wire s <- v;`, never with `=`, which always binds compile-time values.
- Paths in a spec may use `..` and `-I` directories, but must stay inside the spec's directory, the current directory or an `-I` directory.
- `RAM` and `DataMem` have a read enable `re`, as in the textbook datapath (MemRead): `rd` is 0 while it is 0, and `--strict` checks only the accesses the circuit asks for. `MipsControl` drives it with `memRead`.
- In a `.hex` file, values are always hex (`0x` optional, as MARS writes them), but `@` addresses are numbers as everywhere else in the tool: decimal (`@28`) or hex with `0x`.
- Memories are named only by their path (`--load top.imem=prog.hex`, `"state": { "top.rf": ... }`). There are no shortcuts by kind of memory (`--rom`, `--dump-regs`, `"regs"`): they saved typing, but a spec still had to fix the labels for `init` and the signals it checks.
- The final `state` of `mhdl run --json` is every memory the circuit can write, without the cells that hold 0, in the shape of `expect.state`, so the exam platform can compare it with a spec.
- A trace has a cycle every period and draws the design's clock under its own name; a design without a clock has none. A trace holds memory cells only when they are watched, even with `--trace-all`.
- `mhdl test` can write a trace too, so a student sees the waveform of exactly the run that failed.
- The std chips are files of a std folder that the tool finds as gcc finds its include folders (next to the executable, `../share/mhdl/std`, or `$MHDL_STD`), not files built into the binary. A design names them (`std/mips.hdl`), a local file of that name wins, and `--no-std` leaves the folder out.
- A std chip is never available without naming its file, so a lab where students write `MipsControl` cannot pass with the reference by accident.
- Documentation is written as in Go: the `//` block directly above `chip`, and a `//` comment after a port line. `mhdl chips` shows it.
- `mhdl chips` describes a built-in's memory with the numbers of its instance with the defaults (`r[32] of 32 bits with the defaults`), not with the parameters, so a `Spec` needs no extra text.
- The tool knows no instruction set. A view other than `:dec` and `:signed` is a program given with `--view`, which speaks the line protocol of GTKWave's filter processes, and the MIPS disassembler is a separate reference program that an instructor can leave out.
- A view adds a column: a dump keeps its hex values next to the view's text.
- A misspelled pin (E011) hides the E013 of the input it most likely stands for, since both report one mistake.
- Operators on signals and `select` are shorthand for built-in chips, which the elaborator puts in their place, so the simulator does not change and `--allow` counts each construct as its chips. They use the `core` chips whatever `--lib` says. (The design is *docs/proposals/behavioral-constructs.md*, which also plans `init`, `names` and arrays.)
- `select` is the only multiplexer construct: there is no `?:`. A `select` on more than one bit becomes a table multiplexer made for it, one node however many arms it has.
- Signals have no shifts and no bare integers: a shift by a constant is a concatenation, and a number next to an operand is an unsized literal (`'d1`).
- Parentheses are required where `&`, `|` or `^` meet each other, a comparison or arithmetic, and around an expression before `->`.
- The clock is explicit: a chip with state declares `in clock clk;` and connects it to every chip with state, `clk <- clk`. A design has one clock, which feeds only clock pins, and the tool drives the top chip's clock.
- A cycle lasts one period, 10 ns unless `--period` or a spec's `period` sets it; the period sets the time of traces, waveforms and reports, never a result.
- Inputs change over time through waveforms (`drive` in run tests, `--drive` on `mhdl run`), only at the start of a cycle, with their times in order; a run does not stop at a fixed point before the last change. There is no reset port and no repeating waveform.
- The clock has no value during a cycle: tables and JSON rows leave it out, and naming it in `--set`, `--drive`, `--until`, a vector or `expect` is an error.
- Registers are declared after the ports (`reg value[N];`) and written in clock blocks (`on rising clk { … }`), one statement per register; a hold names the register itself and becomes its enable; a register starts at 0 and gets other start values from a reset.
- A register is a `Reg` named after it, so `top.value` is both its signal and its one-cell memory.
- An enum is constants, declared outside the chips, with its width and every value written. A typed signal is still a bus: the type only names its values, so nothing checks that a value has a name.
- Text shows the names of an enum and JSON its numbers, so programs that read JSON do not change; `--enums` chooses the other one.
- An enum with a built-in chip's name is error E034, not warning W003: it cannot replace the chip.
- A struct is a bundle of signals, one for each field, and not a bus with named slices, so a pipeline register can have more than 64 bits. A small one is also a bus of its width.
- A struct takes no value of another struct, even of the same width, though it takes a plain bus of its width.
- Fields that nothing reads are not reported, and tests give a struct by field, never as one number.
- `mhdl graph` draws one chip, one level deep, in Graphviz's DOT: a user chip inside is a box that is not opened, and each construct is the box of the chip it becomes, so a behavioral design shows its hardware. DOT rather than Mermaid, because a schematic needs edges that meet a pin of a box, which Mermaid cannot draw. The `graph` package holds the diagram apart from its writer, so another format can be added.

**Open questions**

1. Does the course need `lb`, `lh`, `sb` and `sh`? If yes, `DataMem` gains byte-enable pins.
2. Should the ALU report signed overflow, for `add` versus `addu`?
3. Is a command-line file list enough for the exam platform, or do you want `import "alu.hdl";`?

Pipelining needs no new language features: stage registers are `Reg` chips, and hazard logic is ordinary wiring, so it can be a later course unit.

**Go package layout**

The Go sources are the folder `src/`, one module, `github.com/ideras/mhdl`, with these packages: `source` (files and positions), `diag` (diagnostics, in the text and JSON forms above), `lexer`, `ast` (the syntax tree, with a printer for its canonical form), `parser` (hand-written recursive descent, a position on every node for diagnostics), `elab` (generics, `for` / `if`, the behavioral shorthand, flattening, and the checks: names, widths, drivers, loops), `sim` (netlist compiled to an ordered list of operations, one 64-bit word per signal), `builtin` (the chip interfaces, `Spec` and `Library`), `builtin/state` (cell storage for chips that hold data), `builtin/testkit` (contract tests for every chip), `lib/core` and `lib/mips` (the two libraries), `memfile` (memory file formats), `trace` (VCD writer), `wave` (times, the period and waveforms), `graph` (the diagram of a chip and its DOT writer), `spec` (JSON tests), `stdlib` (finds the std folder) and `cmd/mhdl`. The reference chips are the folder `std/`, and the reference disassembler is `src/cmd/mips-disasm`, a program of its own. The companion document [*Mini-HDL Component Model*](component-model.md) describes the `builtin` interfaces.

**Build order**

1. Lexer, parser, elaborator and checker, with the `builtin` interfaces and `testkit`, the gates and the other `core` chips except the memories, the `--table` output, and `mhdl test` for chip and run specs. Students can already build gates and an adder, and tests grade them.
2. The rest of `core`, `builtin/state`, `memfile` with `--load`, `--set` and `--dump`, then the `mips` library. The worked example runs.
3. VCD tracing, `--changes`, `--watch`, and `mhdl run --json`. The exam platform can grade full programs.
4. The `std/` reference chips, `mhdl chips`, value views such as `:asm`, and the `help:` hints on diagnostics.
5. Integration with the exam platform, which runs `mhdl test --json`.

Golden-file tests for every error code in the diagnostics table will keep the messages stable while the language settles, and `testkit` checks every chip of every library against the interface contracts.
