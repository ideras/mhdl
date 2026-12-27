# Mini-HDL Component Model (Draft v0.1)

Nov 26, 2026 · Companion to [*Mini-HDL Language Specification (Draft v0.1)*](language-spec.md)

## Summary

This document is the design. To add a chip, follow [Adding a built-in chip in Go](guides/adding-a-chip.md).

Each built-in chip becomes a plain Go type that implements a few small interfaces. The tool checks which interfaces a chip implements to find out what it can do. The simulator, the CLI and the test runner no longer refer to any MIPS chip by name.

- **Five interfaces.** `Component` evaluates the chip. `Clocked` updates its state at the clock edge. `Memory` lets the tool read its cells. `Loadable` lets the tool write them too, and `Nameable` lets the design name them.
- **Import and export are generic.** They are functions over `Memory` and `Loadable`, not methods on each chip. The register file, the memories and even the PC register can be loaded from and dumped to every file format without extra code.
- **Pins carry timing.** Each input is marked as either read by `Eval` or only sampled at the clock edge. This makes evaluation order and loop detection exact for `RegFile` and `DataMem`, which the draft cannot order correctly (see *Pin timing*). A chip with state also declares a clock pin, which the design connects and the Go code never sees (see *The clock pin*).
- **MIPS is a library.** `core` holds the generic chips. `mips` configures them as `InstrMem`, `DataMem`, `RegFile` and `ALU`, with a disassembler beside it. The register names are in the design, in a `names` statement. The chip names students use stay the same.
- **One conformance suite** checks every registered chip against the interface contracts, so adding a chip is low-risk.

## What ties the draft to MIPS

| Draft v0.1 | Why it is MIPS-specific | In this design |
| --- | --- | --- |
| `RegFile`: register 0 reads 0 | `$zero` | An option of the generic register file; the `mips` library turns it on |
| Dumps print MIPS register names; tests use `"$t2"` | Names are hard-coded in the tool | Names are data in the memory's `Layout`, given by the design's `names` statement; any memory can have them, and no built-in has names of its own |
| `InstrMem`, `DataMem`: 32-bit words, byte addresses, low two bits ignored | The MIPS memory model | Generic `ROM` and `RAM` with `DW`, `DEPTH`, `BASE`, `STRIDE`; `InstrMem` and `DataMem` are presets |
| `--rom`, `--ram`, `regs`, `mem` mean "the only InstrMem / DataMem / RegFile" | The tool knows chip names | Removed: every memory is named by its path (`--load top.imem=...`, `--dump top.rf`, `state` by path) |
| `top.rf.r[8]`, `top.dmem.w[0x10010004]` | Paths special-cased per chip | A cell label in the `Layout`; works for any memory |
| Halt when "no register, memory word or PC" changes | The tool knows which chips hold state | `Tick` reports whether anything changed |
| ALU operation codes | The textbook encoding | One ALU engine; the library supplies the op table |
| Disassembly comments in `--table` | A MIPS decoder inside the tracer | A view printed by a program, `--view asm=mips-disasm`; the tool knows no instruction set |

## Two kinds of "read-only"

A ROM is read-only to the circuit, but the tool has to write it, because that is how the program gets in. "Read-only" and "read/write" therefore describe two separate things, and the design keeps them apart.

| | Circuit writes it (`Clocked`) | Circuit only reads it |
| --- | --- | --- |
| **Tool reads and writes it** (`Memory` + `Loadable`) | `RAM`, `DataMem`, `RegFile`, `Reg`, `DFF` | `ROM`, `InstrMem` |
| **Tool only reads it** (`Memory`) | A future `Console` device, whose cells are the bytes the program printed | — |
| **No state** | — | Gates, `Mux`, `Add`, `ALU`, `SignExt`, … |

- **The circuit side** is already covered by `Clocked`. A chip with no `Tick` can never change its own contents, so it behaves as a ROM. No separate ROM interface is needed.
- **The tool side** is what the `Memory` / `Loadable` split covers. Export, dumps and test checks need only `Memory`. Import and test setup need `Loadable`.

The register file shows how this works. `RegFile` implements `Clocked` and `Loadable`, so `--load top.rf=regs.hex` imports it and `--dump top.rf=final.hex` exports it. `InstrMem` implements `Loadable` but not `Clocked`, so it imports and exports in the same way while the circuit still cannot write it.

## The interfaces

Package `builtin` defines the interfaces. The simulator checks each instance against them once, at build time, with a type assertion, in the same way `io.WriterTo` and `http.Flusher` are optional extras in the standard library.

