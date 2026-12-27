package elab

import (
	"fmt"
	"math"
	"sort"
	"strings"

	"github.com/ideras/mhdl/ast"
	"github.com/ideras/mhdl/builtin"
	"github.com/ideras/mhdl/diag"
	"github.com/ideras/mhdl/source"
)

// A chip type is a user chip elaborated with one set of parameter values.
type chipType struct {
	name    string // "RippleAdder<8>"
	chip    *ast.Chip
	params  map[string]uint64
	ports   []*signal // in declaration order
	signals []*signal // every signal of the chip, ports first
	byName  map[string]*signal
	insts   []*inst
	copies  []*copyOp
	probes  []probe
	mems    []*memStmt // init and names, in source order
	portsOK bool       // the ports are known, so instances can be checked against them
	ok      bool       // no errors here or in any chip it uses
}

type sigKind uint8

const (
	sigIn sigKind = iota
	sigOut
	sigWire
	sigImplicit // declared by being driven
	sigHidden   // the bus of a concatenation or repetition
	sigReg      // a register: "reg value[N];", written in a clock block
)

type signal struct {
	name    string
	width   int
	enum    *Enum // the type it is declared with, or nil
	kind    sigKind
	decl    source.Span
	used    bool            // read somewhere, or probed
	bad     bool            // its declaration had an error: skip checks that involve it
	clock   bool            // the chip's clock, "in clock clk;"
	written *ast.AssignStmt // a register: the statement of a clock block that writes it
	drivers []driver
	count   int       // an array: the number of elements; 0 for a single signal
	elems   []*signal // a wire array: its elements, q[0] to q[N-1], which are its signals
	elemOf  *signal   // an element of a wire array: the array
	mem     *regArray // a register array: its memory
}

type driver struct {
	lo, width int
	desc      string // for messages: "u1.y", "'r[20..0] <- b'"
	span      source.Span
}

// operand is a range of bits of a local signal, or a constant when sig is
// nil. For an output, a nil sig means the pin is not connected.
type operand struct {
	sig   *signal
	lo    int
	width int
	value uint64
	text  string // a constant: as the source writes it, for diagrams; "" when the tool makes it
}

// inst is an instance of a built-in chip (spec) or of a user chip (child).
type inst struct {
	label   string
	at      source.Span // the label, or the chip name when there is no label
	spec    *builtin.Spec
	params  builtin.Params
	child   *chipType
	inputs  []operand // in pin or port order, without the clock
	outputs []operand
	clock   operand  // what drives the clock pin, when the chip has one
	hidden  bool     // made by an operator or a select: it has no path of its own
	pins    []string // how a diagram names the inputs, when not by the chip's pins: a select's labels
}

// operands returns what each pin or port of the instance is connected to, in
// the order its chip declares them.
func (in *inst) operands() []operand {
	ops := make([]operand, 0, len(in.inputs)+len(in.outputs)+1)
	ii, oi := 0, 0
	add := func(clock, input bool) {
		switch {
		case clock:
			ops = append(ops, in.clock)
		case input:
			ops, ii = append(ops, in.inputs[ii]), ii+1
		default:
			ops, oi = append(ops, in.outputs[oi]), oi+1
		}
	}
	if in.spec != nil {
		for _, p := range in.spec.Pins {
			add(p.Clock, p.Dir == builtin.DirIn)
		}
		return ops
	}
	for _, p := range in.child.ports {
		add(p.clock, p.kind == sigIn)
	}
	return ops
}

// copyOp copies bits from src to dst: an assignment, or a part of a
// concatenation.
type copyOp struct {
	src, dst operand
	span     source.Span
	name     string // for loop messages
}

type probe struct {
	text string
	op   operand
}

// ctx holds the state of elaborating one chip type.
type ctx struct {
	d        *Design
	t        *chipType
	failed   bool
	ctNames  map[string]string // every compile-time name of the chip, with its kind
	labels   map[string]source.Span
	auto     map[string]int
	poisoned map[string]bool   // names a failed instance would have declared
	maxIdx   map[string]uint64 // every name's largest bit index, after 'for' is expanded
	idxWidth map[string]bound  // the bound of the loops whose variable indexes a name, "N"; none when they differ
	insts    []*pendInst
	assigns  []*pendAssign
	probes   [][]rRef
	hiddenN  map[string]int
	clock    *signal   // the chip's clock, or nil
	regs     []*signal // the registers, in declaration order
	arrays   []*signal // the register arrays
	mems     []*pendMem
	// bares holds the bare integers used as signals, each an E023 that is
	// reported where the width it should have is known; true once reported.
	bares map[source.Span]bareInt
}

type bareInt struct {
	v        rValue
	reported bool
}

type pinInfo struct {
	name  string
	out   bool
	width int
	clock bool
}

// pendInst is an instance statement after pass 1: its chip and generics
// are resolved and its compile-time expressions evaluated.
type pendInst struct {
	stmt    *ast.InstanceStmt
	label   string
	display string // the chip as written: "Mux<32>"
	spec    *builtin.Spec
	params  builtin.Params
	child   *chipType
	pins    []pinInfo
	conns   []rConn
	bad     bool // the chip could not be resolved: its connections are not checked
}

func (pi *pendInst) pin(name string) (pinInfo, bool) {
	for _, p := range pi.pins {
		if p.name == name {
			return p, true
		}
	}
	return pinInfo{}, false
}

type rConn struct {
	pin *ast.Ident
	out bool
	val rValue
	at  source.Span
}

type valKind uint8

const (
	vBad valKind = iota // already reported
	vRef
	vConst // sized literal or true/false
	vFill
	vComp // $NAME, ${NAME}, ${NAME:WIDTH}, $ENUM.MEMBER
	vDiscard
	vCat     // a concatenation, or a repetition when repeat > 1
	vUnsized // 'd1: takes the width of the other operand, or of the context
	vOp      // a binary operator on signals: parts[0] op parts[1]
	vNot     // ~parts[0]
	vSelect  // parts[0] is the selector, then the arm values; sel has the arms
	vBare    // a bare integer, 4: always E023 (bare), reported where its width is known
)

// rValue is a value with its compile-time parts evaluated.
type rValue struct {
	kind   valKind
	ref    rRef
	width  int // vConst, and vComp with a width; 0 takes the width of the other side
	value  uint64
	enum   *Enum // vComp: the enum of a member, $Light.Red
	text   string
	span   source.Span
	parts  []rValue // vCat, from the high bits down; vOp, vNot and vSelect, as above
	repeat int      // vCat: how many times the parts repeat
	op     ast.SigOp
	opAt   source.Span // vOp, vNot, vSelect: the operator or keyword, for messages
	sel    *rSelect
}

// rRef is a signal reference with its index evaluated. index, slice, hi and
// lo are a compile-time bit or slice in the last bracket, or the element of
// an array; pick is a run-time index there instead, and elem the first of
// two brackets (see array.go).
type rRef struct {
	name   string
	index  bool
	slice  bool
	hi, lo uint64
	pick   *rIndex
	elem   *rIndex
	text   string
	span   source.Span
	bad    bool
}

func (r rRef) nameSpan() source.Span {
	return source.Span{File: r.span.File, Start: r.span.Start, End: r.span.Start + len(r.name)}
}

type pendAssign struct {
	stmt    *ast.AssignStmt
	target  rRef
	src     rValue
	declare bool // "wire s <- value;": declare s as a wire, with the value's width
	skip    bool
	block   *ast.ClockBlock // the clock block that holds the statement, or nil
	blockOK bool            // the block names the chip's clock
}

func (c *ctx) errorf(code string, span source.Span, format string, args ...any) *diag.Diagnostic {
	c.failed = true
	return c.d.errorf(code, span, format, args...)
}

