package cmd

import (
	"os"
	"fmt"
	"neric/util"
	"neric/internal/lexer"
	"strings"
	"path/filepath"
	"github.com/spf13/cobra"
)

var runCmd = &cobra.Command{
	Use: "run <file-name>",
	Short: "Compiles and runs a neri file",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		filePath := args[0]

		// Check if file is a .nr file
		if !strings.EqualFold(filepath.Ext(filePath), ".nr") {
			return fmt.Errorf("Invalid file %q: expected a .nr file", filePath)
		}

		// Cjeck if the compiler is able to read the file
		data, err := os.ReadFile(filePath)
		if (err!=nil) {
			return fmt.Errorf("Could not read %q: %w", filePath, err)
		}
		
		// Print something
		fmt.Printf("[neric] Loaded %s (%d bytes)\n", filePath, len(data))

		// TO-DO: QBE stuff
		ret, err := util.ExecBin();

		if (err!=nil){
			return fmt.Errorf("Could not create temp folder")
		}

		fmt.Printf("[neric] SUCCESS retcode %d for neri file %s \n", ret, filePath)

		tokens := token.TokenizeAll(string(data))

		for _, t := range tokens {
			fmt.Printf("%+v\n", t)
		}

		return nil;
	},
}

func init() {
	rootCmd.AddCommand(runCmd)
}