package token

type TokenType string

type Token struct {
	Type    TokenType
	Literal string
	Line    int
	Col     int
}

const (
	// KEYWORDS
	KeywordFn     TokenType = "fn"
	KeywordStruct TokenType = "struct"
	KeywordEnum   TokenType = "enum"

	KeywordPub  TokenType = "pub"
	KeywordIf   TokenType = "if"
	KeywordElse TokenType = "else"

	KeywordFor    TokenType = "for"
	KeywordIn     TokenType = "in"
	KeywordReturn TokenType = "return"

	KeywordAnd   TokenType = "and"
	KeywordOr    TokenType = "or"
	KeywordNot   TokenType = "not"
	KeywordTrue  TokenType = "true"
	KeywordFalse TokenType = "false"

	KeywordIs     TokenType = "is"
	KeywordSpawn  TokenType = "spawn"
	KeywordExtern TokenType = "extern"

	// Identifiers & Literals
	Ident         TokenType = "ident"
	LiteralInt    TokenType = "int"
	LiteralString TokenType = "str"
	LiteralFloat  TokenType = "float"

	// Delimiters, Arrows (ans Operators ?)
	LParen   TokenType = "("
	RParen   TokenType = ")"
	LBrace   TokenType = "{"
	RBrace   TokenType = "}"
	Comma    TokenType = ","
	Ellipsis TokenType = "..."
	Colon    TokenType = ":"
	Dot      TokenType = "."
	Arrow    TokenType = "->"

	OpAdd       TokenType = "+"
	OpSub       TokenType = "-"
	OpMul       TokenType = "*"
	OpDiv       TokenType = "/"
	OpMod       TokenType = "%"
	OpAssign    TokenType = "="
	OpDeclare   TokenType = ":="
	OpAddAssign TokenType = "+="
	OpSubAssign TokenType = "-="
	OpMulAssign TokenType = "*="
	OpEqual     TokenType = "=="
	OpNotEqual  TokenType = "!="
	OpLT        TokenType = "<"
	OpLTE       TokenType = "<="
	OpGT        TokenType = ">"
	OpGTE       TokenType = ">="

	// Special Sentinel
	TokenEOF     TokenType = "eof"
	TokenIllegal TokenType = "illegal"
)

var keywords = map[string]TokenType{
	"fn":     KeywordFn,
	"struct": KeywordStruct,
	"enum":   KeywordEnum,
	"pub":    KeywordPub,
	"if":     KeywordIf,
	"else":   KeywordElse,
	"for":    KeywordFor,
	"in":     KeywordIn,
	"return": KeywordReturn,
	"and":    KeywordAnd,
	"or":     KeywordOr,
	"not":    KeywordNot,
	"true":   KeywordTrue,
	"false":  KeywordFalse,
	"is":     KeywordIs,
	"spawn":  KeywordSpawn,
	"extern": KeywordExtern,
}

func LookupIdent(ident string) TokenType {
	if tok, ok := keywords[ident]; ok {
		return tok
	}
	return Ident
}
