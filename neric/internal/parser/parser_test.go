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

func TestEnumDeclarationsAndIsPatterns(t *testing.T) {
	prog, err := ParseCode(`enum Result { Ok(int), Err(str) }
fn main() -> int {
    result := Ok(4)
    if result is Ok(value) {
        return value
    } else if result is Err(message) {
        return 1
    }
    return 0
}`)
	if err != nil {
		t.Fatal(err)
	}
	if len(prog.Enums) != 1 || len(prog.Enums[0].Variants) != 2 {
		t.Fatalf("parsed enums = %#v", prog.Enums)
	}
	if prog.Enums[0].Variants[0].PayloadType != "int" || prog.Enums[0].Variants[1].PayloadType != "str" {
		t.Fatalf("parsed variants = %#v", prog.Enums[0].Variants)
	}
	ifStmt, ok := prog.Functions[0].Body[1].(*IfStmt)
	if !ok || ifStmt.Pattern == nil || ifStmt.Pattern.Binding != "value" {
		t.Fatalf("parsed if pattern = %#v", prog.Functions[0].Body[1])
	}
}

func TestSpawnCallStatement(t *testing.T) {
	prog, err := ParseCode("fn work() {}\nfn main() -> int { spawn work() return 0 }")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := prog.Functions[1].Body[0].(*SpawnStmt); !ok {
		t.Fatalf("spawn statement type = %T", prog.Functions[1].Body[0])
	}
}
