# Adding a built-in chip in Go

A built-in chip is a `builtin.Spec`, which says what the chip looks like to a design (its name, generics and pins), plus a Go value that does the work. This guide adds two chips: `PopCount`, a combinational chip, and `Accumulator`, a chip with state. Their code is in `src/lib/core/guide_test.go`, which compiles them, checks them against the contracts and runs them in a design, so what you read here works.

The design behind this API is in [Mini-HDL Component Model](../component-model.md). The language spec's *Built-in chips* lists the chips that exist.

## Where a chip goes

| Package | For |
| --- | --- |
| `src/lib/core` | Generic chips, which know no instruction set: gates, arithmetic, registers, memories |
| `src/lib/mips` | The course's MIPS chips, which configure generic engines of `core` (`RegFile` is `core.NewRegFile` with register 0 hardwired) |
| A new `src/lib/NAME` | Another family of chips, such as a RISC-V library: see *A new library* below |

A chip is a `var` of the package, and the package's `Library` lists it:

```go
var Library = builtin.NewLibrary("core",
	Nand, Not, And, ...,
	PopCount, // the new chip
)
```

That is all it takes to reach a design, `mhdl chips`, `--allow` and the tests.

## 1. A combinational chip: `PopCount`

```go
// PopCount counts the 1 bits of x.
var PopCount = &builtin.Spec{
	Name:    "PopCount",
	Doc:     "y = the number of 1 bits in x",
	Example: "PopCount<8> pc(x <- total, y -> ones);",
	Params:  []builtin.Param{builtin.Req("N").Range(1, 64)},
	Pins: []builtin.Pin{
		builtin.In("x", "N"),
		builtin.Out("y", "clog2(N + 1)"), // enough bits for N
	},
	New: func(builtin.Params, builtin.Env) (builtin.Component, error) {
		return builtin.Func(func(in, out []uint64) {
			out[0] = uint64(bits.OnesCount64(in[0]))
		}), nil
	},
}
```

**`Name`** is what a design writes: `PopCount<8> pc(x <- v, y -> ones);`. Pick a name no other library uses. Chips are `PascalCase`.

**`Doc`** is one line, which `mhdl chips` shows next to the name. Say what the outputs are, in terms of the pins: `y = sel ? b : a`, not "a multiplexer".

**`Example`** is one instance of the chip, as a design writes it, which `mhdl chips NAME` shows on its `use` line for students to copy. Take it from a real design when there is one, with signal names that say what they carry. `TestBuiltinExamples` in `src/elab` elaborates the example of every chip of `core` and `mips`, so a wrong one fails the tests.

**`Params`** are the generics, in the order a design gives them by position:

| Write | Means |
| --- | --- |
| `builtin.P("N", 32)` | `N` with a default: `Add<>` is `Add<32>` |
| `builtin.Req("N")` | `N` with no default: a design must give it (E050 otherwise) |
| `.Range(1, 64)` | the values it takes, both ends included; `.Range(1, 0)` has no upper bound |

A check that involves several parameters goes in **`Validate`**, an optional `func(p builtin.Params) error`. Its error becomes E050 at the instance, so write it as a sentence about the parameters: `'BASE' (0x3) must be a multiple of 4: words are at byte addresses`.

**`Pins`** are in the order the Go code sees them. A width is a compile-time expression over the parameters, in Mini-HDL syntax, such as `"N"`, `"clog2(NREGS)"` or `"1 << K"`. `mhdl chips` prints it as written, and the elaborator checks every connection against it.

| Pin | Is |
| --- | --- |
| `builtin.In(name, width)` | an input that `Eval` reads: combinational |
| `builtin.InEdge(name, width)` | an input that only `Tick` reads: sampled at the clock edge |
| `builtin.Out(name, width)` | an output |
| `builtin.Clock(name)` | the clock: 1 bit, at most one, which a chip with state has (section 2) |

**`New`** makes one instance, with the parameters of that instance, in its power-on state. An error from it is E050 at the instance. A chip with no state, as here, returns a `builtin.Func`.

**`Eval(in, out)`** computes the outputs. `in` and `out` follow the pin order, inputs and outputs counted apart, without the clock. The rules:

- The inputs arrive masked to their widths, and the simulator masks the outputs, so `Eval` never masks.
- Write every output, every time.
- Read only `In` inputs, never `InEdge` ones.
- Change no state. `Eval` may run more than once per cycle, and in any order with the other chips.

## 2. A chip with state: `Accumulator`

```go
// Accumulator adds d to its total at each clock edge where en is 1; clr
// sets the total to 0, whatever en is.
var Accumulator = &builtin.Spec{
	Name:    "Accumulator",
	Doc:     "q = the sum of d at the edges where en is 1; clr sets it to 0",
	Example: "Accumulator<8> acc(clk <- clk, d <- d, en <- en, clr <- clr, q -> total);",
	Params:  []builtin.Param{builtin.P("N", 8).Range(1, 64)},
	Pins: []builtin.Pin{
		builtin.Clock("clk"),
		builtin.InEdge("d", "N"), builtin.InEdge("en", "1"), builtin.InEdge("clr", "1"),
		builtin.Out("q", "N"),
	},
	New: func(p builtin.Params, env builtin.Env) (builtin.Component, error) {
		a, err := state.New(builtin.Layout{Width: p.Int("N"), Depth: 1}, env, 0)
		if err != nil {
			return nil, err
		}
		return &accumulator{a}, nil
	},
}

type accumulator struct{ *state.Array }

// Eval shows the total. It reads no input: d, en and clr are sampled at the
// edge.
func (a *accumulator) Eval(_, out []uint64) { out[0] = a.Read(0) }

// Tick takes the inputs without the clock: d, en, clr.
func (a *accumulator) Tick(in []uint64) bool {
	d, en, clr := in[0], in[1], in[2]
	switch {
	case clr == 1:
		return a.Write(0, 0)
	case en == 1:
		return a.Write(0, a.Read(0)+d) // Write keeps the low N bits
	}
	return false
}
```