```go
package builtin

// Component is implemented by every built-in chip.
//
// Eval computes the outputs for the current cycle. in and out follow the
// spec's pin order, with inputs and outputs counted separately and the clock
// pin left out. Inputs arrive
// masked to their pin widths, and outputs are masked on the way out, so Eval
// never masks. Eval may read only inputs that are not AtEdge, must write every
// output, and must not change state.
type Component interface {
	Eval(in, out []uint64)
}

// Clocked is implemented by chips whose state changes at the clock edge.
// Such a chip declares a clock pin (builtin.Clock), and only such a chip does.
//
// Tick receives every input but the clock, already settled, and updates only
// the chip's own state. It has no outputs to write, so no tick can see another tick's effect
// and their order never matters. It reports whether any state changed, which
// is how the simulator detects the end-of-program fixed point.
type Clocked interface {
	Tick(in []uint64) (changed bool)
}

// Memory is implemented by chips whose state is an array of cells: memories,
// register files, and registers (one cell). Peek reads a cell from outside the
// circuit, with no clock and no pins. Dumps, export, watches and test checks
// need nothing more.
type Memory interface {
	Layout() Layout
	Peek(i int) uint64
}

// Loadable memories can also be set from outside the circuit: import from a
// file, --set, or the "init" block of a test. A Poke is not a circuit write:
// it is not logged and does not count as a change.
type Loadable interface {
	Memory
	Poke(i int, v uint64)
}

// Nameable memories take the names of their cells from the design, from a
// names statement. No built-in has names of its own.
type Nameable interface {
	Memory
	SetNames(names []string) // one per cell; "" for a cell with no name
}

// Layout describes a Memory to the tool.
type Layout struct {
	Cell   string   // path label of one cell: "r" gives top.rf.r[8]; "" for a single cell, or when the memory's own path names its cells (a register array: top.rf.r[8])
	Width  int      // bits per cell, 1 to 64
	Depth  int      // number of cells
	Base   uint64   // address of cell 0
	Stride uint64   // addresses per cell: 4 for byte-addressed words, 1 for registers
	Names  []string // the names a names statement gives ("$zero", "$at", ...); "" for none
}

func (l Layout) Addr(i int) uint64              // Base + i*Stride
func (l Layout) Index(addr uint64) (int, bool)  // (addr-Base)/Stride; false outside the memory
func (l Layout) Lookup(key string) (int, error) // "$t2", or a number read as an address
func (l Layout) Named(name string) (int, bool)  // the cell with the name
func (l Layout) CellPrefix(path string) string  // what a cell's path starts with: top.rf.r for both kinds

// Env is what the simulator gives a chip when it builds it. Most chips never
// call it directly, because state.Array does.
type Env interface {
	Path() string                     // hierarchical name, such as "top.dmem"
	Strict() bool                     // --strict: an out-of-range access is a fault
	Reserve(cells int) error          // storage budget: RAM<DEPTH = 1 << 40> is E051, not a crash
	Fault(format string, args ...any) // runtime error: the run stops with exit code 3
	Wrote(i int, prev, next uint64)   // a circuit write changed cell i: change log and traces
}
```

There is no `Reset` method. A freshly built component is the power-on state, and rebuilding the components of an elaborated netlist takes microseconds, so every run and every test starts from `New`. There is nothing to get wrong.

## Describing a chip: Spec

A `Spec` holds everything the elaborator and checker need. The last step of checking calls `New` to build every chip, which reserves its memory, so `mhdl check` reports a memory that is too large. Only a run calls `Eval` and `Tick`.

