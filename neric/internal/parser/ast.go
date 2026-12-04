package parser

import token "neric/internal/lexer"

type Program struct {
	Functions []*FunctionDecl
}

type FunctionDecl struct {
	IsPub      bool
	Name       string
	ReturnType string
	Body       *ReturnStmt
}

type ReturnStmt struct {
	Value Expr
}

type Expr interface {
	exprNode()
}

type IntLit struct {
	Value int
}

func (*IntLit) exprNode() {}

type UnaryExpr struct {
	Op    token.TokenType
	Right Expr
}

func (*UnaryExpr) exprNode() {}

type BinaryExpr struct {
	Left  Expr
	Op    token.TokenType
	Right Expr
}

func (*BinaryExpr) exprNode() {}
