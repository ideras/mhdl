// The extension in a stand-in for the VS Code API: opening a file publishes
// its diagnostics, with VS Code's positions (from 0), severities and help.
'use strict';

const test = require('node:test');
const assert = require('node:assert');
const Module = require('module');
const path = require('path');

const repo = path.resolve(__dirname, '../../..');

// A small fake of the parts of the vscode module the extension uses.
function fakeVscode() {
  const handlers = {};
  const on = (name) => (fn) => {
    handlers[name] = fn;
    return { dispose() {} };
  };
  const published = new Map();
  class Range {
    constructor(l1, c1, l2, c2) {
      Object.assign(this, { start: { line: l1, character: c1 }, end: { line: l2, character: c2 } });
    }
  }
  class Diagnostic {
    constructor(range, message, severity) {
      Object.assign(this, { range, message, severity });
    }
  }
  const settings = { path: process.env.MHDL || path.join(repo, 'build', process.platform === 'win32' ? 'mhdl.exe' : 'mhdl') };
  const vscode = {
    Range,
    Diagnostic,
    DiagnosticSeverity: { Error: 0, Warning: 1 },
    Uri: { file: (p) => ({ fsPath: p, scheme: 'file', toString: () => 'file://' + p }) },
    languages: {
      createDiagnosticCollection: () => ({
        set: (uri, list) => published.set(uri.fsPath, list),
        delete: (uri) => published.delete(uri.fsPath),
        dispose() {},
      }),
    },
    window: {
      createOutputChannel: () => ({ appendLine() {}, dispose() {} }),
      showErrorMessage: async () => undefined,
      activeTextEditor: undefined,
    },
    workspace: {
      textDocuments: [],
      getWorkspaceFolder: () => ({ uri: { fsPath: repo } }),
      getConfiguration: () => ({ get: (k, def) => (k in settings ? settings[k] : def) }),
      onDidOpenTextDocument: on('open'),
      onDidSaveTextDocument: on('save'),
      onDidCloseTextDocument: on('close'),
      onDidChangeConfiguration: on('config'),
    },
    commands: { registerCommand: () => ({ dispose() {} }), executeCommand() {} },
  };
  return { vscode, handlers, published };
}

async function waitFor(cond) {
  for (let i = 0; i < 200 && !cond(); i++) {
    await new Promise((r) => setTimeout(r, 25));
  }
  assert.ok(cond(), 'timed out');
}

test('opening a file publishes its diagnostics', async () => {
  const fake = fakeVscode();
  const load = Module._load;
  Module._load = function (request, ...rest) {
    return request === 'vscode' ? fake.vscode : load.call(this, request, ...rest);
  };
  let ext;
  try {
    ext = require('../src/extension');
  } finally {
    Module._load = load;
  }
  ext.activate({ subscriptions: [] });
  const doc = (p) => ({ languageId: 'mhdl', uri: fake.vscode.Uri.file(p) });

  const bad = path.join(repo, 'examples/checks/e032_unknown_name.hdl');
  fake.handlers.open(doc(bad));
  await waitFor(() => fake.published.has(bad));
  const [d] = fake.published.get(bad);
  assert.deepStrictEqual(JSON.parse(JSON.stringify(d.range)), { start: { line: 6, character: 32 }, end: { line: 6, character: 34 } });
  assert.strictEqual(d.message, "unknown name 'bb'\nhelp: did you mean 'b'?");
  assert.strictEqual(d.severity, 0);
  assert.strictEqual(d.code, 'E032');
  assert.strictEqual(d.source, 'mhdl');

  // A missing ';' is an empty span: it marks one character.
  const semi = path.join(repo, 'examples/checks/e001_missing_semicolon.hdl');
  fake.handlers.save(doc(semi));
  await waitFor(() => fake.published.has(semi));
  const [s] = fake.published.get(semi);
  assert.strictEqual(s.range.end.character, s.range.start.character + 1);

  // A design with no problems clears what was there; closing clears too.
  const cpu = path.join(repo, 'examples/mips/cpu/cpu.hdl');
  fake.published.set(cpu, ['old']);
  fake.handlers.save(doc(cpu));
  await waitFor(() => fake.published.get(cpu).length === 0);
  fake.handlers.close(doc(bad));
  assert.ok(!fake.published.has(bad));
});
