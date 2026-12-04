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

type fnSig struct {
	params     []parser.Param
	isVariadic bool
	returnType string
}

type localVar struct {
	slot    string
	qbeType string // "w" for int, "l" for str
}

type qbeEmitter struct {
	dataSB   strings.Builder
	codeSB   strings.Builder
	tempIdx  int
	labelIdx int
	strIdx   int
	locals   map[string]localVar
	fnSigs   map[string]fnSig
}

func (e *qbeEmitter) nextTemp() string {
	name := fmt.Sprintf("%%.t%d", e.tempIdx)
	e.tempIdx++
	return name
}

func (e *qbeEmitter) nextLabel(prefix string) string {
	name := fmt.Sprintf("@%s_%d", prefix, e.labelIdx)
	e.labelIdx++
	return name
}

func (e *qbeEmitter) internString(val string) string {
	sym := fmt.Sprintf("$.str_%d", e.strIdx)
	e.strIdx++

	// Emit null-terminated byte array in QBE data section
	var bytesList []string
	for i := 0; i < len(val); i++ {
		bytesList = append(bytesList, fmt.Sprintf("b %d", val[i]))
	}
	bytesList = append(bytesList, "b 0")

	fmt.Fprintf(&e.dataSB, "data %s = { %s }\n", sym, strings.Join(bytesList, ", "))
	return sym
}

func qbeType(neriType string) (string, error) {
	switch neriType {
	case "int", "Int":
		return "w", nil
	case "str", "Str":
		return "l", nil
	default:
		return "", fmt.Errorf("unsupported type %q", neriType)
	}
}

func (e *qbeEmitter) emitExpr(expr parser.Expr) (string, string, error) {
	switch node := expr.(type) {
	case *parser.IntLit:
		return fmt.Sprintf("%d", node.Value), "w", nil

	case *parser.StringLit:
		sym := e.internString(node.Value)
		return sym, "l", nil

	case *parser.IdentExpr:
		lv, ok := e.locals[node.Name]
		if !ok {
			return "", "", fmt.Errorf("undefined variable %q", node.Name)
		}
		tmp := e.nextTemp()
		loadOp := "loadw"
		if lv.qbeType == "l" {
			loadOp = "loadl"
		}
		fmt.Fprintf(&e.codeSB, "\t%s =%s %s %s\n", tmp, lv.qbeType, loadOp, lv.slot)
		return tmp, lv.qbeType, nil

	case *parser.CallExpr:
		sig, ok := e.fnSigs[node.Callee]
		if !ok {
			return "", "", fmt.Errorf("call to undefined function %q", node.Callee)
		}
		if !sig.isVariadic && len(node.Args) != len(sig.params) {
			return "", "", fmt.Errorf("function %q expects %d arguments, got %d",
				node.Callee, len(sig.params), len(node.Args))
		}
		if sig.isVariadic && len(node.Args) < len(sig.params) {
			return "", "", fmt.Errorf("variadic function %q expects at least %d arguments, got %d",
				node.Callee, len(sig.params), len(node.Args))
		}

		var qbeArgs []string
		for i, argExpr := range node.Args {
			if sig.isVariadic && i == len(sig.params) {
				qbeArgs = append(qbeArgs, "...")
			}
			argVal, inferredType, err := e.emitExpr(argExpr)
			if err != nil {
				return "", "", err
			}
			argType := inferredType
			if i < len(sig.params) {
				argType, err = qbeType(sig.params[i].Type)
				if err != nil {
					return "", "", err
				}
			}
			qbeArgs = append(qbeArgs, fmt.Sprintf("%s %s", argType, argVal))
		}

		retType, err := qbeType(sig.returnType)
		if err != nil {
			return "", "", err
		}

		tmp := e.nextTemp()
		fmt.Fprintf(&e.codeSB, "\t%s =%s call $%s(%s)\n",
			tmp, retType, node.Callee, strings.Join(qbeArgs, ", "))
		return tmp, retType, nil

	case *parser.UnaryExpr:
		rhs, _, err := e.emitExpr(node.Right)
		if err != nil {
			return "", "", err
		}
		if node.Op == token.OpSub {
			tmp := e.nextTemp()
			fmt.Fprintf(&e.codeSB, "\t%s =w sub 0, %s\n", tmp, rhs)
			return tmp, "w", nil
		}
		return "", "", fmt.Errorf("unsupported unary operator %q", node.Op)

	case *parser.BinaryExpr:
		lhs, _, err := e.emitExpr(node.Left)
		if err != nil {
			return "", "", err
		}
		rhs, _, err := e.emitExpr(node.Right)
		if err != nil {
			return "", "", err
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
		case token.OpNotEqual:
			qbeOp = "cnew"
		case token.OpLT:
			qbeOp = "csltw"
		case token.OpLTE:
			qbeOp = "cslew"
		case token.OpGT:
			qbeOp = "csgtw"
		case token.OpGTE:
			qbeOp = "csgew"
		default:
			return "", "", fmt.Errorf("unsupported binary operator %q", node.Op)
		}

		tmp := e.nextTemp()
		fmt.Fprintf(&e.codeSB, "\t%s =w %s %s, %s\n", tmp, qbeOp, lhs, rhs)
		return tmp, "w", nil

	default:
		return "", "", fmt.Errorf("unknown expression node %T", expr)
	}
}

