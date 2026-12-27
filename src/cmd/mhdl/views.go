package main

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"math"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/ideras/mhdl/builtin"
	"github.com/ideras/mhdl/elab"
	"github.com/ideras/mhdl/sim"
)

// view sets how a value prints in a table: hex (the default), dec, signed,
// or the text a --view program gives. A signal declared with an enum prints
// its names, unless it has a view: ":hex" is one only for such a signal. JSON
// and traces always carry the bits.
type view struct {
	name   string     // "" for hex, or for the names of enum
	filter *filter    // the program of a --view, while it runs
	enum   *elab.Enum // the names to print, or nil
}

const builtinViews = ":hex, :dec and :signed"

// viewName is the name a --view may take.
var viewName = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]*$`)

// splitView splits PATH:VIEW. The name is checked once every --view is
// known, since a --view may follow the --watch that uses it.
func splitView(s string) (path, name string) {
	i := strings.LastIndex(s, ":")
	if i < 0 {
		return s, ""
	}
	return s[:i], s[i+1:]
}

// checkView reports whether a view name is known: a view of mhdl, or one
// given with --view.
func (o *options) checkView(cmd, name string) error {
	switch {
	case name == "" || name == "hex" || name == "dec" || name == "signed" || o.views[name] != nil:
		return nil
	case cmd == "run":
		return fmt.Errorf("unknown view ':%s'; the views are %s, and those of a program, such as --view %s='python3 disasm.py'", name, builtinViews, name)
	}
	return fmt.Errorf("unknown view ':%s'; the views are %s", name, builtinViews)
}

// parseViewFlag reads --view NAME=COMMAND.
func (o *options) parseViewFlag(val string) error {
	name, command, ok := strings.Cut(val, "=")
	if !ok || name == "" {
		return fmt.Errorf("--view needs NAME=COMMAND, such as --view asm='python3 disasm.py'; got '%s'", val)
	}
	switch {
	case !viewName.MatchString(name):
		return fmt.Errorf("--view %s: a view name has letters, digits, '_' and '-', and starts with a letter", name)
	case name == "hex" || name == "dec" || name == "signed":
		return fmt.Errorf("--view %s: ':%s' is a view of mhdl; give the program another name", name, name)
	case o.views[name] != nil:
		return fmt.Errorf("--view %s is given twice", name)
	}
	words, err := splitCommand(command)
	if err != nil {
		return fmt.Errorf("--view %s: %v", name, err)
	}
	if len(words) == 0 {
		return fmt.Errorf("--view %s: no command after '='", name)
	}
	if o.views == nil {
		o.views = map[string][]string{}
	}
	o.views[name] = words
	return nil
}

// splitCommand splits a command into words at spaces. Quotes, '...' or
// "...", keep spaces inside a word; there are no escapes, so that Windows
// paths such as C:\tools\disasm.exe need no doubling.
func splitCommand(s string) ([]string, error) {
	var words []string
	var cur strings.Builder
	inWord := false
	var quote rune
	for _, r := range s {
		switch {
		case quote != 0 && r == quote:
			quote = 0
		case quote != 0:
			cur.WriteRune(r)
		case r == '\'' || r == '"':
			quote, inWord = r, true
		case r == ' ' || r == '\t':
			if inWord {
				words = append(words, cur.String())
				cur.Reset()
				inWord = false
			}
		default:
			cur.WriteRune(r)
			inWord = true
		}
	}
	if quote != 0 {
		return nil, fmt.Errorf("a %c is not closed", quote)
	}
	if inWord {
		words = append(words, cur.String())
	}
	return words, nil
}

func (v view) suffix() string {
	if v.name == "" {
		return ""
	}
	return ":" + v.name
}

// format writes x, a value of width bits. addr is the address of the cell
// in hex digits, for a dump, or "".
func (v view) format(x uint64, width int, addr string) string {
	switch {
	case v.filter != nil:
		return v.filter.format(x, width, addr)
	case v.name == "dec":
		return strconv.FormatUint(x, 10)
	case v.name == "signed":
		shift := 64 - width
		return strconv.FormatInt(int64(x<<shift)>>shift, 10)
	case v.name == "" && v.enum != nil:
		if name := v.enum.NameOf(x); name != "" {
			return name
		}
	}
	return sim.Format(x, width)
}

// filterWidth is the room a table keeps for the text of a program. Longer
// text pushes the rest of its row to the right.
const filterWidth = 24

// widest is the length of the longest text a value of width bits prints as.
func (v view) widest(width int) int {
	switch {
	case v.filter != nil:
		return filterWidth
	case v.name == "dec":
		return len(strconv.FormatUint(builtin.Mask(width), 10))
	case v.name == "signed":
		return len(strconv.FormatInt(math.MinInt64>>(64-width), 10))
	}
	n := len(sim.Format(0, width))
	if v.name == "" && v.enum != nil {
		for _, name := range v.enum.Names() {
			n = max(n, len(name))
		}
	}
	return n
}

// view returns the view of a name. Without the running program of a
// --view, which --json does not start, it prints in hex.
func (s *session) view(name string) view {
	return view{name: name, filter: s.filters[name]}
}

// startViews starts the program of every --view that a column or a dump
// prints with, so that a missing program is an error before the run.
func (s *session) startViews() error {
	used := map[string]bool{}
	for _, w := range s.opts.watches {
		used[w.view] = true
	}
	for _, d := range s.opts.dumps {
		used[d.view] = true
	}
	for _, name := range sortedKeys(s.opts.viewNames()) {
		if !used[name] {
			continue
		}
		f, err := startFilter(name, s.opts.views[name])
		if err != nil {
			return err
		}
		if s.filters == nil {
			s.filters = map[string]*filter{}
		}
		s.filters[name] = f
	}
	return nil
}

func (o *options) viewNames() map[string]string {
	names := map[string]string{}
	for n := range o.views {
		names[n] = ""
	}
	return names
}

// closeViews ends every program of a --view. It prints what the programs
// wrote to their standard error, and returns the first problem.
func (s *session) closeViews() error {
	var first error
	for _, name := range sortedKeys(s.opts.viewNames()) {
		if f := s.filters[name]; f != nil {
			if err := f.close(s.stderr); err != nil && first == nil {
				first = err
			}
		}
	}
	s.filters = nil
	return first
}

// viewTimeout is how long a --view program may take to answer one line.
var viewTimeout = 5 * time.Second

// filter is the program of a --view. For each value, mhdl writes one line:
// the value in hex digits, its width in bits, and, for a cell of a dump,
// the cell's address in hex digits ("20080005 32 00400000"). The program
// writes one line of text back. GTKWave's Translate Filter Process sends
// the same first word, so a program that reads whole lines and decodes the
// first word serves both; a GTKWave color prefix, as in "?red?xor", is
// dropped.
type filter struct {
	name   string
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	in     *bufio.Writer
	lines  chan string
	stderr bytes.Buffer
	err    error
	done   bool
	cache  map[string]string // a value always gives the same text
}

func startFilter(name string, words []string) (*filter, error) {
	f := &filter{name: name, lines: make(chan string, 1), cache: map[string]string{}}
	f.cmd = exec.Command(words[0], words[1:]...)
	f.cmd.Stderr = &f.stderr
	stdin, err := f.cmd.StdinPipe()
	if err != nil {
		return nil, fmt.Errorf("--view %s: %v", name, err)
	}
	stdout, err := f.cmd.StdoutPipe()
	if err != nil {
		return nil, fmt.Errorf("--view %s: %v", name, err)
	}
	if err := f.cmd.Start(); err != nil {
		return nil, fmt.Errorf("--view %s: cannot start '%s': %v", name, words[0], unwrapExec(err))
	}
	f.stdin, f.in = stdin, bufio.NewWriter(stdin)
	go func() {
		sc := bufio.NewScanner(stdout)
		sc.Buffer(make([]byte, 4096), 1<<20)
		for sc.Scan() {
			f.lines <- sc.Text()
		}
		close(f.lines)
	}()
	return f, nil
}

func unwrapExec(err error) error {
	if ee, ok := err.(*exec.Error); ok {
		return ee.Err
	}
	return unwrapPath(err)
}

var colorPrefix = regexp.MustCompile(`^\?[A-Za-z0-9 ]*\?`)

// format asks the program for the text of a value. After a problem, every
// value prints as "?", and close reports the problem.
func (f *filter) format(x uint64, width int, addr string) string {
	if f.err != nil {
		return "?"
	}
	req := fmt.Sprintf("%0*x %d", (width+3)/4, x, width)
	if addr != "" {
		req += " " + addr
	}
	if text, ok := f.cache[req]; ok {
		return text
	}
	_, err := f.in.WriteString(req + "\n")
	if err == nil {
		err = f.in.Flush()
	}
	if err != nil {
		return f.fail("cannot write to the program: %v", unwrapPath(err))
	}
	timer := time.NewTimer(viewTimeout)
	defer timer.Stop()
	select {
	case line, ok := <-f.lines:
		if !ok {
			return f.fail("the program stopped before it answered '%s'", req)
		}
		text := colorPrefix.ReplaceAllString(strings.TrimRight(line, "\r"), "")
		f.cache[req] = text
		return text
	case <-timer.C:
		return f.fail("the program gave no answer to '%s' in %v; it must write one line for each line it reads, and flush it", req, viewTimeout)
	}
}

func (f *filter) fail(format string, args ...any) string {
	f.err = fmt.Errorf("--view %s: %s", f.name, fmt.Sprintf(format, args...))
	f.cmd.Process.Kill()
	return "?"
}

// close ends the program: its input ends, and it has a moment to exit.
func (f *filter) close(stderr io.Writer) error {
	if f.done {
		return f.err
	}
	f.done = true
	f.stdin.Close()
	exited := make(chan error, 1)
	go func() { exited <- f.cmd.Wait() }()
	select {
	case <-exited:
	case <-time.After(2 * time.Second):
		f.cmd.Process.Kill()
		<-exited
	}
	if f.stderr.Len() > 0 {
		fmt.Fprintf(stderr, "mhdl run: the program of --view %s wrote:\n", f.name)
		stderr.Write(f.stderr.Bytes())
		if !bytes.HasSuffix(f.stderr.Bytes(), []byte("\n")) {
			fmt.Fprintln(stderr)
		}
	}
	return f.err
}