```go
type Dir uint8

const (
	DirIn Dir = iota
	DirOut
)

// Pin declares one port. Width is a compile-time expression in MHDL syntax, so
// `mhdl chips` prints it as written and the elaborator evaluates it with the
// same code it uses for a user chip's widths.
type Pin struct {
	Name   string
	Dir    Dir
	Width  string // "N", "clog2(NREGS)", "1 << K"
	AtEdge bool   // input read only by Tick, never by Eval
	Clock  bool   // the chip's clock: an input of 1 bit, left out of Eval and Tick
}

func In(name, width string) Pin     { return Pin{Name: name, Dir: DirIn, Width: width} }
func InEdge(name, width string) Pin { return Pin{Name: name, Dir: DirIn, Width: width, AtEdge: true} }
func Clock(name string) Pin         { return Pin{Name: name, Dir: DirIn, Width: "1", Clock: true} }
func Out(name, width string) Pin    { return Pin{Name: name, Dir: DirOut, Width: width} }

type Param struct {
	Name     string
	Default  uint64
	Required bool   // no default; a missing value is E050
	Min, Max uint64 // inclusive range; Max == 0 means no upper bound
}

func P(name string, def uint64) Param     { return Param{Name: name, Default: def} }
func Req(name string) Param               { return Param{Name: name, Required: true} }
func (p Param) Range(lo, hi uint64) Param { p.Min, p.Max = lo, hi; return p }

type Spec struct {
	Name     string
	Doc      string                                     // one line for `mhdl chips`
	Example  string                                     // an instance, for the "use" line of `mhdl chips`
	Params   []Param
	Pins     []Pin
	Validate func(p Params) error                       // optional cross-parameter check (E050)
	New      func(p Params, env Env) (Component, error) // the result is the power-on state
}

// Func turns a function into a stateless Component, like http.HandlerFunc.
type Func func(in, out []uint64)

func (f Func) Eval(in, out []uint64) { f(in, out) }

// Library is a named set of chips.
type Library struct {
	Name  string
	Specs []*Spec
}
```

A library brings chips only. Views of values, such as a disassembly, are not Go code in a library but programs given with `--view NAME=COMMAND` (see Views in the language spec), so that a course with another processor, or students writing their own disassembler, need no change to the tool. `mips-disasm`, the reference MIPS32 disassembler, is a program of its own in `src/cmd/mips-disasm`.

`mhdl chips` is generated from the `Spec`, plus one instance with the default parameters (a required parameter takes its smallest value) to see which interfaces the chip implements. The memory line gives that instance's numbers, and says so:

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

The `use` line is the spec's `Example`, an instance as a design writes it; `TestBuiltinExamples` in `src/elab` elaborates every built-in's example, so none can be wrong. A chip written in MHDL, such as a std chip, shows its documentation instead: the `//` block above `chip`, and the comment after each port line.

### Pin timing

The draft sorts "combinational chips" and allows any loop that passes through a "sequential chip". `RegFile` and `DataMem` are both kinds at once, and the rule fails in both directions:

- **False loop.** In the worked example, `wb` feeds `rf.wd`, and `rf.rd1` feeds the ALU, whose result reaches `wb` again through `dmem` and `wbMux`. If `RegFile` is sorted as a combinational chip, the sorter sees a loop that is not one. If it is skipped as a sequential chip, nothing makes its read run after `rs` and `rt` settle.
- **Missed loop.** `RegFile rf(ra1 <- rd1[4..0], ...)` is a real combinational loop. It passes through a "sequential chip", so the rule lets it through.

Marking each input as `AtEdge` or not makes the rule exact. The scheduler draws a dependency edge only into inputs that `Eval` reads. `rf.wd` is `AtEdge`, so the first loop disappears. `rf.ra1` is not, so the second loop is E040. `Reg` and `DFF` have only `AtEdge` inputs. Together these give the old rule, "a loop must pass through a register", applied pin by pin.

The scheduler places a component once per cycle, after all of its combinational inputs. A future chip whose outputs had independent combinational paths would have to be split into two specs. None of the planned chips needs that.

### The clock pin

A chip with state declares a clock pin, `builtin.Clock("clk")`, first in its pins. The design connects it, `clk <- clk`, so the clock shows in the design as in a schematic, and the elaborator checks the wiring: only the chip's clock drives a clock pin, and the clock drives nothing else (E036). Then it leaves the clock out of the netlist. There is one clock, and `Tick` is its rising edge, so no chip reads the clock during a cycle: `Eval` and `Tick` never receive it, and their input indexes count the other inputs only. Adding the clock pin changed no chip's Go code, only its pin list.

## Storage in one line: `state.Array`

Every chip that holds data embeds a `*state.Array`, which gives it `Layout`, `Peek`, `Poke` and `SetNames`, so it is a `Loadable` and a `Nameable` with no extra code. The array's own `Read` and `Write` methods are the circuit-side access for `Eval` and `Tick`. They check the range, apply `--strict`, and report changes.

