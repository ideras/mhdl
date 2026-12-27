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
| `core/counter/` | `Counter` (a `Reg` in a loop, tested with `tick`, and in `drive.json` with a waveform on `en`) and `CountTo<N, LIMIT>`, which halts at the fixed point. Both declare `in clock clk;` and pass it down |
| `core/shiftreg/` | A chain of `DFF`s |
| `core/sevenseg/` | The generic `ROM` with 7-bit cells: `SevenSeg` loaded from `seg7.hex`, and `SevenSegInit`, whose table is an `init` statement, with no file |
| `core/memincrement/` | The generic `RAM` with `rd` feeding `wd` (pin timing), its read enable `re` tied to `true` |
| `core/behavioral/` | Behavioral shorthand: `SevenSegTable` (the seven-segment ROM as a `select` table, with no file), `Demux4` (one `select` per output) and `MinMax<N>` (comparisons, `select` on one bit, `-`); in `registers.hdl`, `RegCounter<N>` (a register with a hold and a reset, tested with `tick`) and `TrafficLight` (its states an `enum`, a Moore machine, run with waveforms on `rst` and `tick`). The structural versions stay as the exercises |
| `core/pipeline/` | `AddLimit`, a pipeline of two stages whose registers are structs, with a stall (the hold arm), a flush (a bubble) and a struct as an output port. Its spec sets and checks structs by field and as objects of fields |
| `core/arrays/` | Arrays: `RegFile8` (the textbook register file from parts, a wire array driven by `Reg`s and read at `q[ra]`, which passes `--allow Decoder,And,Reg,Mux`), `SevenSegRom` (the seven-segment table as a register array that nothing writes: a ROM filled by `init`) and `DayName` (seven entries and a 3-bit index: day 7 reads 0, and `--strict` stops the run) |
| `../std/` | The reference chips: `std/core.hdl` (`HalfAdder`, `FullAdder`) and `std/mips.hdl` (`ALUControl`, `MipsControl`), named by `control/` and `cpu/` as `std/mips.hdl` |
| `mips/control/` | The control unit's 18 vectors, `memRead` included, run against `std/mips.hdl`; and `alucontrol.hdl`, the `ALUControl` of `std/mips.hdl` written as a nested `select` whose values are an `enum` of the op codes, with every `aluOp` and `funct` case |
| `mips/alu/`, `mips/regfile/` | The `ALU` op table and the `RegFile` as top chips, with no wrapper (so its registers have no names, and `regfile.json` uses their numbers); `regfile/toy.hdl`, the register file of a toy CPU, `RegFile<16, 8>` with names of its own (`zero` to `sp`) and `sp` preset by `init`; `regfile/mipsregs.hdl`, the MIPS register file written as a register array, tested with the vectors of `regfile.json`, by name |
| `mips/cpu/` | The worked-example CPU and its programs: a function call with arguments preset by a spec's `init`, every ALU operation, and an array sum with `lw`, `sw` and a loop over the data at `$gp`. `cpu.hdl` names its registers (`names rf`) and presets `$gp` (`init rf`) |
| `mips/cpu/behavioral.hdl` | The same CPU written with the behavioral constructs: `reg pc[32]` with a reset, the register file and both memories as register arrays (`BASE` and `STRIDE`), the control unit as `select` tables, one of them of a `Control` struct. Its specs, `behavioral_*.json`, are the other specs of `cpu/` with a reset in cycle 0, and expect the same results |
| `views/` | `seg7.py`, a view program in Python for `--view`: a seven-segment pattern shown as the digit it displays (see `docs/guides/view-programs.md`) |
| `checks/` | One file per diagnostic code or case (`// expect: E040`, `// expect: W003`), with the command that shows it (`//   mhdl check ...`) and the exact output in a `.golden` file next to it, plus `ok_*` files the checker must accept |

## Where each spec rule is tested

