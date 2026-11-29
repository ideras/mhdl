// The part of the extension that does not need VS Code: which files a check
// takes, running `mhdl check --json`, and reading its answer. extension.js
// turns the answer into diagnostics.
'use strict';

const cp = require('child_process');
const fs = require('fs');
const path = require('path');

// isStd reports whether a name is a file of the std folder, such as
// std/mips.hdl, which mhdl finds by itself.
function isStd(name) {
  return /^std\/[^/]+\.hdl$/.test(name);
}

// samePath compares two absolute paths; Windows paths ignore case.
function samePath(a, b) {
  return process.platform === 'win32' ? a.toLowerCase() === b.toLowerCase() : a === b;
}

// findSpec returns the first test spec (*.json, by name) in the folder of
// file whose "files" names it, or null. Its files, lib and allow are the
// design `mhdl test` checks, so the editor checks the same.
function findSpec(file) {
  const dir = path.dirname(file);
  let names;
  try {
    names = fs.readdirSync(dir).filter((n) => n.endsWith('.json')).sort();
  } catch {
    return null;
  }
  for (const name of names) {
    let spec;
    try {
      spec = JSON.parse(fs.readFileSync(path.join(dir, name), 'utf8'));
    } catch {
      continue;
    }
    if (!spec || !Array.isArray(spec.files)) {
      continue;
    }
    const files = spec.files.filter((f) => typeof f === 'string');
    if (files.some((f) => !isStd(f) && samePath(path.resolve(dir, f), file))) {
      return {
        path: path.join(dir, name),
        files: files.map((f) => (isStd(f) ? f : path.resolve(dir, f))),
        lib: Array.isArray(spec.lib) ? spec.lib.join(',') : '',
        allow: Array.isArray(spec.allow) ? spec.allow.join(',') : '',
      };
    }
  }
  return null;
}

// design returns the files, --lib and --allow of the check of file (an
// absolute path). settings are the extension's: files (more files, std
// names or paths from root), lib, allow and useSpecs.
function design(file, settings, root) {
  let files = [file];
  let lib = '';
  let allow = '';
  let spec = null;
  if (settings.useSpecs !== false) {
    spec = findSpec(file);
    if (spec) {
      files = spec.files;
      lib = spec.lib;
      allow = spec.allow;
    }
  }
  for (const f of settings.files || []) {
    const full = isStd(f) ? f : path.resolve(root || path.dirname(file), f);
    if (!files.includes(full)) {
      files.push(full);
    }
  }
  if (settings.lib) {
    lib = settings.lib;
  }
  if (settings.allow) {
    allow = settings.allow;
  }
  return { files, lib, allow, spec: spec ? spec.path : null };
}

// args returns the arguments of mhdl for a design.
function args(d) {
  const out = ['check', '--json'];
  if (d.lib) {
    out.push('--lib', d.lib);
  }
  if (d.allow) {
    out.push('--allow', d.allow);
  }
  return out.concat(d.files);
}

// program resolves the mhdl setting: a name on PATH, or a path, relative
// to root when it has a slash (or, on Windows, a backslash).
function program(setting, root) {
  const p = setting || 'mhdl';
  if ((p.includes('/') || p.includes('\\')) && !path.isAbsolute(p) && root) {
    return path.resolve(root, p);
  }
  return p;
}

// run checks a design and calls done with the result:
//   { problems: [{file, severity, line, col, endLine, endCol, code, message, help}] }
//   { usage: 'the message' }   mhdl could not check (exit code 4)
//   { missing: true }          the program does not exist
//   { failed: 'what happened' } anything else
// It returns the child process, so that a newer check can stop it.
function run(exe, d, cwd, done) {
  return cp.execFile(exe, args(d), { cwd, timeout: 20000, maxBuffer: 16 << 20 }, (err, stdout, stderr) => {
    if (err && err.code === 'ENOENT') {
      done({ missing: true });
      return;
    }
    if (err && err.killed) {
      done({ failed: 'stopped' });
      return;
    }
    const code = err ? err.code : 0;
    if (code === 0 || code === 2) {
      let doc;
      try {
        doc = JSON.parse(stdout);
      } catch {
        done({ failed: `mhdl printed no JSON: ${(stderr || stdout).trim()}` });
        return;
      }
      done({ problems: problems(doc, cwd) });
      return;
    }
    if (code === 4) {
      done({ usage: stderr.trim().replace(/^mhdl check: /, '') });
      return;
    }
    done({ failed: `mhdl exited with code ${code}: ${stderr.trim()}` });
  });
}

// problems reads the errors and warnings of `mhdl check --json`, with their
// files made absolute. Lines and columns start at 1.
function problems(doc, cwd) {
  const out = [];
  for (const [list, severity] of [[doc.errors, 'error'], [doc.warnings, 'warning']]) {
    for (const r of list || []) {
      const file = !r.file ? '' : isStd(r.file) ? r.file : path.resolve(cwd, r.file);
      out.push({
        file,
        severity,
        line: r.line || 1,
        col: r.col || 1,
        endLine: r.endLine || r.line || 1,
        endCol: r.endCol || (r.col || 1) + 1,
        code: r.code,
        message: r.message,
        help: r.help || '',
      });
    }
  }
  return out;
}

module.exports = { isStd, findSpec, design, args, program, run, problems };
