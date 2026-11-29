# Mini-HDL for VS Code

Syntax highlighting and basic editor support for Mini-HDL (MHDL), a small
structural hardware description language for computer organization courses,
from Nand gates up to a single-cycle MIPS32 processor.

## Features

- Highlighting for chips, generics, `in` / `out` / `wire` / `const`, the clock
  line `in clock clk;`, `reg` lines and `on rising clk { ... }` clock blocks, `for` / `if`,
  `select`, `init` and `names` statements with their cell names (`"$gp"`),
  sized, unsized (`'d1`, `'h3F`) and fill literals, compile-time values
  (`$LIMIT`, `${LIMIT}`, `${LIMIT:N}`), the operators on signals (`~ & | ^ + - ==`
  ...), and the `<-` / `->` connection arrows
- Built-in chips of the `core` and `mips` libraries (`Mux`, `ROM`, `RAM`, `RegFile`,
  `ALU`, ...) highlighted as classes; `clog2` as a function
- Line and block comments, bracket matching, auto-closing pairs, auto-indent

## File extensions

The extension registers `.mhdl` and `.hdl`. If the Nand2Tetris extension is also
installed, VS Code may pick it for `.hdl` files; use `.mhdl` to avoid the clash.

## Install

Extensions view, `...` menu, **Install from VSIX...**, then pick `mhdl-0.7.0.vsix`.
