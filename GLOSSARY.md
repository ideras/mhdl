# Mini-HDL

The words the Mini-HDL tool, its documents and its code use for a design and for what a test can reach in it. The [language spec](docs/language-spec.md) has the rules.

## The design

**Chip**:
A named piece of hardware with ports: a user chip, written in MHDL, or a built-in one, written in Go.
_Avoid_: Module, component, entity

**Top chip**:
The **chip** a run or a test simulates. Its **path** is `top`.
_Avoid_: Root, main chip

**Instance**:
One use of a **chip** inside another, with a label of its own.

**Signal**:
A named group of bits in a **chip**: a port or a wire.
_Avoid_: Net, variable

**Enum**:
Names for values of one width, such as the states of a machine. A **signal** or a register declared with an enum shows its values by name.
_Avoid_: Type (alone), constants

**Struct**:
A named bundle of **fields**, such as the control signals of a CPU or what a pipeline register holds. A **signal** or a register declared with a struct has all of its fields.
_Avoid_: Record, bundle (alone)

**Field**:
One named part of a **struct**. In a signal declared with the struct, a field is a **signal** of its own, with a path: `top.ctl.regDst`.
_Avoid_: Member (that is a name of an **enum**)

**Pin**:
A port of an **instance**, seen from the chip that holds it.

**Top input**:
An `in` port of the **top chip** other than the **clock**. A **pin** that a top input feeds is not the top input.
_Avoid_: Stimulus

**Clock**:
The signal the tool itself drives, with one rising edge in each cycle. It has no value during a cycle.

## Memories

**Memory**:
State that keeps its value between cycles, as one or more **cells**: a register, a register file, a register array, a ROM or a RAM.

**Cell**:
One value of a **memory**, named by its address or by a name the design gives it.
_Avoid_: Word, entry, slot

**Hardwired cell**:
A **cell** that always holds the same value and ignores writes, such as register 0 of a MIPS register file.

## Reaching a design from outside

**Path**:
The dotted name of a **signal**, a **pin**, a **memory** or a **cell** from the **top chip** down: `top.alu.y`, `top.rf.r[8]`. The `top.` may be left out.
_Avoid_: Hierarchical reference

**Watch**:
One value observed while a design runs: a **signal**, a **pin** or a **cell**.
_Avoid_: Probe (a mark in the source for the default trace)

**Setting**:
Giving a **top input** or a **cell** a value from outside. It is not a **circuit write**.
_Avoid_: Writing, forcing

**Circuit write**:
A change of a **cell** made by the design itself, at a clock edge.

**Waveform**:
The values a **top input** takes over a run, each from the start of a cycle.

**Expectation**:
A value that a **watch** should have at the moment it is compared.
_Avoid_: Assertion
