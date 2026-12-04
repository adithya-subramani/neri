package parser

import token "neric/internal/lexer"

type NodePos struct {
	Line int
	Col  int
}

type Program struct {
	NodePos
	Structs   []*StructDecl
	Enums     []*EnumDecl
	Externs   []*ExternDecl
	Functions []*FunctionDecl
}

type StructDecl struct {
	NodePos
	Name   string
	Fields []StructField
}

type StructField struct {
	NodePos
	Name string
	Type string
}

type EnumDecl struct {
	NodePos
	Name     string
	Variants []EnumVariant
}

type EnumVariant struct {
	NodePos
	Name        string
	PayloadType string
}

type Param struct {
	NodePos
	Name string
	Type string
}

type ExternDecl struct {
	NodePos
	Name       string
	Params     []Param
	IsVariadic bool
	ReturnType string
}

type FunctionDecl struct {
	NodePos
	IsPub      bool
	Name       string
	Params     []Param
	ReturnType string
	Body       []Stmt
}

type Stmt interface {
	stmtNode()
}

type DeclareStmt struct {
	NodePos
	Name         string
	Value        Expr
	ResolvedType string
}

func (*DeclareStmt) stmtNode() {}

type AssignStmt struct {
	NodePos
	Name   string
	Target Expr
	Op     token.TokenType
	Value  Expr
}

func (*AssignStmt) stmtNode() {}

type IfStmt struct {
	NodePos
	Cond    Expr
	Pattern *EnumIsExpr
	Then    []Stmt
	Else    []Stmt
}

func (*IfStmt) stmtNode() {}

type ForStmt struct {
	NodePos
	Cond Expr
	Body []Stmt
}

func (*ForStmt) stmtNode() {}

type ReturnStmt struct {
	NodePos
	Value Expr
}

func (*ReturnStmt) stmtNode() {}

type ExprStmt struct {
	NodePos
	Expr Expr
}

func (*ExprStmt) stmtNode() {}

type SpawnStmt struct {
	NodePos
	Call *CallExpr
}

func (*SpawnStmt) stmtNode() {}

type Expr interface {
	exprNode()
}

type IntLit struct {
	NodePos
	Value        int64
	ResolvedType string
}

func (*IntLit) exprNode() {}

type BoolLit struct {
	NodePos
	Value        bool
	ResolvedType string
}

func (*BoolLit) exprNode() {}

type StringLit struct {
	NodePos
	Value        string
	ResolvedType string
}

func (*StringLit) exprNode() {}

type IdentExpr struct {
	NodePos
	Name         string
	ResolvedType string
}

func (*IdentExpr) exprNode() {}

type CallExpr struct {
	NodePos
	Callee       string
	Args         []Expr
	ResolvedType string
}

func (*CallExpr) exprNode() {}

type UnaryExpr struct {
	NodePos
	Op           token.TokenType
	Right        Expr
	ResolvedType string
}

func (*UnaryExpr) exprNode() {}

type BinaryExpr struct {
	NodePos
	Left         Expr
	Op           token.TokenType
	Right        Expr
	ResolvedType string
}

func (*BinaryExpr) exprNode() {}

type FieldAccessExpr struct {
	NodePos
	Target       Expr
	Field        string
	ResolvedType string
}

func (*FieldAccessExpr) exprNode() {}

type StructLiteralExpr struct {
	NodePos
	TypeName     string
	Fields       []StructLiteralField
	ResolvedType string
}

func (*StructLiteralExpr) exprNode() {}

type StructLiteralField struct {
	NodePos
	Name  string
	Value Expr
}

type EnumIsExpr struct {
	NodePos
	Target       Expr
	Variant      string
	Binding      string
	EnumType     string
	PayloadType  string
	ResolvedType string
}

func (*EnumIsExpr) exprNode() {}
