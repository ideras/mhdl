// Package ast declares the syntax tree of Mini-HDL source files.
//
// The tree keeps two kinds of operand apart. A Value is a signal, a literal
// or an expression on signals that drives one (a, x[7..4], 8'hFF, '0, $LIMIT,
// a & b, select op { ... }). An Expr is a compile-time integer expression
// (N-1, clog2(NREGS)), used for widths, bounds, generic arguments and
// conditions.
package ast

import "github.com/ideras/mhdl/source"

// Node is implemented by every node of the tree.
type Node interface {
	Span() source.Span
}

// File is one parsed source file.
type File struct {
	Source  *source.File
	Enums   []*Enum
	Structs []*Struct
	Chips   []*Chip
}

// Enum gives names to values of one width: "enum Light[2] { Green = 0,
// Yellow = 1, Red = 2 }".
type Enum struct {
	At      source.Span // from "enum" to the closing brace
	Name    *Ident
	Width   Expr
	Members []*Member
}

// Member is one name of an enum. Its value is an *IntValue or a *SizedLit.
type Member struct {
	Name  *Ident
	Value Value
}

// Struct declares a bundle of named fields: "struct IfId { pc4[32], inst[32]
// }".
type Struct struct {
	At     source.Span // from "struct" to the closing brace
	Name   *Ident
	Fields []*Field
}

// Field is one field of a struct, written like a port: "aluOp[2]", or, with
// the enum or the struct that types it, "Control ctl".
type Field struct {
	Type  *Ident // nil for bits
	Name  *Ident
	Width Expr // nil for 1 bit, or with a type
}

// Ident is a name. In an expression it refers to a parameter, a const or a
// loop variable.
type Ident struct {
	At   source.Span
	Name string
}

// Chip is a chip definition.
type Chip struct {
	At     source.Span // from "chip" to the closing brace
	Name   *Ident
	Params []*Param
	Ports  []*Port
	Regs   []*RegLine // the registers, declared after the ports
	Body   []Stmt     // the statements of the impl block
}

// RegLine declares registers: "reg value[N], ready;", or register arrays,
// "reg r[32][32];". Args, written after reg, give the arrays of the line
// their cell addresses: "reg<BASE = 0x00400000, STRIDE = 4> imem[1024][32];".
type RegLine struct {
	At    source.Span
	Args  []*GenericArg
	Decls []*Decl
}

// Param is a generic parameter of a chip.
type Param struct {
	Name    *Ident
	Default Expr // nil when the parameter is required
}

// Dir is the direction of a port.
type Dir uint8

const (
	Input Dir = iota
	Output
)

func (d Dir) String() string {
	if d == Output {
		return "out"
	}
	return "in"
}

// Port is one port declaration line, such as "in a[N], b[N], cin;", or the
// chip's clock, "in clock clk;", which has one 1-bit Decl.
type Port struct {
	At    source.Span
	Dir   Dir
	Clock bool
	Decls []*Decl
}

// Decl declares one port, wire or register. A wire may drive itself from a
// value at once: "wire s[N] <- {$N{sel}};". An array has two brackets, the
// count first: "wire q[8][32];". A type names the enum that gives the signal
// its width, "reg Light state;", or the struct that gives it its fields,
// "wire Control ctl;".
type Decl struct {
	At    source.Span
	Type  *Ident // the enum or struct, for every name of the line; nil for bits
	Name  *Ident
	Count Expr  // an array: its number of elements; nil for a single signal
	Width Expr  // nil for a 1-bit signal, or, with Init, for the width of Init
	Init  Value // nil unless written "name <- value"
}

// Stmt is a statement of an impl block.
type Stmt interface {
	Node
	stmtNode()
}

// WireStmt is "wire a, b[8];".
type WireStmt struct {
	At    source.Span
	Decls []*Decl
}

// ConstStmt is "const H = N / 2;".
type ConstStmt struct {
	At    source.Span
	Name  *Ident
	Value Expr
}