```go
package state

type Array struct {
	layout builtin.Layout
	env    builtin.Env
	cells  []uint64
	mask   uint64
}

func New(l builtin.Layout, env builtin.Env, init uint64) (*Array, error) {
	if err := env.Reserve(l.Depth); err != nil {
		return nil, err
	}
	a := &Array{layout: l, env: env, cells: make([]uint64, l.Depth), mask: maskOf(l.Width)}
	for i := range a.cells {
		a.cells[i] = init & a.mask
	}
	return a, nil
}

// Tool side: builtin.Memory and builtin.Loadable. Callers check i first.
func (a *Array) Layout() builtin.Layout { return a.layout }
func (a *Array) Peek(i int) uint64      { return a.cells[i] }
func (a *Array) Poke(i int, v uint64)   { a.cells[i] = v & a.mask }

// Circuit side: for Eval and Tick.
func (a *Array) Read(i uint64) uint64 {
	if i >= uint64(len(a.cells)) {
		a.outside("read", i)
		return 0
	}
	return a.cells[i]
}

func (a *Array) Write(i, v uint64) (changed bool) {
	if i >= uint64(len(a.cells)) {
		a.outside("write", i)
		return false
	}
	prev := a.cells[i]
	if v &= a.mask; v == prev {
		return false
	}
	a.cells[i] = v
	a.env.Wrote(int(i), prev, v)
	return true
}

// By address: Layout.Index maps an address to its cell and rejects one below
// Base or past the end. WriteAddr is the same around Write.
func (a *Array) ReadAddr(addr uint64) uint64 {
	i, ok := a.layout.Index(addr)
	if !ok {
		a.outside("read", addr)
		return 0
	}
	return a.cells[i]
}

func (a *Array) outside(op string, addr uint64) {
	if a.env.Strict() {
		a.env.Fault("%s at address %s is outside %s (%s)",
			op, a.layout.FormatAddr(addr), a.env.Path(), a.layout.Bounds())
	}
}
```

Out-of-range reads return 0 and out-of-range writes are ignored, as in the draft. Under `--strict` they become a fault. That policy now lives in one place, not in every memory.

Which accesses count is the chip's choice, made by whether it calls `Read` at all. A `RAM` reads only while its read enable `re` is 1, so under `--strict` only the reads the circuit asks for can fault: a `lw` outside `DataMem` does, but the ALU results that reach `dmem.addr` on every other instruction do not. A `ROM` and a `RegFile` read on every cycle, so a PC past the program, or a register number past `NREGS`, is a fault.

## Examples

**A gate.** A stateless chip is a `Spec` plus a function. For a chip like `Not`, `out[0] = ^in[0]` is correct as written, because the simulator masks the result to `N` bits.

```go
var Mux = &builtin.Spec{
	Name:   "Mux",
	Doc:    "y = sel ? b : a",
	Params: []builtin.Param{builtin.P("N", 1)},
	Pins: []builtin.Pin{
		builtin.In("a", "N"), builtin.In("b", "N"), builtin.In("sel", "1"),
		builtin.Out("y", "N"),
	},
	New: func(builtin.Params, builtin.Env) (builtin.Component, error) {
		return builtin.Func(func(in, out []uint64) {
			out[0] = in[0]
			if in[2] != 0 {
				out[0] = in[1]
			}
		}), nil
	},
}
```

**A register: `Clocked` and a one-cell `Memory`.** Its clock pin comes first and is left out of `in`, and both other inputs are `AtEdge`, so `Reg` has no combinational inputs. The scheduler runs it first, and any loop through it is legal. Because it is a memory, `--set top.pcReg=0x00400100` and test checks on `top.pcReg` work.

```go
var Reg = &builtin.Spec{
	Name:   "Reg",
	Doc:    "loads d at the edge when we is 1; starts at INIT",
	Params: []builtin.Param{builtin.P("N", 32), builtin.P("INIT", 0)},
	Pins: []builtin.Pin{builtin.Clock("clk"), builtin.InEdge("d", "N"), builtin.InEdge("we", "1"),
		builtin.Out("q", "N")},
	Validate: func(p builtin.Params) error {
		if !builtin.Fits(p.U64("INIT"), p.Int("N")) {
			return fmt.Errorf("INIT does not fit in %d bits", p.Int("N"))
		}
		return nil
	},
	New: newReg,
}

type reg struct{ *state.Array }

func newReg(p builtin.Params, env builtin.Env) (builtin.Component, error) {
	a, err := state.New(builtin.Layout{Width: p.Int("N"), Depth: 1, Stride: 1}, env, p.U64("INIT"))
	if err != nil {
		return nil, err
	}
	return &reg{a}, nil
}

func (r *reg) Eval(_, out []uint64) { out[0] = r.Read(0) }

func (r *reg) Tick(in []uint64) bool { // in: d, we; the clock is not passed
	if in[1] == 0 { // we
		return false
	}
	return r.Write(0, in[0]) // d
}
```