**The clock pin.** A chip whose state changes at the edge declares `builtin.Clock("clk")`, conventionally first. A design connects it (`clk <- clk`), and the elaborator checks it (E013, E036), but the Go code never sees it: there is one clock, and `Tick` is its edge. A chip has a clock pin exactly when it implements `Tick`.

**`Tick(in) bool`** is the edge. It receives every input but the clock, already settled, and returns whether its state changed: that is how a run finds its fixed point and stops. `Tick` has no outputs, so no `Tick` sees another's effect, and their order never matters.

**`InEdge` inputs** are what `Tick` reads. Marking them is what lets a design feed a chip's output back into it (`q` through an adder into `d`) without a combinational loop (E040). An input that `Eval` reads, such as a memory's read address, is an `In`.

**`state.Array`** holds the cells of a chip. Embedding `*state.Array` gives the chip, with no more code:

- `Layout`, `Peek`, `Poke` and `SetNames`, so the chip is a memory the tool can load, dump, set (`--set top.acc=5`), check in specs (`expect.state`) and name;
- `Read(i)` and `Write(i, v)` for the circuit, by cell number, and `ReadAddr` and `WriteAddr` by address. They check the range (outside, a read gives 0, and `--strict` stops the run), keep the cell's width, and report each change to `--changes` and traces. `Write` returns whether the cell changed, which is what `Tick` returns.

`state.New` takes the memory's `Layout` and the initial value of every cell, and reserves the cells from the design's budget, so a huge `DEPTH` is E051 and not a crash.

| `Layout` field | Is |
| --- | --- |
| `Width` | bits per cell, 1 to 64 |
| `Depth` | the number of cells |
| `Cell` | the label of a cell in paths: `"w"` names the cells `top.dmem.w[0x10010004]`; `""` for one cell, whose path is the instance's |
| `Base`, `Stride` | the address of cell 0, and the distance between two cells: `4` for words at byte addresses. Dumps, `.hex` `@` lines and spec keys use addresses |

A memory such as `RAM` is the same chip with a larger `Depth`: see `NewRAM` in `src/lib/core/memory.go`.

## 3. Tests

**The contracts.** `TestContracts` in `src/lib/core` (and in `src/lib/mips`) runs `builtin/testkit` against every chip of the library, with the defaults and with random parameters. A new chip is tested as soon as it is listed. The checks:

- the spec: pins and parameters, and that every width expression parses and uses only parameters;
- `Eval` writes every output, gives the same outputs twice, ignores `InEdge` inputs and changes no state;
- a chip has a clock pin exactly when it has `Tick`, and `Tick` returns `true` exactly when cells changed, each reported to the environment;
- `Poke` and `Peek` agree, and every memory round-trips through every file format;
- a memory names no cells of its own (names come from the design's `names`).

**The behavior.** The contracts do not know what the chip should compute: test that with a table of inputs and outputs, as `TestBehavior` in `core_test.go` does for the gates, or by running a design, as `TestGuideChips` in `guide_test.go` does for these two chips.

## 4. Use it

```
$ mhdl chips PopCount
PopCount<N>                                        library core
  y = the number of 1 bits in x
  where 1 <= N <= 64
  in   x[N]
  out  y[clog2(N + 1)]
  is   combinational
  use  PopCount<8> pc(x <- total, y -> ones);
```

```mhdl
chip Sum {
    in clock clk;
    in       d[8], en, clr;
    out      total[8], ones[4];
    impl {
        Accumulator<8> acc(clk <- clk, d <- d, en <- en, clr <- clr, q -> total);
        PopCount<8>    pc(x <- total, y -> ones);
    }
}
```

`--allow PopCount` names it as any chip, and `--lib` takes or leaves its library.

**Then update:**

- the language spec: the chip's row in *Built-in chips*, and the number of chips;
- `vscode-extension/mhdl-vscode/syntaxes/mhdl.tmLanguage.json`: the `builtin-chips` list, so that the name highlights as a chip (then bump the extension's version);
- `examples/`: an example, if the chip deserves one, with its test spec.

## A new library

1. A package, `src/lib/NAME`, with `var Library = builtin.NewLibrary("NAME", ...)`.
2. One entry in `libraries`, in `src/compile/builtins.go`: `"NAME": NAME.Library`. `--lib NAME`, `mhdl chips --lib NAME` and the help of E010 ("in the NAME library, which --lib leaves out") follow from it.
3. To have it without `--lib`, add it to `defaultLibs`, next to `libraries`.
4. A `TestContracts` in the package: `func TestContracts(t *testing.T) { testkit.Check(t, Library) }`, and the library in the list of `TestBuiltinExamples`, which checks the examples.

An instruction-set library configures the generic engines of `core` rather than writing chips of its own: `mips.RegFile` is `core.NewRegFile` with register 0 hardwired, and `mips.ALU` is `core.NewALU` with the course's op table. A RISC-V library would do the same with `x0` and its own table.