// AssignStmt connects a value to a signal: "cout <- c[N-1];", or, when
// Reversed, "32'd0 -> zeroBus;".
type AssignStmt struct {
	At       source.Span
	Target   *Ref
	Source   Value
	Reversed bool // written as "source -> target"
}

// InstanceStmt instantiates a chip: "Mux<32> pcMux(a <- pc4, ...);".
type InstanceStmt struct {
	At    source.Span
	Chip  *Ident
	Args  []*GenericArg
	Label *Label // nil when the instance has no label
	Conns []*Conn
}

// ForStmt is "for i = 0 .. N-1 { ... }".
type ForStmt struct {
	At       source.Span
	Var      *Ident
	From, To Expr
	Body     []Stmt
}

// IfStmt is "if (cond) { ... } else { ... }". Else is nil when there is no
// else branch. "else if" is stored as an Else holding one IfStmt, with
// ElseIf set so the printer writes it back the same way.
type IfStmt struct {
	At     source.Span
	Cond   Expr
	Then   []Stmt
	Else   []Stmt
	ElseIf bool
}

// ClockBlock is "on rising clk { value <- next; }": the registers it writes
// take their new values at the rising edge of the clock, all at once.
type ClockBlock struct {
	At    source.Span
	Clock *Ident
	Body  []*AssignStmt
}

// MemStmt is "init TARGET { ... }", the power-on contents of a memory, or,
// when Names is set, "names TARGET { ... }", the names of its cells. The
// target is an instance of a memory, or a memory inside an instance, by its
// path: rf, fa[2], cpu.rf.
type MemStmt struct {
	At      source.Span
	Names   bool
	Target  []*Label // the labels of the path, outermost first
	Entries []*Entry
}

// TargetSpan returns the span of the target: "cpu.rf".
func (s *MemStmt) TargetSpan() source.Span {
	return s.Target[0].At.To(s.Target[len(s.Target)-1].At)
}

// Keyword returns "init" or "names".
func (s *MemStmt) Keyword() string {
	if s.Names {
		return "names"
	}
	return "init"
}

// Entry is one entry of init or names: a value (init: an *IntValue, a
// *SizedLit or a *CompValue) or a name (names: a *StringLit), after an
// optional position. Pos is nil, an *IntValue or a *CompValue (an address),
// or, in init, a *StringLit (a cell name).
type Entry struct {
	At    source.Span
	Pos   Value
	Value Value
}

// ProbeStmt is "probe pc, inst;".
type ProbeStmt struct {
	At   source.Span
	Refs []*Ref
}

// Label names an instance, as in "fa[i]".
type Label struct {
	At    source.Span
	Name  *Ident
	Index Expr // nil when the label has no index
}

// GenericArg is one generic argument: positional ("32") or named ("N = 32").
type GenericArg struct {
	Name  *Ident // nil for a positional argument
	Value Expr
}

// Conn connects a pin: "a <- signal" (an input), or, when Out is set,
// "y -> signal" (an output). For an output, Signal is a *Ref or a *Discard.
type Conn struct {
	At     source.Span
	Pin    *Ident
	Out    bool
	Signal Value
}

// Value is a signal reference or a literal that drives a signal.
type Value interface {
	Node
	valueNode()
}

// Ref refers to a signal, one bit of it or a slice of it: x, x[3], x[7..4];
// an element of an array, q[3], and a bit or a slice of it, q[3][7..4]. An
// index that names a signal picks at run time: x[sel], q[ra], q[ra][0].
//
// The parser does not know whether a name is an array, so one bracket is in
// Hi (or Pick), and the first of two is in Elem. Hi holds an index written
// as a compile-time expression (x[3], q[N-1], also q[ra], which the
// elaborator finds to be a signal); Pick holds one that only a signal
// expression can be (q[ra + 'd1], imem[pc[11..2]]).
type Ref struct {
	At     source.Span
	Name   *Ident
	Fields []*Ident // a field of a struct: ctl.aluOp, or idex.ctl.aluOp in a nested one
	Elem   *Index   // the first of two brackets: q[3][7..4]; nil with one bracket or none
	Hi     Expr     // the index, or the high bound of a slice; nil for the whole signal
	Lo     Expr     // the low bound of a slice; nil unless it is a slice
	Pick   Value    // in place of Hi: an index written as a signal expression
}

