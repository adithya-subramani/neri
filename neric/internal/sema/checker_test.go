package sema

import (
	"strings"
	"testing"

	"neric/internal/parser"
)

func TestCheckReportsTypedAssignmentAtSourcePosition(t *testing.T) {
	prog, err := parser.ParseCode("fn main() -> int {\n    count := 1\n    count = \"wrong\"\n    return 0\n}")
	if err != nil {
		t.Fatal(err)
	}
	err = Check(prog, "dummy.nr")
	if err == nil || !strings.Contains(err.Error(), "dummy.nr:3:5: cannot assign 'str' to variable 'count' of type 'int'") {
		t.Fatalf("unexpected semantic error: %v", err)
	}
}

func TestLayoutStructFields(t *testing.T) {
	prog, err := parser.ParseCode("struct Record { count: int, name: str, enabled: bool }\nfn main() -> int { return 0 }")
	if err != nil {
		t.Fatal(err)
	}
	layouts, err := LayoutStructs(prog.Structs)
	if err != nil {
		t.Fatal(err)
	}
	record := layouts["Record"]
	if record.Size != 24 || record.Align != 8 {
		t.Fatalf("Record layout size/alignment = %d/%d, want 24/8", record.Size, record.Align)
	}
	if got := record.Fields["name"].Offset; got != 8 {
		t.Errorf("name offset = %d, want 8", got)
	}
	if got := record.Fields["enabled"].Offset; got != 16 {
		t.Errorf("enabled offset = %d, want 16", got)
	}
}