func elaborate(d *Design, t *chipType) {
	c := &ctx{d: d, t: t, ctNames: map[string]string{}, labels: map[string]source.Span{},
		auto: map[string]int{}, poisoned: map[string]bool{}, maxIdx: map[string]uint64{}, idxWidth: map[string]bound{},
		hiddenN: map[string]int{}, bares: map[source.Span]bareInt{}}
	sc := &scope{vals: map[string]uint64{}, kinds: map[string]string{}}
	for name, v := range t.params {
		sc.vals[name], sc.kinds[name], c.ctNames[name] = v, "parameter", "parameter"
	}
	for _, port := range t.chip.Ports {
		kind := sigIn
		if port.Dir == ast.Output {
			kind = sigOut
		}
		for _, dcl := range port.Decls {
			s := c.declare(dcl, kind, sc)
			if s == nil {
				continue
			}
			t.ports = append(t.ports, s)
			switch {
			case !port.Clock:
			case c.clock != nil:
				// The second clock stays an ordinary input, so that its
				// uses report nothing more.
				c.errorf("E036", dcl.Name.At, "chip %s has two clocks, '%s' and '%s'", t.chip.Name.Name, c.clock.name, s.name).
					WithHelp("a design runs on one clock; to slow part of it down, make '%s' an ordinary input, 'in %s;', and use it as an enable", s.name, s.name)
			default:
				s.clock, c.clock = true, s
			}
		}
	}
	t.portsOK = !c.failed
	for _, line := range t.chip.Regs {
		base, stride, argsOK := c.regArgs(line, sc)
		for _, dcl := range line.Decls {
			if dcl.Count != nil {
				if s := c.declareArray(dcl, sigReg, sc); s != nil {
					s.bad = s.bad || !argsOK
					c.addRegArray(s, line, base, stride)
				}
				continue
			}
			s := c.declare(dcl, sigReg, sc)
			if s == nil {
				continue
			}
			if len(line.Args) > 0 {
				c.errorf("E050", dcl.Name.At, "'%s' is one register, so it takes no BASE or STRIDE", s.name).
					WithHelp("BASE and STRIDE give the cells of a register array their addresses: reg<BASE = 0x400> %s[16][%d];", s.name, s.width)
			}
			c.regs = append(c.regs, s)
			if c.d.allow != nil && !c.d.allow["Reg"] {
				c.errorf("E060", dcl.Name.At, "register '%s' is a Reg, which is not allowed in this exercise", s.name).
					WithHelp("the built-in chips allowed here are: %s", c.d.allowList())
			}
		}
	}
	c.stmts(t.chip.Body, sc, false)
	c.implicit()
	c.build()
	c.finishArrays()
	c.resolveMems()
	c.checkDrivers()
	t.ok = !c.failed
}

// --- pass 1: declarations and compile-time evaluation ---

func (c *ctx) eval(e ast.Expr, sc *scope) (uint64, bool) {
	v, err := ast.Eval(e, sc.fn())
	if err != nil {
		d := c.errorf(err.Code, err.Span, "%s", err.Msg)
		if err.Code == "E032" {
			name := err.Span.Text()
			if _, isSig := c.t.byName[name]; isSig {
				d.WithHelp("'%s' is a signal; compile-time expressions use parameters, consts and loop variables", name)
			} else {
				c.nearCT(d, name, sc)
			}
		}
		return 0, false
	}
	return v, true
}

// nearCT adds "did you mean" to an unknown compile-time name, from the
// parameters, consts and loop variables in scope.
func (c *ctx) nearCT(d *diag.Diagnostic, name string, sc *scope) {
	if near := Suggest(name, sc.names()); near != "" {
		d.WithHelp("did you mean '%s'?", near)
	}
}

func (c *ctx) declare(dcl *ast.Decl, kind sigKind, sc *scope) *signal {
	name, width := dcl.Name, dcl.Width
	w, bad := 1, false
	var enum *Enum
	switch {
	case dcl.Type != nil:
		if enum = c.enumType(dcl.Type, name); enum == nil || enum.bad {
			enum, bad = nil, true
			break
		}
		w = enum.Width
	case width != nil:
		v, ok := c.eval(width, sc)
		switch {
		case !ok:
			bad = true
		case v < 1 || v > 64:
			c.errorf("E052", width.Span(), "the width of '%s' is %d, but a signal has 1 to 64 bits", name.Name, v)
			bad = true
		default:
			w = int(v)
		}
	}
	s := c.addSignal(name.Name, w, kind, name.At)
	if s != nil {
		s.bad, s.enum = bad, enum
	}
	return s
}

func (c *ctx) addSignal(name string, width int, kind sigKind, at source.Span) *signal {
	if prev, ok := c.t.byName[name]; ok {
		c.errorf("E033", at, "'%s' is already declared at line %d", name, prev.decl.Position().Line).
			WithHelp("each signal of a chip needs a name of its own: rename one of them")
		return nil
	}
	if k, ok := c.ctNames[name]; ok {
		c.errorf("E033", at, "'%s' is already declared as a %s", name, k).
			WithHelp("signals, parameters, consts and loop variables share one set of names: rename one of them")
		return nil
	}
	s := &signal{name: name, width: width, kind: kind, decl: at}
	c.t.signals = append(c.t.signals, s)
	c.t.byName[name] = s
	return s
}

// defineCT declares a const or a loop variable in sc.
func (c *ctx) defineCT(sc *scope, name *ast.Ident, v uint64, kind string) bool {
	if k, ok := sc.kind(name.Name); ok {
		c.errorf("E033", name.At, "'%s' is already declared as a %s", name.Name, k).
			WithHelp("rename one of them")
		return false
	}
	if _, ok := c.t.byName[name.Name]; ok {
		c.errorf("E033", name.At, "'%s' is already declared as a signal", name.Name).
			WithHelp("signals, parameters, consts and loop variables share one set of names: rename one of them")
		return false
	}
	sc.vals[name.Name], sc.kinds[name.Name], c.ctNames[name.Name] = v, kind, kind
	return true
}

func (c *ctx) stmts(list []ast.Stmt, sc *scope, inLoop bool) {
	for _, s := range list {
		switch s := s.(type) {
		case *ast.WireStmt:
			for _, dcl := range s.Decls {
				if dcl.Count != nil {
					c.declareArray(dcl, sigWire, sc)
					continue
				}
				if dcl.Init == nil {
					c.declare(dcl, sigWire, sc)
					continue
				}
				// "wire s[N] <- v;" is "wire s[N]; s <- v;". Without a width,
				// s takes the width of v.
				target := &ast.Ref{At: dcl.Name.At, Name: dcl.Name}
				pa := &pendAssign{stmt: &ast.AssignStmt{At: dcl.At, Target: target, Source: dcl.Init},
					target: c.ref(target, sc), src: c.value(dcl.Init, sc)}
				if dcl.Width != nil || dcl.Type != nil {
					c.declare(dcl, sigWire, sc)
				} else {
					pa.declare = true
				}
				c.assigns = append(c.assigns, pa)
			}
		case *ast.ConstStmt:
			v, _ := c.eval(s.Value, sc)
			c.defineCT(sc, s.Name, v, "const")
		case *ast.ForStmt:
			from, ok1 := c.eval(s.From, sc)
			to, ok2 := c.eval(s.To, sc)
			if !ok1 || !ok2 {
				continue
			}
			if to >= from && to-from >= MaxInstances {
				c.errorf("E051", s.At, "this loop runs %d times; the limit is %s", to-from+1, thousands(MaxInstances)).
					WithHelp("check the bounds: 'for i = 0 .. N-1' runs N times")
				continue
			}
			for i := from; i <= to; i++ {
				inner := sc.child()
				inner.loop = s
				if !c.defineCT(inner, s.Var, i, "loop variable") {
					break
				}
				c.stmts(s.Body, inner, true)
				if i == math.MaxUint64 {
					break
				}
			}
		case *ast.IfStmt:
			cond, ok := c.eval(s.Cond, sc)
			switch {
			case !ok:
			case cond != 0:
				c.stmts(s.Then, sc.child(), inLoop)
			case s.Else != nil:
				c.stmts(s.Else, sc.child(), inLoop)
			}
		case *ast.InstanceStmt:
			c.instance(s, sc, inLoop)
		case *ast.AssignStmt:
			c.assigns = append(c.assigns, &pendAssign{stmt: s, target: c.ref(s.Target, sc), src: c.value(s.Source, sc)})
		case *ast.ClockBlock:
			ok := c.blockClock(s)
			for _, a := range s.Body {
				c.assigns = append(c.assigns, &pendAssign{stmt: a, target: c.ref(a.Target, sc), src: c.value(a.Source, sc),
					block: s, blockOK: ok})
			}
		case *ast.MemStmt:
			c.memStmt(s, sc)
		case *ast.ProbeStmt:
			var refs []rRef
			for _, r := range s.Refs {
				refs = append(refs, c.ref(r, sc))
			}
			c.probes = append(c.probes, refs)
		}
	}
}

