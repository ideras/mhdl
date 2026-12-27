// Package elab turns parsed chips into a flat netlist of built-in chips, and
// checks the design on the way.
//
// Each chip is elaborated once for each distinct set of parameter values (a
// chip type, such as RippleAdder<8>): generics, const, for and if are
// resolved, and the chip's names, connections, widths and drivers are
// checked. Errors are therefore reported once per chip type, however many
// instances it has. Netlist then flattens a top chip into built-in instances
// and copies between signals, and finds combinational loops, which can cross
// chip boundaries.
package elab

import (
	"fmt"
	"math"
	"path/filepath"
	"slices"
	"strings"

	"github.com/ideras/mhdl/ast"
	"github.com/ideras/mhdl/builtin"
	"github.com/ideras/mhdl/diag"
	"github.com/ideras/mhdl/graph"
	"github.com/ideras/mhdl/parser"
	"github.com/ideras/mhdl/source"
	"github.com/ideras/mhdl/stdlib"
)

// Limits from the language spec.
const (
	MaxDepth     = 64
	MaxInstances = 100_000
)

// Options choose the built-in chips a design can use.
type Options struct {
	Libraries []*builtin.Library // in order; the first library with a name wins
	Allow     []string           // when not nil, the only built-in chips allowed (--allow)
	// Elsewhere says where a chip the design cannot use is, for the help of
	// E010: "the mips library, which --lib leaves out", or "std/mips.hdl".
	Elsewhere map[string]string
}

// Design holds the chips of every source file of one design.
type Design struct {
	opts        Options
	names       map[string]declared // the chips, the enums and the structs
	enums       map[string]*Enum
	structs     map[string]*Struct
	chips       map[string]*ast.Chip
	order       []*ast.Chip
	structOrder []*Struct
	builtins    map[string]*builtin.Spec
	allow       map[string]bool
	types       map[string]*chipType
	stack       []string // chip types being elaborated, outermost first
	diags       diag.Set
}

// New collects the chips, the enums and the structs of files. Two with one name are E034; a chip
// with the name of a built-in replaces it, with warning W003.
func New(files []*ast.File, opts Options) *Design {
	d := &Design{
		opts:     opts,
		names:    map[string]declared{},
		enums:    map[string]*Enum{},
		structs:  map[string]*Struct{},
		chips:    map[string]*ast.Chip{},
		builtins: map[string]*builtin.Spec{},
		types:    map[string]*chipType{},
	}
	for _, lib := range opts.Libraries {
		for _, s := range lib.Specs {
			if _, ok := d.builtins[s.Name]; !ok {
				d.builtins[s.Name] = s
			}
		}
	}
	if opts.Allow != nil {
		d.allow = map[string]bool{}
		for _, n := range opts.Allow {
			d.allow[n] = true
		}
	}
	for _, f := range files {
		enums, structs := f.Enums, f.Structs
		// In the order of the file, so that the second of two declarations
		// with one name gets the error.
		types := func(end int) {
			for {
				e := len(enums) > 0 && enums[0].At.Start < end
				s := len(structs) > 0 && structs[0].At.Start < end
				switch {
				case e && (!s || enums[0].At.Start < structs[0].At.Start):
					d.addEnum(enums[0])
					enums = enums[1:]
				case s:
					d.addStruct(structs[0])
					structs = structs[1:]
				default:
					return
				}
			}
		}
		for _, c := range f.Chips {
			types(c.At.Start)
			name := c.Name.Name
			if !d.define("chip", c.Name) {
				continue
			}
			d.chips[name] = c
			d.order = append(d.order, c)
			if _, ok := d.builtins[name]; ok {
				d.warnf("W003", c.Name.At, "chip '%s' in %s replaces the built-in %s",
					name, filepath.Base(c.Name.At.File.Name), name).
					WithHelp("rename it to keep the built-in, or hide this warning with -Wno-W003")
			}
		}
		types(math.MaxInt)
	}
	for _, st := range d.structOrder {
		d.layOut(st)
	}
	return d
}

