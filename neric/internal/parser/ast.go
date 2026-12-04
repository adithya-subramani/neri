package parser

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
	Value int
}