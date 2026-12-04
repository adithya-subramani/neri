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
	slot       string
	qbeType    string
	structType string
	enumType   string
	refCounted bool
}

type localScope struct {
	vars       map[string]localVar
	structVars []string
	enumVars   []string
}

type enumLayout struct {
	size          int64
	payloadOffset int64
}

type qbeEmitter struct {
	dataSB        strings.Builder
	codeSB        strings.Builder
	spawnWrappers strings.Builder
	tempIdx       int
	labelIdx      int
	loopIdx       int
	scIdx         int
	strIdx        int
	varIdx        int
	spawnIdx      int
	scopes        []localScope
	fnSigs        map[string]fnSig
	structs       map[string]*parser.StructDecl
	enums         map[string]*parser.EnumDecl
	variants      map[string]string
	layouts       map[string]sema.StructLayout
	enumLayouts   map[string]enumLayout
	enumMatchPtrs map[*parser.EnumIsExpr]string
	enumRetSlot   string
	enumRetType   string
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
		if lv, ok := e.scopes[i].vars[name]; ok {
			return lv, true
		}
	}
	return localVar{}, false
}

func (e *qbeEmitter) findLocal(name string) (localVar, int, bool) {
	for i := len(e.scopes) - 1; i >= 0; i-- {
		if lv, ok := e.scopes[i].vars[name]; ok {
			return lv, i, true
		}
	}
	return localVar{}, -1, false
}

func (e *qbeEmitter) pushScope() {
	e.scopes = append(e.scopes, localScope{vars: make(map[string]localVar)})
}

func (e *qbeEmitter) popScope() {
	e.scopes = e.scopes[:len(e.scopes)-1]
}

func (e *qbeEmitter) isHeapStructExpr(expr parser.Expr) bool {
	switch node := expr.(type) {
	case *parser.IdentExpr:
		lv, ok := e.lookupLocal(node.Name)
		return ok && lv.structType != "" && lv.refCounted
	case *parser.StructLiteralExpr, *parser.CallExpr:
		return e.isStructType(resolvedType(expr))
	default:
		return false
	}
}

func (e *qbeEmitter) isTemporaryStructExpr(expr parser.Expr) bool {
	switch expr.(type) {
	case *parser.StructLiteralExpr, *parser.CallExpr:
		return e.isStructType(resolvedType(expr))
	default:
		return false
	}
}

func (e *qbeEmitter) isTemporaryEnumExpr(expr parser.Expr) bool {
	call, ok := expr.(*parser.CallExpr)
	return ok && e.isEnumType(call.ResolvedType)
}

func (e *qbeEmitter) emitRetain(ptr string) {
	fmt.Fprintf(&e.codeSB, "\tcall $neri_retain(l %s)\n", ptr)
}

func (e *qbeEmitter) emitRelease(ptr string) {
	fmt.Fprintf(&e.codeSB, "\tcall $neri_release(l %s)\n", ptr)
}

func (e *qbeEmitter) emitReleaseScope(scopeIndex int, exceptName string) error {
	scope := e.scopes[scopeIndex]
	for i := len(scope.structVars) - 1; i >= 0; i-- {
		name := scope.structVars[i]
		lv := scope.vars[name]
		if name == exceptName || !lv.refCounted {
			continue
		}
		ptr := e.nextTemp()
		fmt.Fprintf(&e.codeSB, "\t%s =l loadl %s\n", ptr, lv.slot)
		e.emitRelease(ptr)
	}
	for i := len(scope.enumVars) - 1; i >= 0; i-- {
		name := scope.enumVars[i]
		if name == exceptName {
			continue
		}
		lv := scope.vars[name]
		if err := e.emitEnumDrop(lv.slot, lv.enumType); err != nil {
			return err
		}
	}
	return nil
}

