package main

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"solod.dev/sobind/internal/clang"
)

// Options control the emitted Go source.
type Options struct {
	Package  string            // Go package name
	Includes []string          // extra directories to search for included headers
	Define   []string          // macros to predefine, 'name' or 'name=value'
	Scope    []string          // directories whose headers are emitted, beyond the named files
	Body     bool              // emit function bodies instead of declarations only
	Style    nameStyle         // symbol naming style
	Strip    []string          // C name prefixes to remove, Go naming style only
	Rename   map[string]string // C name to Solod name, overrides the style; empty Solod name drops the symbol
}

// Emit parses C header files and returns a Go source file with so:extern declarations.
func Emit(paths []string, opts Options) ([]byte, error) {
	index := clang.NewIndex()
	defer index.Dispose()

	tu, err := index.Parse("sobind-input.c", includeSource(paths), clangArgs(opts))
	if err != nil {
		return nil, err
	}
	defer tu.Dispose()

	var diagnostics []string
	for _, d := range tu.Diagnostics() {
		if d.Severity >= clang.SeverityError {
			diagnostics = append(diagnostics, d.Message)
		}
	}
	if len(diagnostics) > 0 {
		return nil, fmt.Errorf("libclang: %s", strings.Join(diagnostics, "\n"))
	}

	allowed := make(map[string]bool, len(paths))
	for _, p := range paths {
		abs, err := filepath.Abs(p)
		if err != nil {
			return nil, err
		}
		allowed[abs] = true
	}

	// A scope directory widens emission past the named files to every header
	// under it, so an umbrella header that only includes the library's own
	// headers still produces a binding.
	scope := make([]string, 0, len(opts.Scope))
	for _, s := range opts.Scope {
		abs, err := filepath.Abs(s)
		if err != nil {
			return nil, err
		}
		scope = append(scope, abs)
	}

	g := &generator{
		opts:      opts,
		rename:    newRenamer(opts.Style, opts.Strip, opts.Rename),
		allowed:   allowed,
		scope:     scope,
		structs:   make(map[string]*structDecl),
		consts:    make(map[string]constDecl),
		funcs:     make(map[string]*funcDecl),
		vars:      make(map[string]*varDecl),
		funcTypes: make(map[string]funcTypeDecl),
		enumDecls: make(map[string]*enumDecl),
		macros:    make(map[string]*macroDef),
	}

	g.walkTU(tu)
	g.walkMacros()
	g.dropExcluded()
	if err := g.checkNames(); err != nil {
		return nil, err
	}
	return g.emit(), nil
}

// includeSource builds the synthetic translation unit: every named header is
// included in order, so declarations and macros see the same include order as
// the C compiler would.
func includeSource(paths []string) string {
	var buf strings.Builder
	for _, p := range paths {
		abs, err := filepath.Abs(p)
		if err != nil {
			abs = p
		}
		fmt.Fprintf(&buf, "#include %s\n", strconv.Quote(abs))
	}
	return buf.String()
}

// clangArgs converts the sobind options into libclang command-line arguments.
func clangArgs(opts Options) []string {
	args := []string{"-x", "c", "-fno-color-diagnostics"}
	if dir := resourceDir(); dir != "" {
		args = append(args, "-resource-dir="+dir)
	}
	for _, dir := range opts.Includes {
		args = append(args, "-I"+dir)
	}
	for _, d := range opts.Define {
		args = append(args, "-D"+d)
	}
	return args
}

// resourceDir finds the clang built-in include directory. libclang does not
// always know the directory it was installed with, and without it the headers
// that include <stdarg.h> or <stddef.h> fail to parse. SOBIND_CLANG_RESOURCE_DIR
// overrides the search.
func resourceDir() string {
	if dir := os.Getenv("SOBIND_CLANG_RESOURCE_DIR"); dir != "" {
		return dir
	}

	version := ""
	for _, field := range strings.Fields(clang.Version()) {
		if field[0] >= '0' && field[0] <= '9' {
			version = field
			break
		}
	}
	if version == "" {
		return ""
	}
	major := version
	if i := strings.IndexByte(major, '.'); i >= 0 {
		major = major[:i]
	}

	var candidates []string
	add := func(base string, versions ...string) {
		for _, v := range versions {
			candidates = append(candidates, filepath.Join(base, v))
		}
	}
	for _, base := range []string{"/usr/lib/clang", "/usr/local/lib/clang", "/lib/clang"} {
		add(base, version, major)
	}
	for _, base := range []string{
		"/usr/lib/llvm-" + major + "/lib/clang",
		"/usr/local/opt/llvm/lib/clang",
		"/opt/homebrew/opt/llvm/lib/clang",
		"/Library/Developer/CommandLineTools/usr/lib/clang",
		"/Applications/Xcode.app/Contents/Developer/Toolchains/XcodeDefault.xctoolchain/usr/lib/clang",
	} {
		add(base, version, major)
	}
	for _, dir := range candidates {
		if _, err := os.Stat(filepath.Join(dir, "include", "stdarg.h")); err == nil {
			return dir
		}
	}
	return ""
}

