package util

import (
	"errors"
	"fmt"
	"neric/internal/parser"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

func CreateTempDir() (string, error) {
	return os.MkdirTemp("", "neri-*")
}

func emitQBE(prog *parser.Program) ([]byte, error) {
	var sb strings.Builder

	hasMain := false
	for _, fn := range prog.Functions {
		if fn.Name == "main" {
			hasMain = true
		}

		// Map Neri return type to QBE ABI type (currently int -> w)
		qbeRetType := "w"
		if fn.ReturnType != "int" && fn.ReturnType != "Int" {
			return nil, fmt.Errorf("unsupported return type %q on function %q", fn.ReturnType, fn.Name)
		}

		exportPrefix := ""
		if fn.IsPub || fn.Name == "main" {
			exportPrefix = "export "
		}

		fmt.Fprintf(&sb, "%sfunction %s $%s() {\n@start\n\tret %d\n}\n",
			exportPrefix, qbeRetType, fn.Name, fn.Body.Value)
	}

	if !hasMain {
		return nil, fmt.Errorf("missing entry point: no 'main' function defined")
	}

	return []byte(sb.String()), nil
}

func BuildSsaFile(tmpDir string, prog *parser.Program) (string, error) {
	outFile := filepath.Join(tmpDir, "out.ssa")

	ssaBytes, err := emitQBE(prog)
	if err != nil {
		return "", err
	}

	if err := os.WriteFile(outFile, ssaBytes, 0644); err != nil {
		fmt.Printf("Error writing file: %v\n", err)
		return "", err
	}

	fmt.Println("File written successfully.")
	return outFile, nil
}

func BuildSFile(tmpDir, ssaPath string) (string, error) {
	asmPath := filepath.Join(tmpDir, "out.s")
	err := exec.Command("qbe", ssaPath, "-o", asmPath).Run()
	return asmPath, err
}

func LinkAndExec(tmpDir, asmPath string) (int, error) {
	binPath := filepath.Join(tmpDir, "out")
	ccErr := exec.Command("cc", asmPath, "-o", binPath).Run()
	if ccErr != nil {
		fmt.Printf("Compilation unsuccessful due to %s\n", ccErr)
		return -1, ccErr
	}
	err := exec.Command(binPath).Run()
	if err == nil {
		return 0, nil
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return exitErr.ExitCode(), nil
	}
	return -1, err
}

func ExecBin(prog *parser.Program) (int, error) {
	tmpDir, dirErr := CreateTempDir()
	defer os.RemoveAll(tmpDir)

	if dirErr != nil {
		fmt.Printf("Compilation unsuccessful due to %s\n", dirErr)
		return -1, dirErr
	}

	ssaPath, ssaErr := BuildSsaFile(tmpDir, prog)
	if ssaErr != nil {
		fmt.Printf("Compilation unsuccessful due to %s\n", ssaErr)
		return -1, ssaErr
	}

	asmPath, asmErr := BuildSFile(tmpDir, ssaPath)
	if asmErr != nil {
		fmt.Printf("Compilation unsuccessful due to %s\n", asmErr)
		return -1, asmErr
	}

	ret, err := LinkAndExec(tmpDir, asmPath)
	return ret, err
}