func (e *qbeEmitter) emitReleaseAll(exceptScope int, exceptName string) error {
	for i := len(e.scopes) - 1; i >= 0; i-- {
		name := ""
		if i == exceptScope {
			name = exceptName
		}
		if err := e.emitReleaseScope(i, name); err != nil {
			return err
		}
	}
	return nil
}

func (e *qbeEmitter) emitStructCopy(src, typ string) (string, error) {
	layout, ok := e.layouts[typ]
	if !ok {
		return "", fmt.Errorf("missing layout for struct %q", typ)
	}
	copyPtr := e.nextTemp()
	fmt.Fprintf(&e.codeSB, "\t%s =l call $neri_alloc(l %d)\n", copyPtr, layout.Size)
	if err := e.copyStruct(copyPtr, src, typ); err != nil {
		return "", err
	}
	return copyPtr, nil
}

func rootLocalIdent(expr parser.Expr) (*parser.IdentExpr, bool) {
	switch node := expr.(type) {
	case *parser.IdentExpr:
		return node, true
	case *parser.FieldAccessExpr:
		return rootLocalIdent(node.Target)
	default:
		return nil, false
	}
}

func (e *qbeEmitter) emitEnsureUnique(target parser.Expr) error {
	ident, ok := rootLocalIdent(target)
	if !ok {
		return nil
	}
	lv, _, ok := e.findLocal(ident.Name)
	if !ok || !lv.refCounted {
		return nil
	}
	layout, ok := e.layouts[lv.structType]
	if !ok {
		return fmt.Errorf("missing layout for struct %q", lv.structType)
	}
	ptr := e.nextTemp()
	fmt.Fprintf(&e.codeSB, "\t%s =l loadl %s\n", ptr, lv.slot)
	unique := e.nextTemp()
	fmt.Fprintf(&e.codeSB, "\t%s =l call $neri_make_unique(l %s, l %d)\n", unique, ptr, layout.Size)
	fmt.Fprintf(&e.codeSB, "\tstorel %s, %s\n", unique, lv.slot)
	return nil
}

func (e *qbeEmitter) isEnumType(t string) bool {
	_, ok := e.enums[t]
	return ok
}

func (e *qbeEmitter) layoutEnums() error {
	for name, decl := range e.enums {
		maxPayloadSize := int64(0)
		for _, variant := range decl.Variants {
			var size int64
			switch variant.PayloadType {
			case "":
			case "int", "Int", "bool", "Bool":
				size = 4
			case "str", "Str":
				size = 8
			default:
				layout, ok := e.layouts[variant.PayloadType]
				if !ok {
					return fmt.Errorf("missing layout for enum payload %q", variant.PayloadType)
				}
				size = layout.Size
			}
			if size > maxPayloadSize {
				maxPayloadSize = size
			}
		}
		const payloadOffset = int64(8)
		size := payloadOffset + maxPayloadSize
		if size%8 != 0 {
			size += 8 - size%8
		}
		e.enumLayouts[name] = enumLayout{size: size, payloadOffset: payloadOffset}
	}
	return nil
}

func (e *qbeEmitter) enumVariantIndex(enumType, variantName string) (int, parser.EnumVariant, bool) {
	decl, ok := e.enums[enumType]
	if !ok {
		return 0, parser.EnumVariant{}, false
	}
	for index, variant := range decl.Variants {
		if variant.Name == variantName {
			return index, variant, true
		}
	}
	return 0, parser.EnumVariant{}, false
}