var goReserved = map[string]bool{
	"break": true, "case": true, "chan": true, "const": true,
	"continue": true, "default": true, "defer": true, "else": true,
	"fallthrough": true, "for": true, "func": true, "go": true,
	"goto": true, "if": true, "import": true, "interface": true,
	"map": true, "package": true, "range": true, "return": true,
	"select": true, "struct": true, "switch": true, "type": true,
	"var": true,
}

type generator struct {
	opts      Options
	rename    *renamer
	allowed   map[string]bool
	scope     []string
	structs   map[string]*structDecl
	consts    map[string]constDecl
	funcs     map[string]*funcDecl
	vars      map[string]*varDecl
	funcTypes map[string]funcTypeDecl
	enumDecls map[string]*enumDecl
	macros    map[string]*macroDef
	order     int
}

type enumDecl struct {
	name      string
	cname     string
	typ       string           // Go type name, e.g. "c.Int"
	docstring string           // Documentation comment text
	values    map[string]int64 // constant name -> value
	notes     []note
	order     int
}

func (e *enumDecl) ordinal() int { return e.order }

func (g *generator) nextOrder() int {
	g.order++
	return g.order
}

func (g *generator) isAllowed(pos string) bool {
	abs, err := filepath.Abs(pos)
	if err != nil {
		return false
	}
	if g.allowed[abs] {
		return true
	}
	for _, dir := range g.scope {
		if underDir(dir, abs) {
			return true
		}
	}
	return false
}

// underDir reports whether path is dir itself or a file beneath it.
func underDir(dir, path string) bool {
	return path == dir || strings.HasPrefix(path, dir+string(filepath.Separator))
}

// isAggregateAllowed reports whether a struct or union belongs to the binding.
// Types declared by the allowed headers are written out in full, types from
// other headers (like FILE from stdio.h) stay opaque.
func (g *generator) isAggregateAllowed(c clang.Cursor) bool {
	return g.isAllowed(c.Location().File)
}

func (g *generator) walkTU(tu *clang.TU) {
	// A record declared inside a typedef is represented twice by libclang: a
	// StructDecl/UnionDecl and a TypedefDecl. Let the typedef own it, so the
	// typedef name (not the tag) becomes the Solod type name.
	typedefRecords := g.typedefRecords(tu)

	tu.Cursor().Visit(func(c clang.Cursor) clang.Visit {
		switch c.Kind() {
		case clang.CursorMacroDefinition:
			g.addMacro(c)
		case clang.CursorStructDecl, clang.CursorUnionDecl:
			// A forward declaration has no fields; the typedef that names it or
			// the definition that follows registers the type with the right C
			// name. A use of an undefined tag registers it as opaque.
			if !c.IsDefinition() || typedefRecords[c.Hash()] {
				return clang.VisitContinue
			}
			if !g.isAllowed(c.Location().File) || c.Spelling() == "" || c.IsAnonymous() {
				return clang.VisitContinue
			}
			keyword := "struct"
			if c.Kind() == clang.CursorUnionDecl {
				keyword = "union"
			}
			g.addStruct(c.Spelling(), keyword+" "+c.Spelling(), c)
		case clang.CursorEnumDecl:
			if !g.isAllowed(c.Location().File) {
				return clang.VisitContinue
			}
			g.addEnumConsts(c)
			// Store enum type information for emission. Anonymous enums (including
			// unnamed ones like `enum { A = 1 };`) have no C type name to bind.
			if def := c.Definition(); def.Kind() == clang.CursorEnumDecl {
				name := def.Spelling()
				if name != "" && !strings.Contains(name, "(unnamed") && !def.IsAnonymous() {
					key := g.rename.name(name)
					if _, exists := g.enumDecls[key]; !exists {
						g.enumDecls[key] = &enumDecl{
							name:      g.rename.name(name),
							cname:     name,
							typ:       "c.Int",
							docstring: def.RawComment(),
							values:    map[string]int64{},
							order:     g.nextOrder(),
						}
					}
				}
			}
		case clang.CursorTypedefDecl:
			if !g.isAllowed(c.Location().File) {
				return clang.VisitContinue
			}
			g.walkTypedef(c)
		case clang.CursorFunctionDecl:
			if !g.isAllowed(c.Location().File) {
				return clang.VisitContinue
			}
			g.walkFunction(c)
		case clang.CursorVarDecl:
			if !g.isAllowed(c.Location().File) || c.StorageClass() == clang.StorageStatic {
				return clang.VisitContinue
			}
			name := c.Spelling()
			if name == "" {
				return clang.VisitContinue
			}
			g.addVar(name, c.Type(), c)
		}
		return clang.VisitContinue
	})
}

