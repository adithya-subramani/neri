package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"neric/internal/parser"
	"neric/util"
)

func TestGoldenPrograms(t *testing.T) {
	files, err := filepath.Glob(filepath.Join("testdata", "*.nr"))
	if err != nil {
		t.Fatal(err)
	}
	if len(files) == 0 {
		t.Fatal("no testdata/*.nr programs found")
	}
	for _, sourcePath := range files {
		t.Run(filepath.Base(sourcePath), func(t *testing.T) {
			expectedPath := strings.TrimSuffix(sourcePath, ".nr") + ".expected"
			expectedBytes, err := os.ReadFile(expectedPath)
			if err != nil {
				t.Fatal(err)
			}
			expectedLines := strings.SplitN(string(expectedBytes), "\n", 2)
			if len(expectedLines) != 2 || !strings.HasPrefix(expectedLines[0], "exit: ") {
				t.Fatalf("%s must start with 'exit: <code>'", expectedPath)
			}
			exitCode, err := strconv.Atoi(strings.TrimPrefix(expectedLines[0], "exit: "))
			if err != nil {
				t.Fatalf("invalid exit code in %s: %v", expectedPath, err)
			}

			source, err := os.ReadFile(sourcePath)
			if err != nil {
				t.Fatal(err)
			}
			prog, err := parser.ParseCode(string(source))
			if err != nil {
				t.Fatalf("parse: %v", err)
			}
			binary := filepath.Join(t.TempDir(), "program")
			if err := util.BuildBinary(prog, binary); err != nil {
				t.Fatalf("build: %v", err)
			}
			cmd := exec.Command(binary)
			var stdout, stderr bytes.Buffer
			cmd.Stdout = &stdout
			cmd.Stderr = &stderr
			runErr := cmd.Run()
			gotExit := 0
			if runErr != nil {
				if exitErr, ok := runErr.(*exec.ExitError); ok {
					gotExit = exitErr.ExitCode()
				} else {
					t.Fatalf("run: %v: %s", runErr, stderr.String())
				}
			}
			if gotExit != exitCode {
				t.Errorf("exit code = %d, want %d", gotExit, exitCode)
			}
			gotLines := strings.Split(stdout.String(), "\n")
			programLines := make([]string, 0, len(gotLines))
			for _, line := range gotLines {
				if !strings.HasPrefix(line, "[rt] ") {
					programLines = append(programLines, line)
				}
			}
			if got, want := strings.Join(programLines, "\n"), expectedLines[1]; got != want {
				t.Errorf("stdout = %q, want %q", got, want)
			}
		})
	}
}
