package parser

import token "neric/internal/lexer"

type Program struct {
	Functions []*FunctionDecl
}

type FunctionDecl struct {
	IsPub      bool
	Name       string
	ReturnType string
	Body       []Stmt
}

type Stmt interface {
	stmtNode()
}

type DeclareStmt struct {
	Name  string
	Value Expr
}

func (*DeclareStmt) stmtNode() {}

type AssignStmt struct {
	Name  string
	Value Expr
}

func (*AssignStmt) stmtNode() {}

type ReturnStmt struct {
	Value Expr
}

func (*ReturnStmt) stmtNode() {}

type Expr interface {
	exprNode()
}

type IntLit struct {
	Value int
}

func (*IntLit) exprNode() {}

type IdentExpr struct {
	Name string
}

func (*IdentExpr) exprNode() {}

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
