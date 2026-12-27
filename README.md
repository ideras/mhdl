# Mini-HDL

[![Check](https://github.com/ideras/mhdl/actions/workflows/check.yml/badge.svg)](https://github.com/ideras/mhdl/actions/workflows/check.yml)

Mini-HDL (MHDL) is a small structural hardware description language, plus a command-line simulator, for a Computer Organization course. A chip is defined by wiring other chips together, as in Nand2Tetris, with explicit directions (`pin <- signal`, `pin -> signal`), checked widths and generics, from Nand gates up to a single-cycle MIPS32 processor. Operators on signals and `select` write logic in one line, as shorthand for built-in chips. A chip with state declares its clock, `in clock clk;`, and connects it to every chip with state, as a schematic draws it; registers (`reg state[2];`) are written in clock blocks, `on rising clk { … }`. Arrays of signals (`wire q[8][32];`) and of registers (`reg r[32][32];`, a memory) are indexed at run time by a signal (`q[ra]`). A memory takes its power-on contents and the names of its cells from the design: `init table { 0x3F, 0x06, … }`, `names rf { "$zero", "$at", … }`. The tool, `mhdl`, checks a design, simulates it and grades it with JSON test specs, so an exam platform can use it without parsing text.

```mhdl
// Counts up by one at every clock edge while en is 1.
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

// Counts to LIMIT and holds.
chip CountTo<N = 8, LIMIT = 10> {
    in clock clk;
    out      count[N];
    impl {
        ${LIMIT:N} -> limit;
        Eq<N>      atLimit(a <- count, b <- limit, y -> done);
        Not        stop(x <- done, y -> en);
        Counter<N> c(clk <- clk, en <- en, count -> count);
    }
}
```

```text
$ mhdl run examples/core/counter/counter.hdl --top "CountTo<4, 5>" --table
cycle   count
0       0x0
1       0x1
2       0x2
3       0x3
4       0x4
5       0x5
mhdl run: stopped at a fixed point after 6 cycles (60 ns)
```

A waveform drives an input over time, as a test bench does: here `en` is 1 for the first five cycles.

```text
$ mhdl run examples/core/counter/counter.hdl --top Counter --drive 'en=0:1, 50ns:0' --table
cycle   en  count
0       1   0x00
1       1   0x01
2       1   0x02
3       1   0x03
4       1   0x04
5       0   0x05
mhdl run: stopped at a fixed point after 6 cycles (60 ns)
```

The worked example is a single-cycle MIPS32 CPU, built from chips; `examples/mips/cpu/behavioral.hdl` is the same CPU written with the behavioral constructs. Here the worked example runs a program, with each instruction disassembled by `mips-disasm`:

```text
$ mhdl run examples/mips/cpu/cpu.hdl std/mips.hdl --top Cpu \
      --load top.imem=examples/mips/cpu/programs/sum.hex \
      --load top.rf=examples/mips/cpu/programs/regs.hex \
      --view asm=mips-disasm --watch inst:asm --table
cycle   pc_out      pc          inst        aluY        regWrite  inst:asm
0       0x00400000  0x00400000  0x00851020  0x0000000c  1         add  $v0, $a0, $a1
1       0x00400004  0x00400004  0xaf820000  0x10010000  0         sw   $v0, 0($gp)
2       0x00400008  0x00400008  0x1000ffff  0x00000000  0         beq  $zero, $zero, -1
mhdl run: stopped at a fixed point after 3 cycles (30 ns)
```

## Install

Download the archive for your system from the [latest release](https://github.com/ideras/mhdl/releases/latest): Windows x64, Linux x64, or macOS (one binary for Apple Silicon and Intel). It holds `mhdl`, `mips-disasm` and the std folder; its `INSTALL.md` says how to put them on the `PATH`. The release also has the VS Code extension, `mhdl-VERSION.vsix`.

## Build

You need Go 1.27 or later and `make`. The tool has no other dependencies.

```bash
make                         # build/mhdl, build/mips-disasm and build/std
./build/mhdl help
```

| Target | What it does |
| --- | --- |
| `make` | builds `build/mhdl` and `build/mips-disasm`, and links `build/std` to the std folder |
| `make test` | `go vet`, a `gofmt` check and `go test` |
| `make examples` | builds, then runs every example with `examples/run_examples.sh` |
| `make check` | `test`, `examples` and `test-vscode`: everything to run before a commit |
| `make golden` | rewrites `examples/checks/*.golden` after a deliberate change to a message |
| `make install` | installs `mhdl` and `mips-disasm` in `PREFIX/bin` and the std folder in `PREFIX/share/mhdl/std` (default `PREFIX` is `/usr/local`) |
| `make uninstall` | removes what `make install` put in `PREFIX` |
| `make test-vscode` | runs the tests of the VS Code extension with `build/mhdl` (needs Node.js; `make check` runs them when Node.js is installed) |
| `make vsix` | packages the VS Code extension in `build/` (needs Node.js) |
| `make dist` | the release archives in `build/dist`: Linux and Windows x64, and on a Mac the universal macOS binary |
| `make clean` | removes `build/` |

To install without `sudo`, use a folder of your own: `make install PREFIX=~/.local`, with `~/.local/bin` in your `PATH`. With the default `PREFIX`, run `make` first, then `sudo make install`, which then builds nothing as root.

`mhdl version` prints the version of the build: the output of `git describe` when built with `make`.

**Changes and releases.** `main` takes changes only through pull requests, and the Check workflow tests each one on Linux, Windows and macOS. To publish a release, tag a commit of `main` and push the tag: `git tag v0.1.0 && git push origin v0.1.0`. The Release workflow tests it again, builds the archives and the VS Code extension, runs each archive, and publishes them with their checksums.

## Use

```text
mhdl check files...                  parse and check a design
mhdl run files... [--top NAME]       simulate a design
mhdl test [files...] --spec FILE     run a JSON test spec
mhdl chips [files...] [NAME]         list the chips a design can use, or describe one
mhdl graph files... [--top NAME]     draw a chip as a Graphviz (DOT) diagram
```

`mhdl help` lists every flag. `mhdl chips NAME` describes a chip, with a `use` line to copy into a design. In a terminal, diagnostics and `mhdl chips` are in colors; `--color never`, or the environment variable `NO_COLOR`, turns them off. `--table`, `--watch`, `--dump`, `--changes` and `--json` show what a run did, with the names of an `enum` where a signal is declared with one (`--enums` chooses names or numbers), and `--trace FILE` writes a VCD trace for GTKWave. `mhdl graph` draws one chip, one level deep, with each operator, `select` and register as the chip it becomes: `mhdl graph cpu.hdl --top Cpu -o cpu.dot`, then `dot -Tsvg cpu.dot -o cpu.svg` with [Graphviz](https://graphviz.org). Files named `std/NAME.hdl`, such as `std/mips.hdl`, are the reference chips of the std folder, which `mhdl` finds next to itself (`build/std`), in `../share/mhdl/std` from it, or in `$MHDL_STD`.

## Repository layout

| Folder | What it holds |
| --- | --- |
| `src/` | The Go sources: one module, `github.com/ideras/mhdl`. `src/cmd/mhdl` is the tool and `src/cmd/mips-disasm` the reference disassembler |
| `std/` | The reference chips written in MHDL: `core.hdl` and `mips.hdl` |
| `examples/` | Example circuits with their test specs, which double as the acceptance tests (see [examples/README.md](examples/README.md)) |
| `docs/` | The language spec, the component model and design proposals |
| `.github/workflows/` | `check.yml` tests every push and pull request on Linux, Windows and macOS; `release.yml` publishes a release when a version tag (`v0.1.0`) is pushed |
| `packaging/` | The `INSTALL.md` of the release archives, and the text of a release |
| `vscode-extension/` | The VS Code extension: syntax highlighting, and diagnostics from `mhdl check` as you save ([its README](vscode-extension/mhdl-vscode/README.md)). In this repository, `.vscode/settings.json` points it at `build/mhdl` |

## Documentation

- [Mini-HDL Language Specification](docs/language-spec.md): the language, the command line, test specs and diagnostics.
- [Mini-HDL Component Model](docs/component-model.md): how the built-in chips are written in Go, and their libraries.
- [Adding a built-in chip in Go](docs/guides/adding-a-chip.md): a new chip, with its pins, its state and its tests, and a new library.
- [Writing a view program](docs/guides/view-programs.md): the protocol of `--view`, for a disassembler or any other view of values.
- [Behavioral constructs](docs/proposals/behavioral-constructs.md): the design of operators, `select`, the explicit clock, `reg`, `init`, `names` and arrays (all built).

## License

MIT; see [LICENSE](LICENSE).