func (e *qbeEmitter) emitBlock(fnName string, stmts []parser.Stmt) (bool, error) {
	for _, stmt := range stmts {
		switch s := stmt.(type) {
		case *parser.DeclareStmt:
			if _, exists := e.locals[s.Name]; exists {
				return false, fmt.Errorf("variable %q redeclared in function %q", s.Name, fnName)
			}
			val, valType, err := e.emitExpr(s.Value)
			if err != nil {
				return false, err
			}
			slot := fmt.Sprintf("%%.v_%s", s.Name)
			e.locals[s.Name] = localVar{slot: slot, qbeType: valType}
			if valType == "l" {
				fmt.Fprintf(&e.codeSB, "\t%s =l alloc8 8\n", slot)
				fmt.Fprintf(&e.codeSB, "\tstorel %s, %s\n", val, slot)
			} else {
				fmt.Fprintf(&e.codeSB, "\t%s =l alloc4 4\n", slot)
				fmt.Fprintf(&e.codeSB, "\tstorew %s, %s\n", val, slot)
			}

		case *parser.AssignStmt:
			lv, exists := e.locals[s.Name]
			if !exists {
				return false, fmt.Errorf("assignment to undefined variable %q in function %q", s.Name, fnName)
			}
			val, _, err := e.emitExpr(s.Value)
			if err != nil {
				return false, err
			}
			if lv.qbeType == "l" {
				fmt.Fprintf(&e.codeSB, "\tstorel %s, %s\n", val, lv.slot)
			} else {
				fmt.Fprintf(&e.codeSB, "\tstorew %s, %s\n", val, lv.slot)
			}

		case *parser.IfStmt:
			condVal, _, err := e.emitExpr(s.Cond)
			if err != nil {
				return false, err
			}

			thenLbl := e.nextLabel("then")
			mergeLbl := e.nextLabel("merge")

			if len(s.Else) == 0 {
				fmt.Fprintf(&e.codeSB, "\tjnz %s, %s, %s\n", condVal, thenLbl, mergeLbl)
				fmt.Fprintf(&e.codeSB, "%s\n", thenLbl)
				thenRet, err := e.emitBlock(fnName, s.Then)
				if err != nil {
					return false, err
				}
				if !thenRet {
					fmt.Fprintf(&e.codeSB, "\tjmp %s\n", mergeLbl)
				}
				fmt.Fprintf(&e.codeSB, "%s\n", mergeLbl)
			} else {
				elseLbl := e.nextLabel("else")
				fmt.Fprintf(&e.codeSB, "\tjnz %s, %s, %s\n", condVal, thenLbl, elseLbl)

				fmt.Fprintf(&e.codeSB, "%s\n", thenLbl)
				thenRet, err := e.emitBlock(fnName, s.Then)
				if err != nil {
					return false, err
				}
				if !thenRet {
					fmt.Fprintf(&e.codeSB, "\tjmp %s\n", mergeLbl)
				}

				fmt.Fprintf(&e.codeSB, "%s\n", elseLbl)
				elseRet, err := e.emitBlock(fnName, s.Else)
				if err != nil {
					return false, err
				}
				if !elseRet {
					fmt.Fprintf(&e.codeSB, "\tjmp %s\n", mergeLbl)
				}

				if !thenRet || !elseRet {
					fmt.Fprintf(&e.codeSB, "%s\n", mergeLbl)
				} else {
					return true, nil
				}
			}

		case *parser.ExprStmt:
			if _, _, err := e.emitExpr(s.Expr); err != nil {
				return false, err
			}

		case *parser.ReturnStmt:
			retOperand, _, err := e.emitExpr(s.Value)
			if err != nil {
				return false, err
			}
			fmt.Fprintf(&e.codeSB, "\tret %s\n", retOperand)
			return true, nil

		default:
			return false, fmt.Errorf("unknown statement node %T", stmt)
		}
	}

	return false, nil
}

