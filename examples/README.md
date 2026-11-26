# MHDL examples

These circuits exercise the `core` and `mips` libraries of the language spec. They were written before the implementation, so they also serve as its acceptance tests. Each `.hdl` file starts with the command that runs it. Each test spec lists its own design files (`files`) and expected results. `run_examples.sh` runs them all and checks the exit codes and diagnostic codes.

```
MHDL=./mhdl examples/run_examples.sh
```

The machine code in `mips/programs/*.hex` was assembled and run on a reference model of the worked-example CPU, so the encodings, branch offsets and expected registers have been checked. The `.hdl` files have not been run, because no implementation exists yet.

## Layout

| Path | What it tests |
| --- | --- |
| `core/gates.hdl` | `Not`, `And`, `Or`, `Xor` and `Mux` built from `Nand` only, generic `N`, a `for` loop. Passes `--allow Nand` |
| `core/gates_bench.hdl`, `gates.json` | The Nand-built gates next to the built-in gates; fails `--allow Nand` with E060 |
| `core/adders.hdl`, `adders.json` | `HalfAdder`, `FullAdder`, `RippleAdder<N>` (`for` + `if`), the recursive `OrTree<N>`, all checked against `Add` and `OrReduce` |
| `core/parts.hdl`, `parts.json` | `SignExt`, `ZeroExt`, `ShiftL`, `Decoder`, `Mux4`, `OrReduce`, `AndReduce`, `Eq`, `Split`, `Merge`, fill literals |
| `core/sequential.hdl`, `counter.json`, `shiftreg.json`, `countto.json` | `Reg` and `DFF` in feedback loops, `tick`, compile-time values, and `CountTo<N, LIMIT>`, which halts at the fixed point |
| `core/memories.hdl`, `sevenseg.json`, `memincrement.json` | Generic `ROM` (7-bit cells, loaded from `data/seg7.hex`) and `RAM` with `rd` feeding `wd` (pin timing) |
| `mips/control.hdl`, `control.json` | `ALUControl` and `MipsControl` from core chips; candidates for `std/mips.hdl` |
| `mips/cpu.hdl` | The worked-example CPU, unchanged. It has no `lui`, so every test presets `$gp` |
| `mips/alu.json`, `regfile.json` | The `ALU` op table and the `RegFile` as top chips, with no wrapper |
| `mips/sum.json`, `aluops.json`, `arraysum.json`, `programs/` | Programs on the CPU: a function call with arguments preset by `init`, every ALU operation, and an array sum with `lw`, `sw` and a loop over the data at `$gp` |
| `checks/` | One file per diagnostic (`// expect: E040`, `// expect: W003`), plus `ok_*` files the checker must accept |

## Where each spec rule is tested

| Rule | Where |
| --- | --- |
| A loop through a chip input sampled at the edge is legal | `MemIncrement`, `Counter`, `checks/ok_*`, the CPU's write-back path |
| A loop through a combinational input of a stateful chip is E040 | `checks/e040_regfile_loop.hdl` |
| `$NAME` and `${NAME}` take the pin's width; `${NAME:WIDTH}` has its own, which must match | `checks/ok_value_forms.hdl` (all three forms), `Counter` (`$ONE`), `CountTo` (`${LIMIT:N}`), `checks/e020_value_width.hdl` |
| A compile-time value must fit (E022); a bare parameter is E023 | `checks/e022_value_too_big.hdl`, `checks/e023_bare_parameter.hdl` |
| A `const` inside an `if` body is local to it | `OrTree` in `core/adders.hdl` |
| A user chip may replace a built-in (W003) | `checks/w003_shadow.hdl` |
| `-Wnone` hides every warning; `-Wno-W003` hides only W003 | `run_examples.sh` (`w003_shadow.hdl` with `w001_unused_wire.hdl`) |
| Load any memory by path, in its own cell width | `sevenseg.json` (7-bit ROM), `programs/regs.hex` (`@` is a register number) |
| A value wider than the cell is an error | `data/seg7_bad.hex` in `run_examples.sh` (exit code 4) |
| `init` presets cells, also in chip tests | `regfile.json`, `sum.json`, `arraysum.json` |
| `load` in chip tests | `sevenseg.json` |
| `expect.state` by path, including a register as a one-cell memory | `countto.json` (`top.c.r`), `sum.json` |
| Role shortcuts `rom`, `ram`, `regs`, `mem` | `aluops.json`, `arraysum.json` |
| A built-in as the top chip; its memory is `top` | `alu.json`, `regfile.json` |
| `files` and `lib` keys in a spec | every spec |
| Binary values in a spec | `control.json` |
| `--set` on a top input | `run_examples.sh` (`SevenSeg`) |
| A shortcut that matches nothing, an unknown memory path | `run_examples.sh` (exit code 4) |
| `--lib core` hides the `mips` chips | `run_examples.sh` (E010 on the CPU) |
| `RegFile` register 0 is hardwired and writes land at the edge | `regfile.json` |
| The memory budget is checked by `mhdl check` | `checks/e051_memory_budget.hdl` |
| Without `lui`, a `$gp` preset reaches `DataMem` | `sum.json`, `arraysum.json`, `programs/regs.hex` (`@28`), and the quoted `--set 'top.rf.r[$gp]=...'` in `run_examples.sh` |
