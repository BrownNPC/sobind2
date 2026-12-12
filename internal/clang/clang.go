// Package clang is a small cgo wrapper around the parts of libclang that
// sobind uses.
//
// CXCursor and CXType are passed through the C API by value. They are not
// stored as C structs on the Go side: libclang puts small integer sentinels in
// their pointer-shaped data fields, and the Go runtime cannot copy a stack slot
// that looks like a pointer to address 1. The Go Cursor and Type types keep the
// fields as uintptr_t values and reconstruct the C struct inside each C helper
// instead.
package clang

/*
#cgo LDFLAGS: -lclang
#include <stdint.h>
#include <stdlib.h>
#include <clang-c/Index.h>

typedef struct {
	unsigned kind;
	int xdata;
	uintptr_t data[3];
} sobind_cursor;

typedef struct {
	unsigned kind;
	uintptr_t data[2];
} sobind_type;

static CXCursor sobind_cursor_to_c(sobind_cursor c) {
	CXCursor out;
	out.kind = (enum CXCursorKind)c.kind;
	out.xdata = c.xdata;
	out.data[0] = (const void *)c.data[0];
	out.data[1] = (const void *)c.data[1];
	out.data[2] = (const void *)c.data[2];
	return out;
}

static sobind_cursor sobind_cursor_from_c(CXCursor c) {
	sobind_cursor out;
	out.kind = c.kind;
	out.xdata = c.xdata;
	out.data[0] = (uintptr_t)c.data[0];
	out.data[1] = (uintptr_t)c.data[1];
	out.data[2] = (uintptr_t)c.data[2];
	return out;
}

static CXType sobind_type_to_c(sobind_type t) {
	CXType out;
	out.kind = (enum CXTypeKind)t.kind;
	out.data[0] = (void *)t.data[0];
	out.data[1] = (void *)t.data[1];
	return out;
}

static sobind_type sobind_type_from_c(CXType t) {
	sobind_type out;
	out.kind = t.kind;
	out.data[0] = (uintptr_t)t.data[0];
	out.data[1] = (uintptr_t)t.data[1];
	return out;
}

static CXString sobind_empty_string(void) {
	CXString s = {0};
	return s;
}

static unsigned sobindTUOptions(void) {
	return CXTranslationUnit_DetailedPreprocessingRecord | CXTranslationUnit_KeepGoing;
}

extern enum CXChildVisitResult sobindVisit(unsigned kind, int xdata, uintptr_t d0, uintptr_t d1, uintptr_t d2, uintptr_t handle);

// Implemented in doc.c. Kept out of the preamble because cgo does not always
// expose new static helpers added here.
extern CXString sobind_cursor_get_raw_comment_text(unsigned kind, int xdata,
	uintptr_t d0, uintptr_t d1, uintptr_t d2);
extern CXString sobind_cursor_get_brief_comment_text(unsigned kind, int xdata,
	uintptr_t d0, uintptr_t d1, uintptr_t d2);

static enum CXChildVisitResult sobindVisitThunk(CXCursor cursor, CXCursor parent, CXClientData data) {
	(void)parent;
	return sobindVisit(
		cursor.kind,
		cursor.xdata,
		(uintptr_t)cursor.data[0],
		(uintptr_t)cursor.data[1],
		(uintptr_t)cursor.data[2],
		(uintptr_t)data);
}

static void sobindVisitChildren(sobind_cursor cursor, uintptr_t handle) {
	clang_visitChildren(sobind_cursor_to_c(cursor), sobindVisitThunk, (CXClientData)handle);
}

static sobind_cursor sobind_tu_cursor(CXTranslationUnit tu) {
	return sobind_cursor_from_c(clang_getTranslationUnitCursor(tu));
}

static enum CXCursorKind sobind_cursor_kind(sobind_cursor c) {
	return clang_getCursorKind(sobind_cursor_to_c(c));
}

static CXString sobind_cursor_spelling(sobind_cursor c) {
	return clang_getCursorSpelling(sobind_cursor_to_c(c));
}

static CXString sobind_cursor_file(sobind_cursor c, unsigned *line, unsigned *column) {
	CXSourceLocation loc = clang_getCursorLocation(sobind_cursor_to_c(c));
	CXFile file = NULL;
	unsigned offset = 0;
	clang_getSpellingLocation(loc, &file, line, column, &offset);
	if (file == NULL) {
		return sobind_empty_string();
	}
	return clang_getFileName(file);
}

static unsigned sobind_cursor_is_definition(sobind_cursor c) {
	return clang_isCursorDefinition(sobind_cursor_to_c(c));
}

static sobind_cursor sobind_cursor_definition(sobind_cursor c) {
	return sobind_cursor_from_c(clang_getCursorDefinition(sobind_cursor_to_c(c)));
}

static unsigned sobind_cursor_is_invalid_declaration(sobind_cursor c) {
	return clang_isInvalidDeclaration(sobind_cursor_to_c(c));
}

static unsigned sobind_cursor_is_bitfield(sobind_cursor c) {
	return clang_Cursor_isBitField(sobind_cursor_to_c(c));
}

static unsigned sobind_cursor_is_macro_function_like(sobind_cursor c) {
	return clang_Cursor_isMacroFunctionLike(sobind_cursor_to_c(c));
}

static unsigned sobind_cursor_is_function_inlined(sobind_cursor c) {
	return clang_Cursor_isFunctionInlined(sobind_cursor_to_c(c));
}

static unsigned sobind_cursor_is_anonymous(sobind_cursor c) {
	return clang_Cursor_isAnonymous(sobind_cursor_to_c(c));
}

static unsigned sobind_cursor_is_anonymous_record(sobind_cursor c) {
	return clang_Cursor_isAnonymousRecordDecl(sobind_cursor_to_c(c));
}

static enum CX_StorageClass sobind_cursor_storage_class(sobind_cursor c) {
	return clang_Cursor_getStorageClass(sobind_cursor_to_c(c));
}

static void sobind_cursor_enum_value(sobind_cursor c, long long *signed_value, unsigned long long *unsigned_value) {
	CXCursor cursor = sobind_cursor_to_c(c);
	*signed_value = clang_getEnumConstantDeclValue(cursor);
	*unsigned_value = clang_getEnumConstantDeclUnsignedValue(cursor);
}

static sobind_type sobind_cursor_type(sobind_cursor c) {
	return sobind_type_from_c(clang_getCursorType(sobind_cursor_to_c(c)));
}

static sobind_type sobind_cursor_typedef_type(sobind_cursor c) {
	return sobind_type_from_c(clang_getTypedefDeclUnderlyingType(sobind_cursor_to_c(c)));
}

static sobind_type sobind_cursor_result_type(sobind_cursor c) {
	return sobind_type_from_c(clang_getCursorResultType(sobind_cursor_to_c(c)));
}

static unsigned sobind_cursor_equal(sobind_cursor a, sobind_cursor b) {
	return clang_equalCursors(sobind_cursor_to_c(a), sobind_cursor_to_c(b));
}

static unsigned sobind_cursor_hash(sobind_cursor c) {
	return clang_hashCursor(sobind_cursor_to_c(c));
}

static unsigned sobind_cursor_tokenize(CXTranslationUnit tu, sobind_cursor c, CXToken **tokens) {
	CXSourceRange extent = clang_getCursorExtent(sobind_cursor_to_c(c));
	unsigned n = 0;
	*tokens = NULL;
	clang_tokenize(tu, extent, tokens, &n);
	return n;
}

static unsigned sobind_token_kind(CXToken *tokens, unsigned i) {
	return clang_getTokenKind(tokens[i]);
}

static CXString sobind_token_spelling(CXTranslationUnit tu, CXToken *tokens, unsigned i) {
	return clang_getTokenSpelling(tu, tokens[i]);
}

static void sobind_dispose_tokens(CXTranslationUnit tu, CXToken *tokens, unsigned n) {
	clang_disposeTokens(tu, tokens, n);
}

static enum CXTypeKind sobind_type_kind(sobind_type t) {
	return (enum CXTypeKind)t.kind;
}

static CXString sobind_type_spelling(sobind_type t) {
	return clang_getTypeSpelling(sobind_type_to_c(t));
}

static sobind_type sobind_type_canonical(sobind_type t) {
	return sobind_type_from_c(clang_getCanonicalType(sobind_type_to_c(t)));
}

static sobind_type sobind_type_pointee(sobind_type t) {
	return sobind_type_from_c(clang_getPointeeType(sobind_type_to_c(t)));
}

static sobind_type sobind_type_array_elem(sobind_type t) {
	return sobind_type_from_c(clang_getArrayElementType(sobind_type_to_c(t)));
}

static long long sobind_type_array_size(sobind_type t) {
	return clang_getArraySize(sobind_type_to_c(t));
}

static sobind_type sobind_type_result(sobind_type t) {
	return sobind_type_from_c(clang_getResultType(sobind_type_to_c(t)));
}

static int sobind_type_num_args(sobind_type t) {
	return clang_getNumArgTypes(sobind_type_to_c(t));
}

static sobind_type sobind_type_arg(sobind_type t, unsigned i) {
	return sobind_type_from_c(clang_getArgType(sobind_type_to_c(t), i));
}

static unsigned sobind_type_variadic(sobind_type t) {
	return clang_isFunctionTypeVariadic(sobind_type_to_c(t));
}

static unsigned sobind_type_is_const(sobind_type t) {
	return clang_isConstQualifiedType(sobind_type_to_c(t));
}

static CXString sobind_type_typedef_name(sobind_type t) {
	return clang_getTypedefName(sobind_type_to_c(t));
}

static sobind_cursor sobind_type_declaration(sobind_type t) {
	return sobind_cursor_from_c(clang_getTypeDeclaration(sobind_type_to_c(t)));
}
*/
import "C"