**The register file.** The generic engine lives in `lib/core`, and the `mips` library configures it. It is `Clocked` and `Loadable`, so registers can be imported, exported, set and checked like any other memory.

```go
// lib/core: the generic engine.

type RegFileOptions struct {
	ZeroR0 bool // register 0 always reads 0 and ignores writes (MIPS, RISC-V)
}

// Pin order. Inputs, after the clock: ra1, ra2, wa, wd, we. Outputs: rd1, rd2.
const (
	rfRA1 = iota
	rfRA2
	rfWA
	rfWD
	rfWE
)

type regFile struct {
	*state.Array
	zeroR0 bool
}

func NewRegFile(n, nregs int, opt RegFileOptions, env builtin.Env) (builtin.Component, error) {
	l := builtin.Layout{Cell: "r", Width: n, Depth: nregs, Stride: 1}
	a, err := state.New(l, env, 0)
	if err != nil {
		return nil, err
	}
	return &regFile{Array: a, zeroR0: opt.ZeroR0}, nil
}

func (r *regFile) Eval(in, out []uint64) {
	out[0] = r.Read(in[rfRA1]) // reads are combinational
	out[1] = r.Read(in[rfRA2])
}

func (r *regFile) Tick(in []uint64) bool {
	if in[rfWE] == 0 || (r.zeroR0 && in[rfWA] == 0) {
		return false
	}
	return r.Write(in[rfWA], in[rfWD]) // lands at the edge; this cycle's reads saw the old value
}

// Poke keeps register 0 at zero even when a file or a test tries to set it;
// builtin.Put tells the caller that the value was not taken.
func (r *regFile) Poke(i int, v uint64) {
	if r.zeroR0 && i == 0 {
		return
	}
	r.Array.Poke(i, v)
}
```

```go
// lib/mips: the student-facing chip. No simulation code, only configuration.

var RegFile = &builtin.Spec{
	Name:   "RegFile",
	Doc:    "two combinational read ports, one write port at the edge; register 0 is hardwired to 0",
	Params: []builtin.Param{builtin.P("N", 32), builtin.P("NREGS", 32).Range(2, 1024)},
	Pins: []builtin.Pin{
		builtin.Clock("clk"), builtin.In("ra1", "clog2(NREGS)"), builtin.In("ra2", "clog2(NREGS)"),
		builtin.InEdge("wa", "clog2(NREGS)"), builtin.InEdge("wd", "N"), builtin.InEdge("we", "1"),
		builtin.Out("rd1", "N"), builtin.Out("rd2", "N"),
	},
	New: func(p builtin.Params, env builtin.Env) (builtin.Component, error) {
		return core.NewRegFile(p.Int("N"), p.Int("NREGS"), core.RegFileOptions{ZeroR0: true}, env)
	},
}
```

The registers have no names: the design gives them, as the worked CPU does with `names rf { "$zero", "$at", ... }`. A `RegFile<16, 8>` in a toy CPU takes names of its own (`"zero"`, ..., `"sp"`), where the MIPS names would be wrong. `mips-disasm` keeps its own copy of the MIPS names, for assembly.

**ROM and RAM.** These are the same storage with and without `Tick`, so a `RAM` has a clock pin and a `ROM` has none. `InstrMem` is a ROM preset whose pin is named `instr` instead of `rd`. The implementation reads pins by position, so the name does not matter to it.

```go
// lib/core
type rom struct{ *state.Array } // in: addr              out: rd
type ram struct{ *state.Array } // in: addr, re, wd, we  out: rd   (after clk; wd and we are AtEdge)

func (m *rom) Eval(in, out []uint64) { out[0] = m.ReadAddr(in[0]) }

func (m *ram) Eval(in, out []uint64) {
	out[0] = 0
	if in[1] != 0 { // re: rd is 0 unless the circuit asks for a read
		out[0] = m.ReadAddr(in[0])
	}
}

func (m *ram) Tick(in []uint64) bool {
	if in[3] == 0 { // we
		return false
	}
	return m.WriteAddr(in[0], in[2])
}

// lib/mips
var InstrMem = &builtin.Spec{
	Name:   "InstrMem",
	Doc:    "instruction memory: 32-bit words at byte addresses; loaded from a program file",
	Params: []builtin.Param{builtin.P("DEPTH", 1024), builtin.P("BASE", 0)},
	Pins:   []builtin.Pin{builtin.In("addr", "32"), builtin.Out("instr", "32")},
	New: func(p builtin.Params, env builtin.Env) (builtin.Component, error) {
		return core.NewROM(builtin.Layout{Cell: "w", Width: 32,
			Depth: p.Int("DEPTH"), Base: p.U64("BASE"), Stride: 4}, env)
	},
}
```

