package main

import (
	"fmt"
	"strings"

	"solod.dev/sobind/internal/clang"
)

// fixedWidth maps the fixed-width C typedefs to the Solod types of the same width.
var fixedWidth = map[string]string{
	"int8_t":    "int8",
	"int16_t":   "int16",
	"int32_t":   "int32",
	"int64_t":   "int64",
	"uint8_t":   "uint8",
	"uint16_t":  "uint16",
	"uint32_t":  "uint32",
	"uint64_t":  "uint64",
	"uintptr_t": "uintptr",
}

// namedTypes maps the C typedefs whose width follows the target to the so/c
// types of the same name. Everything else goes through the C type it is
// declared with, so the width stays whatever the C compiler picks.
var namedTypes = map[string]string{
	"size_t":    "c.Size",
	"ssize_t":   "c.SSize",
	"ptrdiff_t": "c.Ptrdiff",
	"intptr_t":  "c.Intptr",
}

func (g *generator) mapType(t clang.Type) string {
	name := typedefName(t)
	if goType, ok := fixedWidth[name]; ok {
		return goType
	}
	if goType, ok := namedTypes[name]; ok {
		return goType
	}

	kind := t.Kind()
	ct := t
	switch kind {
	case clang.TypeTypedef, clang.TypeElaborated, clang.TypeUnexposed, clang.TypeAttributed:
		ct = t.Canonical()
	}

	switch ct.Kind() {
	case clang.TypeVoid:
		return ""
	case clang.TypeBool:
		return "bool"
	case clang.TypeCharU, clang.TypeCharS:
		return "c.Char"
	case clang.TypeSChar:
		return "c.SChar"
	case clang.TypeUChar:
		return "c.UChar"
	case clang.TypeShort:
		return "c.Short"
	case clang.TypeUShort:
		return "c.UShort"
	case clang.TypeInt:
		return "c.Int"
	case clang.TypeUInt:
		return "c.UInt"
	case clang.TypeLong:
		return "c.Long"
	case clang.TypeULong:
		return "c.ULong"
	case clang.TypeLongLong:
		return "c.LongLong"
	case clang.TypeULongLong:
		return "c.ULongLong"
	case clang.TypeFloat:
		return "float32"
	case clang.TypeDouble:
		return "float64"
	case clang.TypeLongDouble:
		return "c.LongDouble"
	case clang.TypeEnum:
		// A C enum has the size of an int.
		return "c.Int"
	case clang.TypePointer:
		if kind == clang.TypePointer {
			return g.mapPointerType(t)
		}
		return g.mapPointerType(ct)
	case clang.TypeRecord:
		return g.mapRecordType(t)
	case clang.TypeFunctionProto, clang.TypeFunctionNoProto:
		typ, _ := g.mapFuncPtrType(ct, nil)
		return typ
	case clang.TypeConstantArray:
		if kind == clang.TypeConstantArray {
			return g.mapArrayType(t)
		}
		return g.mapArrayType(ct)
	default:
		return ""
	}
}

func (g *generator) mapPointerType(pt clang.Type) string {
	return g.mapPointerElem(pt.Pointee())
}

func (g *generator) mapPointerElem(elem clang.Type) string {
	ct := elem
	switch elem.Kind() {
	case clang.TypeTypedef, clang.TypeElaborated, clang.TypeUnexposed, clang.TypeAttributed:
		ct = elem.Canonical()
	}
	if ct.Kind() == clang.TypeVoid {
		return "any"
	}
	// A pointer to a char type declared with a fixed-width typedef (uint8_t*)
	// is a byte buffer, mapped through the typedef below. A pointer to plain
	// char is a C string. signed char and unsigned char keep their signedness,
	// both because they are usually byte buffers rather than text and because
	// mapping them to plain char triggers a C pointer-sign warning at the call.
	if fixedWidth[typedefName(elem)] == "" {
		switch ct.Kind() {
		case clang.TypeCharS, clang.TypeCharU:
			if elem.IsConst() {
				return "*c.ConstChar"
			}
			return "*c.Char"
		case clang.TypeSChar:
			return "*c.SChar"
		case clang.TypeUChar:
			return "*c.UChar"
		}
	}
	if ct.Kind() == clang.TypeFunctionProto || ct.Kind() == clang.TypeFunctionNoProto {
		ft := ct
		if elem.Kind() == clang.TypeFunctionProto || elem.Kind() == clang.TypeFunctionNoProto {
			// Keep the parameter typedefs spelled out in the declaration.
			ft = elem
		}
		typ, _ := g.mapFuncPtrType(ft, nil)
		return typ
	}
	inner := g.mapType(elem)
	if inner == "" {
		return "any"
	}
	return "*" + inner
}

