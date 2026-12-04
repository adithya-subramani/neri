package token

type Lexer struct {
	input   string
	pos     int
	readPos int
	ch      byte
	Line    int
	Col     int
}

func NewLexer(input string) *Lexer {
	l := &Lexer{input: input, Line: 1}
	l.readChar()
	return l
}

func (l *Lexer) readChar() {
	if l.readPos >= len(l.input) {
		l.ch = 0
	} else {
		l.ch = l.input[l.readPos]
	}

	l.pos = l.readPos
	l.readPos++

	if l.ch == '\n' {
		l.Line++
		l.Col = 0
	} else {
		l.Col++
	}
}

func (l *Lexer) peekChar() byte {
	if l.readPos >= len(l.input) {
		return 0
	}
	return l.input[l.readPos]
}

func (l *Lexer) skipWhiteSpace() {
	for l.ch == ' ' || l.ch == '\t' || l.ch == '\n' || l.ch == '\r' {
		l.readChar()
	}
}

func (l *Lexer) skipComment() {
	for l.ch != '\n' && l.ch != 0 {
		l.readChar()
	}
}

func (l *Lexer) NextToken() Token {
	for {
		l.skipWhiteSpace()
		if l.ch == '/' && l.peekChar() == '/' {
			l.skipComment()
			continue
		}
		break
	}

	startLine := l.Line
	startCol := l.Col

	var tok Token

	switch l.ch {
	case '(':
		tok = Token{Type: LParen, Literal: "(", Line: startLine, Col: startCol}
	case ')':
		tok = Token{Type: RParen, Literal: ")", Line: startLine, Col: startCol}
	case '{':
		tok = Token{Type: LBrace, Literal: "{", Line: startLine, Col: startCol}
	case '}':
		tok = Token{Type: RBrace, Literal: "}", Line: startLine, Col: startCol}
	case '+':
		if l.peekChar() == '=' {
			l.readChar()
			tok = Token{Type: OpAddAssign, Literal: "+=", Line: startLine, Col: startCol}
		} else {
			tok = Token{Type: OpAdd, Literal: "+", Line: startLine, Col: startCol}
		}
	case '*':
		if l.peekChar() == '=' {
			l.readChar()
			tok = Token{Type: OpMulAssign, Literal: "*=", Line: startLine, Col: startCol}
		} else {
			tok = Token{Type: OpMul, Literal: "*", Line: startLine, Col: startCol}
		}
	case '/':
		tok = Token{Type: OpDiv, Literal: "/", Line: startLine, Col: startCol}
	case '%':
		tok = Token{Type: OpMod, Literal: "%", Line: startLine, Col: startCol}
	case '-':
		if l.peekChar() == '>' {
			l.readChar()
			tok = Token{Type: Arrow, Literal: "->", Line: startLine, Col: startCol}
		} else if l.peekChar() == '=' {
			l.readChar()
			tok = Token{Type: OpSubAssign, Literal: "-=", Line: startLine, Col: startCol}
		} else {
			tok = Token{Type: OpSub, Literal: "-", Line: startLine, Col: startCol}
		}
	case '=':
		if l.peekChar() == '=' {
			l.readChar()
			tok = Token{Type: OpEqual, Literal: "==", Line: startLine, Col: startCol}
		} else {
			tok = Token{Type: OpAssign, Literal: "=", Line: startLine, Col: startCol}
		}
	case '"':
		lit, ok := l.readString()
		if !ok {
			return Token{Type: TokenIllegal, Literal: lit, Line: startLine, Col: startCol}
		}
		return Token{Type: LiteralString, Literal: lit, Line: startLine, Col: startCol}
	case ',':
		tok = Token{Type: Comma, Literal: ",", Line: startLine, Col: startCol}
	case ':':
		if l.peekChar() == '=' {
			l.readChar()
			tok = Token{Type: OpDeclare, Literal: ":=", Line: startLine, Col: startCol}
		} else {
			tok = Token{Type: Colon, Literal: ":", Line: startLine, Col: startCol}
		}
	case '!':
		if l.peekChar() == '=' {
			l.readChar()
			tok = Token{Type: OpNotEqual, Literal: "!=", Line: startLine, Col: startCol}
		} else {
			tok = Token{Type: TokenIllegal, Literal: "!", Line: startLine, Col: startCol}
		}
	case '<':
		if l.peekChar() == '=' {
			l.readChar()
			tok = Token{Type: OpLTE, Literal: "<=", Line: startLine, Col: startCol}
		} else {
			tok = Token{Type: OpLT, Literal: "<", Line: startLine, Col: startCol}
		}
	case '>':
		if l.peekChar() == '=' {
			l.readChar()
			tok = Token{Type: OpGTE, Literal: ">=", Line: startLine, Col: startCol}
		} else {
			tok = Token{Type: OpGT, Literal: ">", Line: startLine, Col: startCol}
		}
	case '.':
		if l.peekChar() == '.' && l.pos+2 < len(l.input) && l.input[l.pos+2] == '.' {
			l.readChar()
			l.readChar()
			tok = Token{Type: Ellipsis, Literal: "...", Line: startLine, Col: startCol}
		} else {
			tok = Token{Type: Dot, Literal: ".", Line: startLine, Col: startCol}
		}
	case 0:
		tok = Token{Type: TokenEOF, Literal: "", Line: startLine, Col: startCol}
	default:
		if isLetter(l.ch) {
			lit := l.readIdentifier()
			return Token{Type: LookupIdent(lit), Literal: lit, Line: startLine, Col: startCol}
		}
		if isDigit(l.ch) {
			lit, tokType := l.readNumber()
			return Token{Type: tokType, Literal: lit, Line: startLine, Col: startCol}
		}
		tok = Token{Type: TokenIllegal, Literal: string(l.ch), Line: startLine, Col: startCol}
	}

	l.readChar()
	return tok
}