// typedefRecords returns the hashes of record definitions that a typedef names.
func (g *generator) typedefRecords(tu *clang.TU) map[uint32]bool {
	out := map[uint32]bool{}
	tu.Cursor().Visit(func(c clang.Cursor) clang.Visit {
		if c.Kind() != clang.CursorTypedefDecl || !g.isAllowed(c.Location().File) {
			return clang.VisitContinue
		}
		ct := c.TypedefUnderlyingType().Canonical()
		if ct.Kind() != clang.TypeRecord {
			return clang.VisitContinue
		}
		cur := ct.DeclarationCursor()
		if def := cur.Definition(); isRecordCursor(def) {
			cur = def
		}
		if isRecordCursor(cur) {
			out[cur.Hash()] = true
		}
		return clang.VisitContinue
	})
	return out
}

// paramNames returns the parameter names declared under a cursor. A typedef of
// a function pointer has them as children, and libclang keeps the names even
// though the function type itself does not.
func paramNames(c clang.Cursor) []string {
	var names []string
	c.Visit(func(child clang.Cursor) clang.Visit {
		if child.Kind() == clang.CursorParmDecl {
			names = append(names, child.Spelling())
		}
		return clang.VisitContinue
	})
	return names
}

func (g *generator) walkTypedef(c clang.Cursor) {
	name := c.Spelling()
	if name == "" || strings.HasPrefix(name, "_") {
		return
	}
	t := c.TypedefUnderlyingType()
	ct := t.Canonical()

	switch ct.Kind() {
	case clang.TypeRecord:
		cur := ct.DeclarationCursor()
		if def := cur.Definition(); isRecordCursor(def) {
			cur = def
		}
		if cur.Kind() == clang.CursorUnionDecl {
			g.addUnion(name, name, cur)
		} else {
			g.addStruct(name, name, cur)
		}
		// A typedef that names an anonymous record carries the documentation
		// comment itself, not the record declaration.
		if sd, ok := g.structs[name]; ok && sd.docstring == "" {
			sd.docstring = c.RawComment()
		}
	case clang.TypeEnum:
		cur := ct.DeclarationCursor()
		if def := cur.Definition(); def.Kind() == clang.CursorEnumDecl {
			cur = def
		}
		g.addEnumConsts(cur)
		// A typedef gives a name to an anonymous enum (`typedef enum { ... } Name;`).
		// Emit the typedef as the enum's C type name. Named enums are already
		// emitted when their declaration is visited.
		if cur.Spelling() == "" || strings.Contains(cur.Spelling(), "(unnamed") || cur.IsAnonymous() {
			key := g.rename.name(name)
			if _, exists := g.enumDecls[key]; !exists {
				g.enumDecls[key] = &enumDecl{
					name:      g.rename.name(name),
					cname:     name,
					typ:       "c.Int",
					docstring: c.RawComment(),
					values:    map[string]int64{},
					order:     g.nextOrder(),
				}
			}
		}
	case clang.TypePointer, clang.TypeFunctionProto, clang.TypeFunctionNoProto:
		// Function pointer typedefs like typedef int (*callback)(void*,int).
		elem := t
		if ct.Kind() == clang.TypePointer || t.Kind() == clang.TypePointer {
			if t.Kind() == clang.TypePointer {
				elem = t.Pointee()
			} else {
				elem = ct.Pointee()
			}
		}
		ec := elem.Canonical()
		if ec.Kind() != clang.TypeFunctionProto && ec.Kind() != clang.TypeFunctionNoProto {
			// Other pointer typedefs like typedef struct Foo* FooRef - skip,
			// the struct itself will be handled separately.
			return
		}
		// Keep the parameter typedefs as written: canonicalizing the function
		// type would replace a typedef name with the tag it names.
		ft := ec
		if elem.Kind() == clang.TypeFunctionProto || elem.Kind() == clang.TypeFunctionNoProto {
			ft = elem
		}
		// mapFuncPtrType registers the types it walks, so call it
		// even when the typedef is already known.
		sig, reason := g.mapFuncPtrType(ft, paramNames(c))
		if _, exists := g.funcTypes[name]; !exists {
			td := funcTypeDecl{
				name:      g.rename.name(name),
				cname:     name,
				sig:       sig,
				docstring: c.RawComment(),
				order:     g.nextOrder(),
			}
			if reason != "" {
				n := note{noteSkipped, name, reason}
				td.notes = append(td.notes, n)
			}
			g.funcTypes[name] = td
		}
	}
}

func (g *generator) walkFunction(c clang.Cursor) {
	name := c.Spelling()
	if name == "" || strings.HasPrefix(name, "_") || c.IsInvalidDeclaration() {
		return
	}

	storage := c.StorageClass()
	inlined := c.IsFunctionInlined()
	if !c.IsDefinition() && (inlined || storage == clang.StorageStatic) {
		return
	}

	inline := c.IsDefinition() && inlined && storage != clang.StorageStatic && storage != clang.StorageExtern
	g.addFunc(name, c, inline)
}

