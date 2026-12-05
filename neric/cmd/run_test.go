package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

func TestRunRejectsSemanticallyInvalidSource(t *testing.T) {
	sourcePath := filepath.Join(t.TempDir(), "invalid.nr")
	if err := os.WriteFile(sourcePath, []byte(`fn main() -> int { return "not an int" }`), 0o600); err != nil {
		t.Fatal(err)
	}

	err := runCmd.RunE(&cobra.Command{}, []string{sourcePath})
	if err == nil || !strings.Contains(err.Error(), "return type \"str\" does not match function return type \"int\"") {
		t.Fatalf("run error = %v, want semantic return-type error", err)
	}
}
