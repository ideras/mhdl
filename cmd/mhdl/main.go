// Command mhdl checks, simulates and tests Mini-HDL designs.
//
// This version implements "mhdl check", which parses the files and reports
// syntax errors (E001) and the literal errors the parser can see (E022,
// E023). Elaboration and the other checks come with the next stages.
package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"

	"github.com/ideras/mhdl/diag"
	"github.com/ideras/mhdl/parser"
	"github.com/ideras/mhdl/source"
)

// Exit codes from the language spec.
const (
	exitOK      = 0
	exitCompile = 2
	exitUsage   = 4
)

// maxErrors is how many errors the text output shows.
const maxErrors = 20

const usage = `usage: mhdl <command> [flags] [files...]

Commands:
  check files...   parse and check a design; print errors and warnings
  help             show this help

Flags for check:
  --json           print one JSON document instead of text
  -Wnone           hide every warning
  -Wno-CODE        hide one warning code, such as -Wno-W003 (can repeat)

Not implemented yet: mhdl run, mhdl test, mhdl chips, and the flags
--top, --lib and --allow. This version of check parses only.

Exit codes: 0 success, 2 compile error, 4 usage or I/O error.
`

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, usage)
		return exitUsage
	}
	switch cmd := args[0]; cmd {
	case "check":
		return check(args[1:], stdout, stderr)
	case "help", "-h", "--help":
		fmt.Fprint(stdout, usage)
		return exitOK
	case "run", "test", "chips":
		fmt.Fprintf(stderr, "mhdl: '%s' is not implemented yet\n", cmd)
		return exitUsage
	default:
		fmt.Fprintf(stderr, "mhdl: unknown command '%s'\n\n%s", cmd, usage)
		return exitUsage
	}
}

// options are the parsed flags of a command.
type options struct {
	json       bool
	noWarnings bool
	hidden     map[string]bool // warning codes hidden with -Wno-CODE
	files      []string
}

var warningCode = regexp.MustCompile(`^W[0-9]{3}$`)

// notYet are flags of the spec that this version does not implement.
var notYet = map[string]bool{"--top": true, "--lib": true, "--allow": true}

func parseFlags(args []string) (*options, error) {
	opts := &options{hidden: map[string]bool{}}
	flags := true
	for _, a := range args {
		name, _, _ := strings.Cut(a, "=")
		switch {
		case !flags || a == "-" || !strings.HasPrefix(a, "-"):
			opts.files = append(opts.files, a)
		case a == "--":
			flags = false
		case a == "--json":
			opts.json = true
		case a == "-Wnone":
			opts.noWarnings = true
		case strings.HasPrefix(a, "-Wno-"):
			code := strings.TrimPrefix(a, "-Wno-")
			if !warningCode.MatchString(code) {
				return nil, fmt.Errorf("'%s': only warnings can be hidden, by a code such as W003", a)
			}
			opts.hidden[code] = true
		case notYet[name]:
			return nil, fmt.Errorf("'%s' is not supported yet: this version of check parses only", name)
		default:
			return nil, fmt.Errorf("unknown flag '%s'", a)
		}
	}
	return opts, nil
}

func check(args []string, stdout, stderr io.Writer) int {
	opts, err := parseFlags(args)
	if err != nil {
		fmt.Fprintf(stderr, "mhdl check: %v\n", err)
		return exitUsage
	}
	if len(opts.files) == 0 {
		fmt.Fprintln(stderr, "mhdl check: no input files")
		return exitUsage
	}

	// Read every file first: a missing file is a usage error, not a
	// compile error, and nothing is checked.
	var files []*source.File
	ioFailed := false
	for _, name := range opts.files {
		src, err := os.ReadFile(name)
		if err != nil {
			fmt.Fprintf(stderr, "mhdl check: cannot read '%s': %v\n", name, unwrap(err))
			ioFailed = true
			continue
		}
		files = append(files, source.NewFile(name, src))
	}
	if ioFailed {
		return exitUsage
	}

	// Diagnostics in the order of the files on the command line.
	var all diag.List
	for _, f := range files {
		_, diags := parser.ParseFile(f)
		all = append(all, diags...)
	}
	var errs, warnings diag.List
	for _, d := range all {
		switch {
		case d.Severity == diag.Error:
			errs = append(errs, d)
		case !opts.noWarnings && !opts.hidden[d.Code]:
			warnings = append(warnings, d)
		}
	}

	if opts.json {
		writeJSON(stdout, errs, warnings)
	} else {
		writeText(stderr, all, opts)
	}
	if len(errs) > 0 {
		return exitCompile
	}
	return exitOK
}

// writeText prints the diagnostics in file order. After maxErrors errors it
// stops and says how many more there are.
func writeText(w io.Writer, all diag.List, opts *options) {
	shown, errors := 0, 0
	for _, d := range all {
		if d.Severity == diag.Warning {
			if opts.noWarnings || opts.hidden[d.Code] {
				continue
			}
		} else {
			errors++
			if shown == maxErrors {
				continue
			}
			shown++
		}
		diag.Write(w, d)
	}
	if errors > shown {
		fmt.Fprintf(w, "mhdl check: %d more errors not shown\n", errors-shown)
	}
}

type jsonResult struct {
	OK       bool          `json:"ok"`
	Errors   []diag.Record `json:"errors"`
	Warnings []diag.Record `json:"warnings"`
}

func writeJSON(w io.Writer, errs, warnings diag.List) {
	r := jsonResult{OK: len(errs) == 0, Errors: []diag.Record{}, Warnings: []diag.Record{}}
	for _, d := range errs {
		r.Errors = append(r.Errors, d.Record())
	}
	for _, d := range warnings {
		r.Warnings = append(r.Warnings, d.Record())
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	enc.Encode(r)
}

// unwrap returns the innermost error, so that "open x.hdl: no such file or
// directory" prints as "no such file or directory".
func unwrap(err error) error {
	if pe, ok := err.(*os.PathError); ok {
		return pe.Err
	}
	return err
}