func (c *ctx) ref(r *ast.Ref, sc *scope) rRef {
	rr := rRef{name: r.Name.Name, text: r.At.Text(), span: r.At}
	if kind, ok := sc.kind(rr.name); ok {
		c.errorf("E023", r.At, "'%s' is a %s, not a signal", rr.name, kind).
			WithHelp("use '$%s' to make a signal from its value", rr.name)
		rr.bad = true
		return rr
	}
	if r.Elem != nil {
		ix, ok := c.index(r.Elem.Expr, r.Elem.Value, r.Elem.At, sc)
		rr.elem, rr.bad = ix, !ok
	}
	switch {
	case r.Pick != nil || (r.Hi != nil && r.Lo == nil):
		ix, ok := c.index(r.Hi, r.Pick, r.At, sc)
		if !ok {
			rr.bad = true
			break
		}
		if ix.pick != nil {
			rr.pick = ix
			break
		}
		rr.index, rr.hi, rr.lo = true, ix.at, ix.at
	case r.Hi != nil:
		rr.index, rr.slice = true, true
		hi, ok1 := c.eval(r.Hi, sc)
		lo, ok2 := c.eval(r.Lo, sc)
		rr.hi, rr.lo, rr.bad = hi, lo, rr.bad || !ok1 || !ok2
	}
	if rr.index {
		// The widest bit the name needs, for E032's help: a number, and the
		// width written with the bound of the loops whose variable indexes
		// it, c[i]. Other indexes, such as c[i-1] in a carry chain, count
		// only in the number.
		c.maxIdx[rr.name] = max(c.maxIdx[rr.name], rr.hi)
		if !rr.slice && r.Elem == nil {
			if b := loopWidth(r.Hi, sc); b.text != "" {
				if prev, seen := c.idxWidth[rr.name]; seen && prev != b {
					b = bound{} // loops with different bounds: the help writes the number
				}
				c.idxWidth[rr.name] = b
			}
		}
	}
	return rr
}

// bound is the width a bus needs, written with a loop's bound: "N", 4.
type bound struct {
	text  string
	width uint64
}

// loopWidth writes the width a bus needs when hi, a bit index, is the
// variable of a 'for': the loop's bound plus one, N for 'for i = 0 .. N-1'.
// It has no text unless the bound names only parameters and consts of the
// chip, so that a declaration at the chip's level can name them too, nor for
// a bound that is a number: the help then writes the number.
func loopWidth(hi ast.Expr, sc *scope) bound {
	id, ok := hi.(*ast.Ident)
	if !ok {
		return bound{}
	}
	ls := sc.owner(id.Name)
	if ls == nil || ls.loop == nil || ls.loop.Var.Name != id.Name {
		return bound{}
	}
	names := ast.Names(ls.loop.To)
	if len(names) == 0 {
		return bound{}
	}
	for _, n := range names {
		at := ls.parent.owner(n.Name)
		if at == nil || at.parent != nil || (at.kinds[n.Name] != "parameter" && at.kinds[n.Name] != "const") {
			return bound{}
		}
	}
	to, err := ast.Eval(ls.loop.To, ls.parent.fn())
	if err != nil {
		return bound{}
	}
	return bound{plusOne(ls.loop.To), to + 1}
}

// plusOne writes e + 1 as a person would: N for N-1, N+1 for N.
func plusOne(e ast.Expr) string {
	if b, ok := e.(*ast.Binary); ok {
		if one, ok := b.Y.(*ast.IntLit); ok && one.Value == 1 && b.Op == ast.Sub {
			return b.X.Span().Text()
		}
		if b.Op.Precedence() < ast.Add.Precedence() {
			return "(" + e.Span().Text() + ")+1"
		}
	}
	return e.Span().Text() + "+1"
}

func (c *ctx) value(v ast.Value, sc *scope) rValue {
	rv := rValue{span: v.Span(), text: v.Span().Text()}
	switch v := v.(type) {
	case *ast.Ref:
		rv.kind, rv.ref = vRef, c.ref(v, sc)
		rv.parts = rv.ref.picks() // so that markUsed reaches the names of an index
		if rv.ref.bad {
			rv.kind = vBad
		}
	case *ast.SizedLit:
		if v.Width > 0 { // a width of 0 was reported by the lexer (E022)
			rv.kind, rv.width, rv.value = vConst, v.Width, v.Value
		}
	case *ast.FillLit:
		rv.kind = vFill
		if v.Ones {
			rv.value = 1
		}
	case *ast.BoolLit:
		rv.kind, rv.width = vConst, 1
		if v.Value {
			rv.value = 1
		}
	case *ast.CompValue:
		if v.Member != nil {
			c.member(v, &rv)
			return rv
		}
		val, ok := sc.lookup(v.Name.Name)
		if !ok {
			d := c.errorf("E032", v.Name.At, "unknown name '%s'", v.Name.Name)
			if _, isSig := c.t.byName[v.Name.Name]; isSig {
				d.WithHelp("'%s' is a signal; '$' takes a parameter, a const or a loop variable", v.Name.Name)
			} else if e := c.d.enums[v.Name.Name]; e != nil && len(e.Members) > 0 {
				d.WithHelp("'%s' is an enum: name one of its values, as in $%s.%s", e.Name, e.Name, e.Members[0].Name)
			} else {
				c.nearCT(d, v.Name.Name, sc)
			}
			return rv
		}
		rv.kind, rv.value = vComp, val
		if v.Width != nil {
			w, ok := c.eval(v.Width, sc)
			switch {
			case !ok:
				rv.kind = vBad
			case w < 1 || w > 64:
				c.errorf("E052", v.Width.Span(), "the width of '%s' is %d, but a signal has 1 to 64 bits", rv.text, w)
				rv.kind = vBad
			case !builtin.Fits(val, int(w)):
				c.errorf("E022", v.At, "'%s' is %d, which does not fit in %s", rv.text, val, diag.Count(int(w), "bit")).
					WithHelp("%d needs %d bits: write ${%s:%d}", val, bitsFor(val), v.Name.Name, bitsFor(val))
				rv.kind = vBad
			default:
				rv.width = int(w)
			}
		}
	case *ast.Discard:
		rv.kind = vDiscard
	case *ast.Concat:
		rv.kind, rv.repeat = vCat, 1
		rv.parts = c.values(v.Parts, sc, &rv)
	case *ast.Repeat:
		rv.kind = vCat
		n, ok := c.count(v.Count, sc)
		rv.parts = c.values(v.Parts, sc, &rv)
		if !ok {
			rv.kind = vBad
		}
		rv.repeat = int(n)
	case *ast.UnsizedLit:
		rv.kind, rv.value = vUnsized, v.Value
	case *ast.IntValue:
		rv.kind, rv.value = vBare, v.Value
		if _, seen := c.bares[rv.span]; !seen {
			c.bares[rv.span] = bareInt{v: rv}
		}
	case *ast.ParenValue:
		return c.value(v.X, sc)
	case *ast.Not:
		rv.kind, rv.text = vNot, exprText(v)
		rv.opAt = source.Span{File: v.At.File, Start: v.At.Start, End: v.At.Start + 1}
		rv.parts = c.values([]ast.Value{v.X}, sc, &rv)
	case *ast.Operation:
		rv.kind, rv.op, rv.opAt, rv.text = vOp, v.Op, v.OpAt, exprText(v)
		rv.parts = c.values([]ast.Value{v.X, v.Y}, sc, &rv)
	case *ast.Select:
		rv.text = exprText(v)
		rv.opAt = source.Span{File: v.At.File, Start: v.At.Start, End: v.At.Start + len("select")}
		c.selectValue(v, sc, &rv)
	}
	return rv
}

// values evaluates the parts of a concatenation; a bad part makes the whole
// value bad, but the parts are kept so their signals still count as used.
func (c *ctx) values(vs []ast.Value, sc *scope, whole *rValue) []rValue {
	var out []rValue
	for _, v := range vs {
		p := c.value(v, sc)
		if p.kind == vBad {
			whole.kind = vBad
		}
		out = append(out, p)
	}
	return out
}

