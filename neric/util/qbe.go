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
	locals  map[string]string
	fnSigs  map[string]*parser.FunctionDecl
}

func (e *qbeEmitter) nextTemp() string {
	name := fmt.Sprintf("%%.t%d", e.tempIdx)
	e.tempIdx++
	return name
}

func qbeType(neriType string) (string, error) {
	switch neriType {
	case "int", "Int":
		return "w", nil
	default:
		return "", fmt.Errorf("unsupported type %q", neriType)
	}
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

	case *parser.CallExpr:
		sig, ok := e.fnSigs[node.Callee]
		if !ok {
			return "", fmt.Errorf("call to undefined function %q", node.Callee)
		}
		if len(node.Args) != len(sig.Params) {
			return "", fmt.Errorf("function %q expects %d arguments, got %d",
				node.Callee, len(sig.Params), len(node.Args))
		}

		var qbeArgs []string
		for i, argExpr := range node.Args {
			argVal, err := e.emitExpr(argExpr)
			if err != nil {
				return "", err
			}
			argType, err := qbeType(sig.Params[i].Type)
			if err != nil {
				return "", err
			}
			qbeArgs = append(qbeArgs, fmt.Sprintf("%s %s", argType, argVal))
		}

		retType, err := qbeType(sig.ReturnType)
		if err != nil {
			return "", err
		}

		tmp := e.nextTemp()
		fmt.Fprintf(&e.sb, "\t%s =%s call $%s(%s)\n",
			tmp, retType, node.Callee, strings.Join(qbeArgs, ", "))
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
	retType, err := qbeType(fn.ReturnType)
	if err != nil {
		return fmt.Errorf("function %q: %w", fn.Name, err)
	}

	e.tempIdx = 0
	e.locals = make(map[string]string)

	var qbeParams []string
	for _, param := range fn.Params {
		pType, err := qbeType(param.Type)
		if err != nil {
			return fmt.Errorf("function %q param %q: %w", fn.Name, param.Name, err)
		}
		qbeParams = append(qbeParams, fmt.Sprintf("%s %%.p_%s", pType, param.Name))
	}

	exportPrefix := ""
	if fn.IsPub || fn.Name == "main" {
		exportPrefix = "export "
	}

	fmt.Fprintf(&e.sb, "%sfunction %s $%s(%s) {\n@start\n",
		exportPrefix, retType, fn.Name, strings.Join(qbeParams, ", "))

	// Spill incoming parameters into local stack slots so they can be read/reassigned like local vars
	for _, param := range fn.Params {
		if _, exists := e.locals[param.Name]; exists {
			return fmt.Errorf("duplicate parameter %q in function %q", param.Name, fn.Name)
		}
		slot := fmt.Sprintf("%%.v_%s", param.Name)
		e.locals[param.Name] = slot
		fmt.Fprintf(&e.sb, "\t%s =l alloc4 4\n", slot)
		fmt.Fprintf(&e.sb, "\tstorew %%.p_%s, %s\n", param.Name, slot)
	}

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

		case *parser.ExprStmt:
			if _, err := e.emitExpr(s.Expr); err != nil {
				return err
			}

		case *parser.ReturnStmt:
			retOperand, err := e.emitExpr(s.Value)
			if err != nil {
				return err
			}
			fmt.Fprintf(&e.sb, "\tret %s\n", retOperand)
			hasReturn = true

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

	e.sb.WriteString("}\n\n")
	return nil
}

func emitQBE(prog *parser.Program) ([]byte, error) {
	e := &qbeEmitter{
		fnSigs: make(map[string]*parser.FunctionDecl),
	}

	hasMain := false
	for _, fn := range prog.Functions {
		if _, dup := e.fnSigs[fn.Name]; dup {
			return nil, fmt.Errorf("duplicate function definition %q", fn.Name)
		}
		e.fnSigs[fn.Name] = fn
		if fn.Name == "main" {
			hasMain = true
		}
	}

	if !hasMain {
		return nil, fmt.Errorf("missing entry point: no 'main' function defined")
	}

	for _, fn := range prog.Functions {
		if err := e.emitFunction(fn); err != nil {
			return nil, err
		}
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