// Path is the name of the signal or field: "ctl", "ctl.aluOp".
func (r *Ref) Path() string {
	path := r.Name.Name
	for _, f := range r.Fields {
		path += "." + f.Name
	}
	return path
}

// Index is the first of two brackets of a Ref: an expression, or a signal
// expression.
type Index struct {
	At    source.Span // the brackets
	Expr  Expr
	Value Value
}

// StructLit is a value of a struct, field by field: "Control { regDst: '1,
// aluOp: 2'b10, _: '0 }".
type StructLit struct {
	At     source.Span
	Type   *Ident
	Fields []*FieldValue
}

// FieldValue is one field of a StructLit. Name is nil for "_", the value of
// the fields left out, which At points to.
type FieldValue struct {
	At    source.Span // the name, or "_"
	Name  *Ident
	Value Value
}

// SizedLit is a sized literal such as 8'hFF.
type SizedLit struct {
	At    source.Span
	Text  string
	Width int // 0 when the width is invalid (already reported as E022)
	Value uint64
}

// FillLit is '0 or '1.
type FillLit struct {
	At   source.Span
	Ones bool
}

// BoolLit is true or false.
type BoolLit struct {
	At    source.Span
	Value bool
}

// CompValue is a compile-time value used as a signal: $LIMIT, ${LIMIT} or
// ${LIMIT:N}, or a member of an enum, $Light.Red.
type CompValue struct {
	At     source.Span
	Name   *Ident
	Member *Ident // nil unless written $NAME.MEMBER
	Braced bool
	Width  Expr // nil unless written ${NAME:WIDTH}
}

// IntValue is a bare integer where a signal is expected. It is always an
// error (E023), which the checker reports, since it knows the width the value
// should have. It is also a select label and an entry of init or names.
type IntValue struct {
	At    source.Span
	Text  string
	Value uint64
}

// Concat joins values into one bus, the first in the high bits:
// {pc4[31..28], inst[25..0], 2'b00}.
type Concat struct {
	At    source.Span
	Parts []Value
}

// Repeat repeats values Count times: {$N{sel}}, {4{a, b}}. Count is a
// *CompValue without a width ($N, ${N}) or an *IntValue (4).
type Repeat struct {
	At    source.Span
	Count Value
	Parts []Value
}

// Discard is "_" as the target of an output pin, and the label "any other
// value" of a select arm.
type Discard struct {
	At source.Span
}

// StringLit is a string, "$gp": the name of a memory cell, in init and
// names only.
type StringLit struct {
	At    source.Span
	Value string // without the quotes
}

// UnsizedLit is a number with a base and no width, such as 'd1, 'h3F or
// 'b101. It takes the width of the other operand, or of what it connects to.
type UnsizedLit struct {
	At    source.Span
	Text  string
	Value uint64
}

// Not is the bitwise NOT of a signal: ~x.
type Not struct {
	At source.Span // from '~' to the end of X
	X  Value
}

// Operation is a binary operator on signals: a & b, count + 'd1, x == y.
type Operation struct {
	Op   SigOp
	OpAt source.Span
	X, Y Value
}

// ParenValue is a value in parentheses: (a & b).
type ParenValue struct {
	At source.Span
	X  Value
}

// Select is a multiplexer written as a table: select sel { 0: a, 1: b, _: c }.
// Selector is a *Ref, a *Concat or a *ParenValue.
type Select struct {
	At       source.Span
	Selector Value
	Arms     []*Arm
}