import (
	"fmt"
	"runtime/cgo"
	"unsafe"
)

// Kinds. The numeric values match libclang's enums.
type CursorKind uint32
type TypeKind uint32
type TokenKind uint32
type StorageClass uint32
type Severity uint32

const (
	CursorUnexposedDecl      CursorKind = C.CXCursor_UnexposedDecl
	CursorStructDecl         CursorKind = C.CXCursor_StructDecl
	CursorUnionDecl          CursorKind = C.CXCursor_UnionDecl
	CursorEnumDecl           CursorKind = C.CXCursor_EnumDecl
	CursorFieldDecl          CursorKind = C.CXCursor_FieldDecl
	CursorEnumConstantDecl   CursorKind = C.CXCursor_EnumConstantDecl
	CursorFunctionDecl       CursorKind = C.CXCursor_FunctionDecl
	CursorVarDecl            CursorKind = C.CXCursor_VarDecl
	CursorParmDecl           CursorKind = C.CXCursor_ParmDecl
	CursorTypedefDecl        CursorKind = C.CXCursor_TypedefDecl
	CursorMacroDefinition    CursorKind = C.CXCursor_MacroDefinition
	CursorMacroExpansion     CursorKind = C.CXCursor_MacroExpansion
	CursorInclusionDirective CursorKind = C.CXCursor_InclusionDirective
	CursorLinkageSpec        CursorKind = C.CXCursor_LinkageSpec
	CursorTranslationUnit    CursorKind = C.CXCursor_TranslationUnit
	CursorInvalidDeclaration CursorKind = C.CXCursor_FirstInvalid
)