**Adding a chip** takes three steps:

1. Write a type with `Eval`, and add `Tick` if its state changes at the edge; such a chip also declares `builtin.Clock("clk")`.
2. Embed `*state.Array` if it holds data.
3. Add its `Spec` to a library.

The conformance suite then covers it automatically. The exam platform can register its own library through the Go package in the same way, for example for a lab-specific device.

## Libraries

| Library | Chips | Also brings |
| --- | --- | --- |
| `core` | `Nand` `Not` `And` `Or` `Xor` `Nor` `AndReduce` `OrReduce` `Eq` `Lt` `Mux` `Mux4` `Decoder` `Add` `SignExt` `ZeroExt` `ShiftL` `DFF` `Reg` `ROM` `RAM` | `std/core.hdl`: `HalfAdder`, `FullAdder` |
| `mips` | `InstrMem` `DataMem` `RegFile` `ALU` | `std/mips.hdl`: `ALUControl`, `MipsControl` |

- The std files are MHDL, not Go: files of the std folder, which a design names (`std/mips.hdl`). They come with the tool but are not built into it. The reference disassembler, `mips-disasm`, is a separate program for `--view`.

- `--lib core,mips` is the default, so the course sees the same chip names as in the draft. A gate-level lab can use `--lib core`.
- The register-file and ALU engines live in `core`'s Go package, but only ISA libraries register them. Their port shape, the register 0 rule and the op encoding are ISA choices. A later RISC-V library would register its own `RegFile` (`x0` hardwired) and `ALU` over the same engines; its ABI names would come from the design, as the MIPS names do.
- The ALU engine takes its encoding as data, so the textbook table from the language spec is the only MIPS-specific part:

  ```go
  // lib/core
  type ALUOp func(a, b, shamt uint64, n int) uint64
  func NewALU(n int, ops map[uint64]ALUOp) builtin.Component // unknown op: y = 0

  // lib/mips
  var aluOps = map[uint64]core.ALUOp{
  	0b0000: func(a, b, _ uint64, _ int) uint64 { return a & b },
  	0b0010: func(a, b, _ uint64, _ int) uint64 { return a + b },
  	0b0111: func(a, b, _ uint64, n int) uint64 { return b2u(signed(a, n) < signed(b, n)) },
  	// ... the rest of the table
  }
  ```

- Two libraries that define the same chip name are error E034, the same as two `.hdl` files.

**Chips made for a design.** Two chips are in no library, so a design cannot name them: the elaborator makes one for each use of an array, as it makes the table multiplexer of a `select`. They are ordinary specs and components, and `testkit` checks them like the built-ins (`TestArrayChips` in `lib/core`).

```go
// lib/core
func IndexSpec(n int, what, name, noun string) *builtin.Spec // a run-time index: i picks one of e0..e(n-1); past the last, 0, and a fault under --strict
func ArraySpec(reads int, written bool) *builtin.Spec        // the memory of a register array: a read port each, a0 -> d0, ...; wa, wd, we and a clock when written
```

A register array's memory is a `state.Array` with no cell label, so its cells take the array's path, `top.rf.r[5]`. `--allow` counts an index chip as a `Mux`, and an array as a `RAM`, or a `ROM` when it has no write port.

## Import and export: `memfile`

File formats are written once, against the interfaces. With N memories and M formats, the work is N + M instead of N × M. A new format works for every memory, and a new memory works with every format.

```go
package memfile

// Image is what a file holds: runs of consecutive cells, by address.
type Image []Segment

type Segment struct {
	Addr  uint64 // address of Cells[0]
	Cells []uint64
}

// A Format takes widths and addresses from the target's Layout. A .hex line
// holds one cell of Layout.Width bits, and a file with no @address line starts
// at Layout.Base.
type Format interface {
	Decode(r io.Reader, l builtin.Layout, opt Options) (Image, error)
	Encode(w io.Writer, img Image, l builtin.Layout, opt Options) error
}

type Options struct {
	BigEndian bool // .bin only: --endian big
}

func Register(ext string, f Format) // ".hex" and ".bin" in v0.1

// Import checks every cell in the file before poking any of them, so a bad
// file changes nothing. A cell outside the memory is an error that names the
// address and the memory's range; a value wider than Layout.Width is an error
// that names the line.
func Import(dst builtin.Loadable, path string, opt Options) error

// Export writes count cells of src starting at address from; count 0 means all.
func Export(src builtin.Memory, path string, from uint64, count int, opt Options) error

// The two halves of Import and Export, without files: dumps and the
// conformance suite use them.
func Load(dst builtin.Loadable, img Image) error                       // check every cell, then poke
func Snapshot(src builtin.Memory, from uint64, count int) (Image, error) // read cells into an image
```

