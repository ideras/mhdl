#!/usr/bin/env bash
# Runs every example and compares the exit code, and for diagnostics the
# error or warning code, with what the language spec requires. Run it from
# the repository root, where `make examples` builds the programs and runs it:
#
#   make examples
#   MHDL=build/mhdl DISASM=build/mips-disasm examples/run_examples.sh
#
# Single quotes keep $gp, $t0, $zero and the other MIPS register names away
# from the shell, so SC2016 (no expansion inside single quotes) is intended.
# shellcheck disable=SC2016
set -u
MHDL=${MHDL:-build/mhdl}
pass=0
fail=0
TMP=$(mktemp -d)
trap 'rm -rf "$TMP"' EXIT

# expect EXIT [CODE | !CODE] -- MHDL_ARGS...
# CODE must appear in the output as [CODE]; !CODE must not appear.
expect() {
    local want=$1 code=""
    shift
    if [[ $1 != -- ]]; then code=$1; shift; fi
    shift
    local out got seen=1
    out=$("$MHDL" "$@" 2>&1)
    got=$?
    if [[ $code == !* ]]; then
        [[ $out != *"[${code#!}]"* ]] || seen=0
    elif [[ -n $code ]]; then
        [[ $out == *"[$code]"* ]] || seen=0
    fi
    if [[ $got -eq $want && $seen -eq 1 ]]; then
        pass=$((pass + 1)); echo "PASS  mhdl $*"
    else
        fail=$((fail + 1)); echo "FAIL  mhdl $*  (exit $got, want $want${code:+ with $code})"
        echo "$out" | sed 's/^/      /' | head -20
    fi
}

# shows EXIT TEXT -- MHDL_ARGS...
# The output must contain TEXT; with !TEXT, it must not.
shows() {
    local want=$1 text=$2 out got seen=1
    shift 3
    out=$("$MHDL" "$@" 2>&1)
    got=$?
    if [[ $text == !* ]]; then
        [[ $out != *"${text#!}"* ]] || seen=0
    else
        [[ $out == *"$text"* ]] || seen=0
    fi
    if [[ $got -eq $want && $seen -eq 1 ]]; then
        pass=$((pass + 1)); echo "PASS  mhdl $*"
    else
        fail=$((fail + 1)); echo "FAIL  mhdl $*  (exit $got, want $want; want ${text/#!/no } in the output)"
        echo "$out" | sed 's/^/      /' | head -20
    fi
}

# vcd FILE: GTKWave reads the trace (checked only when vcd2fst is installed).
vcd() {
    if ! command -v vcd2fst >/dev/null; then
        echo "SKIP  vcd2fst $1 (GTKWave is not installed)"
    elif vcd2fst "$1" "$TMP/t.fst" >/dev/null 2>&1; then
        pass=$((pass + 1)); echo "PASS  vcd2fst $1"
    else
        fail=$((fail + 1)); echo "FAIL  vcd2fst $1"
    fi
}

# same FILE TEXT: the file holds exactly TEXT.
same() {
    if [[ $(cat "$1" 2>&1) == "$2" ]]; then
        pass=$((pass + 1)); echo "PASS  contents of ${1##*/}"
    else
        fail=$((fail + 1)); echo "FAIL  contents of ${1##*/}"
        sed 's/^/      /' "$1" | head -20
    fi
}

# gv FILE: Graphviz reads the diagram, without a warning (checked only when
# dot is installed).
gv() {
    if ! command -v dot >/dev/null; then
        echo "SKIP  dot $1 (Graphviz is not installed)"
    elif dot -Tsvg "$1" -o "$TMP/g.svg" 2>"$TMP/dot.err" && [[ ! -s $TMP/dot.err ]]; then
        pass=$((pass + 1)); echo "PASS  dot $1"
    else
        fail=$((fail + 1)); echo "FAIL  dot $1"
        sed 's/^/      /' "$TMP/dot.err" | head -20
    fi
}

C=examples/core
M=examples/mips
CPU=("$M/cpu/cpu.hdl" std/mips.hdl)
SEG=$C/sevenseg

echo "== help and version"
shows 0 'Commands:'                   -- help
shows 0 'mhdl '                       -- version

