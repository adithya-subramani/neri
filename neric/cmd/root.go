package cmd

import (
    "os"

    "github.com/spf13/cobra"
)

var rootCmd = &cobra.Command{
	Use: "neric",
	Short: "The compiler for neri programming language",
}

func Execute() {
	err := rootCmd.Execute();
	if (err!=nil){
		os.Exit(1);
	}
}