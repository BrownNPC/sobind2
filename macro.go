package main

import (
	"strconv"
	"strings"
)

// macroDef is an object-like macro definition. tokens is the replacement list,
// with the macro name removed.
type macroDef struct {
	name      string
	tokens    []string
	fnLike    bool
	file      string
	docstring string
}

// macroKind is what an object-like macro expands to.
type macroKind int

const (
	macroOther  macroKind = iota // not a constant
	macroInt                     // integer constant expression
	macroFloat                   // constant expression with a float in it
	macroString                  // string literal
	macroWide                    // wide string literal, L"abc"
)

// constPunct is the set of punctuators a constant expression may contain.
// Any other punctuator (a comma, a brace, a stringize operator) means the
// macro is not a constant.
var constPunct = map[string]bool{
	"(": true, ")": true, "?": true, ":": true,
	"+": true, "-": true, "*": true, "/": true, "%": true,
	"~": true, "&": true, "|": true, "^": true, "!": true, "<": true, ">": true,
	"<<": true, ">>": true,
	"<=": true, ">=": true, "==": true, "!=": true,
	"&&": true, "||": true,
}

// macroValue reports what sobind emits for an object-like macro. kind selects
// the declaration: a numeric macro is a Solod constant and value is the Go
// constant expression, a string macro is a C string variable and value is the
// C text of the literals. reason says why sobind cannot express the value of
// the macro. Everything is empty for a macro that is not a constant at all.
func macroValue(m *macroDef, macros map[string]*macroDef) (kind macroKind, value, reason string) {
	kind = classifyMacro(m, macros, map[string]bool{})
	switch kind {
	case macroInt:
		if text := intText(m, macros); text != "" {
			return kind, text, ""
		}
		return kind, "", "the value is not a literal constant"
	case macroFloat:
		// C has float suffixes and exponents that Solod does not, so the
		// literal text is normalized instead of evaluated.
		if text := floatText(m, macros); text != "" {
			return kind, text, ""
		}
		return kind, "", "the value is a float expression"
	case macroString:
		if text := stringText(m, macros); text != "" {
			return kind, text, ""
		}
		return kind, "", "the value is a string expression"
	case macroWide:
		// so/c has no wchar_t type to point at.
		return kind, "", "the value is a wide string"
	}
	return macroOther, "", ""
}

// classifyMacro reports what a macro expands to, following references to other
// macros. A macro is a constant only if every token of the full expansion is a
// literal, a constant expression punctuator, or another object-like macro.
func classifyMacro(m *macroDef, macros map[string]*macroDef, seen map[string]bool) macroKind {
	if seen[m.name] {
		return macroOther // cyclic reference
	}
	seen[m.name] = true
	defer delete(seen, m.name)

	if len(m.tokens) == 0 {
		return macroOther
	}

	hasFloat, hasString, hasWide := false, false, false
	for _, tok := range m.tokens {
		switch tokenKind(tok, macros, seen) {
		case macroOther:
			return macroOther
		case macroFloat:
			hasFloat = true
		case macroString:
			hasString = true
		case macroWide:
			hasWide = true
		}
	}

	switch {
	case hasFloat && (hasString || hasWide):
		return macroOther
	case hasFloat:
		return macroFloat
	case hasWide:
		// C concatenates a narrow literal next to a wide one into a wide one.
		return macroWide
	case hasString:
		return macroString
	}
	return macroInt
}

// tokenKind returns the kind a single token contributes to its macro, or
// macroOther if the token means the macro is not a constant.
func tokenKind(tok string, macros map[string]*macroDef, seen map[string]bool) macroKind {
	switch {
	case isWideStringLit(tok):
		return macroWide
	case strings.HasPrefix(tok, `"`):
		return macroString
	case strings.HasPrefix(tok, "'") || isWideCharLit(tok):
		return macroInt
	case isNumberLit(tok):
		if isFloatLit(tok) {
			return macroFloat
		}
		return macroInt
	}

	if constPunct[tok] {
		return macroInt
	}
	if ref := macros[tok]; ref != nil && !ref.fnLike {
		return classifyMacro(ref, macros, seen)
	}
	return macroOther
}

// isNumberLit reports whether a token starts like a C numeric literal.
func isNumberLit(tok string) bool {
	if tok == "" {
		return false
	}
	c := tok[0]
	if c >= '0' && c <= '9' {
		return true
	}
	return c == '.' && len(tok) > 1 && tok[1] >= '0' && tok[1] <= '9'
}

func isWideStringLit(tok string) bool {
	return strings.HasPrefix(tok, `L"`) ||
		strings.HasPrefix(tok, `u"`) ||
		strings.HasPrefix(tok, `U"`) ||
		strings.HasPrefix(tok, `u8"`)
}