echo "== core"
expect 0      -- check $C/gates/gates.hdl --lib core --allow Nand
expect 2 E060 -- check $C/gates/gates.hdl $C/gates/gates_bench.hdl --lib core --allow Nand
for spec in gates/gates adders/adders parts/parts counter/counter counter/drive counter/countto shiftreg/shiftreg \
            sevenseg/sevenseg sevenseg/sevenseg_init memincrement/memincrement \
            behavioral/sevenseg_table behavioral/demux behavioral/minmax \
            behavioral/regcounter behavioral/traffic arrays/regfile8 arrays/sevenseg_rom arrays/dayname \
            pipeline/pipeline; do
    expect 0  -- test --spec $C/$spec.json
done
# arrays: a run-time index is a Mux to --allow; an index past the last
# element reads 0, and --strict stops the run; a ROM array dumps its cells
expect 0      -- check $C/arrays/arrays.hdl --lib core --top RegFile8 --allow Decoder,And,Reg,Mux
expect 2 E060 -- check $C/arrays/arrays.hdl --lib core --top RegFile8 --allow Decoder,And,Reg
expect 0      -- run $C/arrays/arrays.hdl --lib core --top DayName --set day=7 --cycles 0
expect 3      -- run $C/arrays/arrays.hdl --lib core --top DayName --set day=7 --cycles 0 --strict
shows 0 'table[10]  0x77'           -- run $C/arrays/arrays.hdl --lib core --top SevenSegRom --set digit=0xA --cycles 0 --dump top.table
# --set on a top input, --cycles 0 to settle a combinational chip once
expect 0      -- run $SEG/sevenseg.hdl --lib core --top SevenSeg --load top.table=$SEG/seg7.hex --set digit=0xA --cycles 0
# operators and select: the chips they stand for count under --allow
expect 0      -- run $C/behavioral/behavioral.hdl --top MinMax --set a=9 --set b=4 --cycles 0
expect 2 E060 -- check $C/behavioral/behavioral.hdl --lib core --allow Nand
# registers: a clock block, a hold, and the register as a one-cell memory by its name
shows 0 'after 11 cycles (110 ns)'   -- run $C/behavioral/registers.hdl --top TrafficLight \
                                         --drive 'rst=0:1, 1:0' --drive 'tick=4:1, 5:0, 9:1, 10:0'
shows 0 'top.value: 0x03'            -- run $C/behavioral/registers.hdl --top RegCounter --drive 'en=0:1, 3:0' --dump top.value
expect 2 E060 -- check $C/behavioral/registers.hdl --lib core --allow Nand,Add,Mux
# an enum: names in tables, dumps and flags, numbers in JSON, --enums for the
# other way, and the names for GTKWave next to a trace
LIGHT=("$C/behavioral/registers.hdl" --top TrafficLight --drive 'tick=0:1')
shows 0 'top.state: 0x2  Red'        -- run "${LIGHT[@]}" --until state==Red --dump top.state
shows 0 '"top.state": "0x2"'         -- run "${LIGHT[@]}" --until state==Red --json
shows 0 '"top.state": "Red"'         -- run "${LIGHT[@]}" --until state==Red --json --enums names
shows 0 '!Yellow'                    -- run "${LIGHT[@]}" --until state==2 --watch state --table --enums numbers
shows 4 'its values are Green, Yellow, Red' -- run "${LIGHT[@]}" --until state==Blue
expect 0      -- run "${LIGHT[@]}" --until state==Red --trace "$TMP/light.vcd" --watch state
vcd "$TMP/light.vcd"
# a struct: a column, a cell and a trace variable for each field
PIPE=("$C/pipeline/pipeline.hdl" --lib core --drive 'valid=0:1, 3:0' --set a=200 --set b=100 --set limit=250 --cycles 6)
shows 0 's1.valid  s1.total  s1.limit' -- run "${PIPE[@]}" --table --watch s1
shows 0 'top.s1.total: 0x12c'        -- run "${PIPE[@]}" --until s1.valid==1 --dump top.s1
shows 0 '"result.value": "0xfa"'     -- run "${PIPE[@]}" --until result.valid==1 --watch top.result --json
shows 4 "did you mean 'total'?"      -- run "${PIPE[@]}" --until s1.totl==1
shows 4 "is a struct: give its fields" -- run "${PIPE[@]}" --until s1==1
expect 2 E060 -- check $C/pipeline/pipeline.hdl --lib core --allow Mux,Add,Lt
expect 0      -- run "${PIPE[@]}" --trace "$TMP/pipeline.vcd" --trace-all
vcd "$TMP/pipeline.vcd"
same "$TMP/light.vcd.Light.txt" $'0 Green\n1 Yellow\n2 Red'
# a value wider than the ROM's 7-bit cells
expect 4      -- run $SEG/sevenseg.hdl --lib core --top SevenSeg --load top.table=$SEG/seg7_bad.hex --cycles 0
# the clock: the tool drives it; a waveform drives an input, at the start of a cycle
shows 0 'after 6 cycles (60 ns)'     -- run $C/counter/counter.hdl --top Counter --drive 'en=0:1, 50ns:0'
shows 0 'after 6 cycles (3 ns)'      -- run $C/counter/counter.hdl --top Counter --drive 'en=0:1, 2.5ns:0' --period 500ps
shows 4 'is inside cycle 2'          -- run $C/counter/counter.hdl --top Counter --drive 'en=0:1, 25ns:0'
shows 4 "'clk' is the clock"         -- run $C/counter/counter.hdl --top Counter --set clk=1

