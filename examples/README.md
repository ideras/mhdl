# MHDL examples

These circuits exercise the `core` and `mips` libraries of the language spec, and double as the acceptance tests of the implementation. Each example has a folder with its `.hdl` files, its test specs and its data. Each `.hdl` file starts with the command that runs it, and each test spec lists its own design files (`files`). The MIPS examples use the reference chips of the std folder, `std/mips.hdl`, at the root of the repository. `run_examples.sh` runs everything and checks the exit codes, the diagnostic codes and some of the text. From the root of the repository:

```
make examples      # builds build/mhdl and build/mips-disasm, then runs examples/run_examples.sh
```

The script uses `build/mhdl` and `build/mips-disasm`; `MHDL=...` and `DISASM=...` choose other programs.

The machine code in `mips/cpu/programs/*.hex` was assembled and run on a reference model of the worked-example CPU, so its encodings, branch offsets and expected registers have been checked.

## Layout

| Folder | What it tests |
| --- | --- |
| `core/gates/` | `Not`, `And`, `Or`, `Xor` and `Mux` built from `Nand` only (`gates.hdl`, passes `--allow Nand`), next to the built-in gates (`gates_bench.hdl`, fails `--allow Nand` with E060). `NandMux` uses `wire s[N] <- {$N{sel}};` |
| `core/adders/` | `HalfAdder`, `FullAdder`, `RippleAdder<N>` (`for` + `if`), the recursive `OrTree<N>`, all checked against `Add` and `OrReduce` |
| `core/parts/` | `SignExt`, `ZeroExt`, `ShiftL`, `Decoder`, `Mux4`, `OrReduce`, `AndReduce`, `Eq`, and the same width changes written with slices, concatenation and repetition |
| `core/counter/` | `Counter` (a `Reg` in a loop, tested with `tick`) and `CountTo<N, LIMIT>`, which halts at the fixed point |
| `core/shiftreg/` | A chain of `DFF`s |
| `core/sevenseg/` | The generic `ROM` with 7-bit cells, loaded from `seg7.hex` |
| `core/memincrement/` | The generic `RAM` with `rd` feeding `wd` (pin timing), its read enable `re` tied to `true` |
| `../std/` | The reference chips: `std/core.hdl` (`HalfAdder`, `FullAdder`) and `std/mips.hdl` (`ALUControl`, `MipsControl`), named by `control/` and `cpu/` as `std/mips.hdl` |
| `mips/control/` | The control unit's 18 vectors, `memRead` included, run against `std/mips.hdl` |
| `mips/alu/`, `mips/regfile/` | The `ALU` op table and the `RegFile` as top chips, with no wrapper |
| `mips/cpu/` | The worked-example CPU and its programs: a function call with arguments preset by `init`, every ALU operation, and an array sum with `lw`, `sw` and a loop over the data at `$gp` |
| `checks/` | One file per diagnostic code or case (`// expect: E040`, `// expect: W003`), with the command that shows it (`//   mhdl check ...`) and the exact output in a `.golden` file next to it, plus `ok_*` files the checker must accept |

## Where each spec rule is tested