Because the format follows the cell width, `.hex` is no longer tied to 32-bit words. An 8-bit `RAM` reads one byte per line. A `RegFile` file holds one register per line, in order from register 0, or with `@8` to start at register 8 (`$t0` in the worked CPU). The language spec has the rules of each format. In short: a `.hex` value is always hex, an `@` address is a number as elsewhere in the tool, and every error names its line.

## How the simulator uses the interfaces

A sketch of `sim`, showing every place the interfaces are used:

```go
// Build: one type assertion per capability, once per instance.
for _, inst := range netlist.Instances {
	c, err := inst.Spec.New(inst.Params, s.envFor(inst))
	if err != nil {
		return err
	}
	n := s.addNode(inst, c) // in/out buffers and the signal bits each pin reads or writes
	if clk, ok := c.(builtin.Clocked); ok {
		n.clk = clk
		s.clocked = append(s.clocked, n)
	}
	if m, ok := c.(builtin.Memory); ok {
		s.memories[inst.Path] = m // --load, --dump, --set, watches, test state
	}
}
s.applyMems() // the design's names (SetNames), then its init (Poke), inner chips first
s.order = schedule(s.nodes) // topological over non-AtEdge inputs; a cycle is E040

// One clock cycle, steps (a) to (c) of the language spec.
func (s *Sim) Step() (changed bool) {
	for _, n := range s.order { // (a) settle
		n.gather()
		n.comp.Eval(n.in, n.out)
		n.scatter() // masks each output to its pin width
	}
	s.sample() // (b) probes, --table, VCD
	for _, n := range s.clocked { // (c) edge
		n.gather()
		if n.clk.Tick(n.in) {
			changed = true
		}
	}
	return changed // false is the fixed point: the run halts unless --no-halt-on-loop
}
```

A fault reported through `Env.Fault` is checked after (a) and after (c), and it ends the run with exit code 3. `Env.Wrote` events feed `--changes`, a per-cycle log of state changes (`cycle 2  top.rf  $t2  0x00000000 -> 0x0000000f`). A VCD trace holds only the memory cells that are watched, and compares just those at each sample, so a trace never rescans a whole memory.

## Command line and test specs

Each form works on any memory, by its path. The draft's shortcuts for "the only instruction memory" and the like (`--rom`, `--ram`, `--dump-regs`, `--dump-mem`, and `rom`, `ram`, `regs`, `mem` in test specs) are gone. They saved typing, but a spec still had to fix the labels for `init` and for the signals it checks, so one way to name a memory is simpler.

| Form | Example |
| --- | --- |
| `--load PATH=FILE` | `--load top.imem=prog.hex` |
| `--dump PATH[@ADDR:COUNT][=FILE]` | `--dump top.rf`, `--dump top.dmem@0x10010000:16` |
| `--set PATH=V`, `--set 'PATH.r[$sp]=V'` | `--set top.pcReg=0x00400100` |
| `--watch PATH[:VIEW]` | `--watch top.inst:asm`, with `--view asm=mips-disasm` |

A path that matches no memory is a usage error (exit code 4) that lists the memories with their chips, for example: `'top.nothing' is not a memory of Cpu (its memories: top.pcReg (Reg), top.imem (InstrMem), top.rf (RegFile), top.dmem (DataMem))`. Without `=FILE`, `--dump` prints a table with cell names, and a view such as `--dump top.imem:asm` adds a column with the disassembly next to the hex values.

```
mhdl run cpu.hdl std/mips.hdl --top Cpu --load top.imem=prog.hex \
    --load top.rf=init-regs.hex --dump top.rf=final-regs.hex \
    --dump top.dmem@0x10010000:16 --view asm=mips-disasm --watch top.inst:asm --table
```

In a test spec, `load`, `init` and `expect.state` are keyed by path too. `init` makes it possible to test a student's function with arguments in registers:

