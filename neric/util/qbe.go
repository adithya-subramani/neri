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
	locals  map[string]string // Neri variable name -> QBE stack slot name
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

	case *parser.IdentExpr:
		slot, ok := e.locals[node.Name]
		if !ok {
			return "", fmt.Errorf("undefined variable %q", node.Name)
		}
		tmp := e.nextTemp()
		fmt.Fprintf(&e.sb, "\t%s =w loadw %s\n", tmp, slot)
		return tmp, nil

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

func (e *qbeEmitter) emitFunction(fn *parser.FunctionDecl) error {
	if fn.ReturnType != "int" && fn.ReturnType != "Int" {
		return fmt.Errorf("unsupported return type %q on function %q", fn.ReturnType, fn.Name)
	}

	e.tempIdx = 0
	e.locals = make(map[string]string)

	exportPrefix := ""
	if fn.IsPub || fn.Name == "main" {
		exportPrefix = "export "
	}

	fmt.Fprintf(&e.sb, "%sfunction w $%s() {\n@start\n", exportPrefix, fn.Name)

	hasReturn := false
	for _, stmt := range fn.Body {
		switch s := stmt.(type) {
		case *parser.DeclareStmt:
			if _, exists := e.locals[s.Name]; exists {
				return fmt.Errorf("variable %q redeclared in function %q", s.Name, fn.Name)
			}
			val, err := e.emitExpr(s.Value)
			if err != nil {
				return err
			}
			slot := fmt.Sprintf("%%.v_%s", s.Name)
			e.locals[s.Name] = slot
			fmt.Fprintf(&e.sb, "\t%s =l alloc4 4\n", slot)
			fmt.Fprintf(&e.sb, "\tstorew %s, %s\n", val, slot)

		case *parser.AssignStmt:
			slot, exists := e.locals[s.Name]
			if !exists {
				return fmt.Errorf("assignment to undefined variable %q in function %q", s.Name, fn.Name)
			}
			val, err := e.emitExpr(s.Value)
			if err != nil {
				return err
			}
			fmt.Fprintf(&e.sb, "\tstorew %s, %s\n", val, slot)

		case *parser.ReturnStmt:
			retOperand, err := e.emitExpr(s.Value)
			if err != nil {
				return err
			}
			fmt.Fprintf(&e.sb, "\tret %s\n", retOperand)
			hasReturn = true
			break

		default:
			return fmt.Errorf("unknown statement node %T", stmt)
		}

		if hasReturn {
			break
		}
	}

	if !hasReturn {
		return fmt.Errorf("function %q missing return statement", fn.Name)
	}

	e.sb.WriteString("}\n")
	return nil
}

func emitQBE(prog *parser.Program) ([]byte, error) {
	e := &qbeEmitter{}

	hasMain := false
	for _, fn := range prog.Functions {
		if fn.Name == "main" {
			hasMain = true
		}
		if err := e.emitFunction(fn); err != nil {
			return nil, err
		}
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