func (e *qbeEmitter) emitEnumConstruct(node *parser.CallExpr) (string, string, error) {
	enumType := e.variants[node.Callee]
	index, variant, ok := e.enumVariantIndex(enumType, node.Callee)
	if !ok {
		return "", "", fmt.Errorf("internal error: missing enum variant %q", node.Callee)
	}
	layout := e.enumLayouts[enumType]
	ptr := e.nextTemp()
	fmt.Fprintf(&e.codeSB, "\t%s =l alloc8 %d\n", ptr, layout.size)
	tagAddr := e.fieldAddress(ptr, 0)
	fmt.Fprintf(&e.codeSB, "\tstorew %d, %s\n", index, tagAddr)
	if variant.PayloadType != "" {
		value, _, err := e.emitExpr(node.Args[0])
		if err != nil {
			return "", "", err
		}
		if e.isStructType(variant.PayloadType) {
			if e.isHeapStructExpr(node.Args[0]) {
				if _, isIdent := node.Args[0].(*parser.IdentExpr); isIdent {
					e.emitRetain(value)
				}
			} else {
				value, err = e.emitStructCopy(value, variant.PayloadType)
				if err != nil {
					return "", "", err
				}
			}
		}
		payloadAddr := e.fieldAddress(ptr, layout.payloadOffset)
		if err := e.storeAt(payloadAddr, value, variant.PayloadType); err != nil {
			return "", "", err
		}
	}
	return ptr, "l", nil
}

func (e *qbeEmitter) emitSpawn(stmt *parser.SpawnStmt) error {
	sig, ok := e.fnSigs[stmt.Call.Callee]
	if !ok {
		return fmt.Errorf("internal error: missing spawned function %q", stmt.Call.Callee)
	}
	if sig.isVariadic {
		return fmt.Errorf("spawn does not support variadic function %q", stmt.Call.Callee)
	}
	var capture string
	if len(stmt.Call.Args) > 0 {
		capture = e.nextTemp()
		fmt.Fprintf(&e.codeSB, "\t%s =l call $neri_alloc(l %d)\n", capture, len(stmt.Call.Args)*8)
	}
	argTypes := make([]string, len(stmt.Call.Args))
	for i, arg := range stmt.Call.Args {
		typ := resolvedType(arg)
		if e.isEnumType(typ) {
			return fmt.Errorf("spawn does not yet support enum arguments")
		}
		value, _, err := e.emitExpr(arg)
		if err != nil {
			return err
		}
		if e.isStructType(typ) {
			if e.isHeapStructExpr(arg) {
				if _, isIdent := arg.(*parser.IdentExpr); isIdent {
					e.emitRetain(value)
				}
			} else {
				value, err = e.emitStructCopy(value, typ)
				if err != nil {
					return err
				}
			}
		}
		argTypes[i], err = qbeType(typ)
		if err != nil {
			return err
		}
		addr := e.fieldAddress(capture, int64(i*8))
		if err := e.storeAt(addr, value, typ); err != nil {
			return err
		}
	}

	wrapperName := fmt.Sprintf("neri_spawn_task_%d", e.spawnIdx)
	e.spawnIdx++
	fmt.Fprintf(&e.spawnWrappers, "function $%s(l %%.capture) {\n@start\n", wrapperName)
	var callArgs []string
	for i, typ := range argTypes {
		addr := fmt.Sprintf("%%.arg_addr_%d", i)
		value := fmt.Sprintf("%%.arg_%d", i)
		fmt.Fprintf(&e.spawnWrappers, "\t%s =l add %%.capture, %d\n", addr, i*8)
		load := "loadw"
		if typ == "l" {
			load = "loadl"
		}
		fmt.Fprintf(&e.spawnWrappers, "\t%s =%s %s %s\n", value, typ, load, addr)
		if e.isStructType(resolvedType(stmt.Call.Args[i])) {
			fmt.Fprintf(&e.spawnWrappers, "\tcall $neri_retain(l %s)\n", value)
		}
		callArgs = append(callArgs, fmt.Sprintf("%s %s", typ, value))
	}
	fmt.Fprintf(&e.spawnWrappers, "\tcall $%s(%s)\n", stmt.Call.Callee, strings.Join(callArgs, ", "))
	for i := range argTypes {
		if e.isStructType(resolvedType(stmt.Call.Args[i])) {
			fmt.Fprintf(&e.spawnWrappers, "\tcall $neri_release(l %%.arg_%d)\n", i)
		}
	}
	if capture != "" {
		e.spawnWrappers.WriteString("\tcall $neri_release(l %.capture)\n")
	}
	e.spawnWrappers.WriteString("\tret\n}\n\n")

	functionPointer := e.nextTemp()
	fmt.Fprintf(&e.codeSB, "\t%s =l copy $%s\n", functionPointer, wrapperName)
	captureArg := capture
	if captureArg == "" {
		captureArg = "0"
	}
	fmt.Fprintf(&e.codeSB, "\tcall $neri_spawn(l %s, l %s)\n", functionPointer, captureArg)
	return nil
}

