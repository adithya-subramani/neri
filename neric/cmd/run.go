package cmd

import (
	"fmt"
	"neric/util"

	"github.com/spf13/cobra"
)

var runCmd = &cobra.Command{
	Use:   "run <file-name>",
	Short: "Compiles and runs a neri file",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		filePath := args[0]

		prog, data, err := loadProgramSource(filePath)
		if err != nil {
			return err
		}
		fmt.Printf("[neric] Loaded %s (%d bytes)\n", filePath, len(data))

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