// count evaluates the count of a repetition: $N, ${N} or an integer.
func (c *ctx) count(v ast.Value, sc *scope) (uint64, bool) {
	var n uint64
	switch v := v.(type) {
	case *ast.IntValue:
		n = v.Value
	case *ast.CompValue:
		val, ok := sc.lookup(v.Name.Name)
		if !ok {
			c.nearCT(c.errorf("E032", v.Name.At, "unknown name '%s'", v.Name.Name), v.Name.Name, sc)
			return 0, false
		}
		n = val
	}
	switch {
	case n == 0:
		c.errorf("E052", v.Span(), "the repetition count '%s' is 0", v.Span().Text()).
			WithHelp("a repetition needs a count of at least 1; when the count can be 0, choose the value with an 'if'")
		return 0, false
	case n > 64:
		c.errorf("E052", v.Span(), "the repetition count '%s' is %d, but a signal has at most 64 bits", v.Span().Text(), n)
		return 0, false
	}
	return n, true
}

func (c *ctx) label(s *ast.InstanceStmt, sc *scope, inLoop bool) (string, bool) {
	if s.Label == nil {
		base := s.Chip.Name
		for {
			name := fmt.Sprintf("%s_%d", base, c.auto[base])
			c.auto[base]++
			if _, used := c.labels[name]; !used {
				c.labels[name] = s.Chip.At
				return name, true
			}
		}
	}
	name := s.Label.Name.Name
	if s.Label.Index != nil {
		idx, ok := c.eval(s.Label.Index, sc)
		if !ok {
			return "", false
		}
		name = fmt.Sprintf("%s[%d]", name, idx)
	}
	if prev, dup := c.labels[name]; dup {
		d := c.errorf("E033", s.Label.At, "instance '%s' is already declared at line %d", name, prev.Position().Line)
		if inLoop && s.Label.Index == nil {
			d.WithHelp("index the label with the loop variable, as in %s[i]", name)
		} else {
			d.WithHelp("each instance needs a label of its own: rename one of them")
		}
		return name, false
	}
	c.labels[name] = s.Label.At
	return name, true
}

func (c *ctx) instance(s *ast.InstanceStmt, sc *scope, inLoop bool) {
	pi := &pendInst{stmt: s, display: s.Chip.Name}
	if len(s.Args) > 0 {
		var texts []string
		for _, a := range s.Args {
			texts = append(texts, a.Span().Text())
		}
		pi.display += "<" + strings.Join(texts, ", ") + ">"
	}
	label, ok := c.label(s, sc, inLoop)
	pi.label, pi.bad = label, !ok
	name := s.Chip.Name
	if chip, user := c.d.chips[name]; user {
		params, ok := c.d.bindUser(chip, s.Args, sc, s.Chip.At, c.errorf)
		var child *chipType
		if ok {
			child = c.d.typeFor(chip, params, s.Chip.At)
		}
		switch {
		case child == nil:
			c.failed = true
			pi.bad = true
		case !child.portsOK:
			c.failed = true
			pi.bad = true
		default:
			if !child.ok {
				c.failed = true // its errors are reported in its own chip
			}
			pi.child = child
			for _, p := range child.ports {
				pi.pins = append(pi.pins, pinInfo{p.name, p.kind == sigOut, p.width, p.clock})
			}
		}
	} else if spec, ok := c.d.builtins[name]; ok {
		if c.d.allow != nil && !c.d.allow[name] {
			c.errorf("E060", s.Chip.At, "'%s' is not allowed in this exercise", name).
				WithHelp("the built-in chips allowed here are: %s", c.d.allowList())
			pi.bad = true
		} else if params, ok := c.d.bindBuiltin(spec, s.Args, sc, s.Chip.At, c.errorf); !ok {
			pi.bad = true
		} else if widths, err := spec.PinWidths(params); err != nil {
			c.errorf("E052", s.Chip.At, "%s: %v", pi.display, err)
			pi.bad = true
		} else {
			pi.spec, pi.params = spec, params
			for i, p := range spec.Pins {
				pi.pins = append(pi.pins, pinInfo{p.Name, p.Dir == builtin.DirOut, widths[i], p.Clock})
			}
		}
	} else {
		msg := fmt.Sprintf("no chip named '%s'", name)
		near := Suggest(name, c.d.allNames())
		if near != "" {
			msg += fmt.Sprintf("; did you mean '%s'?", near)
		}
		d := c.errorf("E010", s.Chip.At, "%s", msg)
		switch where, ok := c.d.opts.Elsewhere[name]; {
		case ok:
			d.WithHelp("%s is in %s", name, where)
		case near == "":
			d.WithHelp("'mhdl chips' lists the chips you can use")
		}
		pi.bad = true
	}
	for _, cn := range s.Conns {
		pi.conns = append(pi.conns, rConn{pin: cn.Pin, out: cn.Out, val: c.value(cn.Signal, sc), at: cn.At})
	}
	c.insts = append(c.insts, pi)
}

func (d *Design) allowList() string {
	var names []string
	for n := range d.allow {
		names = append(names, n)
	}
	sort.Strings(names)
	return strings.Join(names, ", ")
}

// --- pass 2: implicit declarations ---

// implicit declares the names that are driven without being declared, with
// the width of what drives them: an output pin, or the source of an
// assignment.
func (c *ctx) implicit() {
	declare := func(r rRef, width int, kind sigKind) bool {
		if r.bad || r.index || r.indexed() || c.t.byName[r.name] != nil {
			return false
		}
		if _, ct := c.ctNames[r.name]; ct {
			return false
		}
		return c.addSignal(r.name, width, kind, r.span) != nil
	}
	for _, pi := range c.insts {
		for _, cn := range pi.conns {
			if !cn.out || cn.val.kind != vRef {
				continue
			}
			if pi.bad {
				c.poisoned[cn.val.ref.name] = true
				continue
			}
			if pin, ok := pi.pin(cn.pin.Name); ok && pin.out {
				declare(cn.val.ref, pin.width, sigImplicit)
			}
		}
	}
	for _, pa := range c.assigns {
		if s := c.t.byName[pa.target.name]; pa.declare && s != nil {
			c.errorf("E033", pa.target.span, "'%s' is already declared at line %d", pa.target.name, s.decl.Position().Line).
				WithHelp("each signal of a chip needs a name of its own: rename one of them")
			pa.skip = true
		}
	}
	for progress := true; progress; {
		progress = false
		for _, pa := range c.assigns {
			if pa.skip || pa.block != nil || c.t.byName[pa.target.name] != nil {
				continue
			}
			if pa.src.kind == vBad {
				c.poisoned[pa.target.name] = true
				continue
			}
			kind := sigImplicit
			if pa.declare {
				kind = sigWire
			}
			if w := c.widthOf(pa.src); w > 0 && declare(pa.target, w, kind) {
				progress = true
			}
		}
	}
}

// widthOf returns the width a value has on its own, or 0 when it takes the
// width of what it connects to (or is not known yet).
func (c *ctx) widthOf(v rValue) int {
	switch v.kind {
	case vRef:
		s := c.t.byName[v.ref.name]
		if s == nil {
			return 0
		}
		if s.count > 0 || v.ref.indexed() {
			return c.widthOfIndexed(s, v.ref)
		}
		if !v.ref.index {
			return s.width
		}
		if v.ref.hi < v.ref.lo || v.ref.hi >= uint64(s.width) {
			return 0
		}
		return int(v.ref.hi - v.ref.lo + 1)
	case vConst, vComp:
		return v.width
	case vCat:
		sum := 0
		for _, p := range v.parts {
			w := c.widthOf(p)
			if w == 0 {
				return 0
			}
			sum += w
		}
		return sum * v.repeat
	case vOp:
		if v.op.Compare() {
			return 1
		}
		return max(c.widthOf(v.parts[0]), c.widthOf(v.parts[1]))
	case vNot:
		return c.widthOf(v.parts[0])
	case vSelect:
		for _, a := range v.sel.arms {
			if w := c.widthOf(a.value); w > 0 {
				return w
			}
		}
	}
	return 0
}

// --- pass 3: connections ---

