package lexer

import "github.com/ideras/mhdl/source"

// Kind is the kind of a token.
type Kind uint8

const (
	EOF Kind = iota
	Illegal
	Ident
	Int          // 42, 0x2A, 0b101010
	Sized        // 32'd4, 8'hFF, 1'b0
	Fill         // '0, '1
	Unsized      // 'd1, 'h3F, 'b101: a number that takes the width of the other operand
	DollarName   // $LIMIT
	DollarLBrace // ${
	Discard      // _
	String       // "$gp": a cell name, valid only in init and names

	keywordStart
	Chip
	In
	Out
	Impl
	Wire
	Const
	For
	If
	Else
	Probe
	True
	False
	Select
	Reg
	keywordEnd

	LArrow // <-
	RArrow // ->
	DotDot // ..
	Dot    // ., valid only in the target of init and names: cpu.rf
	LBrack
	RBrack
	LParen
	RParen
	LBrace
	RBrace
	Lt
	Gt
	Le
	Ge
	Comma
	Semi
	Colon
	Assign // =
	Plus
	Minus
	Star
	Slash
	Percent
	Shl
	Shr
	EqEq
	NotEq
	AndAnd
	OrOr
	Tilde // ~
	Amp   // &
	Pipe  // |
	Caret // ^
)

var keywords = map[string]Kind{
	"chip": Chip, "in": In, "out": Out, "impl": Impl, "wire": Wire, "const": Const,
	"for": For, "if": If, "else": Else, "probe": Probe, "true": True, "false": False,
	"select": Select, "reg": Reg,
}

var kindNames = [...]string{
	EOF: "end of file", Illegal: "illegal token", Ident: "name", Int: "integer",
	Sized: "sized literal", Fill: "fill literal", Unsized: "unsized literal", DollarName: "compile-time value",
	DollarLBrace: "'${'", Discard: "'_'", String: "string",
	Chip: "'chip'", In: "'in'", Out: "'out'", Impl: "'impl'", Wire: "'wire'", Const: "'const'",
	For: "'for'", If: "'if'", Else: "'else'", Probe: "'probe'", True: "'true'", False: "'false'",
	Select: "'select'", Reg: "'reg'",
	LArrow: "'<-'", RArrow: "'->'", DotDot: "'..'", Dot: "'.'", LBrack: "'['", RBrack: "']'",
	LParen: "'('", RParen: "')'", LBrace: "'{'", RBrace: "'}'", Lt: "'<'", Gt: "'>'",
	Le: "'<='", Ge: "'>='", Comma: "','", Semi: "';'", Colon: "':'", Assign: "'='",
	Plus: "'+'", Minus: "'-'", Star: "'*'", Slash: "'/'", Percent: "'%'", Shl: "'<<'",
	Shr: "'>>'", EqEq: "'=='", NotEq: "'!='", AndAnd: "'&&'", OrOr: "'||'",
	Tilde: "'~'", Amp: "'&'", Pipe: "'|'", Caret: "'^'",
}

// String returns the kind as messages print it: "';'", "'chip'", "name".
func (k Kind) String() string {
	if int(k) < len(kindNames) && kindNames[k] != "" {
		return kindNames[k]
	}
	return "token"
}

// IsKeyword reports whether k is a reserved word.
func (k Kind) IsKeyword() bool { return k > keywordStart && k < keywordEnd }

// Token is one token of a source file.
type Token struct {
	Kind  Kind
	Span  source.Span
	Text  string // the source text, such as "8'hFF" or "$LIMIT"
	Value uint64 // Int, Sized and Unsized: the value; Fill: 0 or 1
	Width int    // Sized: the width in bits
	Msg   string // Illegal: what is wrong
	Help  string // Illegal: how to fix it, when known
}

// Describe returns the token as messages print it: "'Mux'", "keyword 'in'",
// "end of file".
func (t Token) Describe() string {
	switch {
	case t.Kind == EOF:
		return "end of file"
	case t.Kind.IsKeyword():
		return "keyword '" + t.Text + "'"
	default:
		return "'" + t.Text + "'"
	}
}
