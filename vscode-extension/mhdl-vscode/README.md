# Mini-HDL for VS Code

Syntax highlighting and diagnostics for Mini-HDL (MHDL), a small structural
hardware description language for computer organization courses, from Nand
gates up to a single-cycle MIPS32 processor.

## Features

- **Diagnostics.** When an MHDL file is opened or saved, `mhdl check` checks
  it, and its errors and warnings are underlined where they are, with the
  code (`E032`) and the help line of the tool in the hover. They are also in
  the Problems panel. **Mini-HDL: Check This File** in the Command Palette
  checks again.
- Highlighting for chips, generics, `in` / `out` / `wire` / `const`, the clock
  line `in clock clk;`, `enum` and `struct` declarations, typed signals
  (`reg Light state;`), members (`$Light.Red`) and struct values
  (`Control { regDst: '1, _: '0 }`), `reg` lines and `on rising clk { ... }` clock blocks, `for` / `if`,
  `select`, `init` and `names` statements with their cell names (`"$gp"`),
  sized, unsized (`'d1`, `'h3F`) and fill literals, compile-time values
  (`$LIMIT`, `${LIMIT}`, `${LIMIT:N}`), the operators on signals (`~ & | ^ + - ==`
  ...), and the `<-` / `->` connection arrows
- Built-in chips of the `core` and `mips` libraries (`Mux`, `ROM`, `RAM`, `RegFile`,
  `ALU`, ...) highlighted as classes; `clog2` as a function
- Line and block comments, bracket matching, auto-closing pairs, auto-indent

## The files of a check

A design may take more than one file: the worked CPU needs `std/mips.hdl`,
where `MipsControl` is. A file is checked with:

1. the files, `lib` and `allow` of a **test spec** (`.json`) in its folder
   that names it in `"files"`, the first one by name, so the editor checks
   the design `mhdl test` runs, with the exercise's `--allow`;
2. the files of the `mhdl.files` setting, such as `std/mips.hdl`.

Diagnostics are saved files: a check reads the files on disk.

## Settings

| Setting | Default | What it does |
| --- | --- | --- |
| `mhdl.path` | `mhdl` | The `mhdl` program: a name on the `PATH`, or a path. A relative path with a `/` is read from the workspace folder: `build/mhdl` in the mhdl repository |
| `mhdl.files` | `[]` | More files to check with every MHDL file, such as `std/mips.hdl`. A `std/NAME.hdl` name is a file of the std folder of `mhdl`; other paths are read from the workspace folder |
| `mhdl.lib` | empty | The built-in libraries, as `--lib` takes them, such as `core` |
| `mhdl.allow` | empty | The only built-in chips a design may use, as `--allow` takes them, such as `Nand` |
| `mhdl.useSpecs` | `true` | Use a test spec next to the file, as above |

`mhdl.lib` and `mhdl.allow` override the test spec's. For a lab, the
instructor can give its folder a `.vscode/settings.json`:

```json
{ "mhdl.files": ["std/mips.hdl"] }
```

The **Mini-HDL** output channel shows each command the extension runs.

## File extensions

The extension registers `.mhdl` and `.hdl`. If the Nand2Tetris extension is also
installed, VS Code may pick it for `.hdl` files; use `.mhdl` to avoid the clash.

## Install

Extensions view, `...` menu, **Install from VSIX...**, then pick `mhdl-0.9.0.vsix`,
or from a terminal: `code --install-extension mhdl-0.9.0.vsix`. Diagnostics need
`mhdl` (`make install`, or set `mhdl.path`).

## Tests

`make test-vscode` in the mhdl repository runs the extension's tests with
Node.js: its checks against `build/mhdl`, and the extension in a stand-in for
the VS Code API.