| Rule | Where |
| --- | --- |
| A loop through a chip input sampled at the edge is legal | `memincrement/`, `counter/`, `checks/ok_*`, the CPU's write-back path |
| A loop through a combinational input of a stateful chip is E040 | `checks/e040_regfile_loop.hdl` |
| `$NAME` and `${NAME}` take the pin's width; `${NAME:WIDTH}` has its own, which must match | `checks/ok_value_forms.hdl`, `counter/` (`$ONE`, `${LIMIT:N}`), `checks/e020_value_width.hdl` |
| A compile-time value must fit (E022); a bare parameter is E023 | `checks/e022_value_too_big.hdl`, `checks/e023_bare_parameter.hdl` |
| Concatenation and repetition; their parts need a width of their own (E020); a count must be at least 1 (E052) | `parts/`, `gates/` (`NandMux`), `checks/e020_concat_part.hdl`, `checks/e052_repeat_count.hdl` |
| A wire can be driven in its declaration | `gates/` (`NandMux`) |
| A `const` inside an `if` body is local to it | `OrTree` in `adders/` |
| A spec may name files outside its folder with `..`, inside the current directory | `TestPaths` in `src/spec/spec_test.go` |
| `std/mips.hdl` is the file of the std folder from any directory; a local file wins; `--no-std` leaves the folder out | `run_examples.sh` ("the std folder"), `TestStd` in `src/cmd/mhdl`, `TestStdFiles` in `src/spec` |
| A design that uses a std chip without naming its file is E010, with a help that names the file; writing it and naming the file too is E034 | `checks/e010_std_chip.hdl`, `checks/e034_std_chip.hdl` |
| `mhdl chips` lists the built-ins and std chips, `--lib` limits it, a name describes one chip, an unknown name suggests one | `run_examples.sh` ("mhdl chips") |
| A `//` block above `chip` and a comment after a port line are documentation | `std/*.hdl`, through `mhdl chips MipsControl` |
| `--view` prints a column or a dump through a program; `mips-disasm` matches MARS and the comments of the programs | `run_examples.sh` ("observing a run"), `src/cmd/mips-disasm` tests |
| Every diagnostic code prints the same text, caret and help line included | `checks/*.golden`, compared by `TestGolden` in `src/cmd/mhdl` (`make golden` rewrites them) |
| A user chip may replace a built-in (W003) | `checks/w003_shadow.hdl` |
| `-Wnone` hides every warning; `-Wno-W003` hides only W003 | `run_examples.sh` (`w003_shadow.hdl` with `w001_unused_wire.hdl`) |
| Load any memory by path, in its own cell width | `sevenseg/` (7-bit ROM), `mips/cpu/programs/regs.hex` (`@` is a register number) |
| In `.hex`, values are always hex; `@` addresses are decimal or `0x` | `sevenseg/seg7.hex`, `cpu/programs/regs.hex` (`@28`), `cpu/programs/arraysum-data.hex` (`@0x10010000`) |
| `RAM` and `DataMem` read only while `re` is 1; `MipsControl` drives it with `memRead` | `memincrement/`, `control/`, `cpu/` |
| `--strict` checks only the accesses the circuit asks for: a `lw` outside `DataMem` stops the run, the ALU results of other instructions do not | `run_examples.sh` (`arraysum.hex` with and without the `$gp` preset) |
| `--dump` prints a table with cell names and, for word memories, addresses | `run_examples.sh` (the CPU runs) |
| A value wider than the cell is an error | `sevenseg/seg7_bad.hex` in `run_examples.sh` (exit code 4) |
| `init` presets cells, also in chip tests | `regfile/`, `cpu/sum.json`, `cpu/arraysum.json` |
| `load` in chip tests | `sevenseg/` |
| `expect.state` by path, including a register as a one-cell memory | `counter/countto.json` (`top.c.r`), `cpu/sum.json` |
| Memories are named by path everywhere: `--load`, `--set`, `--dump`, `load`, `init`, `expect.state` | `cpu/*.json`, `run_examples.sh` |
| A built-in as the top chip; its memory is `top` | `alu/`, `regfile/` |
| Binary values in a spec | `control/` |
| `--set` on a top input or a memory cell | `run_examples.sh` (`SevenSeg`, the CPU's `$gp`) |
| An unknown memory path is exit code 4, and the message lists the memories | `run_examples.sh` (`top.nothing`) |
| `--watch` adds signals, pins and memory cells, with `*` patterns and the views `:dec` and `:signed`; a path that matches nothing is W002 | `run_examples.sh` ("observing a run") |
| `--changes` prints every cell the circuit writes, PC included | `run_examples.sh` ("observing a run") |
| `--trace` writes a VCD file that GTKWave reads, on `run` and on `test`; `--trace-all` records every signal and pin | `run_examples.sh` (each trace is read back with GTKWave's `vcd2fst` when it is installed) |
| `mhdl run --json` gives the final signals and state in the shape of `expect.state` | `run_examples.sh` ("observing a run") |
| `--lib core` hides the `mips` chips | `run_examples.sh` (E010 on the CPU) |
| `RegFile` register 0 is hardwired and writes land at the edge | `regfile/` |
| The memory budget is checked by `mhdl check` | `checks/e051_memory_budget.hdl` |
| Without `lui`, a `$gp` preset reaches `DataMem` | `cpu/sum.json`, `cpu/arraysum.json`, `cpu/programs/regs.hex` (`@28`), and the quoted `--set 'top.rf.r[$gp]=...'` in `run_examples.sh` |