const (
	TypeInvalid         TypeKind = C.CXType_Invalid
	TypeUnexposed       TypeKind = C.CXType_Unexposed
	TypeVoid            TypeKind = C.CXType_Void
	TypeBool            TypeKind = C.CXType_Bool
	TypeCharU           TypeKind = C.CXType_Char_U
	TypeUChar           TypeKind = C.CXType_UChar
	TypeChar16          TypeKind = C.CXType_Char16
	TypeChar32          TypeKind = C.CXType_Char32
	TypeUShort          TypeKind = C.CXType_UShort
	TypeUInt            TypeKind = C.CXType_UInt
	TypeULong           TypeKind = C.CXType_ULong
	TypeULongLong       TypeKind = C.CXType_ULongLong
	TypeUInt128         TypeKind = C.CXType_UInt128
	TypeCharS           TypeKind = C.CXType_Char_S
	TypeSChar           TypeKind = C.CXType_SChar
	TypeWChar           TypeKind = C.CXType_WChar
	TypeShort           TypeKind = C.CXType_Short
	TypeInt             TypeKind = C.CXType_Int
	TypeLong            TypeKind = C.CXType_Long
	TypeLongLong        TypeKind = C.CXType_LongLong
	TypeInt128          TypeKind = C.CXType_Int128
	TypeFloat           TypeKind = C.CXType_Float
	TypeDouble          TypeKind = C.CXType_Double
	TypeLongDouble      TypeKind = C.CXType_LongDouble
	TypePointer         TypeKind = C.CXType_Pointer
	TypeRecord          TypeKind = C.CXType_Record
	TypeEnum            TypeKind = C.CXType_Enum
	TypeTypedef         TypeKind = C.CXType_Typedef
	TypeFunctionNoProto TypeKind = C.CXType_FunctionNoProto
	TypeFunctionProto   TypeKind = C.CXType_FunctionProto
	TypeConstantArray   TypeKind = C.CXType_ConstantArray
	TypeVector          TypeKind = C.CXType_Vector
	TypeIncompleteArray TypeKind = C.CXType_IncompleteArray
	TypeVariableArray   TypeKind = C.CXType_VariableArray
	TypeElaborated      TypeKind = C.CXType_Elaborated
	TypeAttributed      TypeKind = C.CXType_Attributed
)

