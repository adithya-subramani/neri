package cmd

import (
	"fmt"
	"neric/internal/parser"
	"neric/util"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"
)

var runCmd = &cobra.Command{
	Use:   "run <file-name>",
	Short: "Compiles and runs a neri file",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		filePath := args[0]

		// Check if file is a .nr file
		if !strings.EqualFold(filepath.Ext(filePath), ".nr") {
			return fmt.Errorf("invalid file %q: expected a .nr file", filePath)
		}

		// Check if the compiler is able to read the file
		data, err := os.ReadFile(filePath)
		if err != nil {
			return fmt.Errorf("could not read %q: %w", filePath, err)
		}

		fmt.Printf("[neric] Loaded %s (%d bytes)\n", filePath, len(data))

		// Parse source into AST
		prog, err := parser.ParseCode(string(data))
		if err != nil {
			return fmt.Errorf("parse error in %q: %w", filePath, err)
		}

		// Compile AST via QBE + cc and execute binary
		ret, err := util.ExecBin(prog)
		if err != nil {
			return fmt.Errorf("compilation/execution failed: %w", err)
		}

		fmt.Printf("[neric] SUCCESS retcode %d for neri file %s\n", ret, filePath)
		return nil
	},
}

func init() {
	rootCmd.AddCommand(runCmd)
}