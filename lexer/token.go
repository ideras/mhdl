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
	DollarName   // $LIMIT
	DollarLBrace // ${
	Discard      // _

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
	keywordEnd

	LArrow // <-
	RArrow // ->
	DotDot // ..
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
)

var keywords = map[string]Kind{
	"chip": Chip, "in": In, "out": Out, "impl": Impl, "wire": Wire, "const": Const,
	"for": For, "if": If, "else": Else, "probe": Probe, "true": True, "false": False,
}

var kindNames = [...]string{
	EOF: "end of file", Illegal: "illegal token", Ident: "name", Int: "integer",
	Sized: "sized literal", Fill: "fill literal", DollarName: "compile-time value",
	DollarLBrace: "'${'", Discard: "'_'",
	Chip: "'chip'", In: "'in'", Out: "'out'", Impl: "'impl'", Wire: "'wire'", Const: "'const'",
	For: "'for'", If: "'if'", Else: "'else'", Probe: "'probe'", True: "'true'", False: "'false'",
	LArrow: "'<-'", RArrow: "'->'", DotDot: "'..'", LBrack: "'['", RBrack: "']'",
	LParen: "'('", RParen: "')'", LBrace: "'{'", RBrace: "'}'", Lt: "'<'", Gt: "'>'",
	Le: "'<='", Ge: "'>='", Comma: "','", Semi: "';'", Colon: "':'", Assign: "'='",
	Plus: "'+'", Minus: "'-'", Star: "'*'", Slash: "'/'", Percent: "'%'", Shl: "'<<'",
	Shr: "'>>'", EqEq: "'=='", NotEq: "'!='", AndAnd: "'&&'", OrOr: "'||'",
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
	Value uint64 // Int and Sized: the value; Fill: 0 or 1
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
