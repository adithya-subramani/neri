package sema

import (
	"fmt"

	"neric/internal/parser"
)

type functionSig struct {
	params     []parser.Param
	returnType string
	variadic   bool
}

type Checker struct {
	source   string
	structs  map[string]*parser.StructDecl
	enums    map[string]*parser.EnumDecl
	variants map[string]enumVariant
	function map[string]functionSig
	ifFlows  map[*parser.IfStmt]ifFlow
	scopes   []map[string]string
	retType  string
}

type ifFlow struct {
	thenTerminates bool
	elseTerminates bool
}

type enumVariant struct {
	enumName string
	index    int
	decl     parser.EnumVariant
}

func Check(prog *parser.Program, source string) error {
	c := &Checker{
		source: source, structs: make(map[string]*parser.StructDecl),
		enums: make(map[string]*parser.EnumDecl), variants: make(map[string]enumVariant),
		function: make(map[string]functionSig), ifFlows: make(map[*parser.IfStmt]ifFlow),
	}
	if err := c.declareStructs(prog); err != nil {
		return err
	}
	if err := c.declareEnums(prog); err != nil {
		return err
	}
	if err := validateLayouts(prog.Structs, source); err != nil {
		return err
	}
	for _, ext := range prog.Externs {
		if _, exists := c.function[ext.Name]; exists {
			return c.error(ext.NodePos, "duplicate function %q", ext.Name)
		}
		retType := normalizeType(ext.ReturnType)
		if !c.validType(retType) {
			return c.error(ext.NodePos, "unknown return type %q", ext.ReturnType)
		}
		if _, ok := c.enums[retType]; ok {
			return c.error(ext.NodePos, "extern functions cannot return enum type %q", retType)
		}
		for _, param := range ext.Params {
			paramType := normalizeType(param.Type)
			if !c.validType(paramType) || paramType == "void" {
				return c.error(param.NodePos, "invalid parameter type %q", param.Type)
			}
			if _, ok := c.enums[paramType]; ok {
				return c.error(param.NodePos, "extern functions cannot accept enum type %q", paramType)
			}
		}
		c.function[ext.Name] = functionSig{params: ext.Params, returnType: retType, variadic: ext.IsVariadic}
	}
	hasMain := false
	for _, fn := range prog.Functions {
		if _, exists := c.function[fn.Name]; exists {
			return c.error(fn.NodePos, "duplicate function %q", fn.Name)
		}
		c.function[fn.Name] = functionSig{params: fn.Params, returnType: normalizeType(fn.ReturnType)}
		hasMain = hasMain || fn.Name == "main"
	}
	if !hasMain {
		return fmt.Errorf("%s: missing entry point: no 'main' function defined", source)
	}
	for _, fn := range prog.Functions {
		if err := c.checkFunction(fn); err != nil {
			return err
		}
	}
	return nil
}

func (c *Checker) declareStructs(prog *parser.Program) error {
	for _, decl := range prog.Structs {
		if _, exists := c.structs[decl.Name]; exists {
			return c.error(decl.NodePos, "duplicate struct %q", decl.Name)
		}
		c.structs[decl.Name] = decl
	}
	for _, decl := range prog.Structs {
		seen := make(map[string]bool)
		for _, field := range decl.Fields {
			if seen[field.Name] {
				return c.error(field.NodePos, "duplicate field %q in struct %q", field.Name, decl.Name)
			}
			seen[field.Name] = true
			if !c.validType(normalizeType(field.Type)) {
				return c.error(field.NodePos, "unknown type %q", field.Type)
			}
		}
	}
	return nil
}

