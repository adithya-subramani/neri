package util

import (
	"errors"
	"fmt"
	token "neric/internal/lexer"
	"neric/internal/parser"
	"neric/internal/sema"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

type fnSig struct {
	params     []parser.Param
	isVariadic bool
	returnType string
}

type localVar struct {
	slot    string
	qbeType string
}

type qbeEmitter struct {
	dataSB   strings.Builder
	codeSB   strings.Builder
	tempIdx  int
	labelIdx int
	loopIdx  int
	scIdx    int
	strIdx   int
	varIdx   int
	scopes   []map[string]localVar
	fnSigs   map[string]fnSig
	structs  map[string]*parser.StructDecl
	layouts  map[string]sema.StructLayout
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

func (e *qbeEmitter) lookupLocal(name string) (localVar, bool) {
	for i := len(e.scopes) - 1; i >= 0; i-- {
		if lv, ok := e.scopes[i][name]; ok {
			return lv, true
		}
	}
	return localVar{}, false
}

func (e *qbeEmitter) pushScope() {
	e.scopes = append(e.scopes, make(map[string]localVar))
}

func (e *qbeEmitter) popScope() {
	e.scopes = e.scopes[:len(e.scopes)-1]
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
	case "int", "Int", "bool", "Bool":
		return "w", nil
	case "str", "Str":
		return "l", nil
	case "", "void", "Void":
		return "", nil
	default:
		return "l", nil
	}
}

func (e *qbeEmitter) emitExpr(expr parser.Expr) (string, string, error) {
	switch node := expr.(type) {
	case *parser.IntLit:
		return fmt.Sprintf("%d", node.Value), "w", nil

	case *parser.BoolLit:
		if node.Value {
			return "1", "w", nil
		}
		return "0", "w", nil

	case *parser.StringLit:
		sym := e.internString(node.Value)
		return sym, "l", nil

	case *parser.IdentExpr:
		lv, ok := e.lookupLocal(node.Name)
		if !ok {
			return "", "", fmt.Errorf("internal error: semantic checker did not resolve variable %q", node.Name)
		}
		tmp := e.nextTemp()
		loadOp := "loadw"
		if lv.qbeType == "l" {
			loadOp = "loadl"
		}
		fmt.Fprintf(&e.codeSB, "\t%s =%s %s %s\n", tmp, lv.qbeType, loadOp, lv.slot)
		return tmp, lv.qbeType, nil

	case *parser.FieldAccessExpr:
		addr, fieldType, err := e.emitFieldAddress(node)
		if err != nil {
			return "", "", err
		}
		if e.isStructType(fieldType) {
			return addr, "l", nil
		}
		qtype, err := qbeType(fieldType)
		if err != nil {
			return "", "", err
		}
		load := "loadw"
		if qtype == "l" {
			load = "loadl"
		}
		tmp := e.nextTemp()
		fmt.Fprintf(&e.codeSB, "\t%s =%s %s %s\n", tmp, qtype, load, addr)
		return tmp, qtype, nil

	case *parser.StructLiteralExpr:
		layout, ok := e.layouts[node.TypeName]
		if !ok {
			return "", "", fmt.Errorf("missing layout for struct %q", node.TypeName)
		}
		ptr := e.nextTemp()
		fmt.Fprintf(&e.codeSB, "\t%s =l call $neri_alloc(l %d)\n", ptr, layout.Size)
		values := make(map[string]parser.Expr, len(node.Fields))
		for _, field := range node.Fields {
			values[field.Name] = field.Value
		}
		for _, field := range e.structs[node.TypeName].Fields {
			fieldLayout := layout.Fields[field.Name]
			addr := e.fieldAddress(ptr, fieldLayout.Offset)
			value, _, err := e.emitExpr(values[field.Name])
			if err != nil {
				return "", "", err
			}
			if e.isStructType(field.Type) {
				if err := e.copyStruct(addr, value, field.Type); err != nil {
					return "", "", err
				}
			} else if err := e.storeAt(addr, value, field.Type); err != nil {
				return "", "", err
			}
		}
		return ptr, "l", nil

	case *parser.CallExpr:
		sig, ok := e.fnSigs[node.Callee]
		if !ok {
			return "", "", fmt.Errorf("internal error: semantic checker did not resolve function %q", node.Callee)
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
		if retType == "" {
			fmt.Fprintf(&e.codeSB, "\tcall $%s(%s)\n", node.Callee, strings.Join(qbeArgs, ", "))
			return "", "", nil
		}
		tmp := e.nextTemp()
		fmt.Fprintf(&e.codeSB, "\t%s =%s call $%s(%s)\n", tmp, retType, node.Callee, strings.Join(qbeArgs, ", "))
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
		if node.Op == token.KeywordNot {
			tmp := e.nextTemp()
			fmt.Fprintf(&e.codeSB, "\t%s =w ceqw %s, 0\n", tmp, rhs)
			return tmp, "w", nil
		}
		return "", "", fmt.Errorf("unsupported unary operator %q", node.Op)

	case *parser.BinaryExpr:
		if node.Op == token.KeywordAnd || node.Op == token.KeywordOr {
			return e.emitLogicalExpr(node)
		}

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

func (e *qbeEmitter) emitLogicalExpr(node *parser.BinaryExpr) (string, string, error) {
	left, _, err := e.emitExpr(node.Left)
	if err != nil {
		return "", "", err
	}

	id := e.scIdx
	e.scIdx++
	rightLabel := fmt.Sprintf("@sc_rhs_%d", id)
	shortLabel := fmt.Sprintf("@sc_short_%d", id)
	endLabel := fmt.Sprintf("@sc_end_%d", id)
	slot := fmt.Sprintf("%%.sc_%d", id)
	fmt.Fprintf(&e.codeSB, "\t%s =l alloc4 4\n", slot)
	if node.Op == token.KeywordAnd {
		fmt.Fprintf(&e.codeSB, "\tjnz %s, %s, %s\n", left, rightLabel, shortLabel)
	} else {
		fmt.Fprintf(&e.codeSB, "\tjnz %s, %s, %s\n", left, shortLabel, rightLabel)
	}

	fmt.Fprintf(&e.codeSB, "%s\n", rightLabel)
	right, _, err := e.emitExpr(node.Right)
	if err != nil {
		return "", "", err
	}
	canonical := e.nextTemp()
	fmt.Fprintf(&e.codeSB, "\t%s =w cnew %s, 0\n", canonical, right)
	fmt.Fprintf(&e.codeSB, "\tstorew %s, %s\n\tjmp %s\n", canonical, slot, endLabel)
	shortValue := 0
	if node.Op == token.KeywordOr {
		shortValue = 1
	}
	fmt.Fprintf(&e.codeSB, "%s\n\tstorew %d, %s\n\tjmp %s\n", shortLabel, shortValue, slot, endLabel)
	fmt.Fprintf(&e.codeSB, "%s\n", endLabel)
	tmp := e.nextTemp()
	fmt.Fprintf(&e.codeSB, "\t%s =w loadw %s\n", tmp, slot)
	return tmp, "w", nil
}

func (e *qbeEmitter) isStructType(t string) bool {
	_, ok := e.structs[t]
	return ok
}

func (e *qbeEmitter) fieldAddress(base string, offset int64) string {
	addr := e.nextTemp()
	fmt.Fprintf(&e.codeSB, "\t%s =l add %s, %d\n", addr, base, offset)
	return addr
}

func (e *qbeEmitter) emitFieldAddress(node *parser.FieldAccessExpr) (string, string, error) {
	targetType := resolvedType(node.Target)
	layout, ok := e.layouts[targetType]
	if !ok {
		return "", "", fmt.Errorf("missing layout for struct %q", targetType)
	}
	field, ok := layout.Fields[node.Field]
	if !ok {
		return "", "", fmt.Errorf("struct %q has no field %q", targetType, node.Field)
	}
	base, _, err := e.emitExpr(node.Target)
	if err != nil {
		return "", "", err
	}
	return e.fieldAddress(base, field.Offset), field.Type, nil
}

func resolvedType(expr parser.Expr) string {
	switch node := expr.(type) {
	case *parser.IntLit:
		return node.ResolvedType
	case *parser.BoolLit:
		return node.ResolvedType
	case *parser.StringLit:
		return node.ResolvedType
	case *parser.IdentExpr:
		return node.ResolvedType
	case *parser.CallExpr:
		return node.ResolvedType
	case *parser.UnaryExpr:
		return node.ResolvedType
	case *parser.BinaryExpr:
		return node.ResolvedType
	case *parser.FieldAccessExpr:
		return node.ResolvedType
	case *parser.StructLiteralExpr:
		return node.ResolvedType
	}
	return ""
}

func (e *qbeEmitter) storeAt(addr, value, typ string) error {
	qtype, err := qbeType(typ)
	if err != nil {
		return err
	}
	if qtype == "l" {
		fmt.Fprintf(&e.codeSB, "\tstorel %s, %s\n", value, addr)
	} else {
		fmt.Fprintf(&e.codeSB, "\tstorew %s, %s\n", value, addr)
	}
	return nil
}

func (e *qbeEmitter) copyStruct(dst, src, typ string) error {
	layout, ok := e.layouts[typ]
	if !ok {
		return fmt.Errorf("missing layout for struct %q", typ)
	}
	for _, field := range e.structs[typ].Fields {
		fieldLayout := layout.Fields[field.Name]
		dstAddr := e.fieldAddress(dst, fieldLayout.Offset)
		srcAddr := e.fieldAddress(src, fieldLayout.Offset)
		if e.isStructType(field.Type) {
			if err := e.copyStruct(dstAddr, srcAddr, field.Type); err != nil {
				return err
			}
			continue
		}
		qtype, err := qbeType(field.Type)
		if err != nil {
			return err
		}
		load := "loadw"
		if qtype == "l" {
			load = "loadl"
		}
		value := e.nextTemp()
		fmt.Fprintf(&e.codeSB, "\t%s =%s %s %s\n", value, qtype, load, srcAddr)
		if err := e.storeAt(dstAddr, value, field.Type); err != nil {
			return err
		}
	}
	return nil
}

func (e *qbeEmitter) emitBlock(fnName string, stmts []parser.Stmt) (bool, error) {
	e.pushScope()
	defer e.popScope()
	return e.emitStatements(fnName, stmts)
}

func (e *qbeEmitter) emitStatements(fnName string, stmts []parser.Stmt) (bool, error) {
	for _, stmt := range stmts {
		switch s := stmt.(type) {
		case *parser.DeclareStmt:
			scope := e.scopes[len(e.scopes)-1]
			val, valType, err := e.emitExpr(s.Value)
			if err != nil {
				return false, err
			}
			slot := fmt.Sprintf("%%.v%d", e.varIdx)
			e.varIdx++
			scope[s.Name] = localVar{slot: slot, qbeType: valType}
			if valType == "l" {
				fmt.Fprintf(&e.codeSB, "\t%s =l alloc8 8\n", slot)
				fmt.Fprintf(&e.codeSB, "\tstorel %s, %s\n", val, slot)
			} else {
				fmt.Fprintf(&e.codeSB, "\t%s =l alloc4 4\n", slot)
				fmt.Fprintf(&e.codeSB, "\tstorew %s, %s\n", val, slot)
			}

		case *parser.AssignStmt:
			target := s.Target
			if target == nil {
				target = &parser.IdentExpr{Name: s.Name}
			}
			targetType := resolvedType(target)
			var addr string
			if field, ok := target.(*parser.FieldAccessExpr); ok {
				var err error
				addr, targetType, err = e.emitFieldAddress(field)
				if err != nil {
					return false, err
				}
			} else if ident, ok := target.(*parser.IdentExpr); ok {
				lv, exists := e.lookupLocal(ident.Name)
				if !exists {
					return false, fmt.Errorf("internal error: semantic checker did not resolve variable %q", ident.Name)
				}
				addr = lv.slot
				targetType = ident.ResolvedType
				if targetType == "" {
					targetType = lv.qbeType
				}
				if targetType == "w" {
					targetType = "int"
				} else if targetType == "l" {
					targetType = "str"
				}
			}
			qtype, err := qbeType(targetType)
			if err != nil {
				return false, err
			}
			var val string
			if s.Op == token.OpAddAssign || s.Op == token.OpSubAssign || s.Op == token.OpMulAssign {
				left := e.nextTemp()
				load := "loadw"
				if qtype == "l" {
					load = "loadl"
				}
				fmt.Fprintf(&e.codeSB, "\t%s =%s %s %s\n", left, qtype, load, addr)
				right, rightType, err := e.emitExpr(s.Value)
				if err != nil {
					return false, err
				}
				_ = rightType
				op := "add"
				if s.Op == token.OpSubAssign {
					op = "sub"
				} else if s.Op == token.OpMulAssign {
					op = "mul"
				}
				val = e.nextTemp()
				fmt.Fprintf(&e.codeSB, "\t%s =w %s %s, %s\n", val, op, left, right)
			} else {
				val, _, err = e.emitExpr(s.Value)
				if err != nil {
					return false, err
				}
			}
			if e.isStructType(targetType) {
				if _, isLocal := target.(*parser.IdentExpr); isLocal {
					fmt.Fprintf(&e.codeSB, "\tstorel %s, %s\n", val, addr)
				} else if err := e.copyStruct(addr, val, targetType); err != nil {
					return false, err
				}
			} else if err := e.storeAt(addr, val, targetType); err != nil {
				return false, err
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

		case *parser.ForStmt:
			id := e.loopIdx
			e.loopIdx++
			loopLbl := fmt.Sprintf("@loop_cond_%d", id)
			bodyLbl := fmt.Sprintf("@loop_body_%d", id)
			exitLbl := fmt.Sprintf("@loop_end_%d", id)
			fmt.Fprintf(&e.codeSB, "\tjmp %s\n%s\n", loopLbl, loopLbl)
			if s.Cond != nil {
				condVal, _, err := e.emitExpr(s.Cond)
				if err != nil {
					return false, err
				}
				fmt.Fprintf(&e.codeSB, "\tjnz %s, %s, %s\n", condVal, bodyLbl, exitLbl)
			} else {
				fmt.Fprintf(&e.codeSB, "\tjmp %s\n", bodyLbl)
			}
			fmt.Fprintf(&e.codeSB, "%s\n", bodyLbl)
			bodyRet, err := e.emitBlock(fnName, s.Body)
			if err != nil {
				return false, err
			}
			if !bodyRet {
				fmt.Fprintf(&e.codeSB, "\tjmp %s\n", loopLbl)
			}
			if s.Cond != nil {
				fmt.Fprintf(&e.codeSB, "%s\n", exitLbl)
			} else {
				fmt.Fprintf(&e.codeSB, "%s\n\tjmp %s\n", exitLbl, loopLbl)
				return true, nil
			}

		case *parser.ExprStmt:
			if _, _, err := e.emitExpr(s.Expr); err != nil {
				return false, err
			}

		case *parser.ReturnStmt:
			if s.Value == nil {
				fmt.Fprintln(&e.codeSB, "\tret")
			} else {
				retOperand, _, err := e.emitExpr(s.Value)
				if err != nil {
					return false, err
				}
				if retOperand == "" {
					fmt.Fprintln(&e.codeSB, "\tret")
				} else {
					fmt.Fprintf(&e.codeSB, "\tret %s\n", retOperand)
				}
			}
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
	e.loopIdx = 0
	e.scIdx = 0
	e.varIdx = 0
	e.scopes = []map[string]localVar{make(map[string]localVar)}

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

	qbeSignature := "function "
	if retType != "" {
		qbeSignature += retType + " "
	}
	fmt.Fprintf(&e.codeSB, "%s%s$%s(%s) {\n@start\n",
		exportPrefix, qbeSignature, fn.Name, strings.Join(qbeParams, ", "))

	for _, param := range fn.Params {
		pType, _ := qbeType(param.Type)
		slot := fmt.Sprintf("%%.v%d", e.varIdx)
		e.varIdx++
		e.scopes[0][param.Name] = localVar{slot: slot, qbeType: pType}
		if pType == "l" {
			fmt.Fprintf(&e.codeSB, "\t%s =l alloc8 8\n", slot)
			fmt.Fprintf(&e.codeSB, "\tstorel %%.p_%s, %s\n", param.Name, slot)
		} else {
			fmt.Fprintf(&e.codeSB, "\t%s =l alloc4 4\n", slot)
			fmt.Fprintf(&e.codeSB, "\tstorew %%.p_%s, %s\n", param.Name, slot)
		}
	}

	terminated, err := e.emitStatements(fn.Name, fn.Body)
	if err != nil {
		return err
	}
	if !terminated {
		if retType != "" {
			return fmt.Errorf("internal error: non-void function %q was not terminated after semantic checking", fn.Name)
		}
		e.codeSB.WriteString("\tret\n")
	}

	e.codeSB.WriteString("}\n\n")
	return nil
}

func emitQBE(prog *parser.Program) ([]byte, error) {
	if err := sema.Check(prog, "<source>"); err != nil {
		return nil, err
	}
	layouts, err := sema.LayoutStructs(prog.Structs)
	if err != nil {
		return nil, err
	}
	e := &qbeEmitter{
		fnSigs: make(map[string]fnSig), structs: make(map[string]*parser.StructDecl), layouts: layouts,
	}
	for _, decl := range prog.Structs {
		e.structs[decl.Name] = decl
	}

	for _, ext := range prog.Externs {
		e.fnSigs[ext.Name] = fnSig{
			params:     ext.Params,
			isVariadic: ext.IsVariadic,
			returnType: ext.ReturnType,
		}
	}

	for _, fn := range prog.Functions {
		e.fnSigs[fn.Name] = fnSig{
			params:     fn.Params,
			isVariadic: false,
			returnType: fn.ReturnType,
		}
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

func EmitSSA(prog *parser.Program) ([]byte, error) {
	return emitQBE(prog)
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
		return "", err
	}
	return outFile, nil
}

func BuildSFile(tmpDir, ssaPath string) (string, error) {
	asmPath := filepath.Join(tmpDir, "out.s")
	output, err := exec.Command("qbe", ssaPath, "-o", asmPath).CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("qbe failed: %w: %s", err, strings.TrimSpace(string(output)))
	}
	return asmPath, nil
}

func LinkAndExec(tmpDir, asmPath string) (int, error) {
	binPath := filepath.Join(tmpDir, "out")
	runtimePath := filepath.Join(tmpDir, "neri_rt.c")
	if err := copyRuntimeShim(runtimePath); err != nil {
		return -1, err
	}
	ccErr := exec.Command("cc", asmPath, runtimePath, "-o", binPath).Run()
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

func runtimeSourcePath() string {
	_, thisFile, _, _ := runtime.Caller(0)
	return filepath.Join(filepath.Dir(thisFile), "..", "runtime", "neri_rt.c")
}

func copyRuntimeShim(destination string) error {
	source, err := os.ReadFile(runtimeSourcePath())
	if err != nil {
		return fmt.Errorf("read Neri runtime shim: %w", err)
	}
	if err := os.WriteFile(destination, source, 0644); err != nil {
		return fmt.Errorf("write Neri runtime shim: %w", err)
	}
	return nil
}

func BuildBinary(prog *parser.Program, outputPath string) error {
	ssA, err := EmitSSA(prog)
	if err != nil {
		return err
	}
	tmpDir, err := CreateTempDir()
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmpDir)
	ssaPath := filepath.Join(tmpDir, "out.ssa")
	asmPath := filepath.Join(tmpDir, "out.s")
	if err := os.WriteFile(ssaPath, ssA, 0644); err != nil {
		return err
	}
	if _, err := BuildSFile(tmpDir, ssaPath); err != nil {
		return err
	}
	runtimePath := filepath.Join(tmpDir, "neri_rt.c")
	if err := copyRuntimeShim(runtimePath); err != nil {
		return err
	}
	absoluteOutput, err := filepath.Abs(outputPath)
	if err != nil {
		return err
	}
	output, err := exec.Command("cc", asmPath, runtimePath, "-o", absoluteOutput).CombinedOutput()
	if err != nil {
		return fmt.Errorf("cc failed: %w: %s", err, strings.TrimSpace(string(output)))
	}
	return nil
}