func (g *generator) mapRecordType(t clang.Type) string {
	name, cname, cur := g.recordInfo(t)
	if name == "" {
		return ""
	}
	if cur.Kind() == clang.CursorUnionDecl {
		return g.addUnion(name, cname, cur)
	}
	return g.addStruct(name, cname, cur)
}

// mapFuncPtrType maps a C function pointer type to a Go function type. Unlike
// a plain function, a callback cannot fall back to the any type: C calls it
// through the signature it declares, so a parameter that does not match
// corrupts the call. A signature with a part sobind cannot map is unmappable as
// a whole, and reason says which part.
func (g *generator) mapFuncPtrType(ft clang.Type, names []string) (typ, reason string) {
	switch ft.Kind() {
	case clang.TypeFunctionProto, clang.TypeFunctionNoProto:
	default:
		ft = ft.Canonical()
	}
	if ft.Kind() != clang.TypeFunctionProto && ft.Kind() != clang.TypeFunctionNoProto {
		return "", "the type is not a function"
	}

	var sig strings.Builder
	sig.WriteString("func(")
	n := ft.NumArgTypes()
	if n < 0 {
		n = 0
	}
	if n == 1 && ft.ArgType(0).Canonical().Kind() == clang.TypeVoid {
		n = 0
	}
	for i := range n {
		if i > 0 {
			sig.WriteString(", ")
		}
		goType := g.mapConstType(ft.ArgType(i))
		if goType == "" {
			name := fmt.Sprintf("param %d", i+1)
			if i < len(names) && names[i] != "" {
				name = "param " + names[i]
			}
			return "", fmt.Sprintf("%s has an unmappable type", name)
		}
		sig.WriteString(goType)
	}
	if ft.IsVariadic() {
		if n > 0 {
			sig.WriteString(", ")
		}
		sig.WriteString("...any")
	}
	sig.WriteString(")")
	rt := ft.ResultType()
	if rt.Kind() != clang.TypeVoid {
		goType := g.mapType(rt)
		if goType == "" {
			return "", "the result type is unmappable"
		}
		sig.WriteString(" ")
		sig.WriteString(goType)
	}
	return sig.String(), ""
}

// mapConstType maps a parameter type of a C function pointer. C compares two
// function types parameter by parameter, and a pointer to a const type is not
// compatible with a pointer to the same type without const. A Solod function
// passed as the callback must keep the const, so a pointer to const void maps
// to *c.ConstVoid, and a pointer to a const struct or union maps to a const twin
// type. Every other type maps as usual: a top-level const on a parameter does
// not affect C type compatibility.
func (g *generator) mapConstType(t clang.Type) string {
	if isArrayKind(t.Kind()) {
		elem := t.ArrayElem()
		if elem.IsConst() {
			return g.mapConstElem(elem)
		}
		return g.mapPointerElem(elem)
	}
	pt := t
	switch pt.Kind() {
	case clang.TypeTypedef, clang.TypeElaborated, clang.TypeUnexposed, clang.TypeAttributed:
		pt = pt.Canonical()
	}
	if pt.Kind() != clang.TypePointer {
		return g.mapType(t)
	}
	elem := pt.Pointee()
	if !elem.IsConst() {
		return g.mapType(t)
	}
	return g.mapConstElem(elem)
}