func (c *Checker) declareEnums(prog *parser.Program) error {
	for _, decl := range prog.Enums {
		if _, exists := c.structs[decl.Name]; exists {
			return c.error(decl.NodePos, "type %q is already declared as a struct", decl.Name)
		}
		if _, exists := c.enums[decl.Name]; exists {
			return c.error(decl.NodePos, "duplicate enum %q", decl.Name)
		}
		if len(decl.Variants) == 0 {
			return c.error(decl.NodePos, "enum %q must have at least one variant", decl.Name)
		}
		c.enums[decl.Name] = decl
	}
	for _, decl := range prog.Enums {
		seen := make(map[string]bool)
		for index, variant := range decl.Variants {
			if seen[variant.Name] {
				return c.error(variant.NodePos, "duplicate variant %q in enum %q", variant.Name, decl.Name)
			}
			seen[variant.Name] = true
			if variant.PayloadType != "" {
				payloadType := normalizeType(variant.PayloadType)
				if !c.validType(payloadType) || payloadType == "void" {
					return c.error(variant.NodePos, "invalid payload type %q for variant %q", variant.PayloadType, variant.Name)
				}
				if _, isEnum := c.enums[payloadType]; isEnum {
					return c.error(variant.NodePos, "enum payloads cannot contain enum type %q yet", payloadType)
				}
			}
			if previous, exists := c.variants[variant.Name]; exists {
				return c.error(variant.NodePos, "variant %q is ambiguous between enums %q and %q", variant.Name, previous.enumName, decl.Name)
			}
			c.variants[variant.Name] = enumVariant{enumName: decl.Name, index: index, decl: variant}
		}
	}
	return nil
}

func normalizeType(t string) string {
	switch t {
	case "int", "Int":
		return "int"
	case "bool", "Bool":
		return "bool"
	case "str", "Str":
		return "str"
	case "", "void", "Void":
		return "void"
	default:
		return t
	}
}

func (c *Checker) validType(t string) bool {
	if t == "int" || t == "bool" || t == "str" || t == "void" {
		return true
	}
	_, ok := c.structs[t]
	if ok {
		return true
	}
	_, ok = c.enums[t]
	return ok
}

func (c *Checker) error(p parser.NodePos, format string, args ...any) error {
	return fmt.Errorf("%s:%d:%d: %s", c.source, p.Line, p.Col, fmt.Sprintf(format, args...))
}

func (c *Checker) checkFunction(fn *parser.FunctionDecl) error {
	c.retType = normalizeType(fn.ReturnType)
	if !c.validType(c.retType) {
		return c.error(fn.NodePos, "unknown return type %q", fn.ReturnType)
	}
	c.scopes = []map[string]string{make(map[string]string)}
	for _, param := range fn.Params {
		t := normalizeType(param.Type)
		if !c.validType(t) || t == "void" {
			return c.error(param.NodePos, "invalid parameter type %q", param.Type)
		}
		if _, exists := c.scopes[0][param.Name]; exists {
			return c.error(param.NodePos, "duplicate parameter %q", param.Name)
		}
		c.scopes[0][param.Name] = t
	}
	terminates, err := c.checkBlock(fn.Body)
	if err != nil {
		return err
	}
	if c.retType != "void" && !terminates {
		return c.error(fn.NodePos, "function %q may finish without returning %q", fn.Name, c.retType)
	}
	return nil
}

func (c *Checker) checkBlock(stmts []parser.Stmt) (bool, error) {
	return c.checkBlockWithBinding(stmts, "", "")
}