func (e *qbeEmitter) emitEnumIs(node *parser.EnumIsExpr) (string, string, error) {
	target, _, err := e.emitExpr(node.Target)
	if err != nil {
		return "", "", err
	}
	index, _, ok := e.enumVariantIndex(node.EnumType, node.Variant)
	if !ok {
		return "", "", fmt.Errorf("internal error: missing enum pattern %q.%s", node.EnumType, node.Variant)
	}
	tagAddr := e.fieldAddress(target, 0)
	tag := e.nextTemp()
	fmt.Fprintf(&e.codeSB, "\t%s =w loadw %s\n", tag, tagAddr)
	match := e.nextTemp()
	fmt.Fprintf(&e.codeSB, "\t%s =w ceqw %s, %d\n", match, tag, index)
	e.enumMatchPtrs[node] = target
	return match, "w", nil
}

func (e *qbeEmitter) emitEnumCopy(dst, src, typ string) error {
	layout, ok := e.enumLayouts[typ]
	if !ok {
		return fmt.Errorf("missing layout for enum %q", typ)
	}
	srcTagAddr := e.fieldAddress(src, 0)
	tag := e.nextTemp()
	fmt.Fprintf(&e.codeSB, "\t%s =w loadw %s\n", tag, srcTagAddr)
	dstTagAddr := e.fieldAddress(dst, 0)
	fmt.Fprintf(&e.codeSB, "\tstorew %s, %s\n", tag, dstTagAddr)
	end := e.nextLabel("enum_copy_end")
	for index, variant := range e.enums[typ].Variants {
		body := e.nextLabel("enum_copy_variant")
		next := e.nextLabel("enum_copy_next")
		match := e.nextTemp()
		fmt.Fprintf(&e.codeSB, "\t%s =w ceqw %s, %d\n\tjnz %s, %s, %s\n%s\n", match, tag, index, match, body, next, body)
		if variant.PayloadType != "" {
			srcAddr := e.fieldAddress(src, layout.payloadOffset)
			dstAddr := e.fieldAddress(dst, layout.payloadOffset)
			qtype, err := qbeType(variant.PayloadType)
			if err != nil {
				return err
			}
			load := "loadw"
			if qtype == "l" {
				load = "loadl"
			}
			value := e.nextTemp()
			fmt.Fprintf(&e.codeSB, "\t%s =%s %s %s\n", value, qtype, load, srcAddr)
			fmt.Fprintf(&e.codeSB, "\tstore%s %s, %s\n", qtype, value, dstAddr)
			if e.isStructType(variant.PayloadType) {
				e.emitRetain(value)
			}
		}
		fmt.Fprintf(&e.codeSB, "\tjmp %s\n%s\n", end, next)
	}
	fmt.Fprintf(&e.codeSB, "%s\n", end)
	return nil
}