func (c *ctx) build() {
	for _, pi := range c.insts {
		c.buildInst(pi)
	}
	for _, pa := range c.assigns {
		if pa.block != nil {
			c.buildClocked(pa)
		} else {
			c.buildAssign(pa)
		}
	}
	c.unwrittenRegs()
	c.unreportedBares()
	for _, refs := range c.probes {
		for _, r := range refs {
			if s := c.t.byName[r.name]; s != nil && s.kind != sigReg && s.count > 0 && !r.index && !r.indexed() {
				s.used = true
				for _, e := range s.elems {
					e.used = true
					c.t.probes = append(c.t.probes, probe{text: e.name, op: operand{sig: e, width: e.width}})
				}
				continue
			}
			if s := c.t.byName[r.name]; s != nil && s.clock && !r.index {
				s.used = true // the clock is drawn in traces; tables leave it out
				c.t.probes = append(c.t.probes, probe{text: r.text, op: operand{sig: s, width: 1}})
				continue
			}
			if op, ok := c.read(r); ok {
				c.t.probes = append(c.t.probes, probe{text: r.text, op: op})
			}
		}
	}
	// A label and a signal with one name would make paths such as top.alu
	// ambiguous.
	for label, at := range c.labels {
		base, _, _ := strings.Cut(label, "[")
		if s := c.t.byName[base]; s != nil {
			c.errorf("E033", at, "'%s' names both an instance and a signal (declared at line %d)", base, s.decl.Position().Line).
				WithHelp("a path such as top.%s must name one thing: rename the instance or the signal", base)
		}
	}
}

// skipTarget is called for an output connection that had an error: the
// signal it would have driven is not checked for drivers, so the first error
// does not cause more.
func (c *ctx) skipTarget(v rValue) {
	if v.kind != vRef {
		return
	}
	if s := c.t.byName[v.ref.name]; s != nil {
		s.bad = true
	} else {
		c.poisoned[v.ref.name] = true
	}
}

func (c *ctx) markUsed(v rValue) {
	for _, p := range v.parts {
		c.markUsed(p)
	}
	if v.kind == vRef {
		if s := c.t.byName[v.ref.name]; s != nil {
			s.used = true
		}
	}
}

func (c *ctx) buildInst(pi *pendInst) {
	if pi.bad {
		for _, cn := range pi.conns {
			if cn.out {
				c.skipTarget(cn.val)
			} else {
				c.markUsed(cn.val)
			}
		}
		return
	}
	var nIn, nOut int
	slot := map[string]int{}
	for _, p := range pi.pins {
		switch {
		case p.clock: // not an input of Eval, nor a port copied in
		case p.out:
			slot[p.name] = nOut
			nOut++
		default:
			slot[p.name] = nIn
			nIn++
		}
	}
	in, out := make([]operand, nIn), make([]operand, nOut)
	var clock operand
	set := map[string]bool{}
	var unknown []*diag.Diagnostic
	for _, cn := range pi.conns {
		pin, ok := pi.pin(cn.pin.Name)
		if !ok {
			unknown = append(unknown, c.unknownPin(pi.display, cn.pin, pi.pins))
			if cn.out {
				c.skipTarget(cn.val)
			} else {
				c.markUsed(cn.val)
			}
			continue
		}
		if set[pin.name] {
			c.errorf("E014", cn.pin.At, "pin '%s' of %s is connected twice", pin.name, pi.display).
				WithHelp("keep one connection for each pin")
			continue
		}
		set[pin.name] = true
		if pin.out != cn.out {
			c.wrongArrow(pi.display, pin, cn)
			if pin.out {
				c.markUsed(cn.val)
			} else {
				c.skipTarget(cn.val)
			}
			continue
		}
		where := fmt.Sprintf("pin '%s' of %s", pin.name, pi.display)
		if pin.clock {
			clock = c.clockInput(pi, pin, cn)
			continue
		}
		if cn.out {
			if cn.val.kind == vDiscard || cn.val.kind == vBad {
				continue
			}
			if op, ok := c.target(cn.val.ref, pin.width, where, "'"+pi.label+"."+pin.name+"'", cn.at); ok {
				out[slot[pin.name]] = op
			}
		} else {
			op, _ := c.input(cn.val, pin.width, where)
			in[slot[pin.name]] = op
		}
	}
	var open []string
	for _, p := range pi.pins {
		if !p.out && !set[p.name] {
			open = append(open, p.name)
			if len(unknown) > 0 {
				continue // the unknown pin is most likely this one, misspelled
			}
			d := c.errorf("E013", pi.stmt.Chip.At, "pin '%s' of %s is not connected", p.name, pi.display)
			if p.clock {
				c.clockHelp(d, p.name)
				continue
			}
			tie := "false"
			if p.width > 1 {
				tie = "'0"
			}
			d.WithHelp("connect it, as in '%s <- signal', or tie it to a constant, as in '%s <- %s'", p.name, p.name, tie)
		}
	}
	if len(open) > 0 {
		for _, d := range unknown {
			if d.Help != "" && !strings.HasPrefix(d.Help, "did you mean") {
				d.Help += fmt.Sprintf("; %s not connected", isAre(open))
			}
		}
	}
	at := pi.stmt.Chip.At
	if pi.stmt.Label != nil {
		at = pi.stmt.Label.At
	}
	c.t.insts = append(c.t.insts, &inst{label: pi.label, at: at, spec: pi.spec, params: pi.params,
		child: pi.child, inputs: in, outputs: out, clock: clock})
}

// clockInput checks what drives a clock pin: only the chip's own clock can
// (E036), since the design runs on one clock.
func (c *ctx) clockInput(pi *pendInst, pin pinInfo, cn rConn) operand {
	v := cn.val
	if v.kind == vBad {
		c.markUsed(v)
		return operand{}
	}
	if v.kind == vRef && !v.ref.index && !v.ref.indexed() && !v.ref.bad {
		s := c.t.byName[v.ref.name]
		if s == nil {
			c.read(v.ref) // an unknown name, E032
			return operand{}
		}
		if s.clock {
			s.used = true
			return operand{sig: s, width: 1}
		}
	}
	if v.kind == vBare {
		c.bares[v.span] = bareInt{v: v, reported: true} // E036 says it: one mistake, one message
	}
	d := c.errorf("E036", v.span, "'%s' is not a clock, so it cannot drive pin '%s' of %s", v.text, pin.name, pi.display)
	c.clockHelp(d, pin.name)
	c.markUsed(v)
	return operand{}
}

// clockHelp tells how to connect a clock pin: from the chip's clock, which
// the chip may have to declare first. The clock then counts as used, so the
// error comes without a W001 that says the same.
func (c *ctx) clockHelp(d *diag.Diagnostic, pin string) {
	if c.clock != nil {
		c.clock.used = true
		d.WithHelp("connect the clock of chip %s: '%s <- %s'", c.t.chip.Name.Name, pin, c.clock.name)
		return
	}
	d.WithHelp("declare 'in clock clk;' in chip %s and connect %s <- clk", c.t.chip.Name.Name, pin)
}

func (c *ctx) unknownPin(chip string, pin *ast.Ident, pins []pinInfo) *diag.Diagnostic {
	var names []string
	for _, p := range pins {
		names = append(names, p.name)
	}
	d := c.errorf("E011", pin.At, "chip %s has no pin '%s'", chip, pin.Name)
	if s := Suggest(pin.Name, names); s != "" {
		d.WithHelp("did you mean '%s'?", s)
	} else if len(names) > 0 {
		d.WithHelp("its pins are %s", joinAnd(names))
	}
	return d
}

// isAre writes "'b' is" or "'a' and 'b' are".
func isAre(names []string) string {
	quoted := make([]string, len(names))
	for i, n := range names {
		quoted[i] = "'" + n + "'"
	}
	if len(names) == 1 {
		return quoted[0] + " is"
	}
	return joinAnd(quoted) + " are"
}

// bitsFor returns the number of bits v needs, at least 1.
// bare reports a bare integer used as a signal (E023). Its help writes the
// literal it should be: w is the width it needs, or 0 when nothing gives one,
// and of names the operand whose width an unsized literal would take, or ""
// for what it connects to.
func (c *ctx) bare(v rValue, w int, of string) {
	c.bares[v.span] = bareInt{v: v, reported: true}
	d := c.errorf("E023", v.span, "'%s' is a bare integer, not a signal", v.text)
	takes := "what it connects to"
	if of != "" {
		takes = "'" + of + "'"
	}
	switch {
	case w > 0 && !builtin.Fits(v.value, w):
		d.WithHelp("%d needs %d bits, but %s has %d", v.value, bitsFor(v.value), takes, w)
	case w > 0:
		d.WithHelp("write 'd%d, which takes the width of %s, or %d'd%d", v.value, takes, w, v.value)
	default:
		d.WithHelp("write a sized literal, such as %d'd%d", bitsFor(v.value), v.value)
	}
}