func (g *generator) addMacro(c clang.Cursor) {
	name := c.Spelling()
	if name == "" {
		return
	}
	toks := c.Tokens()
	if len(toks) > 0 && toks[0].Spelling == name {
		toks = toks[1:]
	}
	spellings := make([]string, len(toks))
	for i, tok := range toks {
		spellings[i] = tok.Spelling
	}
	g.macros[name] = &macroDef{
		name:      name,
		tokens:    spellings,
		fnLike:    c.IsMacroFunctionLike(),
		file:      c.Location().File,
		docstring: c.RawComment(),
	}
}

// addVar registers a C global variable. A variable of a type sobind cannot map
// is not emitted, and keeps a note in its place.
func (g *generator) addVar(name string, t clang.Type, cur clang.Cursor) {
	if _, exists := g.vars[name]; exists {
		return
	}
	vd := &varDecl{
		name:      g.rename.name(name),
		cname:     name,
		typ:       g.mapType(t),
		docstring: cur.RawComment(),
		order:     g.nextOrder(),
	}
	if vd.typ == "" {
		n := note{noteSkipped, name, "the type is unmappable"}
		vd.notes = append(vd.notes, n)
	}
	g.vars[name] = vd
}

// addStruct registers a struct and returns its Solod name.
func (g *generator) addStruct(name, cname string, cur clang.Cursor) string {
	if sd, exists := g.structs[name]; exists {
		if sd.docstring == "" {
			sd.docstring = cur.RawComment()
		}
		if !sd.filling && sd.fields == nil && len(sd.notes) == 0 && cur.IsDefinition() {
			g.fillStruct(sd, cur)
		}
		return sd.name
	}

	// Register before resolving fields to break self-referential cycles.
	sd := &structDecl{
		name:      g.rename.name(cname),
		cname:     cname,
		docstring: cur.RawComment(),
		order:     g.nextOrder(),
	}
	g.structs[name] = sd
	g.fillStruct(sd, cur)
	return sd.name
}

// addUnion registers a union and returns its Solod name.
func (g *generator) addUnion(name, cname string, cur clang.Cursor) string {
	if sd, exists := g.structs[name]; exists {
		if sd.docstring == "" {
			sd.docstring = cur.RawComment()
		}
		if !sd.filling && sd.fields == nil && len(sd.notes) == 0 && cur.IsDefinition() {
			g.fillStruct(sd, cur)
		}
		return sd.name
	}

	sd := &structDecl{
		name:      g.rename.name(cname),
		cname:     cname,
		docstring: cur.RawComment(),
		order:     g.nextOrder(),
	}
	g.structs[name] = sd
	g.fillStruct(sd, cur)
	return sd.name
}

// addConstStruct registers the const twin of a struct and returns its Solod name.
// The twin repeats the fields of the base struct under the C name with a const
// modifier. A Solod function passed as a C callback needs the twin to keep the
// const of a pointer parameter.
func (g *generator) addConstStruct(name, cname string, cur clang.Cursor) string {
	key := constKey(name)
	if sd, exists := g.structs[key]; exists {
		return sd.name
	}

	// Register before resolving fields to break self-referential cycles.
	sd := &structDecl{
		name:      g.rename.constName(cname),
		cname:     "const " + cname,
		docstring: g.baseDoc(name, cur),
		order:     g.nextOrder(),
	}
	g.structs[key] = sd
	g.fillStruct(sd, cur)
	return sd.name
}

// addConstUnion registers the const twin of a union and returns its Solod name.
func (g *generator) addConstUnion(name, cname string, cur clang.Cursor) string {
	key := constKey(name)
	if sd, exists := g.structs[key]; exists {
		return sd.name
	}

	sd := &structDecl{
		name:      g.rename.constName(cname),
		cname:     "const " + cname,
		docstring: g.baseDoc(name, cur),
		order:     g.nextOrder(),
	}
	g.structs[key] = sd
	g.fillStruct(sd, cur)
	return sd.name
}

// baseDoc returns the documentation of the base type a const twin repeats,
// falling back to the cursor itself when the base has none.
func (g *generator) baseDoc(name string, cur clang.Cursor) string {
	if base, ok := g.structs[name]; ok && base.docstring != "" {
		return base.docstring
	}
	return cur.RawComment()
}

// fillStruct resolves the fields of a struct or union into sd,
// or leaves sd opaque with a note saying why.
func (g *generator) fillStruct(sd *structDecl, cur clang.Cursor) {
	sd.filling = true
	defer func() { sd.filling = false }()
	switch {
	case !g.isAggregateAllowed(cur):
		n := note{noteOpaque, sd.cname, "declared outside the binding"}
		sd.notes = append(sd.notes, n)
	case hasFlexibleArrayMember(cur):
		n := note{noteOpaque, sd.cname, "has a flexible array member"}
		sd.notes = append(sd.notes, n)
	default:
		g.fillFields(sd, cur)
	}
}