// mapConstElem maps the pointed-to type of a const pointer. void and records
// keep an explicit const; everything else maps as a pointer to the type.
func (g *generator) mapConstElem(elem clang.Type) string {
	ct := elem
	switch ct.Kind() {
	case clang.TypeTypedef, clang.TypeElaborated, clang.TypeUnexposed, clang.TypeAttributed:
		ct = ct.Canonical()
	}
	if ct.Kind() == clang.TypeVoid {
		return "*c.ConstVoid"
	}
	if ct.Kind() == clang.TypeRecord {
		name, cname, cur := g.recordInfo(elem)
		if name != "" {
			if cur.Kind() == clang.CursorUnionDecl {
				g.addUnion(name, cname, cur)
				return "*" + g.addConstUnion(name, cname, cur)
			}
			g.addStruct(name, cname, cur)
			return "*" + g.addConstStruct(name, cname, cur)
		}
	}
	return g.mapPointerElem(elem)
}

func isArrayKind(k clang.TypeKind) bool {
	return k == clang.TypeConstantArray || k == clang.TypeIncompleteArray || k == clang.TypeVariableArray
}

// mapParamType maps a plain function parameter. An array parameter decays to a
// pointer in C, so it maps like a pointer to its element.
func (g *generator) mapParamType(t clang.Type) string {
	if isArrayKind(t.Kind()) {
		return g.mapPointerElem(t.ArrayElem())
	}
	return g.mapType(t)
}

func (g *generator) mapArrayType(at clang.Type) string {
	elem := g.mapType(at.ArrayElem())
	if elem == "" {
		return ""
	}
	size := at.ArraySize()
	if size <= 0 {
		return ""
	}
	return fmt.Sprintf("[%d]%s", size, elem)
}

var numeric = map[string]bool{
	"byte": true, "uintptr": true,
	"int8": true, "int16": true, "int32": true, "int64": true,
	"uint8": true, "uint16": true, "uint32": true, "uint64": true,
	"float32": true, "float64": true,
}

func zeroValue(typ string) string {
	switch typ {
	case "bool":
		return "false"
	case "string":
		return `""`
	case "any":
		return "nil"
	}
	if numeric[typ] {
		return "0"
	}
	if strings.HasPrefix(typ, "c.") {
		return "0" // every so/c type sobind emits is a number
	}
	if strings.HasPrefix(typ, "*") {
		return "nil"
	}
	if strings.HasPrefix(typ, "func(") {
		return "nil"
	}
	if strings.HasPrefix(typ, "[") {
		return typ + "{}"
	}
	// Struct type - return zero struct.
	return typ + "{}"
}

// recordInfo returns the C name of a struct or union and the cursor that holds
// its fields. A typedef name is used when the type is referred to through a
// typedef; otherwise the tag is used and the C name carries the keyword.
func (g *generator) recordInfo(t clang.Type) (name, cname string, cur clang.Cursor) {
	cur = t.DeclarationCursor()
	if def := cur.Definition(); isRecordCursor(def) {
		cur = def
	}
	if !isRecordCursor(cur) {
		canon := t.Canonical()
		cur = canon.DeclarationCursor()
		if def := cur.Definition(); isRecordCursor(def) {
			cur = def
		}
	}
	if !isRecordCursor(cur) {
		return "", "", cur
	}

	if td := typedefName(t); td != "" && !strings.HasPrefix(td, "_") {
		return td, td, cur
	}
	if cur.IsAnonymous() {
		return "", "", cur
	}
	tag := cur.Spelling()
	if tag == "" || strings.Contains(tag, "(unnamed at ") || strings.Contains(tag, "(anonymous at ") {
		return "", "", cur
	}
	keyword := "struct"
	if cur.Kind() == clang.CursorUnionDecl {
		keyword = "union"
	}
	return tag, keyword + " " + tag, cur
}

func isRecordCursor(c clang.Cursor) bool {
	return c.Kind() == clang.CursorStructDecl || c.Kind() == clang.CursorUnionDecl
}

// typedefName returns the name a type is declared with, or "" if the type is
// not a typedef. For example, "int32_t x" is a C int named "int32_t".
func typedefName(t clang.Type) string {
	if name := t.TypedefName(); name != "" {
		return name
	}
	cur := t.DeclarationCursor()
	if cur.Kind() == clang.CursorTypedefDecl {
		return cur.Spelling()
	}
	return ""
}