// unreportedBares reports the bare integers no part of the chip reported,
// such as one in a connection that had another error, so that none goes
// unsaid.
func (c *ctx) unreportedBares() {
	var spans []source.Span
	for sp, b := range c.bares {
		if !b.reported {
			spans = append(spans, sp)
		}
	}
	sort.Slice(spans, func(i, j int) bool { return spans[i].Start < spans[j].Start })
	for _, sp := range spans {
		c.bare(c.bares[sp].v, 0, "")
	}
}

// compName returns the name in the text of a compile-time value: K in $K,
// ${K} and ${K:8}.
func compName(text string) string {
	name := strings.TrimPrefix(strings.TrimPrefix(text, "${"), "$")
	name, _, _ = strings.Cut(name, ":")
	return strings.TrimSuffix(name, "}")
}

func bitsFor(v uint64) int {
	n := 1
	for v > 1 {
		v >>= 1
		n++
	}
	return n
}

func (c *ctx) wrongArrow(chip string, pin pinInfo, cn rConn) {
	if pin.out {
		c.errorf("E012", cn.pin.At, "pin '%s' of %s is an output; use '->'", pin.name, chip).
			WithHelp("an output pin drives a signal: %s -> signal", pin.name)
	} else {
		c.errorf("E012", cn.pin.At, "pin '%s' of %s is an input; use '<-'", pin.name, chip).
			WithHelp("an input pin is fed from a signal: %s <- signal", pin.name)
	}
}

func joinAnd(names []string) string {
	if len(names) == 1 {
		return names[0]
	}
	return strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1]
}

// read resolves a signal reference that is read.
func (c *ctx) read(r rRef) (operand, bool) {
	if r.bad {
		return operand{}, false
	}
	s := c.t.byName[r.name]
	if s == nil {
		if c.poisoned[r.name] {
			c.failed = true
			return operand{}, false
		}
		d := c.errorf("E032", r.nameSpan(), "unknown name '%s'", r.name)
		if near := Suggest(r.name, c.signalNames()); near != "" {
			d.WithHelp("did you mean '%s'?", near)
		}
		return operand{}, false
	}
	s.used = true
	if s.clock {
		c.errorf("E036", r.span, "the clock '%s' cannot be used as data", r.name).
			WithHelp("the clock feeds only clock pins, as in 'clk <- %s'; to slow a circuit down, use an enable", r.name)
		return operand{width: 1}, false
	}
	if s.count > 0 || r.indexed() {
		return c.readIndexed(s, r)
	}
	lo, width, ok := c.bits(s, r)
	return operand{sig: s, lo: lo, width: width}, ok
}

// signalNames returns the names a chip declares, arrays included and their
// elements not, for "did you mean".
func (c *ctx) signalNames() []string {
	var names []string
	for _, s := range c.t.signals {
		if s.elemOf == nil && s.kind != sigHidden {
			names = append(names, s.name)
		}
	}
	return names
}

// bits returns the bit range a reference selects.
func (c *ctx) bits(s *signal, r rRef) (lo, width int, ok bool) {
	if !r.index {
		return 0, s.width, true
	}
	if r.slice && r.hi < r.lo {
		c.errorf("E021", r.span, "'%s' is written low..high; write '%s[%d..%d]'", r.text, r.name, r.lo, r.hi)
		return 0, 0, false
	}
	if r.hi >= uint64(s.width) {
		bits := "bits"
		if s.width == 1 {
			bits = "bit"
		}
		d := c.errorf("E021", r.span, "'%s' used but '%s' has %d %s", r.text, r.name, s.width, bits)
		if s.width == 1 {
			d.WithHelp("'%s' is a single bit: use it without an index", r.name)
		} else {
			d.WithHelp("the bits of '%s' are %d..0", r.name, s.width-1)
		}
		return 0, 0, false
	}
	return int(r.lo), int(r.hi - r.lo + 1), true
}

// input resolves a value that feeds something w bits wide.
func (c *ctx) input(v rValue, w int, where string) (operand, bool) {
	switch v.kind {
	case vRef:
		if s := c.t.byName[v.ref.name]; s != nil && s.clock && strings.HasPrefix(where, "pin ") {
			s.used = true
			c.errorf("E036", v.span, "the clock '%s' drives %s, a data input", v.ref.name, where).
				WithHelp("the clock feeds only clock pins, as in 'clk <- %s'; to slow a circuit down, use an enable", v.ref.name)
			return operand{width: w}, false
		}
		op, ok := c.read(v.ref)
		if !ok {
			return operand{width: w}, false
		}
		if !op.sig.bad && op.width != w {
			d := c.errorf("E020", v.span, "width mismatch on %s: expected %s, got %d (signal '%s')", where, diag.Count(w, "bit"), op.width, v.text)
			if op.width < w {
				d.WithHelp("widen '%s' with SignExt<%d, %d> or ZeroExt<%d, %d>", v.text, op.width, w, op.width, w)
			} else if w == 1 {
				d.WithHelp("use one of its bits, such as '%s[%d]'", v.ref.name, op.lo)
			} else {
				d.WithHelp("use a slice of %d bits, such as '%s[%d..%d]'", w, v.ref.name, op.lo+w-1, op.lo)
			}
			return op, false
		}
		return op, true
	case vConst:
		if v.width != w {
			c.errorf("E020", v.span, "width mismatch on %s: expected %s, got %d (literal '%s')", where, diag.Count(w, "bit"), v.width, v.text).
				WithHelp("write a %d-bit literal, such as %d'd%d, or a fill literal ('0 or '1), which takes the pin's width", w, w, v.value&builtin.Mask(w))
			return operand{width: w}, false
		}
		return operand{width: w, value: v.value, text: v.text}, true
	case vFill:
		if v.value == 1 {
			return operand{width: w, value: builtin.Mask(w), text: v.text}, true
		}
		return operand{width: w, text: v.text}, true
	case vComp:
		if v.width == 0 {
			if !builtin.Fits(v.value, w) {
				c.errorf("E022", v.span, "'%s' is %d, which does not fit in %s", v.text, v.value, diag.Count(w, "bit")).
					WithHelp("%s; %d needs %d bits", diag.Holds(w), v.value, bitsFor(v.value))
				return operand{width: w}, false
			}
		} else if v.width != w && v.enum != nil {
			c.errorf("E020", v.span, "width mismatch on %s: expected %s, got %d ('%s')", where, diag.Count(w, "bit"), v.width, v.text).
				WithHelp("the values of %s have %s", v.enum.Name, diag.Count(v.width, "bit"))
			return operand{width: w}, false
		} else if v.width != w {
			name := compName(v.text)
			c.errorf("E020", v.span, "width mismatch on %s: expected %s, got %d ('%s')", where, diag.Count(w, "bit"), v.width, v.text).
				WithHelp("write ${%s:%d}, or $%s, which takes the width of the pin", name, w, name)
			return operand{width: w}, false
		}
		return operand{width: w, value: v.value, text: v.text}, true
	case vUnsized:
		if !builtin.Fits(v.value, w) {
			c.errorf("E022", v.span, "'%s' is %d, which does not fit in %s", v.text, v.value, diag.Count(w, "bit")).
				WithHelp("%s; %d needs %d bits", diag.Holds(w), v.value, bitsFor(v.value))
			return operand{width: w}, false
		}
		return operand{width: w, value: v.value, text: v.text}, true
	case vBare:
		c.bare(v, w, "")
		return operand{width: w}, false
	case vOp, vNot, vSelect:
		op, ok := c.expr(v, w)
		if !ok {
			return operand{width: w}, false
		}
		if op.width != w {
			d := c.errorf("E020", v.span, "width mismatch on %s: expected %s, got %d ('%s')", where, diag.Count(w, "bit"), op.width, v.text)
			if v.kind == vOp && v.op.Compare() {
				d.WithHelp("a comparison gives 1 bit")
			}
			return operand{width: w}, false
		}
		return op, true
	case vCat:
		op, ok := c.catValue(v, w)
		if !ok {
			return operand{width: w}, false
		}
		if op.width != w {
			d := c.errorf("E020", v.span, "width mismatch on %s: expected %s, got %d ('%s')", where, diag.Count(w, "bit"), op.width, v.text)
			if op.width < w {
				d.WithHelp("its parts add up to %s; add %d more, such as %d'd0 in front", diag.Count(op.width, "bit"), w-op.width, w-op.width)
			} else {
				d.WithHelp("its parts add up to %d bits, %d too many", op.width, op.width-w)
			}
			return operand{width: w}, false
		}
		return op, true
	}
	if v.kind == vBad {
		c.markUsed(v)
	}
	return operand{width: w}, false
}