func (e *qbeEmitter) emitEnumDrop(ptr, typ string) error {
	layout, ok := e.enumLayouts[typ]
	if !ok {
		return fmt.Errorf("missing layout for enum %q", typ)
	}
	hasOwnedPayload := false
	for _, variant := range e.enums[typ].Variants {
		hasOwnedPayload = hasOwnedPayload || e.isStructType(variant.PayloadType)
	}
	if !hasOwnedPayload {
		return nil
	}
	tagAddr := e.fieldAddress(ptr, 0)
	tag := e.nextTemp()
	fmt.Fprintf(&e.codeSB, "\t%s =w loadw %s\n", tag, tagAddr)
	end := e.nextLabel("enum_drop_end")
	for index, variant := range e.enums[typ].Variants {
		if !e.isStructType(variant.PayloadType) {
			continue
		}
		body := e.nextLabel("enum_drop_variant")
		next := e.nextLabel("enum_drop_next")
		match := e.nextTemp()
		fmt.Fprintf(&e.codeSB, "\t%s =w ceqw %s, %d\n\tjnz %s, %s, %s\n%s\n", match, tag, index, match, body, next, body)
		payloadAddr := e.fieldAddress(ptr, layout.payloadOffset)
		payload := e.nextTemp()
		fmt.Fprintf(&e.codeSB, "\t%s =l loadl %s\n", payload, payloadAddr)
		e.emitRelease(payload)
		fmt.Fprintf(&e.codeSB, "\tjmp %s\n%s\n", end, next)
	}
	fmt.Fprintf(&e.codeSB, "%s\n", end)
	return nil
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
		if lv.enumType != "" {
			return lv.slot, "l", nil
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

	case *parser.EnumIsExpr:
		return e.emitEnumIs(node)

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
				if e.isTemporaryStructExpr(values[field.Name]) {
					e.emitRelease(value)
				}
			} else if err := e.storeAt(addr, value, field.Type); err != nil {
				return "", "", err
			}
		}
		return ptr, "l", nil

	case *parser.CallExpr:
		if _, isVariant := e.variants[node.Callee]; isVariant {
			return e.emitEnumConstruct(node)
		}
		sig, ok := e.fnSigs[node.Callee]
		if !ok {
			return "", "", fmt.Errorf("internal error: semantic checker did not resolve function %q", node.Callee)
		}

		var qbeArgs []string
		var temporaryEnumArgs []struct {
			value string
			typ   string
		}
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
			if e.isStructType(resolvedType(argExpr)) {
				if e.isHeapStructExpr(argExpr) {
					if _, isIdent := argExpr.(*parser.IdentExpr); isIdent {
						e.emitRetain(argVal)
					}
				} else {
					argVal, err = e.emitStructCopy(argVal, resolvedType(argExpr))
					if err != nil {
						return "", "", err
					}
				}
			}
			if e.isEnumType(resolvedType(argExpr)) && e.isTemporaryEnumExpr(argExpr) {
				temporaryEnumArgs = append(temporaryEnumArgs, struct {
					value string
					typ   string
				}{value: argVal, typ: resolvedType(argExpr)})
			}
			qbeArgs = append(qbeArgs, fmt.Sprintf("%s %s", argType, argVal))
		}

		if e.isEnumType(sig.returnType) {
			result := e.nextTemp()
			fmt.Fprintf(&e.codeSB, "\t%s =l alloc8 %d\n", result, e.enumLayouts[sig.returnType].size)
			qbeArgs = append([]string{fmt.Sprintf("l %s", result)}, qbeArgs...)
			fmt.Fprintf(&e.codeSB, "\tcall $%s(%s)\n", node.Callee, strings.Join(qbeArgs, ", "))
			for _, temporary := range temporaryEnumArgs {
				if err := e.emitEnumDrop(temporary.value, temporary.typ); err != nil {
					return "", "", err
				}
			}
			return result, "l", nil
		}

		retType, err := qbeType(sig.returnType)
		if err != nil {
			return "", "", err
		}
		if retType == "" {
			fmt.Fprintf(&e.codeSB, "\tcall $%s(%s)\n", node.Callee, strings.Join(qbeArgs, ", "))
			for _, temporary := range temporaryEnumArgs {
				if err := e.emitEnumDrop(temporary.value, temporary.typ); err != nil {
					return "", "", err
				}
			}
			return "", "", nil
		}
		tmp := e.nextTemp()
		fmt.Fprintf(&e.codeSB, "\t%s =%s call $%s(%s)\n", tmp, retType, node.Callee, strings.Join(qbeArgs, ", "))
		for _, temporary := range temporaryEnumArgs {
			if err := e.emitEnumDrop(temporary.value, temporary.typ); err != nil {
				return "", "", err
			}
		}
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
	case *parser.EnumIsExpr:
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
	return e.emitBlockWithPattern(fnName, stmts, nil)
}