func (c *Checker) checkBlockWithBinding(stmts []parser.Stmt, bindingName, bindingType string) (bool, error) {
	c.scopes = append(c.scopes, make(map[string]string))
	defer func() { c.scopes = c.scopes[:len(c.scopes)-1] }()
	if bindingName != "" {
		c.scopes[len(c.scopes)-1][bindingName] = bindingType
	}
	terminated := false
	for _, stmt := range stmts {
		if terminated {
			break
		}
		switch s := stmt.(type) {
		case *parser.DeclareStmt:
			scope := c.scopes[len(c.scopes)-1]
			if _, exists := scope[s.Name]; exists {
				return false, c.error(s.NodePos, "variable %q redeclared in the same scope", s.Name)
			}
			t, err := c.checkExpr(s.Value)
			if err != nil {
				return false, err
			}
			if t == "void" {
				return false, c.error(s.NodePos, "cannot declare variable %q with type void", s.Name)
			}
			scope[s.Name], s.ResolvedType = t, t
		case *parser.AssignStmt:
			target := s.Target
			if target == nil {
				target = &parser.IdentExpr{NodePos: s.NodePos, Name: s.Name}
			}
			targetType, err := c.checkExpr(target)
			if err != nil {
				return false, err
			}
			valueType, err := c.checkExpr(s.Value)
			if err != nil {
				return false, err
			}
			if s.Op != "=" && s.Op != "" {
				if targetType != "int" || valueType != "int" {
					return false, c.error(s.NodePos, "compound assignment requires int operands")
				}
			} else if targetType != valueType {
				return false, c.error(s.NodePos, "cannot assign '%s' to variable '%s' of type '%s'",
					valueType, assignmentTargetName(target), targetType)
			}
		case *parser.IfStmt:
			cond, err := c.checkExpr(s.Cond)
			if err != nil {
				return false, err
			}
			if cond != "bool" {
				return false, c.error(s.NodePos, "if condition must be bool, got %q", cond)
			}
			bindingName, bindingType := "", ""
			if s.Pattern != nil && s.Pattern.Binding != "" {
				bindingName, bindingType = s.Pattern.Binding, s.Pattern.PayloadType
			}
			thenTerminates, err := c.checkBlockWithBinding(s.Then, bindingName, bindingType)
			if err != nil {
				return false, err
			}
			elseTerminates := false
			if len(s.Else) > 0 {
				elseTerminates, err = c.checkBlock(s.Else)
				if err != nil {
					return false, err
				}
			}
			c.ifFlows[s] = ifFlow{thenTerminates: thenTerminates, elseTerminates: elseTerminates}
			terminated = thenTerminates && elseTerminates
			if s.Pattern != nil && c.patternChainExhaustive(s) && c.patternChainTerminates(s) {
				terminated = true
			}
		case *parser.ForStmt:
			if s.Cond != nil {
				cond, err := c.checkExpr(s.Cond)
				if err != nil {
					return false, err
				}
				if cond != "bool" {
					return false, c.error(s.NodePos, "for condition must be bool, got %q", cond)
				}
			}
			_, err := c.checkBlock(s.Body)
			if err != nil {
				return false, err
			}
			terminated = s.Cond == nil
		case *parser.ReturnStmt:
			valueType := "void"
			if s.Value != nil {
				var err error
				valueType, err = c.checkExpr(s.Value)
				if err != nil {
					return false, err
				}
			}
			if valueType != c.retType {
				return false, c.error(s.NodePos, "return type %q does not match function return type %q", valueType, c.retType)
			}
			terminated = true
		case *parser.ExprStmt:
			if _, err := c.checkExpr(s.Expr); err != nil {
				return false, err
			}
		case *parser.SpawnStmt:
			resultType, err := c.checkExpr(s.Call)
			if err != nil {
				return false, err
			}
			if sig := c.function[s.Call.Callee]; sig.variadic {
				return false, c.error(s.NodePos, "spawn does not support variadic function %q", s.Call.Callee)
			}
			if resultType != "void" {
				return false, c.error(s.NodePos, "spawned function must return void, got %q", resultType)
			}
			for _, arg := range s.Call.Args {
				if _, ok := c.enums[resolvedExprType(arg)]; ok {
					return false, c.error(argPos(arg), "spawn does not yet support enum arguments")
				}
			}
		default:
			return false, c.error(parser.NodePos{}, "unknown statement node %T", stmt)
		}
	}
	return terminated, nil
}

func (c *Checker) lookup(name string) (string, bool) {
	for i := len(c.scopes) - 1; i >= 0; i-- {
		if t, ok := c.scopes[i][name]; ok {
			return t, true
		}
	}
	return "", false
}

func (c *Checker) patternChainExhaustive(root *parser.IfStmt) bool {
	if root.Pattern == nil {
		return false
	}
	enumType := root.Pattern.EnumType
	target, ok := root.Pattern.Target.(*parser.IdentExpr)
	if !ok {
		return false
	}
	covered := make(map[string]bool)
	current := root
	for {
		if current.Pattern == nil || current.Pattern.EnumType != enumType {
			return false
		}
		currentTarget, ok := current.Pattern.Target.(*parser.IdentExpr)
		if !ok || currentTarget.Name != target.Name {
			return false
		}
		covered[current.Pattern.Variant] = true
		if len(current.Else) == 0 {
			break
		}
		if len(current.Else) == 1 {
			if nested, ok := current.Else[0].(*parser.IfStmt); ok && nested.Pattern != nil {
				current = nested
				continue
			}
		}
		return true
	}
	decl := c.enums[enumType]
	if decl == nil || len(covered) != len(decl.Variants) {
		return false
	}
	for _, variant := range decl.Variants {
		if !covered[variant.Name] {
			return false
		}
	}
	return true
}