// declared is a name of the top level of a file.
type declared struct {
	kind string // "chip", "enum", "struct"
	name *ast.Ident
}

// define declares a name at the top level of a file. The chips, the enums and the
// structs of a design share one set of names (E034).
func (d *Design) define(kind string, id *ast.Ident) bool {
	name, now := id.Name, declared{kind, id}
	prev, ok := d.names[name]
	if !ok {
		d.names[name] = now
		return true
	}
	where := fmt.Sprintf("line %d", prev.name.At.Position().Line)
	if prev.name.At.File != id.At.File {
		where = prev.name.At.Position().String()
	}
	as := func(x declared) string { // two kinds, a chip and an enum: say which is the other
		if prev.kind == kind {
			return ""
		}
		if x.kind == "enum" {
			return ", as an enum"
		}
		return ", as a " + x.kind
	}
	prevStd, std := stdlib.IsStd(prev.name.At.File.Name), stdlib.IsStd(id.At.File.Name)
	if prevStd == std {
		d.errorf("E034", id.At, "%s '%s' is already defined at %s%s", kind, name, where, as(prev)).
			WithHelp("rename one of them, or leave one of the files out")
		return false
	}
	// One is a std name: the error goes to the one the student wrote.
	own, other := prev, now
	if prevStd {
		own, other = now, prev
	}
	stdFile := other.name.At.File.Name
	d.errorf("E034", own.name.At, "%s '%s' is also defined in %s%s", own.kind, name, stdFile, as(other)).
		WithHelp("leave %s out to use your own %s, or rename yours", stdFile, name)
	return false
}

// Diagnostics returns every problem found so far, without duplicates.
func (d *Design) Diagnostics() diag.List { return d.diags.List }

// HasErrors reports whether any error has been found.
func (d *Design) HasErrors() bool { return d.diags.List.HasErrors() }

// DefaultTops returns the chips that `mhdl check` checks when it is given no
// --top: those whose generics all have defaults, in file order.
func (d *Design) DefaultTops() []string {
	var names []string
outer:
	for _, c := range d.order {
		for _, p := range c.Params {
			if p.Default == nil {
				continue outer
			}
		}
		names = append(names, c.Name.Name)
	}
	return names
}

// Chips returns the names of the user chips, in file order.
func (d *Design) Chips() []string {
	var names []string
	for _, c := range d.order {
		names = append(names, c.Name.Name)
	}
	return names
}

// UsageError is a problem with how the design was asked for, such as a --top
// that names no chip. The command line reports it with exit code 4.
type UsageError struct{ Msg string }

func (e *UsageError) Error() string { return e.Msg }

// Netlist elaborates the chip that top names, such as "Cpu" or
// "RippleAdder<8>", and flattens it. It returns nil when the design has
// errors; they are in Diagnostics.
func (d *Design) Netlist(top string) (*Netlist, error) {
	t, name, args, user, err := d.userTop(top)
	switch {
	case err != nil:
		return nil, err
	case user && t == nil:
		return nil, nil
	case user:
		return d.flatten(t), nil
	}
	if spec, ok := d.builtins[name.Name]; ok {
		if d.allow != nil && !d.allow[spec.Name] {
			d.errorf("E060", name.At, "'%s' is not allowed in this exercise", spec.Name).
				WithHelp("the built-in chips allowed here are: %s", d.allowList())
			return nil, nil
		}
		params, ok := d.bindBuiltin(spec, args, nil, name.At, d.errorf)
		if !ok {
			return nil, nil
		}
		widths, err := spec.PinWidths(params)
		if err != nil {
			d.errorf("E052", name.At, "%s: %v", top, err)
			return nil, nil
		}
		return builtinNetlist(top, spec, params, widths, name.At), nil
	}
	return nil, d.noChip(name.Name)
}

