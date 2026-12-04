package util

import (
	"errors"
	"fmt"
	token "neric/internal/lexer"
	"neric/internal/parser"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

type qbeEmitter struct {
	sb      strings.Builder
	tempIdx int
}

func (e *qbeEmitter) nextTemp() string {
	name := fmt.Sprintf("%%.t%d", e.tempIdx)
	e.tempIdx++
	return name
}

func (e *qbeEmitter) emitExpr(expr parser.Expr) (string, error) {
	switch node := expr.(type) {
	case *parser.IntLit:
		return fmt.Sprintf("%d", node.Value), nil

	case *parser.UnaryExpr:
		rhs, err := e.emitExpr(node.Right)
		if err != nil {
			return "", err
		}
		if node.Op == token.OpSub {
			tmp := e.nextTemp()
			fmt.Fprintf(&e.sb, "\t%s =w sub 0, %s\n", tmp, rhs)
			return tmp, nil
		}
		return "", fmt.Errorf("unsupported unary operator %q", node.Op)

	case *parser.BinaryExpr:
		lhs, err := e.emitExpr(node.Left)
		if err != nil {
			return "", err
		}
		rhs, err := e.emitExpr(node.Right)
		if err != nil {
			return "", err
		}

		var qbeOp string
		switch node.Op {
		case token.OpAdd:
			qbeOp = "add"
		case token.OpSub:
			qbeOp = "sub"
		case token.OpMul:
			qbeOp = "mul"
		case token.OpDiv:
			qbeOp = "div"
		case token.OpMod:
			qbeOp = "rem"
		case token.OpEqual:
			qbeOp = "ceqw"
		default:
			return "", fmt.Errorf("unsupported binary operator %q", node.Op)
		}

		tmp := e.nextTemp()
		fmt.Fprintf(&e.sb, "\t%s =w %s %s, %s\n", tmp, qbeOp, lhs, rhs)
		return tmp, nil

	default:
		return "", fmt.Errorf("unknown expression node %T", expr)
	}
}

func emitQBE(prog *parser.Program) ([]byte, error) {
	e := &qbeEmitter{}

	hasMain := false
	for _, fn := range prog.Functions {
		if fn.Name == "main" {
			hasMain = true
		}

		if fn.ReturnType != "int" && fn.ReturnType != "Int" {
			return nil, fmt.Errorf("unsupported return type %q on function %q", fn.ReturnType, fn.Name)
		}

		exportPrefix := ""
		if fn.IsPub || fn.Name == "main" {
			exportPrefix = "export "
		}

		fmt.Fprintf(&e.sb, "%sfunction w $%s() {\n@start\n", exportPrefix, fn.Name)
		retOperand, err := e.emitExpr(fn.Body.Value)
		if err != nil {
			return nil, err
		}
		fmt.Fprintf(&e.sb, "\tret %s\n}\n", retOperand)
	}

	if !hasMain {
		return nil, fmt.Errorf("missing entry point: no 'main' function defined")
	}

	return []byte(e.sb.String()), nil
}

func CreateTempDir() (string, error) {
	return os.MkdirTemp("", "neri-*")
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