func (g *generator) fillFields(sd *structDecl, cur clang.Cursor) {
	fields, reason := g.mapFields(cur)
	sd.fields = fields
	if reason != "" {
		n := note{noteOpaque, sd.cname, reason}
		sd.notes = append(sd.notes, n)
	}
}

// constKey returns the map key of a const twin. The base type holds the plain
// C name, so the twin needs a key of its own.
func constKey(name string) string {
	return "const " + name
}

func hasFlexibleArrayMember(cur clang.Cursor) bool {
	if !cur.IsDefinition() {
		return false
	}
	var last clang.Type
	cur.Visit(func(c clang.Cursor) clang.Visit {
		if c.Kind() == clang.CursorFieldDecl {
			last = c.Type()
		}
		return clang.VisitContinue
	})
	return last.Canonical().Kind() == clang.TypeIncompleteArray
}

// mapFields maps the fields of a struct or union. A field it cannot map makes
// the whole type opaque: the Solod side keeps the C layout only as long as no
// field lies about it. reason says why the type is opaque, and is empty when
// the C type is incomplete and has no fields to map in the first place.
func (g *generator) mapFields(cur clang.Cursor) (fields []fieldDecl, reason string) {
	if !cur.IsDefinition() {
		return nil, ""
	}

	cur.Visit(func(f clang.Cursor) clang.Visit {
		if f.Kind() == clang.CursorStructDecl || f.Kind() == clang.CursorUnionDecl {
			if f.IsAnonymousRecordDecl() {
				reason = "has an unnamed field"
				return clang.VisitBreak
			}
			return clang.VisitContinue
		}
		if f.Kind() != clang.CursorFieldDecl {
			return clang.VisitContinue
		}
		if f.IsBitField() {
			reason = fmt.Sprintf("field %s is a bitfield", f.Spelling())
			return clang.VisitBreak
		}
		cname := f.Spelling()
		if cname == "" {
			reason = "has an unnamed field"
			return clang.VisitBreak
		}
		goType := g.mapType(f.Type())
		if goType == "" {
			reason = g.fieldReason(f)
			return clang.VisitBreak
		}
		name := g.rename.name(cname)
		if goReserved[name] {
			// A `c:"..."` tag keeps the C name when the Go one has to change.
			name += "_"
		}
		fields = append(fields, fieldDecl{
			name:      name,
			cname:     cname,
			typ:       goType,
			docstring: f.RawComment(),
		})
		return clang.VisitContinue
	})
	if reason != "" {
		return nil, reason
	}
	return fields, ""
}

// fieldReason says why a field type could not be mapped. A struct or union
// declared inside the field has no name to refer to it by, which is the common
// case; anything else is reported as it is.
func (g *generator) fieldReason(f clang.Cursor) string {
	t := f.Type()
	ct := t.Canonical()
	if ct.Kind() == clang.TypeRecord {
		name, _, cur := g.recordInfo(t)
		if name == "" {
			kind := "struct"
			if cur.Kind() == clang.CursorUnionDecl {
				kind = "union"
			}
			return fmt.Sprintf("field %s has an anonymous %s type", f.Spelling(), kind)
		}
	}
	return fmt.Sprintf("field %s has an unmappable type", f.Spelling())
}

func (g *generator) addEnumConsts(cur clang.Cursor) {
	if cur.Kind() != clang.CursorEnumDecl {
		return
	}
	cur.Visit(func(e clang.Cursor) clang.Visit {
		if e.Kind() != clang.CursorEnumConstantDecl {
			return clang.VisitContinue
		}
		name := e.Spelling()
		if strings.HasPrefix(name, "_") {
			return clang.VisitContinue
		}
		if _, exists := g.consts[name]; exists {
			return clang.VisitContinue
		}
		signed, unsigned := e.EnumValue()
		value := strconv.FormatUint(unsigned, 10)
		if signed < 0 {
			value = strconv.FormatInt(signed, 10)
		}
		g.consts[name] = constDecl{
			name:      g.rename.name(name),
			cname:     name,
			value:     value,
			docstring: e.RawComment(),
			order:     g.nextOrder(),
		}
		return clang.VisitContinue
	})
}

func (g *generator) addFunc(name string, cur clang.Cursor, inline bool) {
	if _, exists := g.funcs[name]; exists {
		return
	}
	if strings.HasPrefix(name, "_") {
		return
	}

	ft := cur.Type()
	if ft.Kind() != clang.TypeFunctionProto && ft.Kind() != clang.TypeFunctionNoProto {
		ft = ft.Canonical()
	}
	params, guessed := g.mapParams(cur, ft)
	result := ""
	rt := ft.ResultType()
	if rt.Kind() != clang.TypeVoid {
		result = g.mapType(rt)
		if result == "" {
			guessed = append(guessed, "the result type is unmappable, so the function returns nothing")
		}
	}

	g.funcs[name] = &funcDecl{
		name:      g.rename.name(name),
		cname:     name,
		params:    params,
		result:    result,
		variadic:  ft.IsVariadic(),
		docstring: cur.RawComment(),
		notes:     funcNotes(name, inline, guessed),
		order:     g.nextOrder(),
	}
}