const (
	TokenPunctuation TokenKind = C.CXToken_Punctuation
	TokenKeyword     TokenKind = C.CXToken_Keyword
	TokenIdentifier  TokenKind = C.CXToken_Identifier
	TokenLiteral     TokenKind = C.CXToken_Literal
)

const (
	StorageNone     StorageClass = C.CX_SC_None
	StorageExtern   StorageClass = C.CX_SC_Extern
	StorageStatic   StorageClass = C.CX_SC_Static
	StoragePrivate  StorageClass = C.CX_SC_PrivateExtern
	StorageOpenCL   StorageClass = C.CX_SC_OpenCLWorkGroupLocal
	StorageAuto     StorageClass = C.CX_SC_Auto
	StorageRegister StorageClass = C.CX_SC_Register
)

const (
	SeverityIgnored Severity = C.CXDiagnostic_Ignored
	SeverityNote    Severity = C.CXDiagnostic_Note
	SeverityWarning Severity = C.CXDiagnostic_Warning
	SeverityError   Severity = C.CXDiagnostic_Error
	SeverityFatal   Severity = C.CXDiagnostic_Fatal
)

// Visit controls cursor traversal.
type Visit uint32

const (
	VisitBreak    Visit = C.CXChildVisit_Break
	VisitContinue Visit = C.CXChildVisit_Continue
	VisitRecurse  Visit = C.CXChildVisit_Recurse
)

// Index is a libclang index.
type Index struct {
	c C.CXIndex
}

func NewIndex() *Index {
	return &Index{c: C.clang_createIndex(0, 0)}
}

// Version returns the libclang version string, for example
// "clang version 22.1.8".
func Version() string {
	return goString(C.clang_getClangVersion())
}

func (i *Index) Dispose() {
	if i != nil && i.c != nil {
		C.clang_disposeIndex(i.c)
		i.c = nil
	}
}

// TU is a parsed translation unit.
type TU struct {
	c C.CXTranslationUnit
}

func (i *Index) Parse(name, source string, args []string) (*TU, error) {
	cname := C.CString(name)
	defer C.free(unsafe.Pointer(cname))
	csource := C.CString(source)
	defer C.free(unsafe.Pointer(csource))

	cargs := make([]*C.char, len(args))
	for j, arg := range args {
		cargs[j] = C.CString(arg)
		defer C.free(unsafe.Pointer(cargs[j]))
	}
	var argp **C.char
	if len(cargs) > 0 {
		argp = &cargs[0]
	}

	unsaved := C.struct_CXUnsavedFile{
		Filename: cname,
		Contents: csource,
		Length:   C.ulong(len(source)),
	}

	var tu C.CXTranslationUnit
	code := C.clang_parseTranslationUnit2(
		i.c,
		cname,
		argp,
		C.int(len(cargs)),
		&unsaved,
		1,
		C.uint(C.sobindTUOptions()),
		&tu,
	)
	if code != C.CXError_Success {
		return nil, fmt.Errorf("libclang parse: %s", errorString(int(code)))
	}
	if tu == nil {
		return nil, fmt.Errorf("libclang parse: empty translation unit")
	}
	return &TU{c: tu}, nil
}