// Arm is one arm of a select: its labels and its value. A label is an
// *IntValue, a *SizedLit, a *CompValue or a *Discard ("_", any other value).
type Arm struct {
	At     source.Span
	Labels []Value
	Value  Value
}

// SigOp is a binary operator on signals.
type SigOp uint8

const (
	SigAdd SigOp = iota + 1
	SigSub
	SigLt
	SigLe
	SigGt
	SigGe
	SigEq
	SigNe
	SigAnd
	SigXor
	SigOr
)

var sigOpText = [...]string{
	SigAdd: "+", SigSub: "-", SigLt: "<", SigLe: "<=", SigGt: ">", SigGe: ">=",
	SigEq: "==", SigNe: "!=", SigAnd: "&", SigXor: "^", SigOr: "|",
}

func (op SigOp) String() string { return sigOpText[op] }

// Precedence returns how tightly op binds; higher binds tighter: + -, then
// < <= > >=, then == !=, then &, then ^, then |. ~ binds tighter than all.
func (op SigOp) Precedence() int {
	switch op {
	case SigAdd, SigSub:
		return 6
	case SigLt, SigLe, SigGt, SigGe:
		return 5
	case SigEq, SigNe:
		return 4
	case SigAnd:
		return 3
	case SigXor:
		return 2
	case SigOr:
		return 1
	}
	return 0
}

// Bitwise reports whether op is &, | or ^.
func (op SigOp) Bitwise() bool { return op == SigAnd || op == SigOr || op == SigXor }

// Compare reports whether op is a comparison, whose result is one bit.
func (op SigOp) Compare() bool { return op >= SigLt && op <= SigNe }

// Expr is a compile-time integer expression.
type Expr interface {
	Node
	exprNode()
}

// IntLit is an integer literal in an expression.
type IntLit struct {
	At    source.Span
	Text  string
	Value uint64
}

// Paren is a parenthesized expression.
type Paren struct {
	At source.Span
	X  Expr
}

// Binary is a binary operation.
type Binary struct {
	Op   BinOp
	OpAt source.Span
	X, Y Expr
}

// Call is a call of a compile-time function, such as clog2(N).
type Call struct {
	At   source.Span
	Func *Ident
	Args []Expr
}

// BinOp is a binary operator of compile-time expressions.
type BinOp uint8

const (
	Add BinOp = iota + 1
	Sub
	Mul
	Div
	Mod
	Shl
	Shr
	Lt
	Le
	Gt
	Ge
	Eq
	Ne
	LogAnd
	LogOr
)

var opText = [...]string{
	Add: "+", Sub: "-", Mul: "*", Div: "/", Mod: "%", Shl: "<<", Shr: ">>",
	Lt: "<", Le: "<=", Gt: ">", Ge: ">=", Eq: "==", Ne: "!=", LogAnd: "&&", LogOr: "||",
}

func (op BinOp) String() string { return opText[op] }

// Precedence returns how tightly op binds; higher binds tighter. The order
// is C's: * / %, then + -, then << >>, then < <= > >=, then == !=, then &&,
// then ||.
func (op BinOp) Precedence() int {
	switch op {
	case Mul, Div, Mod:
		return 7
	case Add, Sub:
		return 6
	case Shl, Shr:
		return 5
	case Lt, Le, Gt, Ge:
		return 4
	case Eq, Ne:
		return 3
	case LogAnd:
		return 2
	case LogOr:
		return 1
	}
	return 0
}