echo "== mips"
for spec in control/control control/alucontrol alu/alu regfile/regfile regfile/toy regfile/mipsregs \
            cpu/sum cpu/steps cpu/aluops cpu/arraysum cpu/behavioral_sum cpu/behavioral_aluops cpu/behavioral_arraysum; do
    expect 0  -- test --spec $M/$spec.json
done
# a register file with names of its own, and a preset, from the design
shows 0 'r[7]  sp    0x7ff0'  -- run $M/regfile/toy.hdl --top ToyRegs --cycles 0 --dump top.rf
P=$M/cpu/programs
expect 0      -- run "${CPU[@]}" --top Cpu --load top.imem=$P/sum.hex --load top.rf=$P/regs.hex --dump top.rf
# cpu.hdl presets $gp with init, and names its registers: the dump shows $gp
shows 0 '$gp    0x10010000' -- run "${CPU[@]}" --top Cpu --load top.imem=$P/arraysum.hex --load top.dmem=$P/arraysum-data.hex \
                     --dump top.dmem@0x10010000:6 --dump top.rf
expect 4      -- run "${CPU[@]}" --top Cpu --load top.imem=$P/sum.hex --load top.nothing=$P/regs.hex
# the behavioral CPU: a reset in cycle 0, and its register file a register
# array, whose cells its own path names (top.rf[$a0], not top.rf.r[$a0])
BCPU=$M/cpu/behavioral.hdl
shows 0 'rf[2]  $v0  0x0000000c' -- run $BCPU --top BehavioralCpu --load top.imem=$P/sum.hex --drive 'rst=0:1, 1:0' \
                     --set 'top.rf[$a0]=5' --set 'top.rf[$a1]=7' --dump 'top.rf@2:4'
expect 0      -- run $BCPU --top BehavioralCpu --load top.imem=$P/arraysum.hex --load top.dmem=$P/arraysum-data.hex \
                     --drive 'rst=0:1, 1:0' --watch 'top.rf[$t*]' --changes --trace "$TMP/behavioral.vcd"
vcd "$TMP/behavioral.vcd"
# --strict checks only the accesses the circuit asks for: with $gp preset, every
# lw and sw is inside DataMem, and the ALU results that reach dmem.addr on other
# instructions do not count (re is 0) ...
expect 0      -- run "${CPU[@]}" --top Cpu --load top.imem=$P/arraysum.hex --load top.dmem=$P/arraysum-data.hex --strict
# ... but --set overrides the design's init (the quotes keep $gp and [ ] from
# the shell): with $gp at 0, the first lw reads address 0, a runtime error
expect 3      -- run "${CPU[@]}" --top Cpu --load top.imem=$P/arraysum.hex --load top.dmem=$P/arraysum-data.hex --strict \
                     --set 'top.rf.r[$gp]=0'