// ownWidth resolves a part of a concatenation, which needs a width of its
// own. A part that takes the width of what it connects to — '0, 'd1, ${N} —
// is left to catValue, which knows the width it needs to complete the bus.
func (c *ctx) ownWidth(v rValue, whole string) (operand, bool) {
	switch v.kind {
	case vRef:
		return c.read(v.ref)
	case vConst:
		return operand{width: v.width, value: v.value}, true
	case vCat:
		return c.catValue(v, 0)
	case vComp:
		if v.width > 0 {
			return operand{width: v.width, value: v.value}, true
		}
	case vBare:
		c.bare(v, 0, "") // a part of a concatenation needs a width of its own
	case vOp, vNot, vSelect:
		if c.widthOf(v) > 0 {
			return c.expr(v, 0)
		}
		if !c.unknownRefs(v) {
			c.errorf("E020", v.span, "'%s' has no width of its own, so it cannot be part of '%s'", v.text, whole).
				WithHelp("give one of its operands a width of its own, such as 8'd1 instead of 'd1")
		}
	case vBad:
		c.markUsed(v)
	}
	return operand{}, false
}

// noOwnWidth reports a part of a concatenation that has no width of its own.
// gap is the width that completes the bus, 0 when it cannot be told: the
// target has no width, more than one part takes it, or another part failed.
func (c *ctx) noOwnWidth(v rValue, whole string, gap int) {
	d := c.errorf("E020", v.span, "'%s' has no width of its own, so it cannot be part of '%s'", v.text, whole)
	if gap > 0 && v.kind != vFill && !builtin.Fits(v.value, gap) {
		// A width of gap bits would not hold the value: that help is E022.
		d.WithHelp("%d needs %s, but the other parts leave room for %d", v.value, diag.Count(bitsFor(v.value), "bit"), gap)
		return
	}
	// With no gap, the example has 4 bits for a fill and 8 for a value,
	// or the bits the value needs.
	example := max(8, bitsFor(v.value))
	switch v.kind {
	case vComp:
		name := compName(v.text)
		if gap > 0 {
			d.WithHelp("give it a width, such as ${%s:%d}", name, gap)
		} else {
			d.WithHelp("give it a width of its own, such as ${%s:%d}", name, example)
		}
	case vFill:
		if gap > 0 {
			ones := uint64(0) // '0 fills with zeros, '1 with ones
			if v.value == 1 {
				ones = builtin.Mask(gap)
			}
			d.WithHelp("use a sized literal, such as %d'h%X", gap, ones)
		} else {
			d.WithHelp("use a sized literal with the width this part needs, such as 4'h%s for 4 bits",
				map[uint64]string{0: "0", 1: "F"}[v.value])
		}
	case vUnsized:
		if gap > 0 {
			d.WithHelp("use a sized literal, such as %d'd%d", gap, v.value)
		} else {
			d.WithHelp("use a sized literal with the width this part needs, such as %d'd%d for %d bits", example, v.value, example)
		}
	}
}

// catValue builds the bus of a concatenation or repetition. w is the width
// the bus must have, 0 when it is not known. Constant parts fold into one
// constant; otherwise the bus is a hidden signal, driven part by part from
// the high bits down.
func (c *ctx) catValue(v rValue, w int) (operand, bool) {
	var ops []operand
	width, ok, constant := 0, true, true
	var widthless []rValue // the parts with no width of their own
	for _, p := range v.parts {
		if p.kind == vFill || p.kind == vUnsized || (p.kind == vComp && p.width == 0) {
			widthless = append(widthless, p)
			continue
		}
		op, good := c.ownWidth(p, v.text)
		if !good {
			ok = false
			continue
		}
		ops = append(ops, op)
		width += op.width
		constant = constant && op.sig == nil
	}
	if len(widthless) > 0 {
		// The width a widthless part needs is what the other parts leave
		// of the width the bus must have — but only one part can take it,
		// and only when every other part has its width (ok).
		gap := 0
		if ok && len(widthless) == 1 && w > 0 && v.repeat > 0 && w%v.repeat == 0 {
			if g := w/v.repeat - width; g >= 1 && g <= 64 {
				gap = g
			}
		}
		for _, p := range widthless {
			c.noOwnWidth(p, v.text, gap)
		}
		ok = false
	}
	if !ok {
		return operand{}, false
	}
	total := width * v.repeat
	if total > 64 {
		c.errorf("E052", v.span, "'%s' is %d bits wide, but a signal has 1 to 64 bits", v.text, total)
		return operand{}, false
	}
	if constant {
		var val uint64
		for range v.repeat {
			for _, op := range ops {
				val = val<<op.width | op.value
			}
		}
		return operand{width: total, value: val, text: v.text}, true
	}
	bus := c.hiddenSignal(v.text, total, v.span).sig
	lo := total
	for range v.repeat {
		for _, op := range ops {
			lo -= op.width
			c.t.copies = append(c.t.copies, &copyOp{src: op, dst: operand{sig: bus, lo: lo, width: op.width}, span: v.span, name: v.text})
		}
	}
	return operand{sig: bus, width: total}, true
}

// hiddenSignal declares a signal that has no name in the source: the bus of a
// concatenation, or the result of an operator or a select. It is named after
// the text that makes it, "#2" and so on when the text repeats.
func (c *ctx) hiddenSignal(text string, width int, at source.Span) operand {
	n := c.hiddenN[text]
	c.hiddenN[text]++
	name := text
	if n > 0 {
		name = fmt.Sprintf("%s#%d", text, n+1)
	}
	bus := &signal{name: name, width: width, kind: sigHidden, decl: at, used: true}
	c.t.signals = append(c.t.signals, bus)
	return operand{sig: bus, width: width}
}

// target resolves a signal that is driven by something w bits wide (w < 0:
// any width), and records the driver.
func (c *ctx) target(r rRef, w int, where, desc string, at source.Span) (operand, bool) {
	if r.bad {
		return operand{}, false
	}
	s := c.t.byName[r.name]
	if s == nil {
		if c.poisoned[r.name] {
			c.failed = true
			return operand{}, false
		}
		d := c.errorf("E032", r.nameSpan(), "unknown name '%s'", r.name)
		switch {
		case (r.index && !r.slice || r.elem != nil) && w > 1:
			d.WithHelp("declare the array first, as in 'wire %s[N][%d];', to drive its elements", r.name, w)
		case r.index || r.indexed():
			// The name's largest bit index over every reference, after 'for' is
			// expanded, not just the one being reported; written with the
			// loops' bound when that bound is the largest index.
			width := fmt.Sprint(c.maxIdx[r.name] + 1)
			if b := c.idxWidth[r.name]; b.text != "" && b.width == c.maxIdx[r.name]+1 {
				width = b.text // every bit up to the bound is referenced
			}
			d.WithHelp("declare it first, as in 'wire %s[%s];', to drive it bit by bit", r.name, width)
		default:
			if near := Suggest(r.name, c.signalNames()); near != "" {
				d.WithHelp("did you mean '%s'?", near)
			}
		}
		if r.index || r.indexed() {
			c.poisoned[r.name] = true // its reads say nothing more
		}
		return operand{}, false
	}
	if s.count > 0 || r.indexed() {
		return c.targetIndexed(s, r, w, where, desc, at)
	}
	return c.targetSignal(s, r, w, where, desc, at)
}