| Rule | Where |
| --- | --- |
| A loop through a chip input sampled at the edge is legal | `memincrement/`, `counter/`, `checks/ok_*`, the CPU's write-back path |
| A loop through a combinational input of a stateful chip is E040 | `checks/e040_regfile_loop.hdl` |
| A chip with state declares `in clock clk;` and connects it to every chip with state; the clock line has one name and no width (E001) | every design with state (`counter/`, `shiftreg/`, `memincrement/`, `cpu/`), `checks/e001_clock_line.hdl`, `TestClockPort` in `src/parser` |
| An unconnected clock pin is E013, with a help that writes the fix | `checks/e013_clock_not_connected.hdl` |
| Only the chip's clock drives a clock pin, the clock drives only clock pins, and a chip has one clock (E036); an unused clock is W001 | `checks/e036_*.hdl`, `checks/w001_unused_clock.hdl`, `TestClockErrors` in `src/elab` |
| The tool drives the top chip's clock: `--set`, `--drive`, `--until` and vectors cannot name it, and tables leave it out | `TestDriveAndPeriod` in `src/cmd/mhdl`, `TestDrive` in `src/spec`, `run_examples.sh` (`--set clk=1`) |
| A waveform changes an input at the start of a cycle, its times in order; the fixed-point stop waits for its last change | `counter/drive.json`, `run_examples.sh` (`--drive`), `TestInputs` in `src/sim`, `src/wave` tests |
| `--period` and a spec's `period` set the time of traces, waveforms and reports | `run_examples.sh` (`--period 500ps`, with a trace read back), `TestPeriod` in `src/trace` |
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
| `mhdl graph` draws one chip, one level deep: instances as boxes with their pins, each construct as the box of its chip (an operator its `core` chip, a `select` a multiplexer with its labels, a register its `Reg`, a register array its memory) with a dashed border, every box in the color of its family, concatenations as buses; a loop is drawn, not reported; Graphviz reads every diagram | `TestGraph*` in `src/elab` (`TestGraphFamilies`: every chip of `core` and `mips` has a family), `TestWriteDOT` in `src/graph`, `TestGraph` in `src/cmd/mhdl`, `run_examples.sh` ("mhdl graph", read back by `dot` when Graphviz is installed) |
| Every diagnostic code prints the same text, caret and help line included | `checks/*.golden`, compared by `TestGolden` in `src/cmd/mhdl` (`make golden` rewrites them) |
| A user chip may replace a built-in (W003) | `checks/w003_shadow.hdl` |
| Operators and `select` give what Go's arithmetic gives, at widths 1 to 64 | `TestOperators` and `TestSelect` in `src/sim` |
| Operands have one width (E020); an unsized literal takes the other operand's width and must fit (E022); a bare integer next to an operand is E023, whose help names that operand and writes the literal with its width (`4'd1`) | `checks/e020_operand_widths.hdl`, `checks/e022_unsized_too_big.hdl`, `checks/e023_bare_operand.hdl`, `checks/ok_expressions.hdl` |
| `&`, `\|` and `^` need parentheses next to each other, comparisons and arithmetic; signals have no shifts; an expression before `->` goes in parentheses (E001) | `checks/e001_mixed_operators.hdl`, `checks/e001_shift_operator.hdl`, `checks/e001_expression_arrow.hdl` |
| A `select` covers every value (E024), gives each label once (E035), and warns about a `_` nothing reaches (W004) | `checks/e024_select_not_covered.hdl`, `checks/e035_label_twice.hdl`, `checks/w004_unreachable_default.hdl` |
| `'1` as an operand of `+`, `-` or a comparison is W005 | `checks/w005_ones_as_number.hdl` |
| A register is declared after the ports and written in one statement of a clock block on the chip's clock (E037, E036); a register nothing writes is W006 | `checks/e037_*.hdl`, `checks/e036_block_not_clock.hdl`, `checks/w006_register_never_written.hdl`, `TestRegErrors` in `src/elab` |
| A hold arm, at any depth of nested `select`s, keeps the register's value and becomes its `Reg`'s enable | `behavioral/regcounter.json`, `behavioral/traffic.json`, `TestRegisters` in `src/sim` (random inputs against a model), `TestRegNetlist` in `src/elab` |
| A register is a one-cell memory under its own name: `--dump top.value`, `expect.state` | `behavioral/traffic.json` (`top.state`), `run_examples.sh` (`--dump top.value`) |
| `init` gives a memory its power-on contents, and `names` the names of its cells; a target that is not a memory is E053 or E054 | `sevenseg/` (`SevenSegInit`), `cpu/cpu.hdl`, `regfile/toy.hdl`, `checks/e053_*.hdl`, `checks/e054_*.hdl`, `TestMemErrors` in `src/elab`, `TestMemBuildErrors` in `src/sim` |
| A value in `init` fits its cell (E022) and has its width (E020); a list does not run past the memory (E053); names have a form (E054) | `checks/e022_init_value_too_big.hdl`, `checks/e053_past_the_end.hdl`, `checks/e054_name_reads_as_address.hdl` |
| A memory is named once in a design; an enclosing chip's `init` wins, cell by cell; `--set` and a spec's `init` win over the design's | `checks/e054_named_twice.hdl`, `TestMemApplied` in `src/sim`, `run_examples.sh` (`--set 'top.rf.r[$gp]=0'` under `--strict`) |
| A string outside `names` and `init` is E001 | `checks/e001_string_outside.hdl` |
| No built-in names its cells: a name the design does not give is an error that says so | `regfile/regfile.json` (register numbers), `TestRegFile` in `src/lib/mips`, the testkit contract |
| Wire arrays are signals, `q[0]` to `q[N-1]`; a compile-time index outside is E021; the array as a whole is E020; an array as a port is E001; too many elements is E052 | `arrays/`, `checks/e021_index_outside.hdl`, `checks/e001_array_port.hdl`, `checks/e052_array_size.hdl`, `TestArrayErrors` in `src/elab` |
| A run-time index picks a bit or an element, has exactly the bits it needs (E020), reads 0 past the last element and stops a `--strict` run there, counts as a `Mux`, and cannot be driven (E032) | `arrays/` (`RegFile8`, `DayName`), `checks/e020_index_width.hdl`, `checks/e032_runtime_target.hdl`, `TestArrays` and `TestIndexOutside` in `src/sim` |
| A register array is one memory, with a read port per index and one write port (E037 for a second), a hold arm as its write enable, `BASE` and `STRIDE` for its addresses, cells named by its own path, and `init`/`names`; one that nothing writes is a ROM | `regfile/mipsregs.hdl`, `arrays/` (`SevenSegRom`), `cpu/behavioral.hdl`, `checks/e037_array_two_writes.hdl`, `TestArrayNetlist` in `src/elab`, `TestMemArrays` in `src/sim` |
| The behavioral CPU gives the structural CPU's results on every program | `cpu/behavioral_*.json` (the expectations of `cpu/*.json`) |
| An enum's names and values are unique (E055), its values have its width (E020, E022), and it shares its names with the chips (E034) | `checks/e055_*.hdl`, `checks/e020_enum_value_width.hdl`, `checks/e022_enum_value_too_big.hdl`, `checks/e034_enum_and_chip.hdl`, `TestEnumErrors` in `src/elab` |
| An enum adds nothing to the netlist, and a typed signal is still a bus (E024 for a `select` that names every member but not every value) | `TestEnumNetlist` in `src/elab`, `checks/ok_enum.hdl`, `checks/e024_enum_not_covered.hdl` |
| Values of a typed signal are shown and read by name; `--enums` chooses; a trace has a filter file for GTKWave | `behavioral/traffic.json`, `run_examples.sh` (`--until state==Red`), `TestEnumNames` in `src/sim` |
| A struct is its fields, each a signal; a value gives every field once (E026), and only fields it has (E025); another struct is E027; one of more than 64 bits is not a bus (E052) | `checks/ok_struct.hdl`, `checks/e025_*.hdl`, `checks/e026_*.hdl`, `checks/e027_other_struct.hdl`, `checks/e052_struct_too_wide.hdl`, `TestStructErrors` in `src/elab` |
| A design with structs behaves as the same one written with plain signals | `TestStructPipeline` in `src/sim`, `cpu/behavioral_*.json` |
| A register of a struct is written whole or by field, holds, and is one box in a diagram; fields are watched, set and checked by path | `pipeline/pipeline.json`, `checks/e037_field_twice.hdl`, `TestStructRegisterBox` in `src/elab`, `TestStructPaths` in `src/sim`, `run_examples.sh` |
| A construct counts as the chips it stands for under `--allow` (E060); every construct that is not allowed is reported, one inside another too | `checks/e060_operator_not_allowed.hdl`, `checks/e060_nested_constructs.hdl`, `TestEveryConstructNotAllowed` in `src/elab`, `run_examples.sh` (`behavioral.hdl` with `--allow Nand`) |
| The `select` version of `ALUControl` matches the structural one | `mips/control/alucontrol.json` (the same 17 vectors pass on `std/mips.hdl`) |
| `-Wnone` hides every warning; `-Wno-W003` hides only W003 | `run_examples.sh` (`w003_shadow.hdl` with `w001_unused_wire.hdl`) |
| Load any memory by path, in its own cell width | `sevenseg/` (7-bit ROM), `mips/cpu/programs/regs.hex` (`@` is a register number) |
| In `.hex`, values are always hex; `@` addresses are decimal or `0x` | `sevenseg/seg7.hex`, `cpu/programs/regs.hex` (`@28`), `cpu/programs/arraysum-data.hex` (`@0x10010000`) |
| `RAM` and `DataMem` read only while `re` is 1; `MipsControl` drives it with `memRead` | `memincrement/`, `control/`, `cpu/` |
| `--strict` checks only the accesses the circuit asks for: a `lw` outside `DataMem` stops the run, the ALU results of other instructions do not | `run_examples.sh` (`arraysum.hex` with the design's `$gp`, and with `--set 'top.rf.r[$gp]=0'`) |
| `--dump` prints a table with cell names and, for word memories, addresses | `run_examples.sh` (the CPU runs) |
| A value wider than the cell is an error | `sevenseg/seg7_bad.hex` in `run_examples.sh` (exit code 4) |
| A spec's `init` presets cells, also in chip tests | `regfile/`, `regfile/toy.json` (by name), `cpu/sum.json` |
| `load` in chip tests | `sevenseg/` |
| A chip test that sets and checks registers and memory between instructions | `cpu/steps.json` |
| `expect.state` by path, including a register as a one-cell memory | `counter/countto.json` (`top.c.r`), `cpu/sum.json` |
| Memories are named by path everywhere: `--load`, `--set`, `--dump`, `load`, `init`, `expect.state` | `cpu/*.json`, `run_examples.sh` |
| A built-in as the top chip; its memory is `top` | `alu/`, `regfile/` |
| Binary values in a spec | `control/` |
| `--set` on a top input or a memory cell | `run_examples.sh` (`SevenSeg`, the CPU's `$a0` and `$gp`) |
| An unknown memory path is exit code 4, and the message lists the memories | `run_examples.sh` (`top.nothing`) |
| `--watch` adds signals, pins and memory cells, with `*` patterns and the views `:dec` and `:signed`; a path that matches nothing is W002 | `run_examples.sh` ("observing a run") |
| `--changes` prints every cell the circuit writes, PC included | `run_examples.sh` ("observing a run") |
| `--trace` writes a VCD file that GTKWave reads, on `run` and on `test`; `--trace-all` records every signal and pin | `run_examples.sh` (each trace is read back with GTKWave's `vcd2fst` when it is installed) |
| `mhdl run --json` gives the final signals and state in the shape of `expect.state` | `run_examples.sh` ("observing a run") |
| `--lib core` hides the `mips` chips | `run_examples.sh` (E010 on the CPU) |
| `RegFile` register 0 is hardwired and writes land at the edge | `regfile/` |
| The memory budget is checked by `mhdl check` | `checks/e051_memory_budget.hdl` |
| Without `lui`, a `$gp` preset reaches `DataMem` | `cpu/cpu.hdl` (`init rf { "$gp": 0x10010000 }`), so `cpu/sum.json` and `cpu/arraysum.json` preset nothing; `cpu/programs/regs.hex` (`@28`) is the same preset as a file |
