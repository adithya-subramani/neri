package parser

import (
	"testing"

	token "neric/internal/lexer"
)

func TestCompoundAssignmentDesugarsToBinaryExpression(t *testing.T) {
	prog, err := ParseCode("fn main() -> int {\n    value := 1\n    value += 2\n    return value\n}")
	if err != nil {
		t.Fatal(err)
	}
	assign, ok := prog.Functions[0].Body[1].(*AssignStmt)
	if !ok {
		t.Fatalf("statement type = %T, want *AssignStmt", prog.Functions[0].Body[1])
	}
	binary, ok := assign.Value.(*BinaryExpr)
	if !ok {
		t.Fatalf("assignment value type = %T, want *BinaryExpr", assign.Value)
	}
	if assign.Op != token.OpAssign || binary.Op != token.OpAdd {
		t.Fatalf("assignment operators = %q and %q, want '=' and '+'", assign.Op, binary.Op)
	}
}

func TestConditionalAndInfiniteForLoops(t *testing.T) {
	prog, err := ParseCode("fn main() -> int { for true {} for {} return 0 }")
	if err != nil {
		t.Fatal(err)
	}
	conditional, ok := prog.Functions[0].Body[0].(*ForStmt)
	if !ok || conditional.Cond == nil {
		t.Fatalf("conditional loop parsed as %#v", prog.Functions[0].Body[0])
	}
	infinite, ok := prog.Functions[0].Body[1].(*ForStmt)
	if !ok || infinite.Cond != nil {
		t.Fatalf("infinite loop parsed as %#v", prog.Functions[0].Body[1])
	}
}
