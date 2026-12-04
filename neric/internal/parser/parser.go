package parser

import (
	"fmt"
	"strconv"

	token "neric/internal/lexer"
)

type Parser struct {
	tokens []token.Token
	pos    int
}

func ParseCode(src string) (*Program, error) {
	p := &Parser{
		tokens: token.TokenizeAll(src),
		pos:    0,
	}
	return p.parseProgram()
}

func (p *Parser) cur() token.Token {
	if p.pos >= len(p.tokens) {
		return p.tokens[len(p.tokens)-1]
	}
	return p.tokens[p.pos]
}

func (p *Parser) advance() token.Token {
	tok := p.cur()
	if p.pos < len(p.tokens)-1 {
		p.pos++
	}
	return tok
}

func (p *Parser) expect(expectedType token.TokenType) (token.Token, error) {
	tok := p.cur()
	if tok.Type == token.TokenIllegal {
		return tok, fmt.Errorf("line %d, col %d: illegal token %q",
			tok.Line, tok.Col, tok.Literal)
	}
	if tok.Type != expectedType {
		return tok, fmt.Errorf("line %d, col %d: expected %q, got %q (%q)",
			tok.Line, tok.Col, expectedType, tok.Type, tok.Literal)
	}
	return p.advance(), nil
}

func (p *Parser) parseProgram() (*Program, error) {
	prog := &Program{}
	for p.cur().Type != token.TokenEOF {
		if p.cur().Type == token.TokenIllegal {
			tok := p.cur()
			return nil, fmt.Errorf("line %d, col %d: illegal token %q",
				tok.Line, tok.Col, tok.Literal)
		}
		fn, err := p.parseFunction()
		if err != nil {
			return nil, err
		}
		prog.Functions = append(prog.Functions, fn)
	}
	if len(prog.Functions) == 0 {
		return nil, fmt.Errorf("empty program: expected at least one function")
	}
	return prog, nil
}

func (p *Parser) parseFunction() (*FunctionDecl, error) {
	fn := &FunctionDecl{}

	if p.cur().Type == token.KeywordPub {
		fn.IsPub = true
		p.advance()
	}

	if _, err := p.expect(token.KeywordFn); err != nil {
		return nil, err
	}

	nameTok, err := p.expect(token.Ident)
	if err != nil {
		return nil, err
	}
	fn.Name = nameTok.Literal

	if _, err := p.expect(token.LParen); err != nil {
		return nil, err
	}
	if _, err := p.expect(token.RParen); err != nil {
		return nil, err
	}
	if _, err := p.expect(token.Arrow); err != nil {
		return nil, err
	}

	retTypeTok, err := p.expect(token.Ident)
	if err != nil {
		return nil, err
	}
	fn.ReturnType = retTypeTok.Literal

	if _, err := p.expect(token.LBrace); err != nil {
		return nil, err
	}

	retStmt, err := p.parseReturnStmt()
	if err != nil {
		return nil, err
	}
	fn.Body = retStmt

	if _, err := p.expect(token.RBrace); err != nil {
		return nil, err
	}

	return fn, nil
}

func (p *Parser) parseReturnStmt() (*ReturnStmt, error) {
	if _, err := p.expect(token.KeywordReturn); err != nil {
		return nil, err
	}

	valTok, err := p.expect(token.LiteralInt)
	if err != nil {
		return nil, err
	}

	val, err := strconv.Atoi(valTok.Literal)
	if err != nil {
		return nil, fmt.Errorf("line %d, col %d: invalid integer %q: %w",
			valTok.Line, valTok.Col, valTok.Literal, err)
	}

	return &ReturnStmt{Value: val}, nil
}