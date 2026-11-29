// Tests of the check logic against the real mhdl of the repository (make
// builds it in build/): node --test vscode-extension/mhdl-vscode/test
'use strict';

const test = require('node:test');
const assert = require('node:assert');
const fs = require('fs');
const os = require('os');
const path = require('path');
const check = require('../src/check');

const repo = path.resolve(__dirname, '../../..');
const exe = process.env.MHDL || path.join(repo, 'build', process.platform === 'win32' ? 'mhdl.exe' : 'mhdl');
const ex = (p) => path.join(repo, 'examples', p);

function run(d, cwd) {
  return new Promise((resolve) => check.run(exe, d, cwd, resolve));
}

test('a spec next to the file gives the files, lib and allow of its design', () => {
  const cpu = ex('mips/cpu/cpu.hdl');
  const d = check.design(cpu, {}, repo);
  assert.deepStrictEqual(d.files, [cpu, 'std/mips.hdl']);
  assert.strictEqual(path.basename(d.spec), 'aluops.json');
  const arrays = check.design(ex('core/arrays/arrays.hdl'), {}, repo);
  assert.strictEqual(arrays.lib, 'core');
  assert.strictEqual(path.basename(arrays.spec), 'dayname.json');
});

test("a spec's allow applies in the editor", async () => {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'mhdl-ext-'));
  try {
    const file = path.join(dir, 'and2.hdl');
    fs.writeFileSync(file, 'chip And2 { in a, b; out y; impl { And g(a <- a, b <- b, y -> y); } }\n');
    fs.writeFileSync(path.join(dir, 'and2.json'), JSON.stringify({ kind: 'chip', top: 'And2', files: ['and2.hdl'], lib: ['core'], allow: ['Nand'], vectors: [] }));
    const d = check.design(file, {}, dir);
    assert.deepStrictEqual([d.lib, d.allow], ['core', 'Nand']);
    const r = await run(d, dir);
    assert.deepStrictEqual(r.problems.map((p) => p.code), ['E060']);
  } finally {
    fs.rmSync(dir, { recursive: true });
  }
});

test('the settings add files and override lib and allow', () => {
  const file = ex('mips/cpu/cpu.hdl');
  const d = check.design(file, { useSpecs: false, files: ['std/mips.hdl', 'examples/mips/regfile/toy.hdl'], lib: 'core,mips', allow: 'Mux' }, repo);
  assert.deepStrictEqual(d.files, [file, 'std/mips.hdl', ex('mips/regfile/toy.hdl')]);
  assert.deepStrictEqual(check.args(d).slice(0, 6), ['check', '--json', '--lib', 'core,mips', '--allow', 'Mux']);
  assert.strictEqual(check.program('build/mhdl', '/w'), path.resolve('/w', 'build/mhdl'));
  assert.strictEqual(check.program('mhdl', '/w'), 'mhdl');
});

test('a design that checks has no problems', async () => {
  const cpu = ex('mips/cpu/cpu.hdl');
  const r = await run(check.design(cpu, {}, repo), path.dirname(cpu));
  assert.deepStrictEqual(r, { problems: [] });
});

test('an error has its span, code and help; a warning is a warning', async () => {
  const file = ex('checks/e032_unknown_name.hdl');
  const r = await run(check.design(file, {}, repo), path.dirname(file));
  assert.deepStrictEqual(r.problems, [{
    file, severity: 'error', line: 7, col: 33, endLine: 7, endCol: 35,
    code: 'E032', message: "unknown name 'bb'", help: "did you mean 'b'?",
  }]);
  const w = ex('checks/w001_unused_wire.hdl');
  const rw = await run(check.design(w, {}, repo), path.dirname(w));
  assert.strictEqual(rw.problems.length, 1);
  assert.strictEqual(rw.problems[0].severity, 'warning');
  assert.strictEqual(rw.problems[0].code, 'W001');
});

test('a file mhdl cannot read, and a missing mhdl', async () => {
  const file = ex('mips/cpu/cpu.hdl');
  const r = await run(check.design(file, { useSpecs: false, files: ['nothing.hdl'] }, repo), path.dirname(file));
  assert.match(r.usage, /nothing\.hdl/);
  const m = await new Promise((resolve) => check.run('/no/such/mhdl', check.design(file, {}, repo), repo, resolve));
  assert.deepStrictEqual(m, { missing: true });
});