func (x *Ident) Span() source.Span        { return x.At }
func (x *Chip) Span() source.Span         { return x.At }
func (x *Port) Span() source.Span         { return x.At }
func (x *Decl) Span() source.Span         { return x.At }
func (x *WireStmt) Span() source.Span     { return x.At }
func (x *ConstStmt) Span() source.Span    { return x.At }
func (x *AssignStmt) Span() source.Span   { return x.At }
func (x *InstanceStmt) Span() source.Span { return x.At }
func (x *ForStmt) Span() source.Span      { return x.At }
func (x *IfStmt) Span() source.Span       { return x.At }
func (x *ProbeStmt) Span() source.Span    { return x.At }
func (x *MemStmt) Span() source.Span      { return x.At }
func (x *Entry) Span() source.Span        { return x.At }
func (x *StringLit) Span() source.Span    { return x.At }
func (x *RegLine) Span() source.Span      { return x.At }
func (x *ClockBlock) Span() source.Span   { return x.At }
func (x *Label) Span() source.Span        { return x.At }
func (x *Conn) Span() source.Span         { return x.At }
func (x *Ref) Span() source.Span          { return x.At }
func (x *Index) Span() source.Span        { return x.At }
func (x *SizedLit) Span() source.Span     { return x.At }
func (x *FillLit) Span() source.Span      { return x.At }
func (x *BoolLit) Span() source.Span      { return x.At }
func (x *CompValue) Span() source.Span    { return x.At }
func (x *Enum) Span() source.Span         { return x.At }
func (x *Struct) Span() source.Span       { return x.At }
func (x *StructLit) Span() source.Span    { return x.At }
func (x *IntValue) Span() source.Span     { return x.At }
func (x *Discard) Span() source.Span      { return x.At }
func (x *UnsizedLit) Span() source.Span   { return x.At }
func (x *Not) Span() source.Span          { return x.At }
func (x *Operation) Span() source.Span    { return x.X.Span().To(x.Y.Span()) }
func (x *ParenValue) Span() source.Span   { return x.At }
func (x *Select) Span() source.Span       { return x.At }
func (x *Arm) Span() source.Span          { return x.At }
func (x *Concat) Span() source.Span       { return x.At }
func (x *Repeat) Span() source.Span       { return x.At }
func (x *IntLit) Span() source.Span       { return x.At }
func (x *Paren) Span() source.Span        { return x.At }
func (x *Binary) Span() source.Span       { return x.X.Span().To(x.Y.Span()) }
func (x *Call) Span() source.Span         { return x.At }

// Span returns the span from the parameter's name to the end of its default.
func (x *Param) Span() source.Span {
	if x.Default == nil {
		return x.Name.At
	}
	return x.Name.At.To(x.Default.Span())
}

// Span returns the span of the argument, including its name.
func (x *GenericArg) Span() source.Span {
	if x.Name == nil {
		return x.Value.Span()
	}
	return x.Name.At.To(x.Value.Span())
}

func (*WireStmt) stmtNode()     {}
func (*ConstStmt) stmtNode()    {}
func (*AssignStmt) stmtNode()   {}
func (*InstanceStmt) stmtNode() {}
func (*ForStmt) stmtNode()      {}
func (*IfStmt) stmtNode()       {}
func (*ProbeStmt) stmtNode()    {}
func (*ClockBlock) stmtNode()   {}
func (*MemStmt) stmtNode()      {}

func (*Ref) valueNode()        {}
func (*SizedLit) valueNode()   {}
func (*FillLit) valueNode()    {}
func (*BoolLit) valueNode()    {}
func (*CompValue) valueNode()  {}
func (*IntValue) valueNode()   {}
func (*Discard) valueNode()    {}
func (*Concat) valueNode()     {}
func (*StructLit) valueNode()  {}
func (*Repeat) valueNode()     {}
func (*UnsizedLit) valueNode() {}
func (*Not) valueNode()        {}
func (*Operation) valueNode()  {}
func (*ParenValue) valueNode() {}
func (*Select) valueNode()     {}
func (*StringLit) valueNode()  {}

func (*Ident) exprNode()  {}
func (*IntLit) exprNode() {}
func (*Paren) exprNode()  {}
func (*Binary) exprNode() {}
func (*Call) exprNode()   {}
