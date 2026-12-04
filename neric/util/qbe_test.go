package util

import (
	"regexp"
	"strings"
	"testing"

	"neric/internal/parser"
)

func TestEmitStructReferenceCounting(t *testing.T) {
	prog, err := parser.ParseCode(`
struct Item {
    value: int
}

struct Holder {
	item: Item
}

fn consume(value: Item) {}

fn identity(value: Item) -> Item {
    return value
}

pub fn main() -> int {
    original := Item{value: 1}
    alias := original
    consume(alias)
    original = Item{value: 2}
    if true {
        scoped := original
    }
	holder := Holder{item: Item{value: 3}}
	nested := holder.item
	holder = Holder{item: Item{value: 4}}
    result := identity(original)
    return 0
}
`)
	if err != nil {
		t.Fatalf("parse source: %v", err)
	}

	ssa, err := EmitSSA(prog)
	if err != nil {
		t.Fatalf("emit SSA: %v", err)
	}

	functions := string(ssa)
	mainBody := functionBody(t, functions, "export function w $main")
	consumeBody := functionBody(t, functions, "function $consume")
	identityBody := functionBody(t, functions, "function l $identity")

	if got := strings.Count(mainBody, "call $neri_retain("); got != 4 {
		t.Errorf("main retain calls = %d, want 4", got)
	}
	if got := strings.Count(mainBody, "call $neri_release("); got != 10 {
		t.Errorf("main release calls = %d, want 10", got)
	}
	if got := strings.Count(consumeBody, "call $neri_release("); got != 1 {
		t.Errorf("consume release calls = %d, want 1", got)
	}
	if strings.Contains(identityBody, "call $neri_release(") {
		t.Error("identity releases the struct parameter returned to its caller")
	}
	if matched, _ := regexp.MatchString(`call \$neri_release\(l %\.t\d+\)\n\tstorel %\.t\d+, %\.v0`, mainBody); !matched {
		t.Error("struct reassignment does not release the old pointer before storing the new one")
	}
}

func functionBody(t *testing.T, ssa, signature string) string {
	t.Helper()
	start := strings.Index(ssa, signature)
	if start < 0 {
		t.Fatalf("missing function signature %q in SSA", signature)
	}
	end := strings.Index(ssa[start:], "\n}\n")
	if end < 0 {
		t.Fatalf("unterminated function %q in SSA", signature)
	}
	return ssa[start : start+end]
}