func errorString(code int) string {
	switch code {
	case int(C.CXError_Success):
		return "success"
	case int(C.CXError_Failure):
		return "failure"
	case int(C.CXError_Crashed):
		return "crashed"
	case int(C.CXError_InvalidArguments):
		return "invalid arguments"
	case int(C.CXError_ASTReadError):
		return "AST read error"
	default:
		return fmt.Sprintf("error %d", code)
	}
}

func (t *TU) Dispose() {
	if t != nil && t.c != nil {
		C.clang_disposeTranslationUnit(t.c)
		t.c = nil
	}
}

func (t *TU) Cursor() Cursor {
	return Cursor{c: C.sobind_tu_cursor(t.c), tu: t}
}

// Diagnostic is a formatted libclang diagnostic.
type Diagnostic struct {
	Severity Severity
	Message  string
}

func (t *TU) Diagnostics() []Diagnostic {
	n := C.clang_getNumDiagnostics(t.c)
	out := make([]Diagnostic, 0, int(n))
	for i := C.uint(0); i < n; i++ {
		d := C.clang_getDiagnostic(t.c, i)
		msg := goString(C.clang_formatDiagnostic(d, C.clang_defaultDiagnosticDisplayOptions()))
		sev := Severity(C.clang_getDiagnosticSeverity(d))
		C.clang_disposeDiagnostic(d)
		out = append(out, Diagnostic{Severity: sev, Message: msg})
	}
	return out
}

// Location is a spelling location in a source file.
type Location struct {
	File   string
	Line   int
	Column int
}

func (l Location) String() string {
	if l.File == "" {
		return ""
	}
	return fmt.Sprintf("%s:%d:%d", l.File, l.Line, l.Column)
}

// Cursor is a libclang cursor.
type Cursor struct {
	c  C.sobind_cursor
	tu *TU
}

func (c Cursor) Kind() CursorKind {
	return CursorKind(C.sobind_cursor_kind(c.c))
}

func (c Cursor) Spelling() string {
	return goString(C.sobind_cursor_spelling(c.c))
}

func (c Cursor) Location() Location {
	var line, column C.uint
	name := goString(C.sobind_cursor_file(c.c, &line, &column))
	return Location{File: name, Line: int(line), Column: int(column)}
}

func (c Cursor) IsDefinition() bool {
	return C.sobind_cursor_is_definition(c.c) != 0
}

func (c Cursor) Definition() Cursor {
	return Cursor{c: C.sobind_cursor_definition(c.c), tu: c.tu}
}

func (c Cursor) IsInvalidDeclaration() bool {
	return C.sobind_cursor_is_invalid_declaration(c.c) != 0
}

func (c Cursor) IsBitField() bool {
	return C.sobind_cursor_is_bitfield(c.c) != 0
}

func (c Cursor) IsMacroFunctionLike() bool {
	return C.sobind_cursor_is_macro_function_like(c.c) != 0
}

func (c Cursor) IsFunctionInlined() bool {
	return C.sobind_cursor_is_function_inlined(c.c) != 0
}

func (c Cursor) IsAnonymous() bool {
	return C.sobind_cursor_is_anonymous(c.c) != 0
}

func (c Cursor) IsAnonymousRecordDecl() bool {
	return C.sobind_cursor_is_anonymous_record(c.c) != 0
}

func (c Cursor) StorageClass() StorageClass {
	return StorageClass(C.sobind_cursor_storage_class(c.c))
}

func (c Cursor) EnumValue() (int64, uint64) {
	var signed C.longlong
	var unsigned C.ulonglong
	C.sobind_cursor_enum_value(c.c, &signed, &unsigned)
	return int64(signed), uint64(unsigned)
}

func (c Cursor) Type() Type {
	return Type{c: C.sobind_cursor_type(c.c)}
}

func (c Cursor) TypedefUnderlyingType() Type {
	return Type{c: C.sobind_cursor_typedef_type(c.c)}
}

func (c Cursor) ResultType() Type {
	return Type{c: C.sobind_cursor_result_type(c.c)}
}

func (c Cursor) Equal(other Cursor) bool {
	return C.sobind_cursor_equal(c.c, other.c) != 0
}

func (c Cursor) Hash() uint32 {
	return uint32(C.sobind_cursor_hash(c.c))
}

