# Installing Mini-HDL

This folder holds `mhdl`, the Mini-HDL tool, `mips-disasm`, the reference
MIPS disassembler for `--view`, and the `std` folder of reference chips
(`std/mips.hdl`). Keep them together: `mhdl` finds `std` next to itself.

## 1. Put the folder somewhere for good

Move the whole folder to a place you will not delete by mistake, such as
`C:\Tools\mhdl` on Windows or `~/tools/mhdl` on Linux and macOS.

## 2. Add it to the PATH

So that a terminal finds `mhdl` from any folder.

**Windows.** Start menu, search **environment variables**, open *Edit the
environment variables for your account*, select **Path**, **Edit**, **New**,
and paste the folder, such as `C:\Tools\mhdl`. Open a new terminal.

**Linux and macOS.** Add this line to `~/.bashrc` (bash) or `~/.zshrc` (zsh,
the default on macOS), with your folder, and open a new terminal:

```
export PATH="$HOME/tools/mhdl:$PATH"
```

## 3. The first run

```
mhdl version
mhdl chips
```

**macOS** blocks a program downloaded from the Internet that Apple has not
notarized: *"mhdl" cannot be opened because the developer cannot be
verified*. Allow the folder once, in a terminal:

```
xattr -dr com.apple.quarantine ~/tools/mhdl
```

or, after the warning, open *System Settings*, *Privacy & Security*, and
choose **Open Anyway**.

**Windows** may say *Windows protected your PC*: choose **More info**, then
**Run anyway**. In PowerShell, `Get-ChildItem C:\Tools\mhdl -Recurse |
Unblock-File` does the same for the whole folder.

## 4. VS Code

The Mini-HDL extension, `mhdl-VERSION.vsix` on the same release page,
highlights MHDL files and underlines the errors `mhdl check` finds when a
file is saved. In VS Code: Extensions view, `...` menu, **Install from
VSIX...**. It finds `mhdl` on the PATH.

## 5. Diagrams (optional)

`mhdl graph` draws a chip as a diagram for Graphviz. To see it as a picture,
install Graphviz from https://graphviz.org/download/ (on macOS, `brew
install graphviz`; on Ubuntu, `sudo apt install graphviz`), then:

```
mhdl graph design.hdl --top Chip -o chip.dot
dot -Tsvg chip.dot -o chip.svg
```

and open `chip.svg` in a web browser. Write the diagram with `-o`, not
with `>`: in PowerShell 5.1, `>` writes a file Graphviz cannot read.

## More

`mhdl help` lists every command and flag. The language, the tool and the
examples are at https://github.com/ideras/mhdl.
