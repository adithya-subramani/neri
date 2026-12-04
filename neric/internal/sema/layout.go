package sema

import (
	"fmt"

	"neric/internal/parser"
)

type FieldLayout struct {
	Offset int64
	Size   int64
	Align  int64
	Type   string
}

type StructLayout struct {
	Size   int64
	Align  int64
	Fields map[string]FieldLayout
}

func LayoutStructs(decls []*parser.StructDecl) (map[string]StructLayout, error) {
	structs := make(map[string]*parser.StructDecl, len(decls))
	for _, decl := range decls {
		structs[decl.Name] = decl
	}
	layouts := make(map[string]StructLayout, len(decls))
	visiting := make(map[string]bool)
	var layout func(string) (StructLayout, error)
	layout = func(name string) (StructLayout, error) {
		if known, ok := layouts[name]; ok {
			return known, nil
		}
		decl, ok := structs[name]
		if !ok {
			return StructLayout{}, fmt.Errorf("unknown struct type %q", name)
		}
		if visiting[name] {
			return StructLayout{}, fmt.Errorf("%d:%d: recursive struct layout for %q", decl.Line, decl.Col, name)
		}
		visiting[name] = true
		defer delete(visiting, name)
		result := StructLayout{Align: 1, Fields: make(map[string]FieldLayout, len(decl.Fields))}
		for _, field := range decl.Fields {
			typ := normalizeType(field.Type)
			var size, align int64
			switch typ {
			case "int", "bool":
				size, align = 4, 4
			case "str":
				size, align = 8, 8
			case "void":
				return StructLayout{}, fmt.Errorf("%d:%d: struct field %q cannot have void type", field.Line, field.Col, field.Name)
			default:
				nested, err := layout(typ)
				if err != nil {
					return StructLayout{}, err
				}
				size, align = nested.Size, nested.Align
			}
			result.Size = alignTo(result.Size, align)
			result.Fields[field.Name] = FieldLayout{Offset: result.Size, Size: size, Align: align, Type: typ}
			result.Size += size
			if align > result.Align {
				result.Align = align
			}
		}
		result.Size = alignTo(result.Size, result.Align)
		layouts[name] = result
		return result, nil
	}
	for _, decl := range decls {
		if _, err := layout(decl.Name); err != nil {
			return nil, err
		}
	}
	return layouts, nil
}

func alignTo(size, align int64) int64 {
	if align <= 1 || size%align == 0 {
		return size
	}
	return size + align - size%align
}

func validateLayouts(decls []*parser.StructDecl, source string) error {
	_, err := LayoutStructs(decls)
	if err != nil {
		return fmt.Errorf("%s: %w", source, err)
	}
	return nil
}
