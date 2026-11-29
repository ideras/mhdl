// Mini-HDL for VS Code: diagnostics from `mhdl check`. A file is checked
// when it is opened and when it is saved, with the files of its design (a
// test spec next to it that names it, and the mhdl.files setting), and its
// errors and warnings are underlined, each with its help line.
'use strict';

const vscode = require('vscode');
const path = require('path');
const check = require('./check');

function activate(context) {
  const diagnostics = vscode.languages.createDiagnosticCollection('mhdl');
  const output = vscode.window.createOutputChannel('Mini-HDL');
  const running = new Map(); // file -> the child process of its check
  let warnedMissing = false;

  // lint checks one document and publishes the diagnostics of every file of
  // its design.
  function lint(doc) {
    if (doc.languageId !== 'mhdl' || doc.uri.scheme !== 'file') {
      return;
    }
    const file = doc.uri.fsPath;
    const folder = vscode.workspace.getWorkspaceFolder(doc.uri);
    const root = folder ? folder.uri.fsPath : path.dirname(file);
    const cfg = vscode.workspace.getConfiguration('mhdl', doc.uri);
    const settings = {
      files: cfg.get('files', []),
      lib: cfg.get('lib', ''),
      allow: cfg.get('allow', ''),
      useSpecs: cfg.get('useSpecs', true),
    };
    const d = check.design(file, settings, root);
    const exe = check.program(cfg.get('path', 'mhdl'), root);
    const prev = running.get(file);
    if (prev) {
      prev.kill();
    }
    output.appendLine(`${exe} ${check.args(d).join(' ')}${d.spec ? `   (the files of ${path.basename(d.spec)})` : ''}`);
    const child = check.run(exe, d, path.dirname(file), (result) => {
      if (running.get(file) === child) {
        running.delete(file);
      }
      if (result.failed === 'stopped') {
        return;
      }
      if (result.missing) {
        diagnostics.delete(doc.uri);
        if (!warnedMissing) {
          warnedMissing = true;
          vscode.window
            .showErrorMessage(`Mini-HDL: cannot run '${exe}'. Install mhdl, or set mhdl.path to it.`, 'Open Settings')
            .then((choice) => {
              if (choice === 'Open Settings') {
                vscode.commands.executeCommand('workbench.action.openSettings', 'mhdl.path');
              }
            });
        }
        return;
      }
      if (result.usage || result.failed) {
        // mhdl could not check, for instance a file of the design is
        // missing: say so at the top of the file.
        const msg = result.usage || result.failed;
        output.appendLine(`  ${msg}`);
        const diag = new vscode.Diagnostic(new vscode.Range(0, 0, 0, 0), `mhdl cannot check this file: ${msg}`,
          vscode.DiagnosticSeverity.Error);
        diag.source = 'mhdl';
        diagnostics.set(doc.uri, [diag]);
        return;
      }
      publish(d, result.problems);
    });
    running.set(file, child);
  }

  // publish sets the diagnostics of every file of the design, an empty list
  // for a file with none.
  function publish(d, problems) {
    const byFile = new Map();
    for (const f of d.files) {
      if (!check.isStd(f)) {
        byFile.set(f, []);
      }
    }
    for (const p of problems) {
      if (!byFile.has(p.file)) {
        continue; // a std file: it is part of the tool
      }
      byFile.get(p.file).push(diagnostic(p));
    }
    for (const [f, list] of byFile) {
      diagnostics.set(vscode.Uri.file(f), list);
    }
  }

  context.subscriptions.push(
    diagnostics,
    output,
    vscode.workspace.onDidOpenTextDocument(lint),
    vscode.workspace.onDidSaveTextDocument(lint),
    vscode.workspace.onDidCloseTextDocument((doc) => diagnostics.delete(doc.uri)),
    vscode.workspace.onDidChangeConfiguration((e) => {
      if (e.affectsConfiguration('mhdl')) {
        warnedMissing = false;
        vscode.workspace.textDocuments.forEach(lint);
      }
    }),
    vscode.commands.registerCommand('mhdl.check', () => {
      const editor = vscode.window.activeTextEditor;
      if (editor) {
        lint(editor.document);
      }
    }),
  );
  vscode.workspace.textDocuments.forEach(lint);
}

// diagnostic turns a problem into a VS Code diagnostic. Lines and columns
// start at 1 in mhdl and at 0 in VS Code; an empty span (a missing ';')
// marks one character.
function diagnostic(p) {
  let endLine = p.endLine - 1;
  let endCol = p.endCol - 1;
  if (endLine === p.line - 1 && endCol <= p.col - 1) {
    endCol = p.col;
  }
  const message = p.help ? `${p.message}\nhelp: ${p.help}` : p.message;
  const severity = p.severity === 'error' ? vscode.DiagnosticSeverity.Error : vscode.DiagnosticSeverity.Warning;
  const d = new vscode.Diagnostic(new vscode.Range(p.line - 1, p.col - 1, endLine, endCol), message, severity);
  d.source = 'mhdl';
  d.code = p.code;
  return d;
}

function deactivate() {}

module.exports = { activate, deactivate };