// funcNotes returns the notes of a function: an inlined note when the header
// defines it with the inline specifier alone, and a guessed note when sobind
// could not map the signature exactly.
func funcNotes(name string, inline bool, guessed []string) []note {
	var notes []note
	if inline {
		n := note{noteInlined, name, "the symbol has to come from the linked library"}
		notes = append(notes, n)
	}
	if len(guessed) > 0 {
		n := note{noteGuessed, name, strings.Join(guessed, "; ")}
		notes = append(notes, n)
	}
	return notes
}

// mapParams maps the parameters of a function. guessed lists the parameters
// sobind could not map, which fall back to the any type.
func (g *generator) mapParams(cur clang.Cursor, ft clang.Type) (params []paramDecl, guessed []string) {
	var names []string
	cur.Visit(func(c clang.Cursor) clang.Visit {
		if c.Kind() == clang.CursorParmDecl {
			names = append(names, c.Spelling())
		}
		return clang.VisitContinue
	})

	n := ft.NumArgTypes()
	if n < 0 {
		n = 0
	}
	if n == 1 && ft.ArgType(0).Canonical().Kind() == clang.TypeVoid {
		return nil, nil
	}

	for i := range n {
		name := ""
		if i < len(names) {
			name = names[i]
		}
		if name == "" {
			name = fmt.Sprintf("arg%d", i)
		}
		if goReserved[name] {
			name += "_"
		}
		goType := g.mapParamType(ft.ArgType(i))
		if goType == "" {
			goType = "any"
			guessed = append(guessed, fmt.Sprintf("param %s has an unmappable type, mapped to any", name))
		}
		// Only direct function params get the string conversion;
		// nested pointers (const char**) stay as **c.ConstChar.
		if goType == "*c.ConstChar" {
			goType = "string"
		}
		params = append(params, paramDecl{name: name, typ: goType})
	}
	return params, guessed
}

func (g *generator) walkMacros() {
	// Sort macro names for deterministic output order.
	names := slices.Sorted(maps.Keys(g.macros))
	for _, name := range names {
		m := g.macros[name]
		if m.fnLike {
			continue
		}
		if strings.HasPrefix(name, "_") {
			continue
		}
		if _, exists := g.consts[name]; exists {
			continue
		}
		if _, exists := g.vars[name]; exists {
			continue
		}
		if !g.isAllowed(m.file) {
			continue
		}

		kind, value, reason := macroValue(m, g.macros)
		switch {
		case reason != "":
			g.consts[name] = constDecl{
				name:      g.rename.name(name),
				cname:     name,
				value:     "0",
				docstring: m.docstring,
				notes:     []note{{noteSkipped, name, reason}},
				order:     g.nextOrder(),
			}
		case kind == macroOther:
			// Macro could not be expressed as a constant (e.g. involves
			// other macros like SDL_UINT64_C()). Fall back to zero.
			g.consts[name] = constDecl{
				name:      g.rename.name(name),
				cname:     name,
				value:     "0",
				docstring: m.docstring,
				notes:     []note{{noteSkipped, name, "value is not a literal constant"}},
				order:     g.nextOrder(),
			}
		case kind == macroString:
			// A string literal is a char array in C, not a Solod string, so the
			// macro names a C string pointer.
			g.vars[name] = &varDecl{
				name:      g.rename.name(name),
				cname:     name,
				typ:       "*c.ConstChar",
				comment:   value,
				docstring: m.docstring,
				order:     g.nextOrder(),
			}
		case value != "":
			g.consts[name] = constDecl{
				name:      g.rename.name(name),
				cname:     name,
				value:     value,
				docstring: m.docstring,
				order:     g.nextOrder(),
			}
		}
	}
}

// dropExcluded removes the symbols the rename file drops. A dropped symbol
// leaves the walk with a normal name, so this runs before checkNames, which
// then ignores it. The keys of every declaration map are C names.
func (g *generator) dropExcluded() {
	for _, cname := range g.rename.excluded() {
		// A struct or union is keyed by its bare name, while the rename file
		// names it as C does, so match the C name of the declaration instead.
		maps.DeleteFunc(g.structs, func(_ string, sd *structDecl) bool {
			return sd.cname == cname || sd.cname == "const "+cname
		})
		delete(g.consts, cname)
		delete(g.funcs, cname)
		delete(g.vars, cname)
		delete(g.funcTypes, cname)
	}
}