// Graph elaborates the user chip that top names, as Netlist does, and
// returns its diagram: the chip's ports, the chips inside it as boxes (a
// user chip is not opened) and the signals between them. It returns nil
// when the design has errors; they are in Diagnostics. A combinational loop
// is not an error here: the diagram is how to find it.
func (d *Design) Graph(top string) (*graph.Graph, error) {
	t, name, _, user, err := d.userTop(top)
	switch {
	case err != nil:
		return nil, err
	case user && t == nil:
		return nil, nil
	case user:
		return draw(t), nil
	}
	if _, ok := d.builtins[name.Name]; ok {
		return nil, &UsageError{fmt.Sprintf("'%s' is a built-in chip, whose behavior is written in Go: it has no circuit to draw; 'mhdl chips %s' lists its pins",
			name.Name, name.Name)}
	}
	return nil, d.noChip(name.Name)
}

// userTop finds the chip that a --top such as "RippleAdder<8>" names. For a
// user chip (user is true) it binds the generic arguments and elaborates
// the chip type; t is nil when that fails, and the errors are in
// Diagnostics. Otherwise name and args are what top gives, for a built-in.
func (d *Design) userTop(top string) (t *chipType, name *ast.Ident, args []*ast.GenericArg, user bool, err error) {
	name, args, diags := parser.ParseChipRef("--top", top)
	if len(diags) > 0 {
		return nil, nil, nil, false, &UsageError{fmt.Sprintf("bad top chip '%s': %s", top, diags[0].Message)}
	}
	chip, ok := d.chips[name.Name]
	if !ok {
		return nil, name, args, false, nil
	}
	params, ok := d.bindUser(chip, args, nil, name.At, d.errorf)
	if !ok {
		return nil, name, args, true, nil
	}
	if t = d.typeFor(chip, params, name.At); t == nil || !t.ok {
		return nil, name, args, true, nil
	}
	return t, name, args, true, nil
}

// noChip is the error of a --top that names no chip.
func (d *Design) noChip(name string) error {
	msg := fmt.Sprintf("no chip named '%s'", name)
	if s := Suggest(name, d.allNames()); s != "" {
		msg += fmt.Sprintf("; did you mean '%s'?", s)
	}
	return &UsageError{msg}
}

func (d *Design) allNames() []string {
	names := d.Chips()
	for n := range d.builtins {
		if _, user := d.chips[n]; !user {
			names = append(names, n)
		}
	}
	return names
}

type reportFunc func(code string, span source.Span, format string, args ...any) *diag.Diagnostic

func (d *Design) errorf(code string, span source.Span, format string, args ...any) *diag.Diagnostic {
	return d.diags.Add(diag.Errorf(code, span, format, args...))
}

func (d *Design) warnf(code string, span source.Span, format string, args ...any) *diag.Diagnostic {
	return d.diags.Add(diag.Warningf(code, span, format, args...))
}

// typeName returns the name of a chip type: "RippleAdder<8>", or the plain
// chip name when it has no parameters.
func typeName(chip *ast.Chip, params map[string]uint64) string {
	if len(chip.Params) == 0 {
		return chip.Name.Name
	}
	var vs []string
	for _, p := range chip.Params {
		vs = append(vs, fmt.Sprint(params[p.Name.Name]))
	}
	return chip.Name.Name + "<" + strings.Join(vs, ", ") + ">"
}

// typeFor returns the elaborated chip type for chip with params, elaborating
// it the first time. at is the instance that asks, for limit errors.
func (d *Design) typeFor(chip *ast.Chip, params map[string]uint64, at source.Span) *chipType {
	key := typeName(chip, params)
	for _, k := range d.stack {
		if k == key {
			d.errorf("E051", at, "chip %s instantiates itself with the same parameters", key).
				WithHelp("a chip may instantiate itself only with different parameters, and an 'if' must stop the recursion")
			return nil
		}
	}
	if t, ok := d.types[key]; ok {
		return t
	}
	if len(d.stack) >= MaxDepth {
		d.errorf("E051", at, "chips are nested more than %d deep (%s instantiates %s)", MaxDepth, d.stack[len(d.stack)-1], key).
			WithHelp("check that an 'if' stops the recursion")
		return nil
	}
	d.stack = append(d.stack, key)
	defer func() { d.stack = d.stack[:len(d.stack)-1] }()
	t := &chipType{name: key, chip: chip, params: params, byName: map[string]*signal{}}
	d.types[key] = t
	elaborate(d, t)
	return t
}