func (e *qbeEmitter) emitFunction(fn *parser.FunctionDecl) error {
	retType, err := qbeType(fn.ReturnType)
	if err != nil {
		return fmt.Errorf("function %q: %w", fn.Name, err)
	}

	e.tempIdx = 0
	e.labelIdx = 0
	e.locals = make(map[string]localVar)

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

	fmt.Fprintf(&e.codeSB, "%sfunction %s $%s(%s) {\n@start\n",
		exportPrefix, retType, fn.Name, strings.Join(qbeParams, ", "))

	for _, param := range fn.Params {
		if _, exists := e.locals[param.Name]; exists {
			return fmt.Errorf("duplicate parameter %q in function %q", param.Name, fn.Name)
		}
		pType, _ := qbeType(param.Type)
		slot := fmt.Sprintf("%%.v_%s", param.Name)
		e.locals[param.Name] = localVar{slot: slot, qbeType: pType}
		if pType == "l" {
			fmt.Fprintf(&e.codeSB, "\t%s =l alloc8 8\n", slot)
			fmt.Fprintf(&e.codeSB, "\tstorel %%.p_%s, %s\n", param.Name, slot)
		} else {
			fmt.Fprintf(&e.codeSB, "\t%s =l alloc4 4\n", slot)
			fmt.Fprintf(&e.codeSB, "\tstorew %%.p_%s, %s\n", param.Name, slot)
		}
	}

	terminated, err := e.emitBlock(fn.Name, fn.Body)
	if err != nil {
		return err
	}
	if !terminated {
		return fmt.Errorf("function %q missing return statement on all paths", fn.Name)
	}

	e.codeSB.WriteString("}\n\n")
	return nil
}

func emitQBE(prog *parser.Program) ([]byte, error) {
	e := &qbeEmitter{
		fnSigs: make(map[string]fnSig),
	}

	for _, ext := range prog.Externs {
		if _, dup := e.fnSigs[ext.Name]; dup {
			return nil, fmt.Errorf("duplicate function/extern definition %q", ext.Name)
		}
		e.fnSigs[ext.Name] = fnSig{
			params:     ext.Params,
			isVariadic: ext.IsVariadic,
			returnType: ext.ReturnType,
		}
	}

	hasMain := false
	for _, fn := range prog.Functions {
		if _, dup := e.fnSigs[fn.Name]; dup {
			return nil, fmt.Errorf("duplicate function definition %q", fn.Name)
		}
		e.fnSigs[fn.Name] = fnSig{
			params:     fn.Params,
			isVariadic: false,
			returnType: fn.ReturnType,
		}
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

	var out strings.Builder
	if e.dataSB.Len() > 0 {
		out.WriteString(e.dataSB.String())
		out.WriteString("\n")
	}
	out.WriteString(e.codeSB.String())
	return []byte(out.String()), nil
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
	cmd := exec.Command(binPath)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	err := cmd.Run()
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