// checkNames reports C symbols that map to one Solod name.
func (g *generator) checkNames() error {
	var all []symbol
	all = append(all, symbols(g.funcTypes)...)
	all = append(all, symbols(g.structs)...)
	all = append(all, symbols(g.consts)...)
	all = append(all, symbols(g.vars)...)
	all = append(all, symbols(g.funcs)...)

	// Solod name to the C names that map to it, and the Solod names in first-seen
	// order for a stable report.
	cnames := map[string][]string{}
	var order []string
	for _, s := range all {
		cname, name := s.names()
		if _, ok := cnames[name]; !ok {
			order = append(order, name)
		}
		cnames[name] = append(cnames[name], cname)
	}

	// Collect the colliding pairs and the width of the C name column so the Solod
	// names line up.
	type pair struct{ cname, soname string }
	var pairs []pair
	width := 0
	for _, name := range order {
		if len(cnames[name]) < 2 {
			continue
		}
		for _, cname := range cnames[name] {
			pairs = append(pairs, pair{cname, name})
			width = max(width, len(cname))
		}
	}
	if len(pairs) == 0 {
		return nil
	}

	var buf strings.Builder
	for _, p := range pairs {
		fmt.Fprintf(&buf, "\n%-*s  %s", width, p.cname, p.soname)
	}
	return fmt.Errorf("C names collide; copy these into a -rename file and edit the Solod names apart:%s", buf.String())
}

// notes returns the notes of every declaration, in header order.
func (g *generator) notes() []note {
	var all []note
	for _, t := range sorted(g.funcTypes) {
		all = append(all, t.notes...)
	}
	for _, s := range sorted(g.structs) {
		all = append(all, s.notes...)
	}
	for _, c := range sorted(g.consts) {
		all = append(all, c.notes...)
	}
	for _, v := range sorted(g.vars) {
		all = append(all, v.notes...)
	}
	for _, f := range sorted(g.funcs) {
		all = append(all, f.notes...)
	}
	return all
}

func (g *generator) emit() []byte {
	var buf strings.Builder
	g.emitHeader(&buf)
	g.emitFuncTypes(&buf)
	g.emitStructs(&buf)
	g.emitEnums(&buf)
	g.emitConsts(&buf)
	g.emitVars(&buf)
	g.emitFuncs(&buf)
	return []byte(buf.String())
}

func (g *generator) emitHeader(buf *strings.Builder) {
	buf.WriteString(`// Code generated by "so bind"; DO NOT EDIT.`)
	buf.WriteString("\n")
	if summary := noteSummary(g.notes()); summary != "" {
		buf.WriteString(summary)
		buf.WriteString("\n")
	}
	buf.WriteString("\n")
	buf.WriteString("package ")
	buf.WriteString(g.opts.Package)
	buf.WriteString("\n\n")

	buf.WriteString(`import "solod.dev/so/c"`)
	buf.WriteString("\n")
	buf.WriteString("var _ c.Char\n")
}

func (g *generator) emitFuncTypes(buf *strings.Builder) {
	for _, t := range sorted(g.funcTypes) {
		if t.sig == "" {
			buf.WriteString("\n")
			emitNotes(buf, t.notes)
			continue
		}
		buf.WriteString("\n")
		emitDoc(buf, t.docstring, "")
		buf.WriteString("type ")
		buf.WriteString(t.name)
		buf.WriteString(" ")
		buf.WriteString(t.sig)
		buf.WriteString("\n")
	}
}

func (g *generator) emitStructs(buf *strings.Builder) {
	for _, s := range sorted(g.structs) {
		buf.WriteString("\n")
		emitNotes(buf, s.notes)
		emitDoc(buf, s.docstring, "")
		buf.WriteString("//so:extern ")
		buf.WriteString(s.cname)
		buf.WriteString("\ntype ")
		buf.WriteString(s.name)
		buf.WriteString(" struct {")
		if s.fields != nil {
			buf.WriteString("\n")
			for _, f := range s.fields {
				emitDoc(buf, f.docstring, "\t")
				buf.WriteString("\t")
				buf.WriteString(f.name)
				buf.WriteString(" ")
				buf.WriteString(f.typ)
				if f.cname != f.name {
					fmt.Fprintf(buf, " `c:%q`", f.cname)
				}
				buf.WriteString("\n")
			}
		}
		buf.WriteString("}\n")
	}
}

func (g *generator) emitEnums(buf *strings.Builder) {
	for _, e := range sorted(g.enumDecls) {
		buf.WriteString("\n")
		emitNotes(buf, e.notes)
		// Emit the original C documentation comment above the type.
		emitDoc(buf, e.docstring, "")
		buf.WriteString("//so:extern ")
		buf.WriteString(e.cname)
		buf.WriteString("\n")
		if e.typ != "" {
			buf.WriteString("type ")
			buf.WriteString(e.name)
			buf.WriteString(" ")
			buf.WriteString(e.typ)
			buf.WriteString("\n")
		}
		// Emit enum constants that are not already emitted
		if len(e.values) > 0 {
			for name, value := range e.values {
				if _, exists := g.consts[name]; !exists {
					buf.WriteString("//so:extern ")
					buf.WriteString(name)
					buf.WriteString("\nconst ")
					buf.WriteString(name)
					buf.WriteString(" = ")
					buf.WriteString(strconv.FormatInt(value, 10))
					buf.WriteString("\n")
				}
			}
		}
	}
}

