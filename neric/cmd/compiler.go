package cmd

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"neric/internal/parser"
	"neric/internal/sema"
	"neric/util"

	"github.com/spf13/cobra"
)

func loadProgram(path string) (*parser.Program, error) {
	prog, _, err := loadProgramSource(path)
	return prog, err
}

func loadProgramSource(path string) (*parser.Program, []byte, error) {
	if !strings.EqualFold(filepath.Ext(path), ".nr") {
		return nil, nil, fmt.Errorf("invalid file %q: expected a .nr file", path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, nil, fmt.Errorf("could not read %q: %w", path, err)
	}
	prog, err := parser.ParseCode(string(data))
	if err != nil {
		return nil, nil, fmt.Errorf("parse error in %q: %w", path, err)
	}
	if err := sema.Check(prog, path); err != nil {
		return nil, nil, err
	}
	return prog, data, nil
}

var buildOutput string
var buildCmd = &cobra.Command{
	Use:   "build <file.nr>",
	Short: "Compile a Neri source file to a native binary",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		if buildOutput == "" {
			return fmt.Errorf("output path is required (use -o <bin>)")
		}
		prog, err := loadProgram(args[0])
		if err != nil {
			return err
		}
		return util.BuildBinary(prog, buildOutput)
	},
}

var emitSSACmd = &cobra.Command{
	Use:   "emit-ssa <file.nr>",
	Short: "Print generated QBE SSA",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		prog, err := loadProgram(args[0])
		if err != nil {
			return err
		}
		ssa, err := util.EmitSSA(prog)
		if err != nil {
			return err
		}
		_, err = cmd.OutOrStdout().Write(ssa)
		return err
	},
}

var checkCmd = &cobra.Command{
	Use:   "check <file.nr>",
	Short: "Parse and semantically check a Neri source file",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		if _, err := loadProgram(args[0]); err != nil {
			return err
		}
		_, err := fmt.Fprintln(cmd.OutOrStdout(), "OK")
		return err
	},
}

func init() {
	buildCmd.Flags().StringVarP(&buildOutput, "output", "o", "", "output binary path")
	rootCmd.AddCommand(buildCmd, emitSSACmd, checkCmd)
}