func (l *Lexer) readIdentifier() string {
	start := l.pos
	for isLetter(l.ch) || isDigit(l.ch) {
		l.readChar()
	}
	return l.input[start:l.pos]
}

func (l *Lexer) readNumber() (string, TokenType) {
	start := l.pos
	tokType := LiteralInt
	if l.ch == '0' && (l.peekChar() == 'x' || l.peekChar() == 'X' || l.peekChar() == 'b' || l.peekChar() == 'B') {
		l.readChar()
		base := l.ch
		l.readChar()
		for isDigit(l.ch) || (base == 'x' || base == 'X') && isHexDigit(l.ch) {
			l.readChar()
		}
		return l.input[start:l.pos], tokType
	}
	for isDigit(l.ch) {
		l.readChar()
	}
	if l.ch == '.' && isDigit(l.peekChar()) {
		tokType = LiteralFloat
		l.readChar()
		for isDigit(l.ch) {
			l.readChar()
		}
	}
	return l.input[start:l.pos], tokType
}

func (l *Lexer) readString() (string, bool) {
	l.readChar() // skip opening '"'
	var out []byte
	for l.ch != '"' && l.ch != 0 {
		if l.ch == '\\' {
			l.readChar()
			switch l.ch {
			case 'n':
				out = append(out, '\n')
			case 't':
				out = append(out, '\t')
			case 'r':
				out = append(out, '\r')
			case '\\':
				out = append(out, '\\')
			case '"':
				out = append(out, '"')
			case 0:
				return string(out), false
			default:
				out = append(out, '\\', l.ch)
			}
			l.readChar()
			continue
		}
		out = append(out, l.ch)
		l.readChar()
	}
	if l.ch == 0 {
		return string(out), false
	}
	l.readChar() // skip closing '"'
	return string(out), true
}

func isLetter(ch byte) bool {
	return (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || ch == '_'
}

func isDigit(ch byte) bool {
	return ch >= '0' && ch <= '9'
}

func isHexDigit(ch byte) bool {
	return isDigit(ch) || (ch >= 'a' && ch <= 'f') || (ch >= 'A' && ch <= 'F')
}

func TokenizeAll(src string) []Token {
	l := NewLexer(src)
	tokens := []Token{}
	for {
		tok := l.NextToken()
		tokens = append(tokens, tok)
		if tok.Type == TokenEOF {
			break
		}
	}
	return tokens
}