func (e *qbeEmitter) emitBlockWithPattern(fnName string, stmts []parser.Stmt, pattern *parser.EnumIsExpr) (bool, error) {
	e.pushScope()
	scopeIndex := len(e.scopes) - 1
	defer e.popScope()
	if pattern != nil && pattern.Binding != "" {
		ptr, ok := e.enumMatchPtrs[pattern]
		if !ok {
			return false, fmt.Errorf("internal error: missing enum pointer for pattern %q", pattern.Variant)
		}
		layout := e.enumLayouts[pattern.EnumType]
		payloadAddr := e.fieldAddress(ptr, layout.payloadOffset)
		qtype, err := qbeType(pattern.PayloadType)
		if err != nil {
			return false, err
		}
		load := "loadw"
		if qtype == "l" {
			load = "loadl"
		}
		value := e.nextTemp()
		fmt.Fprintf(&e.codeSB, "\t%s =%s %s %s\n", value, qtype, load, payloadAddr)
		slot := fmt.Sprintf("%%.v%d", e.varIdx)
		e.varIdx++
		if e.isStructType(pattern.PayloadType) {
			e.emitRetain(value)
			fmt.Fprintf(&e.codeSB, "\t%s =l alloc8 8\n\tstorel %s, %s\n", slot, value, slot)
			e.scopes[scopeIndex].vars[pattern.Binding] = localVar{slot: slot, qbeType: "l", structType: pattern.PayloadType, refCounted: true}
			e.scopes[scopeIndex].structVars = append(e.scopes[scopeIndex].structVars, pattern.Binding)
		} else {
			allocOp, storeOp := "alloc4", "storew"
			if qtype == "l" {
				allocOp, storeOp = "alloc8", "storel"
			}
			fmt.Fprintf(&e.codeSB, "\t%s =l %s %d\n\t%s %s, %s\n", slot, allocOp, map[bool]int{true: 8, false: 4}[qtype == "l"], storeOp, value, slot)
			e.scopes[scopeIndex].vars[pattern.Binding] = localVar{slot: slot, qbeType: qtype}
		}
	}
	terminated, err := e.emitStatements(fnName, stmts)
	if err != nil {
		return false, err
	}
	if !terminated {
		if err := e.emitReleaseScope(scopeIndex, ""); err != nil {
			return false, err
		}
	}
	return terminated, nil
}