// RawComment returns the raw documentation comment attached to the cursor,
// including the comment delimiters. It returns an empty string when the
// declaration has no comment.
func (c Cursor) RawComment() string {
	return goString(C.sobind_cursor_get_raw_comment_text(
		C.uint(c.c.kind),
		c.c.xdata,
		c.c.data[0],
		c.c.data[1],
		c.c.data[2],
	))
}

// BriefComment returns the brief documentation comment attached to the cursor,
// without the comment delimiters. It returns an empty string when the
// declaration has no comment.
func (c Cursor) BriefComment() string {
	return goString(C.sobind_cursor_get_brief_comment_text(
		C.uint(c.c.kind),
		c.c.xdata,
		c.c.data[0],
		c.c.data[1],
		c.c.data[2],
	))
}

// Visit calls fn for each child cursor.
func (c Cursor) Visit(fn func(Cursor) Visit) {
	data := &visitData{tu: c.tu, fn: fn}
	h := cgo.NewHandle(data)
	defer h.Delete()
	C.sobindVisitChildren(c.c, C.uintptr_t(h))
}

type visitData struct {
	tu *TU
	fn func(Cursor) Visit
}

//export sobindVisit
func sobindVisit(kind C.uint, xdata C.int, d0, d1, d2 C.uintptr_t, handle C.uintptr_t) C.enum_CXChildVisitResult {
	h := cgo.Handle(uintptr(handle))
	v := h.Value().(*visitData)
	c := Cursor{
		c: C.sobind_cursor{
			kind:  kind,
			xdata: xdata,
			data:  [3]C.uintptr_t{d0, d1, d2},
		},
		tu: v.tu,
	}
	return C.enum_CXChildVisitResult(v.fn(c))
}

// Token is a lexed source token.
type Token struct {
	Kind     TokenKind
	Spelling string
}

// Tokens tokenizes the extent of a cursor.
func (c Cursor) Tokens() []Token {
	if c.tu == nil || c.tu.c == nil {
		return nil
	}
	var raw *C.CXToken
	n := C.sobind_cursor_tokenize(c.tu.c, c.c, &raw)
	if n == 0 {
		return nil
	}
	defer C.sobind_dispose_tokens(c.tu.c, raw, n)
	out := make([]Token, int(n))
	for i := C.uint(0); i < n; i++ {
		out[i] = Token{
			Kind:     TokenKind(C.sobind_token_kind(raw, i)),
			Spelling: goString(C.sobind_token_spelling(c.tu.c, raw, i)),
		}
	}
	return out
}

// Type is a libclang type.
type Type struct {
	c C.sobind_type
}

func (t Type) Kind() TypeKind {
	return TypeKind(C.sobind_type_kind(t.c))
}

func (t Type) Spelling() string {
	return goString(C.sobind_type_spelling(t.c))
}

func (t Type) Canonical() Type {
	return Type{c: C.sobind_type_canonical(t.c)}
}

func (t Type) Pointee() Type {
	return Type{c: C.sobind_type_pointee(t.c)}
}

func (t Type) ArrayElem() Type {
	return Type{c: C.sobind_type_array_elem(t.c)}
}

func (t Type) ArraySize() int64 {
	return int64(C.sobind_type_array_size(t.c))
}

func (t Type) ResultType() Type {
	return Type{c: C.sobind_type_result(t.c)}
}

func (t Type) NumArgTypes() int {
	return int(C.sobind_type_num_args(t.c))
}

func (t Type) ArgType(i int) Type {
	return Type{c: C.sobind_type_arg(t.c, C.uint(i))}
}

func (t Type) IsVariadic() bool {
	return C.sobind_type_variadic(t.c) != 0
}

func (t Type) IsConst() bool {
	return C.sobind_type_is_const(t.c) != 0
}

func (t Type) TypedefName() string {
	return goString(C.sobind_type_typedef_name(t.c))
}

func (t Type) DeclarationCursor() Cursor {
	return Cursor{c: C.sobind_type_declaration(t.c)}
}

func goString(s C.CXString) string {
	p := C.clang_getCString(s)
	if p == nil {
		C.clang_disposeString(s)
		return ""
	}
	out := C.GoString(p)
	C.clang_disposeString(s)
	return out
}