expect 2 E010 -- check "${CPU[@]}" --lib core

echo "== the std folder"
# From another directory, std/mips.hdl is the file of the std folder next to
# mhdl (or in $MHDL_STD); --no-std leaves the folder out.
ROOT=$PWD
SAVED=$MHDL
MHDL=$(realpath "$(command -v "$MHDL")")
pushd "$TMP" >/dev/null || exit 1
expect 0      -- check "$ROOT/$M/cpu/cpu.hdl" std/mips.hdl
expect 0      -- test --spec "$ROOT/$M/cpu/sum.json"
expect 4      -- check "$ROOT/$M/cpu/cpu.hdl" std/mips.hdl --no-std
popd >/dev/null || exit 1
MHDL=$SAVED

echo "== mhdl chips"
shows 0 'std/mips.hdl'                -- chips
shows 0 'Lt<N, SIGNED = 0>'           -- chips --lib core
shows 0 '!library mips'               -- chips --lib core
shows 0 'sampled at the clock edge'   -- chips RegFile
shows 0 'use  Add<32> pcInc(a <- pc'   -- chips Add
shows 0 'in   clock clk'              -- chips Reg
shows 0 'the read enable of DataMem'  -- chips MipsControl
shows 4 "did you mean 'RegFile'?"     -- chips Regfile
shows 4 'which --lib leaves out'      -- chips RegFile --lib core
shows 0 'RippleAdder<N = 32>'         -- chips $C/adders/adders.hdl
shows 0 'Result '                     -- chips AddLimit $C/pipeline/pipeline.hdl

echo "== mhdl graph"
# one chip, one level deep: user chips are boxes, constructs the boxes of their chips
shows 0 'digraph "FullAdder"'         -- graph $C/adders/adders.hdl --top FullAdder
shows 0 '<b>fa[7]</b>'                -- graph $C/adders/adders.hdl --top 'RippleAdder<8>'
shows 0 'RAM, 32 × 32 bits'           -- graph $M/cpu/behavioral.hdl
shows 0 "6'h23: aluSrc, memToReg, regWrite, memRead"  -- graph $M/cpu/behavioral.hdl
expect 0      -- graph $M/cpu/behavioral.hdl -o "$TMP/behavioral.dot"
gv "$TMP/behavioral.dot"
expect 0      -- graph "${CPU[@]}" --top Cpu -o "$TMP/cpu.dot"
gv "$TMP/cpu.dot"
expect 0      -- graph $C/arrays/arrays.hdl --top RegFile8 -o "$TMP/regfile8.dot"
gv "$TMP/regfile8.dot"
expect 0      -- graph $C/behavioral/registers.hdl --top TrafficLight -o "$TMP/traffic.dot"
gv "$TMP/traffic.dot"
expect 2 E032 -- graph examples/checks/e032_unknown_name.hdl
# a register of a struct is one box, with a pin for each field
shows 0 'Reg, Sum'                    -- graph $C/pipeline/pipeline.hdl
expect 0      -- graph $C/pipeline/pipeline.hdl -o "$TMP/pipeline.dot"
gv "$TMP/pipeline.dot"
shows 4 'has no circuit to draw'      -- graph $C/adders/adders.hdl --top Add
shows 4 '--top is required'           -- graph $C/adders/adders.hdl

echo "== observing a run"
# --watch adds signals, pins and cells, with views; a path that matches nothing is W002
expect 0      -- run "${CPU[@]}" --top Cpu --load top.imem=$P/aluops.hex --table --watch 'aluY:signed,top.alu.*,top.rf.r[$t*]'
expect 0 W002 -- run "${CPU[@]}" --top Cpu --load top.imem=$P/aluops.hex --watch top.alu.carry
expect 0      -- run "${CPU[@]}" --top Cpu --load top.imem=$P/sum.hex --set 'top.rf.r[$a0]=5' --changes
expect 0      -- run "${CPU[@]}" --top Cpu --load top.imem=$P/sum.hex --set 'top.rf.r[$a0]=5' --json --changes
# traces for GTKWave: the default one with every register, everything, and a test's run
expect 0      -- run "${CPU[@]}" --top Cpu --load top.imem=$P/arraysum.hex --load top.dmem=$P/arraysum-data.hex \
                     --trace "$TMP/arraysum.vcd" --watch top.rf
