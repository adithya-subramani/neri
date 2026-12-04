package parser

import (
	"fmt"
	"strconv"

	token "neric/internal/lexer"
)

const (
	precLowest  = 1
	precEquals  = 2 // == !=
	precCompare = 3 // < <= > >=
	precSum     = 4 // + -
	precProduct = 5 // * / %
	precPrefix  = 6 // -x
)

var precedences = map[token.TokenType]int{
	token.OpEqual:    precEquals,
	token.OpNotEqual: precEquals,
	token.OpLT:       precCompare,
	token.OpLTE:      precCompare,
	token.OpGT:       precCompare,
	token.OpGTE:      precCompare,
	token.OpAdd:      precSum,
	token.OpSub:      precSum,
	token.OpMul:      precProduct,
	token.OpDiv:      precProduct,
	token.OpMod:      precProduct,
}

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

func (p *Parser) peek() token.Token {
	if p.pos+1 >= len(p.tokens) {
		return p.tokens[len(p.tokens)-1]
	}
	return p.tokens[p.pos+1]
}

func (p *Parser) advance() token.Token {
	tok := p.cur()
	if p.pos < len(p.tokens)-1 {
		p.pos++
	}
	return tok
}

func (p *Parser) curPrecedence() int {
	if p, ok := precedences[p.cur().Type]; ok {
		return p
	}
	return precLowest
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
		if p.cur().Type == token.KeywordExtern {
			ext, err := p.parseExternDecl()
			if err != nil {
				return nil, err
			}
			prog.Externs = append(prog.Externs, ext)
			continue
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

func (p *Parser) parseExternDecl() (*ExternDecl, error) {
	if _, err := p.expect(token.KeywordExtern); err != nil {
		return nil, err
	}
	if _, err := p.expect(token.KeywordFn); err != nil {
		return nil, err
	}

	nameTok, err := p.expect(token.Ident)
	if err != nil {
		return nil, err
	}

	params, isVariadic, err := p.parseParamList(true)
	if err != nil {
		return nil, err
	}

	if _, err := p.expect(token.Arrow); err != nil {
		return nil, err
	}

	retTypeTok, err := p.expect(token.Ident)
	if err != nil {
		return nil, err
	}

	return &ExternDecl{
		Name:       nameTok.Literal,
		Params:     params,
		IsVariadic: isVariadic,
		ReturnType: retTypeTok.Literal,
	}, nil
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

	params, _, err := p.parseParamList(false)
	if err != nil {
		return nil, err
	}
	fn.Params = params

	if _, err := p.expect(token.Arrow); err != nil {
		return nil, err
	}

	retTypeTok, err := p.expect(token.Ident)
	if err != nil {
		return nil, err
	}
	fn.ReturnType = retTypeTok.Literal

	body, err := p.parseBlock()
	if err != nil {
		return nil, err
	}
	fn.Body = body

	return fn, nil
}

func (p *Parser) parseBlock() ([]Stmt, error) {
	if _, err := p.expect(token.LBrace); err != nil {
		return nil, err
	}

	var stmts []Stmt
	for p.cur().Type != token.RBrace && p.cur().Type != token.TokenEOF {
		stmt, err := p.parseStmt()
		if err != nil {
			return nil, err
		}
		stmts = append(stmts, stmt)
	}

	if _, err := p.expect(token.RBrace); err != nil {
		return nil, err
	}
	return stmts, nil
}

func (p *Parser) parseParamList(allowVariadic bool) ([]Param, bool, error) {
	if _, err := p.expect(token.LParen); err != nil {
		return nil, false, err
	}

	var params []Param
	isVariadic := false

	if p.cur().Type == token.RParen {
		p.advance()
		return params, false, nil
	}

	for {
		if allowVariadic && p.cur().Type == token.Ellipsis {
			p.advance()
			isVariadic = true
			break
		}

		nameTok, err := p.expect(token.Ident)
		if err != nil {
			return nil, false, err
		}
		if _, err := p.expect(token.Colon); err != nil {
			return nil, false, err
		}
		typeTok, err := p.expect(token.Ident)
		if err != nil {
			return nil, false, err
		}
		params = append(params, Param{Name: nameTok.Literal, Type: typeTok.Literal})

		if p.cur().Type == token.Comma {
			p.advance()
			continue
		}
		break
	}

	if _, err := p.expect(token.RParen); err != nil {
		return nil, false, err
	}
	return params, isVariadic, nil
}

func (p *Parser) parseStmt() (Stmt, error) {
	tok := p.cur()
	switch tok.Type {
	case token.KeywordIf:
		return p.parseIfStmt()

	case token.KeywordReturn:
		return p.parseReturnStmt()

	case token.Ident:
		switch p.peek().Type {
		case token.OpDeclare:
			return p.parseDeclareStmt()
		case token.OpAssign:
			return p.parseAssignStmt()
		case token.LParen:
			expr, err := p.parseExpr(precLowest)
			if err != nil {
				return nil, err
			}
			return &ExprStmt{Expr: expr}, nil
		default:
			return nil, fmt.Errorf("line %d, col %d: expected ':=', '=', or '(' after identifier %q, got %q",
				p.peek().Line, p.peek().Col, tok.Literal, p.peek().Literal)
		}

	default:
		return nil, fmt.Errorf("line %d, col %d: unexpected token %q (%q) at start of statement",
			tok.Line, tok.Col, tok.Type, tok.Literal)
	}
}

func (p *Parser) parseIfStmt() (*IfStmt, error) {
	if _, err := p.expect(token.KeywordIf); err != nil {
		return nil, err
	}

	cond, err := p.parseExpr(precLowest)
	if err != nil {
		return nil, err
	}

	thenStmts, err := p.parseBlock()
	if err != nil {
		return nil, err
	}

	var elseStmts []Stmt
	if p.cur().Type == token.KeywordElse {
		p.advance()
		if p.cur().Type == token.KeywordIf {
			nestedIf, err := p.parseIfStmt()
			if err != nil {
				return nil, err
			}
			elseStmts = []Stmt{nestedIf}
		} else {
			elseStmts, err = p.parseBlock()
			if err != nil {
				return nil, err
			}
		}
	}

	return &IfStmt{Cond: cond, Then: thenStmts, Else: elseStmts}, nil
}

func (p *Parser) parseDeclareStmt() (*DeclareStmt, error) {
	nameTok, err := p.expect(token.Ident)
	if err != nil {
		return nil, err
	}
	if _, err := p.expect(token.OpDeclare); err != nil {
		return nil, err
	}
	expr, err := p.parseExpr(precLowest)
	if err != nil {
		return nil, err
	}
	return &DeclareStmt{Name: nameTok.Literal, Value: expr}, nil
}

func (p *Parser) parseAssignStmt() (*AssignStmt, error) {
	nameTok, err := p.expect(token.Ident)
	if err != nil {
		return nil, err
	}
	if _, err := p.expect(token.OpAssign); err != nil {
		return nil, err
	}
	expr, err := p.parseExpr(precLowest)
	if err != nil {
		return nil, err
	}
	return &AssignStmt{Name: nameTok.Literal, Value: expr}, nil
}

func (p *Parser) parseReturnStmt() (*ReturnStmt, error) {
	if _, err := p.expect(token.KeywordReturn); err != nil {
		return nil, err
	}

	expr, err := p.parseExpr(precLowest)
	if err != nil {
		return nil, err
	}

	return &ReturnStmt{Value: expr}, nil
}

func (p *Parser) parseExpr(precedence int) (Expr, error) {
	left, err := p.parsePrefix()
	if err != nil {
		return nil, err
	}

	for p.cur().Type != token.TokenEOF && precedence < p.curPrecedence() {
		opTok := p.advance()
		right, err := p.parseExpr(precedences[opTok.Type])
		if err != nil {
			return nil, err
		}
		left = &BinaryExpr{
			Left:  left,
			Op:    opTok.Type,
			Right: right,
		}
	}

	return left, nil
}

func (p *Parser) parsePrefix() (Expr, error) {
	tok := p.cur()
	switch tok.Type {
	case token.LiteralInt:
		p.advance()
		val, err := strconv.Atoi(tok.Literal)
		if err != nil {
			return nil, fmt.Errorf("line %d, col %d: invalid integer %q: %w",
				tok.Line, tok.Col, tok.Literal, err)
		}
		return &IntLit{Value: val}, nil

	case token.LiteralString:
		p.advance()
		return &StringLit{Value: tok.Literal}, nil

	case token.Ident:
		p.advance()
		if p.cur().Type == token.LParen {
			return p.parseCallExpr(tok.Literal)
		}
		return &IdentExpr{Name: tok.Literal}, nil

	case token.OpSub:
		p.advance()
		right, err := p.parseExpr(precPrefix)
		if err != nil {
			return nil, err
		}
		return &UnaryExpr{Op: token.OpSub, Right: right}, nil

	case token.LParen:
		p.advance()
		expr, err := p.parseExpr(precLowest)
		if err != nil {
			return nil, err
		}
		if _, err := p.expect(token.RParen); err != nil {
			return nil, err
		}
		return expr, nil

	default:
		return nil, fmt.Errorf("line %d, col %d: unexpected token %q (%q) in expression",
			tok.Line, tok.Col, tok.Type, tok.Literal)
	}
}

func (p *Parser) parseCallExpr(callee string) (*CallExpr, error) {
	if _, err := p.expect(token.LParen); err != nil {
		return nil, err
	}

	var args []Expr
	if p.cur().Type == token.RParen {
		p.advance()
		return &CallExpr{Callee: callee, Args: args}, nil
	}

	for {
		arg, err := p.parseExpr(precLowest)
		if err != nil {
			return nil, err
		}
		args = append(args, arg)

		if p.cur().Type == token.Comma {
			p.advance()
			continue
		}
		break
	}

	if _, err := p.expect(token.RParen); err != nil {
		return nil, err
	}
	return &CallExpr{Callee: callee, Args: args}, nil
}