func isWideCharLit(tok string) bool {
	return strings.HasPrefix(tok, `L'`) ||
		strings.HasPrefix(tok, `u'`) ||
		strings.HasPrefix(tok, `U'`)
}

// isFloatLit reports whether a preprocessing number is a float constant.
// A hex number needs a dot or a binary exponent, since 0x1e5 is an integer;
// a decimal number needs a dot or a decimal exponent.
func isFloatLit(s string) bool {
	if strings.HasPrefix(s, "0x") || strings.HasPrefix(s, "0X") {
		return strings.ContainsAny(s, ".pP")
	}
	return strings.ContainsAny(s, ".eE")
}

// intText returns the Go literal for a macro that expands to a single integer
// constant, optionally signed, or "" for anything more complex.
func intText(m *macroDef, macros map[string]*macroDef) string {
	toks := resolveMacro(m, macros)

	sign := ""
	if len(toks) == 2 && (toks[0] == "+" || toks[0] == "-") {
		sign = toks[0]
		toks = toks[1:]
	}
	if len(toks) != 1 {
		return ""
	}

	lit := toks[0]
	if strings.HasPrefix(lit, "'") || isWideCharLit(lit) {
		return ""
	}
	// C has integer suffixes (10U, 1L, 2ULL), Solod infers the type instead.
	lit = strings.TrimRight(lit, "uUlL")
	if lit == "" {
		return ""
	}

	if sign == "-" {
		v, err := strconv.ParseInt("-"+lit, 0, 64)
		if err != nil {
			return ""
		}
		return strconv.FormatInt(v, 10)
	}
	if v, err := strconv.ParseInt(lit, 0, 64); err == nil {
		return strconv.FormatInt(v, 10)
	}
	if v, err := strconv.ParseUint(lit, 0, 64); err == nil {
		return strconv.FormatUint(v, 10)
	}
	return ""
}

// floatText returns the Go literal for a macro that expands to a single float
// constant, optionally signed, or "" for anything more complex.
func floatText(m *macroDef, macros map[string]*macroDef) string {
	toks := resolveMacro(m, macros)

	sign := ""
	if len(toks) == 2 && (toks[0] == "+" || toks[0] == "-") {
		sign = toks[0]
		toks = toks[1:]
	}
	if len(toks) != 1 {
		return ""
	}

	// C has a float suffix (0.5f, 1.0L), Solod infers the type instead.
	lit := toks[0]
	if n := len(lit); n > 0 && strings.ContainsRune("fFlL", rune(lit[n-1])) {
		lit = lit[:n-1]
	}
	// Rejects what C accepts and Solod does not, such as digit separators.
	if _, err := strconv.ParseFloat(lit, 64); err != nil {
		return ""
	}
	return sign + lit
}

// stringText returns the C text of a macro that expands to string literals,
// or "" for anything else. C concatenates adjacent literals, so the text keeps
// all of them. macroString only means the expansion has a literal somewhere in
// it, and the operators around the literal change the type: "abc" + 1 is still
// a char*, but "abc" - "def" is an integer. Telling those apart takes a real
// expression evaluator, so anything but literals is rejected.
func stringText(m *macroDef, macros map[string]*macroDef) string {
	toks := resolveMacro(m, macros)
	if len(toks) == 0 {
		return ""
	}
	parts := make([]string, len(toks))
	for i, tok := range toks {
		if !strings.HasPrefix(tok, `"`) {
			return ""
		}
		parts[i] = tok
	}
	return strings.Join(parts, " ")
}

// resolveMacro returns the replacement list that carries the value of a macro,
// following aliases (#define B A) and dropping redundant parentheses.
func resolveMacro(m *macroDef, macros map[string]*macroDef) []string {
	seen := map[string]bool{}
	toks := m.tokens
	for {
		toks = unparen(toks)
		if len(toks) != 1 {
			return toks
		}
		ref := macros[toks[0]]
		if ref == nil || ref.fnLike || seen[ref.name] {
			return toks
		}
		seen[ref.name] = true
		toks = ref.tokens
	}
}

// unparen drops the parentheses that wrap the whole token list.
func unparen(toks []string) []string {
	for len(toks) >= 2 && toks[0] == "(" && toks[len(toks)-1] == ")" {
		depth := 0
		for _, tok := range toks[:len(toks)-1] {
			switch tok {
			case "(":
				depth++
			case ")":
				depth--
			}
			if depth == 0 {
				return toks // the first parenthesis closes before the end
			}
		}
		toks = toks[1 : len(toks)-1]
	}
	return toks
}