// targetSignal is target for the signal s that r names.
func (c *ctx) targetSignal(s *signal, r rRef, w int, where, desc string, at source.Span) (operand, bool) {
	if s.kind == sigIn {
		c.errorf("E032", r.span, "'in' port '%s' cannot be driven inside the chip", r.name).
			WithHelp("the chip that uses this one drives '%s'; drive a wire or an 'out' port instead", r.name)
		return operand{}, false
	}
	if s.kind == sigReg {
		s.bad = true // no W006 and no W001 for the same mistake
		if c.clock != nil {
			c.clock.used = true
		}
		c.errorf("E037", r.span, "'%s' is a register: write it in an 'on rising %s' block", r.name, c.clockName()).
			WithHelp("a register changes only at the clock edge: 'on rising %s { %s <- ...; }'", c.clockName(), r.name)
		return operand{}, false
	}
	lo, width, ok := c.bits(s, r)
	if !ok {
		return operand{}, false
	}
	if w >= 0 && !s.bad && width != w {
		c.errorf("E020", r.span, "width mismatch on %s: expected %s, got %d (signal '%s')", where, diag.Count(w, "bit"), width, r.text).
			WithHelp("the pin has %s, so the signal it drives needs %s too", diag.Count(w, "bit"), diag.Count(w, "bit"))
		return operand{}, false
	}
	s.drivers = append(s.drivers, driver{lo: lo, width: width, desc: desc, span: at})
	return operand{sig: s, lo: lo, width: width}, true
}

func (c *ctx) buildAssign(pa *pendAssign) {
	text := ast.ValueString(pa.stmt.Target) + " <- " + ast.ValueString(pa.stmt.Source)
	if pa.stmt.Reversed {
		text = ast.ValueString(pa.stmt.Source) + " -> " + ast.ValueString(pa.stmt.Target)
	}
	if pa.skip {
		c.markUsed(pa.src)
		return
	}
	if c.t.byName[pa.target.name] == nil && !pa.target.index && !pa.target.indexed() && !pa.target.bad && !c.poisoned[pa.target.name] {
		switch pa.src.kind {
		case vOp, vNot, vSelect:
			c.expr(pa.src, 0) // reports what hides the width
			return
		case vBare:
			c.bare(pa.src, 0, "")
			return
		case vFill, vComp, vUnsized:
			c.errorf("E020", pa.target.span, "cannot tell the width of '%s': '%s' takes the width of what it connects to",
				pa.target.name, pa.src.text).
				WithHelp("declare it with 'wire %s[N];', or give the value a width, such as ${NAME:N}", pa.target.name)
			return
		case vCat:
			c.catValue(pa.src, 0) // reports the part without a width
			return
		case vRef:
			c.read(pa.src.ref) // reports the unknown source
			return
		}
	}
	dst, ok := c.target(pa.target, -1, "", "'"+text+"'", pa.target.span)
	if !ok {
		c.markUsed(pa.src)
		return
	}
	src, ok := c.input(pa.src, dst.width, fmt.Sprintf("the assignment to '%s'", pa.target.text))
	if !ok {
		return
	}
	c.t.copies = append(c.t.copies, &copyOp{src: src, dst: dst, span: pa.target.span, name: pa.target.text})
}

// --- pass 4: drivers and unused signals ---

func (c *ctx) checkDrivers() {
	quiet := c.checkArrays()
	for _, s := range c.t.signals {
		if s.count > 0 || quiet[s] {
			continue // checked as an array
		}
		if s.kind == sigReg {
			if !s.used && !s.bad && s.written != nil {
				c.d.warnf("W001", s.decl, "register '%s' is never read", s.name).
					WithHelp("remove it if the chip does not need it, with its statement in the clock block")
			}
			continue
		}
		if s.clock && !s.used && !s.bad {
			c.d.warnf("W001", s.decl, "the clock '%s' is never used", s.name).
				WithHelp("connect it to the clock pins of the chips with state, as in 'clk <- %s', or remove 'in clock %s;' if chip %s has none",
					s.name, s.name, c.t.chip.Name.Name)
		}
		if s.bad || s.kind == sigIn || s.kind == sigHidden {
			continue
		}
		owner := make([]int, s.width)
		for i := range owner {
			owner[i] = -1
		}
		reported := map[[2]int]bool{}
		for di, dr := range s.drivers {
			for b := dr.lo; b < dr.lo+dr.width; b++ {
				prev := owner[b]
				if prev < 0 {
					owner[b] = di
					continue
				}
				if reported[[2]int{prev, di}] {
					continue
				}
				reported[[2]int{prev, di}] = true
				p := s.drivers[prev]
				lo, hi := max(p.lo, dr.lo), min(p.lo+p.width, dr.lo+dr.width)-1
				c.errorf("E030", dr.span, "%s of '%s' %s two drivers: %s and %s",
					bitRange(lo, hi), s.name, verb(lo, hi, "has", "have"), p.desc, dr.desc).
					WithHelp("drive each bit from one place, or choose between the values with a Mux")
			}
		}
		var undriven []string
		for b := s.width - 1; b >= 0; b-- {
			if owner[b] >= 0 {
				continue
			}
			lo := b
			for lo > 0 && owner[lo-1] < 0 {
				lo--
			}
			undriven = append(undriven, rangeText(lo, b))
			b = lo
		}
		switch {
		case len(s.drivers) == 0 && !s.used && s.kind == sigWire:
			c.d.warnf("W001", s.decl, "wire '%s' is never used", s.name).
				WithHelp("remove it if the chip does not need it")
		case len(undriven) == 1 && len(s.drivers) == 0:
			c.errorf("E031", s.decl, "'%s' is never driven", s.name).
				WithHelp("connect an instance output to it, as in 'y -> %s', or assign it: '%s <- ...;'", s.name, s.name)
		case len(undriven) == 1 && !strings.Contains(undriven[0], ".."):
			c.errorf("E031", s.decl, "bit %s of '%s' is never driven", undriven[0], s.name).
				WithHelp("drive it too, as in '%s[%s] <- ...;'", s.name, undriven[0])
		case len(undriven) > 0:
			c.errorf("E031", s.decl, "bits %s of '%s' are never driven", joinAnd(undriven), s.name).
				WithHelp("drive them too, as in '%s[%s] <- ...;'", s.name, undriven[0])
		case !s.used && s.kind != sigOut && s.elemOf == nil:
			switch s.kind {
			case sigImplicit:
				c.d.warnf("W001", s.decl, "'%s' is never used", s.name).
					WithHelp("discard an output you do not need with 'pin -> _'")
			default:
				c.d.warnf("W001", s.decl, "wire '%s' is never used", s.name).
					WithHelp("remove it if the chip does not need it")
			}
		}
	}
}

// checkArrays checks what concerns a whole array: a register array that
// nothing reads (W001), and a wire array that nothing drives (E031) or
// uses (W001), reported once and not for each element, which it returns.
func (c *ctx) checkArrays() map[*signal]bool {
	quiet := map[*signal]bool{}
	for _, s := range c.t.signals {
		switch {
		case s.count == 0 || s.bad:
		case s.kind == sigReg:
			if !s.used {
				c.d.warnf("W001", s.decl, "register array '%s' is never read", s.name).
					WithHelp("remove it if the chip does not need it")
			}
		default:
			driven, used := false, false
			for _, e := range s.elems {
				driven = driven || len(e.drivers) > 0
				used = used || e.used
			}
			if driven {
				continue
			}
			for _, e := range s.elems {
				quiet[e] = true
			}
			if used {
				c.errorf("E031", s.decl, "wire array '%s' is never driven", s.name).
					WithHelp("drive its elements, as in '%s[0] <- ...;', or all of them in a for", s.name)
			} else {
				c.d.warnf("W001", s.decl, "wire array '%s' is never used", s.name).
					WithHelp("remove it if the chip does not need it")
			}
		}
	}
	return quiet
}

// bitRange returns "bit 3" or "bits 20..16".
func bitRange(lo, hi int) string {
	if lo == hi {
		return fmt.Sprintf("bit %d", lo)
	}
	return fmt.Sprintf("bits %d..%d", hi, lo)
}

func rangeText(lo, hi int) string {
	if lo == hi {
		return fmt.Sprint(lo)
	}
	return fmt.Sprintf("%d..%d", hi, lo)
}

func verb(lo, hi int, one, many string) string {
	if lo == hi {
		return one
	}
	return many
}