func (e *qbeEmitter) emitStatements(fnName string, stmts []parser.Stmt) (bool, error) {
	for _, stmt := range stmts {
		switch s := stmt.(type) {
		case *parser.DeclareStmt:
			scopeIndex := len(e.scopes) - 1
			scope := &e.scopes[scopeIndex]
			val, valType, err := e.emitExpr(s.Value)
			if err != nil {
				return false, err
			}
			if e.isEnumType(s.ResolvedType) {
				slot := fmt.Sprintf("%%.v%d", e.varIdx)
				e.varIdx++
				layout := e.enumLayouts[s.ResolvedType]
				fmt.Fprintf(&e.codeSB, "\t%s =l alloc8 %d\n", slot, layout.size)
				if err := e.emitEnumCopy(slot, val, s.ResolvedType); err != nil {
					return false, err
				}
				if e.isTemporaryEnumExpr(s.Value) {
					if err := e.emitEnumDrop(val, s.ResolvedType); err != nil {
						return false, err
					}
				}
				scope.vars[s.Name] = localVar{slot: slot, qbeType: "l", enumType: s.ResolvedType}
				scope.enumVars = append(scope.enumVars, s.Name)
				continue
			}
			structType := ""
			if e.isStructType(s.ResolvedType) {
				structType = s.ResolvedType
				if e.isHeapStructExpr(s.Value) {
					if _, isIdent := s.Value.(*parser.IdentExpr); isIdent {
						e.emitRetain(val)
					}
				} else {
					val, err = e.emitStructCopy(val, structType)
					if err != nil {
						return false, err
					}
				}
			}
			slot := fmt.Sprintf("%%.v%d", e.varIdx)
			e.varIdx++
			lv := localVar{slot: slot, qbeType: valType, structType: structType, refCounted: structType != ""}
			scope.vars[s.Name] = lv
			if structType != "" {
				scope.structVars = append(scope.structVars, s.Name)
			}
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
			localScopeIndex := -1
			var targetLocal localVar
			if field, ok := target.(*parser.FieldAccessExpr); ok {
				if err := e.emitEnsureUnique(field); err != nil {
					return false, err
				}
				var err error
				addr, targetType, err = e.emitFieldAddress(field)
				if err != nil {
					return false, err
				}
			} else if ident, ok := target.(*parser.IdentExpr); ok {
				lv, scopeIndex, exists := e.findLocal(ident.Name)
				if !exists {
					return false, fmt.Errorf("internal error: semantic checker did not resolve variable %q", ident.Name)
				}
				targetLocal = lv
				localScopeIndex = scopeIndex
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
			if e.isEnumType(targetType) {
				ident, ok := target.(*parser.IdentExpr)
				if !ok {
					return false, fmt.Errorf("enum values can only be assigned to local variables")
				}
				if source, ok := s.Value.(*parser.IdentExpr); ok && source.Name == ident.Name {
					continue
				}
				if err := e.emitEnumDrop(addr, targetType); err != nil {
					return false, err
				}
				if err := e.emitEnumCopy(addr, val, targetType); err != nil {
					return false, err
				}
				if e.isTemporaryEnumExpr(s.Value) {
					if err := e.emitEnumDrop(val, targetType); err != nil {
						return false, err
					}
				}
				continue
			}
			if e.isStructType(targetType) {
				if ident, isLocal := target.(*parser.IdentExpr); isLocal {
					newRefCounted := true
					if e.isHeapStructExpr(s.Value) {
						if _, isIdent := s.Value.(*parser.IdentExpr); isIdent {
							e.emitRetain(val)
						}
					} else {
						val, err = e.emitStructCopy(val, targetType)
						if err != nil {
							return false, err
						}
					}
					if targetLocal.refCounted {
						oldPtr := e.nextTemp()
						fmt.Fprintf(&e.codeSB, "\t%s =l loadl %s\n", oldPtr, addr)
						e.emitRelease(oldPtr)
					}
					fmt.Fprintf(&e.codeSB, "\tstorel %s, %s\n", val, addr)
					targetLocal.refCounted = newRefCounted
					e.scopes[localScopeIndex].vars[ident.Name] = targetLocal
				} else {
					if err := e.copyStruct(addr, val, targetType); err != nil {
						return false, err
					}
					if e.isTemporaryStructExpr(s.Value) {
						e.emitRelease(val)
					}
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
				thenRet, err := e.emitBlockWithPattern(fnName, s.Then, s.Pattern)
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
				thenRet, err := e.emitBlockWithPattern(fnName, s.Then, s.Pattern)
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
		case *parser.SpawnStmt:
			if err := e.emitSpawn(s); err != nil {
				return false, err
			}

		case *parser.ReturnStmt:
			if s.Value == nil {
				if err := e.emitReleaseAll(-1, ""); err != nil {
					return false, err
				}
				fmt.Fprintln(&e.codeSB, "\tret")
			} else {
				retOperand, _, err := e.emitExpr(s.Value)
				if err != nil {
					return false, err
				}
				if e.enumRetSlot != "" {
					if err := e.emitEnumCopy(e.enumRetSlot, retOperand, e.enumRetType); err != nil {
						return false, err
					}
					if e.isTemporaryEnumExpr(s.Value) {
						if err := e.emitEnumDrop(retOperand, e.enumRetType); err != nil {
							return false, err
						}
					}
					if err := e.emitReleaseAll(-1, ""); err != nil {
						return false, err
					}
					fmt.Fprintln(&e.codeSB, "\tret")
					return true, nil
				}
				exceptScope, exceptName := -1, ""
				if ident, ok := s.Value.(*parser.IdentExpr); ok && e.isStructType(resolvedType(s.Value)) {
					if _, scopeIndex, exists := e.findLocal(ident.Name); exists && e.isHeapStructExpr(s.Value) {
						exceptScope, exceptName = scopeIndex, ident.Name
					}
				}
				if e.isStructType(resolvedType(s.Value)) && !e.isHeapStructExpr(s.Value) {
					retOperand, err = e.emitStructCopy(retOperand, resolvedType(s.Value))
					if err != nil {
						return false, err
					}
				}
				if err := e.emitReleaseAll(exceptScope, exceptName); err != nil {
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
	e.scopes = []localScope{{vars: make(map[string]localVar)}}
	e.enumMatchPtrs = make(map[*parser.EnumIsExpr]string)
	e.enumRetType = ""
	e.enumRetSlot = ""
	if e.isEnumType(fn.ReturnType) {
		e.enumRetSlot = "%.ret_enum"
		e.enumRetType = fn.ReturnType
		retType = ""
	}

	var qbeParams []string
	if e.enumRetSlot != "" {
		qbeParams = append(qbeParams, fmt.Sprintf("l %s", e.enumRetSlot))
	}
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
		if e.isEnumType(param.Type) {
			layout := e.enumLayouts[param.Type]
			fmt.Fprintf(&e.codeSB, "\t%s =l alloc8 %d\n", slot, layout.size)
			if err := e.emitEnumCopy(slot, fmt.Sprintf("%%.p_%s", param.Name), param.Type); err != nil {
				return err
			}
			e.scopes[0].vars[param.Name] = localVar{slot: slot, qbeType: "l", enumType: param.Type}
			e.scopes[0].enumVars = append(e.scopes[0].enumVars, param.Name)
			continue
		}
		structType := ""
		if e.isStructType(param.Type) {
			structType = param.Type
		}
		lv := localVar{slot: slot, qbeType: pType, structType: structType, refCounted: structType != ""}
		e.scopes[0].vars[param.Name] = lv
		if structType != "" {
			e.scopes[0].structVars = append(e.scopes[0].structVars, param.Name)
		}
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
		if fn.ReturnType != "" && fn.ReturnType != "void" {
			return fmt.Errorf("internal error: non-void function %q was not terminated after semantic checking", fn.Name)
		}
		if err := e.emitReleaseAll(-1, ""); err != nil {
			return err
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
		fnSigs: make(map[string]fnSig), structs: make(map[string]*parser.StructDecl),
		enums: make(map[string]*parser.EnumDecl), variants: make(map[string]string),
		layouts: layouts, enumLayouts: make(map[string]enumLayout), enumMatchPtrs: make(map[*parser.EnumIsExpr]string),
	}
	for _, decl := range prog.Structs {
		e.structs[decl.Name] = decl
	}
	for _, decl := range prog.Enums {
		e.enums[decl.Name] = decl
		for _, variant := range decl.Variants {
			e.variants[variant.Name] = decl.Name
		}
	}
	if err := e.layoutEnums(); err != nil {
		return nil, err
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
	out.WriteString(e.spawnWrappers.String())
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
	ccErr := exec.Command("cc", "-pthread", asmPath, runtimePath, "-o", binPath).Run()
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
	output, err := exec.Command("cc", "-pthread", asmPath, runtimePath, "-o", absoluteOutput).CombinedOutput()
	if err != nil {
		return fmt.Errorf("cc failed: %w: %s", err, strings.TrimSpace(string(output)))
	}
	return nil
}
