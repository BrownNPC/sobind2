// Comment extraction helpers live in a separate C file because cgo does not
// reliably expose new static helpers added to the preamble. The Go side passes
// the cursor fields as plain integers so this file does not need the preamble's
// private struct layout.

#include <stdint.h>
#include <clang-c/Index.h>

static CXCursor sobind_cursor_from_fields(unsigned kind, int xdata,
                                          uintptr_t d0, uintptr_t d1, uintptr_t d2) {
	CXCursor c;
	c.kind = (enum CXCursorKind)kind;
	c.xdata = xdata;
	c.data[0] = (const void *)d0;
	c.data[1] = (const void *)d1;
	c.data[2] = (const void *)d2;
	return c;
}

CXString sobind_cursor_get_raw_comment_text(unsigned kind, int xdata,
                                            uintptr_t d0, uintptr_t d1, uintptr_t d2) {
	return clang_Cursor_getRawCommentText(
		sobind_cursor_from_fields(kind, xdata, d0, d1, d2));
}

CXString sobind_cursor_get_brief_comment_text(unsigned kind, int xdata,
                                              uintptr_t d0, uintptr_t d1, uintptr_t d2) {
	return clang_Cursor_getBriefCommentText(
		sobind_cursor_from_fields(kind, xdata, d0, d1, d2));
}