// param is a generic parameter of a user chip or a built-in chip.
type param struct {
	name     string
	required bool
	def      uint64   // built-in default
	defExpr  ast.Expr // user default
	check    func(uint64) error
}

func userParams(chip *ast.Chip) []param {
	var ps []param
	for _, p := range chip.Params {
		ps = append(ps, param{name: p.Name.Name, required: p.Default == nil, defExpr: p.Default})
	}
	return ps
}

func builtinParams(spec *builtin.Spec) []param {
	var ps []param
	for _, p := range spec.Params {
		ps = append(ps, param{name: p.Name, required: p.Required, def: p.Default, check: p.CheckRange})
	}
	return ps
}

func (d *Design) bindUser(chip *ast.Chip, args []*ast.GenericArg, sc *scope, at source.Span, report reportFunc) (map[string]uint64, bool) {
	return d.bind(chip.Name.Name, userParams(chip), args, sc, at, report)
}

// signature writes a chip with its parameters, as mhdl chips does:
// "Mux<N = 1>", "RippleAdder<N = 32>".
func signature(chip string, params []param) string {
	if len(params) == 0 {
		return chip
	}
	var ps []string
	for _, p := range params {
		switch {
		case p.defExpr != nil:
			ps = append(ps, p.name+" = "+ast.ExprString(p.defExpr))
		case p.required:
			ps = append(ps, p.name)
		default:
			ps = append(ps, fmt.Sprintf("%s = %d", p.name, p.def))
		}
	}
	return chip + "<" + strings.Join(ps, ", ") + ">"
}

// genericsHelp is the help of E050: the chip's parameters.
func genericsHelp(chip string, params []param) string {
	if len(params) == 0 {
		return fmt.Sprintf("%s has no generic parameters", chip)
	}
	return "the chip is " + signature(chip, params)
}

func (d *Design) bindBuiltin(spec *builtin.Spec, args []*ast.GenericArg, sc *scope, at source.Span, report reportFunc) (builtin.Params, bool) {
	vals, ok := d.bind(spec.Name, builtinParams(spec), args, sc, at, report)
	if !ok {
		return nil, false
	}
	p := builtin.Params(vals)
	if spec.Validate != nil {
		if err := spec.Validate(p); err != nil {
			report("E050", at, "%s: %v", spec.Name, err)
			return nil, false
		}
	}
	return p, true
}

// bind matches generic arguments to parameters: positional ones in order,
// named ones by name, then defaults. A user chip's default may use the
// parameters before it.
func (d *Design) bind(chip string, params []param, args []*ast.GenericArg, sc *scope, at source.Span, report reportFunc) (map[string]uint64, bool) {
	ok := true
	given := map[string]uint64{}
	argAt := map[string]source.Span{}
	pos := 0
	for _, a := range args {
		v, err := ast.Eval(a.Value, sc.fn())
		if err != nil {
			report(err.Code, err.Span, "%s", err.Msg)
			ok = false
			continue
		}
		var name string
		if a.Name != nil {
			name = a.Name.Name
			if !hasParam(params, name) {
				report("E050", a.Name.At, "chip %s has no parameter '%s'", chip, name).WithHelp("%s", genericsHelp(chip, params))
				ok = false
				continue
			}
		} else {
			if pos >= len(params) {
				report("E050", a.Value.Span(), "chip %s takes %s, got %d", chip, diag.Count(len(params), "generic argument"), len(args)).
					WithHelp("%s", genericsHelp(chip, params))
				return nil, false
			}
			name = params[pos].name
			pos++
		}
		if _, dup := given[name]; dup {
			report("E050", a.Span(), "parameter '%s' of chip %s is given twice", name, chip).
				WithHelp("give each parameter once; %s", genericsHelp(chip, params))
			ok = false
			continue
		}
		given[name], argAt[name] = v, a.Span()
	}
	if !ok {
		return nil, false
	}
	vals := map[string]uint64{}
	for _, p := range params {
		v, set := given[p.name]
		switch {
		case set:
		case p.defExpr != nil:
			def, err := ast.Eval(p.defExpr, func(n string) (uint64, bool) { x, ok := vals[n]; return x, ok })
			if err != nil {
				report(err.Code, err.Span, "default of '%s': %s", p.name, err.Msg)
				return nil, false
			}
			v = def
		case !p.required:
			v = p.def
		default:
			report("E050", at, "chip %s needs a value for '%s'", chip, p.name).
				WithHelp("%s; give '%s' a value, such as %s<%s = 8>", genericsHelp(chip, params), p.name, chip, p.name)
			return nil, false
		}
		if p.check != nil {
			if err := p.check(v); err != nil {
				span, isArg := argAt[p.name]
				if !isArg {
					span = at
				}
				report("E050", span, "%s: %v", chip, err).WithHelp("%s", genericsHelp(chip, params))
				return nil, false
			}
		}
		vals[p.name] = v
	}
	return vals, true
}