vcd "$TMP/arraysum.vcd"
expect 0      -- run "${CPU[@]}" --top Cpu --load top.imem=$P/aluops.hex --trace "$TMP/all.vcd" --trace-all
vcd "$TMP/all.vcd"
expect 0      -- test --spec $M/cpu/sum.json --trace "$TMP/sum.vcd" --watch 'top.rf.r[$v0]'
vcd "$TMP/sum.vcd"
expect 0      -- test --spec $M/regfile/regfile.json --trace "$TMP/regfile.vcd" --watch top
vcd "$TMP/regfile.vcd"
# a period of 500 ps: a trace in picoseconds, with the clock under its name
expect 0      -- run $C/counter/counter.hdl --top Counter --drive 'en=0:1, 5:0' --period 500ps --trace "$TMP/fast.vcd"
vcd "$TMP/fast.vcd"

# --view: a program prints the values of a column or a dump; mips-disasm is
# the reference MIPS disassembler (make builds it in build/)
DISASM=${DISASM:-build/mips-disasm}
if [[ -x $DISASM ]]; then
    shows 0 'beq  $t0, $zero, 5'          -- run "${CPU[@]}" --top Cpu --load top.imem=$P/arraysum.hex --load top.dmem=$P/arraysum-data.hex \
                                              --view asm="$DISASM" --watch inst:asm --table
    shows 0 '0x1000fffa  beq  $zero, $zero, 0x0040000c' -- run "${CPU[@]}" --top Cpu --load top.imem=$P/arraysum.hex \
                                              --view asm="$DISASM" --cycles 0 --dump top.imem:asm@0x00400000:11
    shows 4 'unknown view' -- run "${CPU[@]}" --top Cpu --load top.imem=$P/sum.hex --watch inst:asm
else
    echo "SKIP  --view asm=$DISASM (build it with: make)"
fi
# the view program of docs/guides/view-programs.md, in Python: a column and a dump
PY=""
for py in python3 python; do
    if "$py" -c 'import sys' >/dev/null 2>&1; then PY=$py; break; fi
done
if [[ -n $PY ]]; then
    shows 0 'w[10]  0x77  A'            -- run $SEG/sevenseg.hdl --lib core --top SevenSeg --load top.table=$SEG/seg7.hex \
                                           --set digit=0xA --cycles 0 --view glyph="$PY examples/views/seg7.py" \
                                           --watch seg:glyph --dump top.table:glyph
else
    echo "SKIP  examples/views/seg7.py (Python is not installed)"
fi

echo "== checks"
# Each file runs the command it documents ("//   mhdl check FILE --allow Nand"),
# or "check FILE"; src/cmd/mhdl's TestGolden compares the full text of each.
for f in examples/checks/*.hdl; do
    want=$(sed -n 's|^// expect: \([A-Za-z0-9]*\).*|\1|p' "$f" | head -1)
    read -r -a cmd <<< "$(sed -n 's|^//   mhdl \(.*\)|\1|p' "$f" | head -1)"
    [[ ${#cmd[@]} -gt 0 ]] || cmd=(check "$f")
    case $want in
        ok) expect 0 -- "${cmd[@]}" ;;
        W*) expect 0 "$want" -- "${cmd[@]}" ;;
        *)  expect 2 "$want" -- "${cmd[@]}" ;;
    esac
done
expect 0      -- run examples/checks/ok_regfile_feedback.hdl --top RegFeedback --until 'top.t0==4'

echo "== hiding warnings"
WARN=(examples/checks/w003_shadow.hdl examples/checks/w001_unused_wire.hdl)
expect 0 W003   -- check "${WARN[@]}"
expect 0 W001   -- check "${WARN[@]}"
expect 0 '!W003' -- check "${WARN[@]}" -Wno-W003
expect 0 W001   -- check "${WARN[@]}" -Wno-W003
expect 0 '!W001' -- check "${WARN[@]}" -Wnone
expect 0 '!W003' -- check "${WARN[@]}" -Wnone

echo "== $pass passed, $fail failed"
[[ $fail -eq 0 ]]
