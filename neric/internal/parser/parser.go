package parser

import (
	"fmt"
	"strconv"

	token "neric/internal/lexer"
)

const (
	precLowest  = 1
	precOr      = 2
	precAnd     = 3
	precEquals  = 4
	precCompare = 5
	precSum     = 6
	precProduct = 7
	precPrefix  = 8
	precMember  = 9
)

var precedences = map[token.TokenType]int{
	token.KeywordOr:  precOr,
	token.KeywordAnd: precAnd,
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
	p := &Parser{tokens: token.TokenizeAll(src)}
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

func (p *Parser) expect(expected token.TokenType) (token.Token, error) {
	tok := p.cur()
	if tok.Type == token.TokenIllegal {
		return tok, fmt.Errorf("line %d, col %d: illegal token %q", tok.Line, tok.Col, tok.Literal)
	}
	if tok.Type != expected {
		return tok, fmt.Errorf("line %d, col %d: expected %q, got %q (%q)",
			tok.Line, tok.Col, expected, tok.Type, tok.Literal)
	}
	return p.advance(), nil
}

func pos(tok token.Token) NodePos { return NodePos{Line: tok.Line, Col: tok.Col} }

func (p *Parser) parseProgram() (*Program, error) {
	prog := &Program{NodePos: pos(p.cur())}
	for p.cur().Type != token.TokenEOF {
		switch p.cur().Type {
		case token.KeywordStruct:
			decl, err := p.parseStructDecl()
			if err != nil {
				return nil, err
			}
			prog.Structs = append(prog.Structs, decl)
		case token.KeywordEnum:
			decl, err := p.parseEnumDecl()
			if err != nil {
				return nil, err
			}
			prog.Enums = append(prog.Enums, decl)
		case token.KeywordExtern:
			decl, err := p.parseExternDecl()
			if err != nil {
				return nil, err
			}
			prog.Externs = append(prog.Externs, decl)
		default:
			fn, err := p.parseFunction()
			if err != nil {
				return nil, err
			}
			prog.Functions = append(prog.Functions, fn)
		}
	}
	if len(prog.Functions) == 0 {
		return nil, fmt.Errorf("empty program: expected at least one function")
	}
	return prog, nil
}

func (p *Parser) parseEnumDecl() (*EnumDecl, error) {
	start, err := p.expect(token.KeywordEnum)
	if err != nil {
		return nil, err
	}
	name, err := p.expect(token.Ident)
	if err != nil {
		return nil, err
	}
	if _, err := p.expect(token.LBrace); err != nil {
		return nil, err
	}
	decl := &EnumDecl{NodePos: pos(start), Name: name.Literal}
	for p.cur().Type != token.RBrace && p.cur().Type != token.TokenEOF {
		variant, err := p.expect(token.Ident)
		if err != nil {
			return nil, err
		}
		item := EnumVariant{NodePos: pos(variant), Name: variant.Literal}
		if p.cur().Type == token.LParen {
			p.advance()
			payload, err := p.expect(token.Ident)
			if err != nil {
				return nil, err
			}
			item.PayloadType = payload.Literal
			if _, err := p.expect(token.RParen); err != nil {
				return nil, err
			}
		}
		decl.Variants = append(decl.Variants, item)
		if p.cur().Type != token.Comma {
			break
		}
		p.advance()
	}
	if _, err := p.expect(token.RBrace); err != nil {
		return nil, err
	}
	return decl, nil
}

func (p *Parser) parseStructDecl() (*StructDecl, error) {
	start, err := p.expect(token.KeywordStruct)
	if err != nil {
		return nil, err
	}
	name, err := p.expect(token.Ident)
	if err != nil {
		return nil, err
	}
	if _, err := p.expect(token.LBrace); err != nil {
		return nil, err
	}
	decl := &StructDecl{NodePos: pos(start), Name: name.Literal}
	for p.cur().Type != token.RBrace && p.cur().Type != token.TokenEOF {
		fieldName, err := p.expect(token.Ident)
		if err != nil {
			return nil, err
		}
		if _, err := p.expect(token.Colon); err != nil {
			return nil, err
		}
		fieldType, err := p.expect(token.Ident)
		if err != nil {
			return nil, err
		}
		decl.Fields = append(decl.Fields, StructField{
			NodePos: pos(fieldName), Name: fieldName.Literal, Type: fieldType.Literal,
		})
		if p.cur().Type != token.Comma {
			break
		}
		p.advance()
	}
	if _, err := p.expect(token.RBrace); err != nil {
		return nil, err
	}
	return decl, nil
}

func (p *Parser) parseExternDecl() (*ExternDecl, error) {
	start, err := p.expect(token.KeywordExtern)
	if err != nil {
		return nil, err
	}
	if _, err := p.expect(token.KeywordFn); err != nil {
		return nil, err
	}
	name, err := p.expect(token.Ident)
	if err != nil {
		return nil, err
	}
	params, variadic, err := p.parseParamList(true)
	if err != nil {
		return nil, err
	}
	ret := "void"
	if p.cur().Type == token.Arrow {
		p.advance()
		retTok, err := p.expect(token.Ident)
		if err != nil {
			return nil, err
		}
		ret = retTok.Literal
	}
	return &ExternDecl{
		NodePos: pos(start), Name: name.Literal, Params: params,
		IsVariadic: variadic, ReturnType: ret,
	}, nil
}

func (p *Parser) parseFunction() (*FunctionDecl, error) {
	fn := &FunctionDecl{}
	if p.cur().Type == token.KeywordPub {
		fn.IsPub = true
		p.advance()
	}
	start, err := p.expect(token.KeywordFn)
	if err != nil {
		return nil, err
	}
	fn.NodePos = pos(start)
	name, err := p.expect(token.Ident)
	if err != nil {
		return nil, err
	}
	fn.Name = name.Literal
	fn.Params, _, err = p.parseParamList(false)
	if err != nil {
		return nil, err
	}
	fn.ReturnType = "void"
	if p.cur().Type == token.Arrow {
		p.advance()
		ret, err := p.expect(token.Ident)
		if err != nil {
			return nil, err
		}
		fn.ReturnType = ret.Literal
	}
	fn.Body, err = p.parseBlock()
	if err != nil {
		return nil, err
	}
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
	variadic := false
	for p.cur().Type != token.RParen && p.cur().Type != token.TokenEOF {
		if allowVariadic && p.cur().Type == token.Ellipsis {
			p.advance()
			variadic = true
			break
		}
		name, err := p.expect(token.Ident)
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
		params = append(params, Param{NodePos: pos(name), Name: name.Literal, Type: typeTok.Literal})
		if p.cur().Type != token.Comma {
			break
		}
		p.advance()
	}
	if _, err := p.expect(token.RParen); err != nil {
		return nil, false, err
	}
	return params, variadic, nil
}

func (p *Parser) parseStmt() (Stmt, error) {
	start := p.cur()
	switch start.Type {
	case token.KeywordIf:
		return p.parseIfStmt()
	case token.KeywordFor:
		return p.parseForStmt()
	case token.KeywordReturn:
		return p.parseReturnStmt()
	case token.KeywordSpawn:
		p.advance()
		expr, err := p.parseExpr(precLowest)
		if err != nil {
			return nil, err
		}
		call, ok := expr.(*CallExpr)
		if !ok {
			return nil, fmt.Errorf("line %d, col %d: spawn requires a function call", start.Line, start.Col)
		}
		return &SpawnStmt{NodePos: pos(start), Call: call}, nil
	case token.Ident:
		if p.peek().Type == token.OpDeclare {
			return p.parseDeclareStmt()
		}
	}

	expr, err := p.parseExpr(precLowest)
	if err != nil {
		return nil, err
	}
	switch p.cur().Type {
	case token.OpAssign, token.OpAddAssign, token.OpSubAssign, token.OpMulAssign:
		op := p.advance()
		value, err := p.parseExpr(precLowest)
		if err != nil {
			return nil, err
		}
		assignmentOp := token.OpAssign
		var binaryOp token.TokenType
		switch op.Type {
		case token.OpAddAssign:
			binaryOp = token.OpAdd
		case token.OpSubAssign:
			binaryOp = token.OpSub
		case token.OpMulAssign:
			binaryOp = token.OpMul
		}
		if binaryOp != "" {
			value = &BinaryExpr{NodePos: pos(op), Left: expr, Op: binaryOp, Right: value}
		}
		name := ""
		if ident, ok := expr.(*IdentExpr); ok {
			name = ident.Name
		} else if field, ok := expr.(*FieldAccessExpr); !ok {
			return nil, fmt.Errorf("line %d, col %d: invalid assignment target", start.Line, start.Col)
		} else {
			_ = field
		}
		return &AssignStmt{NodePos: pos(start), Name: name, Target: expr, Op: assignmentOp, Value: value}, nil
	default:
		return &ExprStmt{NodePos: pos(start), Expr: expr}, nil
	}
}

func (p *Parser) parseIfStmt() (*IfStmt, error) {
	start, err := p.expect(token.KeywordIf)
	if err != nil {
		return nil, err
	}
	cond, err := p.parseExpr(precLowest)
	if err != nil {
		return nil, err
	}
	var pattern *EnumIsExpr
	if p.cur().Type == token.KeywordIs {
		isToken := p.advance()
		variant, err := p.expect(token.Ident)
		if err != nil {
			return nil, err
		}
		pattern = &EnumIsExpr{NodePos: pos(isToken), Target: cond, Variant: variant.Literal}
		if p.cur().Type == token.LParen {
			p.advance()
			binding, err := p.expect(token.Ident)
			if err != nil {
				return nil, err
			}
			pattern.Binding = binding.Literal
			if _, err := p.expect(token.RParen); err != nil {
				return nil, err
			}
		}
		cond = pattern
	}
	then, err := p.parseBlock()
	if err != nil {
		return nil, err
	}
	var otherwise []Stmt
	if p.cur().Type == token.KeywordElse {
		p.advance()
		if p.cur().Type == token.KeywordIf {
			nested, err := p.parseIfStmt()
			if err != nil {
				return nil, err
			}
			otherwise = []Stmt{nested}
		} else {
			otherwise, err = p.parseBlock()
			if err != nil {
				return nil, err
			}
		}
	}
	return &IfStmt{NodePos: pos(start), Cond: cond, Pattern: pattern, Then: then, Else: otherwise}, nil
}

func (p *Parser) parseForStmt() (*ForStmt, error) {
	start, err := p.expect(token.KeywordFor)
	if err != nil {
		return nil, err
	}
	var cond Expr
	if p.cur().Type != token.LBrace {
		cond, err = p.parseExpr(precLowest)
		if err != nil {
			return nil, err
		}
	}
	body, err := p.parseBlock()
	if err != nil {
		return nil, err
	}
	return &ForStmt{NodePos: pos(start), Cond: cond, Body: body}, nil
}

func (p *Parser) parseDeclareStmt() (*DeclareStmt, error) {
	name, err := p.expect(token.Ident)
	if err != nil {
		return nil, err
	}
	if _, err := p.expect(token.OpDeclare); err != nil {
		return nil, err
	}
	value, err := p.parseExpr(precLowest)
	if err != nil {
		return nil, err
	}
	return &DeclareStmt{NodePos: pos(name), Name: name.Literal, Value: value}, nil
}

func (p *Parser) parseReturnStmt() (*ReturnStmt, error) {
	start, err := p.expect(token.KeywordReturn)
	if err != nil {
		return nil, err
	}
	var value Expr
	if p.cur().Type != token.RBrace && p.cur().Type != token.TokenEOF {
		value, err = p.parseExpr(precLowest)
		if err != nil {
			return nil, err
		}
	}
	return &ReturnStmt{NodePos: pos(start), Value: value}, nil
}

func (p *Parser) curPrecedence() int {
	if p.cur().Type == token.Dot {
		return precMember
	}
	if precedence := precedences[p.cur().Type]; precedence != 0 {
		return precedence
	}
	return precLowest
}

func (p *Parser) parseExpr(precedence int) (Expr, error) {
	left, err := p.parsePrefix()
	if err != nil {
		return nil, err
	}
	for p.cur().Type != token.TokenEOF && precedence < p.curPrecedence() {
		if p.cur().Type == token.Dot {
			p.advance()
			field, err := p.expect(token.Ident)
			if err != nil {
				return nil, err
			}
			left = &FieldAccessExpr{NodePos: pos(field), Target: left, Field: field.Literal}
			continue
		}
		op := p.advance()
		right, err := p.parseExpr(precedences[op.Type])
		if err != nil {
			return nil, err
		}
		left = &BinaryExpr{NodePos: pos(op), Left: left, Op: op.Type, Right: right}
	}
	return left, nil
}

func (p *Parser) parsePrefix() (Expr, error) {
	tok := p.cur()
	switch tok.Type {
	case token.LiteralInt:
		p.advance()
		value, err := strconv.ParseInt(tok.Literal, 0, 64)
		if err != nil {
			return nil, fmt.Errorf("line %d, col %d: invalid integer %q: %w", tok.Line, tok.Col, tok.Literal, err)
		}
		return &IntLit{NodePos: pos(tok), Value: value}, nil
	case token.LiteralString:
		p.advance()
		return &StringLit{NodePos: pos(tok), Value: tok.Literal}, nil
	case token.KeywordTrue, token.KeywordFalse:
		p.advance()
		return &BoolLit{NodePos: pos(tok), Value: tok.Type == token.KeywordTrue}, nil
	case token.Ident:
		p.advance()
		if p.cur().Type == token.LParen {
			return p.parseCallExpr(tok)
		}
		if p.cur().Type == token.LBrace && p.pos+2 < len(p.tokens) &&
			p.tokens[p.pos+1].Type == token.Ident && p.tokens[p.pos+2].Type == token.Colon {
			return p.parseStructLiteral(tok)
		}
		return &IdentExpr{NodePos: pos(tok), Name: tok.Literal}, nil
	case token.OpSub, token.KeywordNot:
		p.advance()
		right, err := p.parseExpr(precPrefix)
		if err != nil {
			return nil, err
		}
		return &UnaryExpr{NodePos: pos(tok), Op: tok.Type, Right: right}, nil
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

func (p *Parser) parseCallExpr(callee token.Token) (*CallExpr, error) {
	if _, err := p.expect(token.LParen); err != nil {
		return nil, err
	}
	var args []Expr
	for p.cur().Type != token.RParen && p.cur().Type != token.TokenEOF {
		arg, err := p.parseExpr(precLowest)
		if err != nil {
			return nil, err
		}
		args = append(args, arg)
		if p.cur().Type != token.Comma {
			break
		}
		p.advance()
	}
	if _, err := p.expect(token.RParen); err != nil {
		return nil, err
	}
	return &CallExpr{NodePos: pos(callee), Callee: callee.Literal, Args: args}, nil
}

func (p *Parser) parseStructLiteral(typeName token.Token) (*StructLiteralExpr, error) {
	if _, err := p.expect(token.LBrace); err != nil {
		return nil, err
	}
	lit := &StructLiteralExpr{NodePos: pos(typeName), TypeName: typeName.Literal}
	for p.cur().Type != token.RBrace && p.cur().Type != token.TokenEOF {
		field, err := p.expect(token.Ident)
		if err != nil {
			return nil, err
		}
		if _, err := p.expect(token.Colon); err != nil {
			return nil, err
		}
		value, err := p.parseExpr(precLowest)
		if err != nil {
			return nil, err
		}
		lit.Fields = append(lit.Fields, StructLiteralField{NodePos: pos(field), Name: field.Literal, Value: value})
		if p.cur().Type != token.Comma {
			break
		}
		p.advance()
	}
	if _, err := p.expect(token.RBrace); err != nil {
		return nil, err
	}
	return lit, nil
}