```json
{
  "kind": "run",
  "top": "Cpu",
  "load":   { "top.imem": "sum.hex", "top.dmem": "data.hex" },
  "init":   { "top.rf": { "$a0": 5, "$a1": 7 } },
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

Keys are resolved by `Layout.Lookup`: a cell name first, then a number read as an address. For a register file, the address is the register number.

## Conformance tests

`builtin/testkit` runs every contract against every chip of every library, with default parameters and a few random parameter sets:

```go
func TestLibraries(t *testing.T) { testkit.Check(t, core.Library, mips.Library) }
```

1. The spec is well formed: pin names are unique, width expressions parse and use only declared parameters, default widths are between 1 and 64, and there is at most one clock pin, an input of 1 bit. A chip has a clock pin exactly when it is `Clocked`.
2. `Eval` writes every output (the output buffer is poisoned first).
3. `Eval` ignores `AtEdge` inputs: randomizing them leaves the outputs unchanged. This is what keeps the scheduler honest.
4. `Eval` changes no state (`Peek` before and after).
5. The `changed` result of `Tick` matches the `Peek` difference, and every changed cell was reported through `Env.Wrote`.
6. `Poke` then `Peek` returns the value masked to `Layout.Width`, and all `Layout.Depth` cells are addressable. A cell may be hardwired, as register 0 of a MIPS register file is: then it must ignore every `Poke`, and some other cell must take them. The design's `init` reports a write to such a cell (E053), and so do `--set`, `--load` and a spec's `init` and `load`, unless the value is the one the cell holds (`builtin.Put`).
7. A memory names no cells of its own, and a `Nameable` memory finds a cell by the name `SetNames` gave it.
8. Every `Loadable` round-trips through every `memfile` format.

## Alternatives considered

- **One large interface** (`Eval`, `Tick`, `Load`, `Dump`) with no-op methods for gates. Rejected: every `Nand` would carry memory methods, and the tool could not tell what a chip actually supports.
- **`Load` and `Dump` methods on each memory.** Rejected: each component would reimplement each format. With only `Peek` and `Poke` as the contract, `memfile` serves every memory.
- **Separate ROM and RAM interfaces.** The distinction is real, but it concerns the circuit, and `Clocked` already expresses it. A ROM that implemented only a "read" interface could not be loaded.
- **A `Reset` method.** Rejected: `New` already gives the power-on state.

## Changes to the language spec

These changes are now part of the language spec.

1. **Lexical structure.** Add `clog2(x)` to the compile-time expressions. The draft already uses it for `ALU` and `RegFile` pin widths but never defines it.
2. **Built-in chips.** Split the section into the `core` and `mips` libraries, add `ROM` and `RAM`. Each pin table gets a "sampled at the edge" mark.
3. **Simulation semantics, step 3.** Order chips over combinational pins only, and define E040 as a loop through combinational pins.
4. **Probes, tracing and memory loading.** Use `--load`, `--dump`, `--set` and `--watch` on any memory path, with views (`:dec`, `:signed`, and programs given with `--view`, such as `asm`) and the new `--changes`. The draft's `--rom`, `--ram`, `--dump-regs` and `--dump-mem` give way to paths. Add `--lib`.
5. **Test specs.** Add `load`, `init` and `expect.state` keyed by path, in place of the draft's `rom`, `ram`, `regs` and `mem`.
6. **Running untrusted submissions.** Add a total storage budget (`Env.Reserve`) to the E051 limits, so a huge `DEPTH` cannot exhaust the exam machine.
7. **Go package layout.** Add `builtin`, `builtin/state`, `builtin/testkit`, `lib/core`, `lib/mips` and `memfile`, and replace the single `builtin` package.

## Decisions to confirm

- `RegFile` and `ALU` exist only in the `mips` library, and `core` has only single-port `ROM` and `RAM`. A gate-level lab with `--lib core` has no register file.
- `Reg` and `DFF` are one-cell memories, which is what makes `--set top.pcReg=...` and state checks on registers work.
- In a cell's path, a number in brackets is the cell's address (`top.dmem.w[0x10010004]`), as in `@` ranges and test-spec keys. For a register file it is the register number.
- Each chip has at most one memory. A chip with two arrays, such as a cache with tags and data, would need a later extension.
- A chip decides which of its accesses `--strict` checks, by whether it reads at all: `RAM` and `DataMem` read only while `re` is 1.
- Memories are named only by their path. A `Layout` has no role, and there are no shortcuts such as `--rom`.
- A chip with state declares its clock pin, and `Eval` and `Tick` never receive it: the design shows the clock, and the Go code of a chip does not need it.