func hasParam(ps []param, name string) bool {
	for _, p := range ps {
		if p.name == name {
			return true
		}
	}
	return false
}

// thousands writes n with commas: 100,000.
func thousands(n int) string {
	s := fmt.Sprint(n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}

// Suggest returns the candidate closest to name, if it is close enough to
// be a typo, or "".
func Suggest(name string, candidates []string) string {
	candidates = slices.Sorted(slices.Values(candidates)) // ties go to the first name, whatever the map order
	best, bestD := "", 3
	for _, c := range candidates {
		if c == name {
			continue
		}
		if strings.EqualFold(c, name) {
			return c
		}
		if d := distance(strings.ToLower(name), strings.ToLower(c)); d < bestD && d < len(name) {
			best, bestD = c, d
		}
	}
	return best
}

// distance is the edit distance in which swapping two neighboring letters
// is one edit, the commonest typo ('Nnad' is one edit from 'Nand').
func distance(a, b string) int {
	d := make([][]int, len(a)+1)
	for i := range d {
		d[i] = make([]int, len(b)+1)
		d[i][0] = i
	}
	for j := range d[0] {
		d[0][j] = j
	}
	for i := 1; i <= len(a); i++ {
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			d[i][j] = min(d[i-1][j]+1, d[i][j-1]+1, d[i-1][j-1]+cost)
			if i > 1 && j > 1 && a[i-1] == b[j-2] && a[i-2] == b[j-1] {
				d[i][j] = min(d[i][j], d[i-2][j-2]+1)
			}
		}
	}
	return d[len(a)][len(b)]
}

// scope holds compile-time names: parameters, consts and loop variables.
type scope struct {
	parent *scope
	vals   map[string]uint64
	kinds  map[string]string
	loop   *ast.ForStmt // the 'for' whose variable this scope defines, if any
}

func (s *scope) child() *scope {
	return &scope{parent: s, vals: map[string]uint64{}, kinds: map[string]string{}}
}

// names returns every compile-time name in scope.
func (s *scope) names() []string {
	var names []string
	for ; s != nil; s = s.parent {
		for n := range s.vals {
			names = append(names, n)
		}
	}
	return names
}

func (s *scope) lookup(name string) (uint64, bool) {
	for ; s != nil; s = s.parent {
		if v, ok := s.vals[name]; ok {
			return v, true
		}
	}
	return 0, false
}

// owner returns the scope that defines name, nil when none does.
func (s *scope) owner(name string) *scope {
	for ; s != nil; s = s.parent {
		if _, ok := s.vals[name]; ok {
			return s
		}
	}
	return nil
}

func (s *scope) kind(name string) (string, bool) {
	for ; s != nil; s = s.parent {
		if k, ok := s.kinds[name]; ok {
			return k, true
		}
	}
	return "", false
}

func (s *scope) fn() ast.Scope { return s.lookup }