func (c *Checker) patternChainTerminates(root *parser.IfStmt) bool {
	current := root
	for {
		flow, ok := c.ifFlows[current]
		if !ok || !flow.thenTerminates {
			return false
		}
		if len(current.Else) == 0 {
			return true
		}
		if len(current.Else) == 1 {
			if nested, ok := current.Else[0].(*parser.IfStmt); ok && nested.Pattern != nil {
				current = nested
				continue
			}
		}
		return flow.elseTerminates
	}
}

func (c *Checker) checkExpr(expr parser.Expr) (string, error) {
	set := func(t string) (string, error) {
		switch node := expr.(type) {
		case *parser.IntLit:
			node.ResolvedType = t
		case *parser.BoolLit:
			node.ResolvedType = t
		case *parser.StringLit:
			node.ResolvedType = t
		case *parser.IdentExpr:
			node.ResolvedType = t
		case *parser.CallExpr:
			node.ResolvedType = t
		case *parser.UnaryExpr:
			node.ResolvedType = t
		case *parser.BinaryExpr:
			node.ResolvedType = t
		case *parser.FieldAccessExpr:
			node.ResolvedType = t
		case *parser.StructLiteralExpr:
			node.ResolvedType = t
		case *parser.EnumIsExpr:
			node.ResolvedType = t
		}
		return t, nil
	}
	switch node := expr.(type) {
	case *parser.IntLit:
		return set("int")
	case *parser.BoolLit:
		return set("bool")
	case *parser.StringLit:
		return set("str")
	case *parser.IdentExpr:
		t, ok := c.lookup(node.Name)
		if !ok {
			return "", c.error(node.NodePos, "undefined variable %q", node.Name)
		}
		return set(t)
	case *parser.CallExpr:
		sig, ok := c.function[node.Callee]
		if !ok {
			variant, isVariant := c.variants[node.Callee]
			if !isVariant {
				return "", c.error(node.NodePos, "call to undefined function or enum variant %q", node.Callee)
			}
			wantArgs := 0
			if variant.decl.PayloadType != "" {
				wantArgs = 1
			}
			if len(node.Args) != wantArgs {
				return "", c.error(node.NodePos, "variant %q called with %d arguments; expected %d", node.Callee, len(node.Args), wantArgs)
			}
			if wantArgs == 1 {
				actual, err := c.checkExpr(node.Args[0])
				if err != nil {
					return "", err
				}
				if actual != normalizeType(variant.decl.PayloadType) {
					return "", c.error(argPos(node.Args[0]), "variant %q expects payload %q, got %q", node.Callee, normalizeType(variant.decl.PayloadType), actual)
				}
			}
			return set(variant.enumName)
		}
		if (!sig.variadic && len(node.Args) != len(sig.params)) || (sig.variadic && len(node.Args) < len(sig.params)) {
			return "", c.error(node.NodePos, "function %q called with %d arguments; expected %d%s",
				node.Callee, len(node.Args), len(sig.params), map[bool]string{true: " or more", false: ""}[sig.variadic])
		}
		for i, arg := range node.Args {
			actual, err := c.checkExpr(arg)
			if err != nil {
				return "", err
			}
			if i < len(sig.params) && actual != normalizeType(sig.params[i].Type) {
				return "", c.error(argPos(arg), "argument %d to %q has type %q; expected %q", i+1, node.Callee, actual, normalizeType(sig.params[i].Type))
			}
		}
		return set(sig.returnType)
	case *parser.UnaryExpr:
		right, err := c.checkExpr(node.Right)
		if err != nil {
			return "", err
		}
		if node.Op == "not" {
			if right != "bool" {
				return "", c.error(node.NodePos, "operator not requires bool, got %q", right)
			}
			return set("bool")
		}
		if right != "int" {
			return "", c.error(node.NodePos, "unary - requires int, got %q", right)
		}
		return set("int")
	case *parser.BinaryExpr:
		left, err := c.checkExpr(node.Left)
		if err != nil {
			return "", err
		}
		right, err := c.checkExpr(node.Right)
		if err != nil {
			return "", err
		}
		switch node.Op {
		case "and", "or":
			if left != "bool" || right != "bool" {
				return "", c.error(node.NodePos, "logical operators require bool operands, got %q and %q", left, right)
			}
			return set("bool")
		case "+", "-", "*", "/", "%":
			if left != "int" || right != "int" {
				return "", c.error(node.NodePos, "operator %s requires int operands, got %q and %q", node.Op, left, right)
			}
			return set("int")
		case "==", "!=":
			if left != right || left == "void" {
				return "", c.error(node.NodePos, "cannot compare %q with %q", left, right)
			}
			return set("bool")
		case "<", "<=", ">", ">=":
			if left != "int" || right != "int" {
				return "", c.error(node.NodePos, "comparison requires int operands, got %q and %q", left, right)
			}
			return set("bool")
		default:
			return "", c.error(node.NodePos, "unsupported operator %q", node.Op)
		}
	case *parser.FieldAccessExpr:
		targetType, err := c.checkExpr(node.Target)
		if err != nil {
			return "", err
		}
		decl, ok := c.structs[targetType]
		if !ok {
			return "", c.error(node.NodePos, "field access requires a struct, got %q", targetType)
		}
		for _, field := range decl.Fields {
			if field.Name == node.Field {
				return set(normalizeType(field.Type))
			}
		}
		return "", c.error(node.NodePos, "struct %q has no field %q", targetType, node.Field)
	case *parser.StructLiteralExpr:
		decl, ok := c.structs[node.TypeName]
		if !ok {
			return "", c.error(node.NodePos, "unknown struct %q", node.TypeName)
		}
		fields := make(map[string]parser.StructField, len(decl.Fields))
		for _, f := range decl.Fields {
			fields[f.Name] = f
		}
		seen := make(map[string]bool)
		for _, value := range node.Fields {
			field, ok := fields[value.Name]
			if !ok {
				return "", c.error(value.NodePos, "struct %q has no field %q", node.TypeName, value.Name)
			}
			if seen[value.Name] {
				return "", c.error(value.NodePos, "field %q initialized more than once", value.Name)
			}
			seen[value.Name] = true
			actual, err := c.checkExpr(value.Value)
			if err != nil {
				return "", err
			}
			if actual != normalizeType(field.Type) {
				return "", c.error(value.NodePos, "field %q expects %q, got %q", value.Name, normalizeType(field.Type), actual)
			}
		}
		if len(seen) != len(fields) {
			for name := range fields {
				if !seen[name] {
					return "", c.error(node.NodePos, "missing initializer for field %q of %q", name, node.TypeName)
				}
			}
		}
		return set(node.TypeName)
	case *parser.EnumIsExpr:
		if _, ok := node.Target.(*parser.IdentExpr); !ok {
			return "", c.error(node.NodePos, "is pattern target must be an enum variable")
		}
		enumType, err := c.checkExpr(node.Target)
		if err != nil {
			return "", err
		}
		decl, ok := c.enums[enumType]
		if !ok {
			return "", c.error(node.NodePos, "is pattern requires an enum value, got %q", enumType)
		}
		var variant *parser.EnumVariant
		for i := range decl.Variants {
			if decl.Variants[i].Name == node.Variant {
				variant = &decl.Variants[i]
				break
			}
		}
		if variant == nil {
			return "", c.error(node.NodePos, "enum %q has no variant %q", enumType, node.Variant)
		}
		if (variant.PayloadType == "") != (node.Binding == "") {
			return "", c.error(node.NodePos, "pattern for %q must %s bind its payload", node.Variant, map[bool]string{true: "not", false: ""}[variant.PayloadType == ""])
		}
		node.EnumType = enumType
		node.PayloadType = normalizeType(variant.PayloadType)
		return set("bool")
	default:
		return "", c.error(parser.NodePos{}, "unknown expression node %T", expr)
	}
}

func assignmentTargetName(expr parser.Expr) string {
	switch node := expr.(type) {
	case *parser.IdentExpr:
		return node.Name
	case *parser.FieldAccessExpr:
		return assignmentTargetName(node.Target) + "." + node.Field
	}
	return "<expression>"
}

func argPos(expr parser.Expr) parser.NodePos {
	switch n := expr.(type) {
	case *parser.IntLit:
		return n.NodePos
	case *parser.BoolLit:
		return n.NodePos
	case *parser.StringLit:
		return n.NodePos
	case *parser.IdentExpr:
		return n.NodePos
	case *parser.CallExpr:
		return n.NodePos
	case *parser.UnaryExpr:
		return n.NodePos
	case *parser.BinaryExpr:
		return n.NodePos
	case *parser.FieldAccessExpr:
		return n.NodePos
	case *parser.StructLiteralExpr:
		return n.NodePos
	}
	return parser.NodePos{}
}

func resolvedExprType(expr parser.Expr) string {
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