func (g *generator) emitConsts(buf *strings.Builder) {
	for _, c := range sorted(g.consts) {
		if c.value == "" {
			buf.WriteString("\n")
			emitNotes(buf, c.notes)
			continue
		}
		buf.WriteString("\n")
		emitDoc(buf, c.docstring, "")
		buf.WriteString("//so:extern ")
		buf.WriteString(c.cname)
		buf.WriteString("\nconst ")
		buf.WriteString(c.name)
		buf.WriteString(" = ")
		buf.WriteString(c.value)
		buf.WriteString("\n")
	}
}

func (g *generator) emitVars(buf *strings.Builder) {
	for _, v := range sorted(g.vars) {
		if v.typ == "" {
			buf.WriteString("\n")
			emitNotes(buf, v.notes)
			continue
		}
		buf.WriteString("\n")
		emitDoc(buf, v.docstring, "")
		buf.WriteString("//so:extern ")
		buf.WriteString(v.cname)
		buf.WriteString("\nvar ")
		buf.WriteString(v.name)
		buf.WriteString(" ")
		buf.WriteString(v.typ)
		if v.comment != "" {
			buf.WriteString(" // ")
			buf.WriteString(v.comment)
		}
		buf.WriteString("\n")
	}
}

func (g *generator) emitFuncs(buf *strings.Builder) {
	for _, f := range sorted(g.funcs) {
		buf.WriteString("\n")
		emitNotes(buf, f.notes)
		emitDoc(buf, f.docstring, "")
		buf.WriteString("//so:extern ")
		buf.WriteString(f.cname)
		buf.WriteString("\nfunc ")
		buf.WriteString(f.name)
		buf.WriteString("(")
		for i, p := range f.params {
			if i > 0 {
				buf.WriteString(", ")
			}
			buf.WriteString(p.name)
			buf.WriteString(" ")
			buf.WriteString(p.typ)
		}
		if f.variadic {
			if len(f.params) > 0 {
				buf.WriteString(", ")
			}
			buf.WriteString("args ...any")
		}
		buf.WriteString(")")
		if f.result != "" {
			buf.WriteString(" ")
			buf.WriteString(f.result)
		}
		if g.opts.Body {
			g.emitFuncBody(buf, f)
		} else {
			buf.WriteString("\n")
		}
	}
}

func (g *generator) emitFuncBody(buf *strings.Builder, f *funcDecl) {
	buf.WriteString(" {\n")
	// Blank-assign all parameters.
	allParams := make([]string, 0, len(f.params))
	for _, p := range f.params {
		allParams = append(allParams, p.name)
	}
	if f.variadic {
		allParams = append(allParams, "args")
	}
	if len(allParams) > 0 {
		blanks := make([]string, len(allParams))
		for i := range blanks {
			blanks[i] = "_"
		}
		buf.WriteString("\t")
		buf.WriteString(strings.Join(blanks, ", "))
		buf.WriteString(" = ")
		buf.WriteString(strings.Join(allParams, ", "))
		buf.WriteString("\n")
	}

	// Return zero value.
	if f.result != "" {
		buf.WriteString("\treturn ")
		buf.WriteString(zeroValue(f.result))
		buf.WriteString("\n")
	}
	buf.WriteString("}\n")
}

// emitDoc writes a C documentation comment above a declaration. Every line is
// re-indented so a field comment stays aligned inside its struct, regardless of
// the indentation the comment had in the C header.
func emitDoc(buf *strings.Builder, doc, indent string) {
	doc = strings.TrimRight(doc, "\n")
	if doc == "" {
		return
	}
	lines := strings.Split(doc, "\n")
	for i, line := range lines {
		line = strings.TrimRight(line, " \t")
		trimmed := strings.TrimLeft(line, " \t")
		switch {
		case i == 0:
			buf.WriteString(indent)
			buf.WriteString(trimmed)
		case trimmed == "":
			// Preserve a blank line inside the comment.
		case strings.HasPrefix(trimmed, "*"):
			// Keep the conventional one-space alignment under the opening /**.
			buf.WriteString(indent)
			buf.WriteString(" ")
			buf.WriteString(trimmed)
		default:
			buf.WriteString(indent)
			buf.WriteString(trimmed)
		}
		buf.WriteString("\n")
	}
}

// emitNotes writes the notes of a declaration, one per line.
func emitNotes(buf *strings.Builder, notes []note) {
	for _, n := range notes {
		buf.WriteString(n.String())
		buf.WriteString("\n")
	}
}
