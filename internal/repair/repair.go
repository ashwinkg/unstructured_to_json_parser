package repair

import (
	"encoding/json"
	"strings"
	"unicode"
)

// Result contains the repaired JSON string, whether it is now valid JSON,
// and a human-readable list of repairs applied.
type Result struct {
	Output string   `json:"output"`
	Valid  bool     `json:"valid"`
	Fixes  []string `json:"fixes"`
}

// Repair attempts to deterministically fix common JSON syntax errors:
//   - Markdown code fences (```json ... ```)
//   - Single-line (//) and multi-line (/* */) comments
//   - Single-quoted strings
//   - Unquoted object keys
//   - Python/JS literals (True, False, None, undefined)
//   - Unescaped control characters inside strings
//   - Trailing commas before } or ]
//   - Truncated strings, objects, and arrays
func Repair(input string) Result {
	trimmed := strings.TrimSpace(input)
	if trimmed == "" {
		return Result{Output: "", Valid: false}
	}

	if json.Valid([]byte(trimmed)) {
		return Result{Output: trimmed, Valid: true}
	}

	var fixes []string
	addFix := func(msg string) {
		for _, f := range fixes {
			if f == msg {
				return
			}
		}
		fixes = append(fixes, msg)
	}

	s := trimmed

	// 1. Strip UTF-8 BOM if present.
	if strings.HasPrefix(s, "\uFEFF") {
		s = strings.TrimPrefix(s, "\uFEFF")
		addFix("Removed UTF-8 BOM")
	}

	// 2. Strip markdown code fences or leading/trailing prose around the first JSON container.
	if stripped, changed := stripCodeFences(s); changed {
		s = stripped
		addFix("Stripped Markdown code fences")
	}

	// 3. Single-pass lexer/rewriter for comments, single quotes, unescaped control chars,
	//    unquoted keys, and Python/JS literals.
	rewritten, lexFixes := rewriteTokens(s)
	s = rewritten
	for _, f := range lexFixes {
		addFix(f)
	}

	// 4. Remove trailing commas before } or ].
	if cleaned, changed := removeTrailingCommas(s); changed {
		s = cleaned
		addFix("Removed trailing commas")
	}

	// 5. Close truncated brackets/braces.
	if closed, changed := closeTruncatedContainers(s); changed {
		s = closed
		addFix("Closed truncated brackets/braces")
	}

	// Final trailing-comma cleanup in case closing containers exposed one (e.g. "[1, 2," -> "[1, 2,]").
	if cleaned, changed := removeTrailingCommas(s); changed {
		s = cleaned
		addFix("Removed trailing commas")
	}

	s = strings.TrimSpace(s)
	return Result{
		Output: s,
		Valid:  json.Valid([]byte(s)),
		Fixes:  fixes,
	}
}

func stripCodeFences(s string) (string, bool) {
	trimmed := strings.TrimSpace(s)
	if !strings.HasPrefix(trimmed, "```") {
		// Also check if a fenced block is embedded in prose.
		start := strings.Index(trimmed, "```")
		if start == -1 {
			return s, false
		}
		rest := trimmed[start+3:]
		nl := strings.IndexByte(rest, '\n')
		if nl == -1 {
			return s, false
		}
		body := rest[nl+1:]
		end := strings.LastIndex(body, "```")
		if end == -1 {
			return strings.TrimSpace(body), true
		}
		return strings.TrimSpace(body[:end]), true
	}

	// Starts with ```
	rest := trimmed[3:]
	if nl := strings.IndexByte(rest, '\n'); nl != -1 {
		rest = rest[nl+1:]
	}
	if end := strings.LastIndex(rest, "```"); end != -1 {
		rest = rest[:end]
	}
	return strings.TrimSpace(rest), true
}

func rewriteTokens(s string) (string, []string) {
	var out strings.Builder
	out.Grow(len(s) + 16)

	var fixes []string
	addFix := func(msg string) {
		for _, f := range fixes {
			if f == msg {
				return
			}
		}
		fixes = append(fixes, msg)
	}

	n := len(s)
	i := 0
	for i < n {
		c := s[i]

		// Double-quoted string
		if c == '"' {
			out.WriteByte('"')
			i++
			closed := false
			for i < n {
				ch := s[i]
				if ch == '\\' {
					if i+1 < n {
						next := s[i+1]
						// Fix invalid escape sequences like \' inside double-quoted strings.
						if next == '\'' {
							out.WriteByte('\'')
							addFix("Fixed invalid escape sequence")
							i += 2
							continue
						}
						out.WriteByte(ch)
						out.WriteByte(next)
						i += 2
						continue
					}
					// Dangling backslash at EOF
					out.WriteString(`\\`)
					addFix("Escaped dangling backslash")
					i++
					continue
				}
				if ch == '"' {
					out.WriteByte('"')
					i++
					closed = true
					break
				}
				if ch < 0x20 {
					writeEscapedControl(&out, ch)
					addFix("Escaped control characters inside strings")
					i++
					continue
				}
				out.WriteByte(ch)
				i++
			}
			if !closed {
				out.WriteByte('"')
				addFix("Closed unterminated string")
			}
			continue
		}

		// Single-quoted string -> convert to double-quoted string
		if c == '\'' {
			addFix("Converted single quotes to double quotes")
			out.WriteByte('"')
			i++
			closed := false
			for i < n {
				ch := s[i]
				if ch == '\\' && i+1 < n {
					next := s[i+1]
					if next == '\'' {
						out.WriteByte('\'')
						i += 2
						continue
					}
					out.WriteByte(ch)
					out.WriteByte(next)
					i += 2
					continue
				}
				if ch == '\'' {
					out.WriteByte('"')
					i++
					closed = true
					break
				}
				if ch == '"' {
					out.WriteString(`\"`)
					i++
					continue
				}
				if ch < 0x20 {
					writeEscapedControl(&out, ch)
					addFix("Escaped control characters inside strings")
					i++
					continue
				}
				out.WriteByte(ch)
				i++
			}
			if !closed {
				out.WriteByte('"')
				addFix("Closed unterminated string")
			}
			continue
		}

		// Single-line comment // ...
		if c == '/' && i+1 < n && s[i+1] == '/' {
			addFix("Stripped comments")
			i += 2
			for i < n && s[i] != '\n' {
				i++
			}
			continue
		}

		// Multi-line comment /* ... */
		if c == '/' && i+1 < n && s[i+1] == '*' {
			addFix("Stripped comments")
			i += 2
			for i+1 < n && !(s[i] == '*' && s[i+1] == '/') {
				i++
			}
			if i+1 < n {
				i += 2
			} else {
				i = n
			}
			continue
		}

		// Identifier outside strings: could be an unquoted key (followed by ':'),
		// a valid JSON literal (true, false, null), or a Python/JS literal (True, False, None, undefined).
		if isIdentStart(c) {
			start := i
			i++
			for i < n && isIdentPart(s[i]) {
				i++
			}
			word := s[start:i]

			// Look ahead past whitespace for ':'
			j := i
			for j < n && (s[j] == ' ' || s[j] == '\t' || s[j] == '\r' || s[j] == '\n') {
				j++
			}
			if j < n && s[j] == ':' {
				// Unquoted object key
				out.WriteByte('"')
				out.WriteString(word)
				out.WriteByte('"')
				addFix("Quoted unquoted object keys")
				continue
			}

			switch word {
			case "true", "false", "null":
				out.WriteString(word)
			case "True":
				out.WriteString("true")
				addFix("Normalized Python/JS literals")
			case "False":
				out.WriteString("false")
				addFix("Normalized Python/JS literals")
			case "None", "undefined", "NaN", "Infinity":
				out.WriteString("null")
				addFix("Normalized Python/JS literals")
			default:
				out.WriteString(word)
			}
			continue
		}

		out.WriteByte(c)
		i++
	}

	return out.String(), fixes
}

func writeEscapedControl(out *strings.Builder, ch byte) {
	switch ch {
	case '\n':
		out.WriteString(`\n`)
	case '\r':
		out.WriteString(`\r`)
	case '\t':
		out.WriteString(`\t`)
	case '\b':
		out.WriteString(`\b`)
	case '\f':
		out.WriteString(`\f`)
	default:
		const hex = "0123456789abcdef"
		out.WriteString(`\u00`)
		out.WriteByte(hex[ch>>4])
		out.WriteByte(hex[ch&0x0f])
	}
}

func isIdentStart(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || b == '_' || b == '$'
}

func isIdentPart(b byte) bool {
	return isIdentStart(b) || (b >= '0' && b <= '9') || b == '-'
}

func removeTrailingCommas(s string) (string, bool) {
	var out strings.Builder
	out.Grow(len(s))
	changed := false
	inString := false
	escaped := false

	for i := 0; i < len(s); i++ {
		c := s[i]
		if inString {
			out.WriteByte(c)
			if escaped {
				escaped = false
			} else if c == '\\' {
				escaped = true
			} else if c == '"' {
				inString = false
			}
			continue
		}
		if c == '"' {
			inString = true
			out.WriteByte(c)
			continue
		}
		if c == ',' {
			j := i + 1
			for j < len(s) && unicode.IsSpace(rune(s[j])) {
				j++
			}
			if j < len(s) && (s[j] == '}' || s[j] == ']') {
				changed = true
				continue
			}
			// Trailing comma at very end of truncated input
			if j == len(s) {
				changed = true
				continue
			}
		}
		out.WriteByte(c)
	}
	return out.String(), changed
}

func closeTruncatedContainers(s string) (string, bool) {
	var stack []byte
	inString := false
	escaped := false

	for i := 0; i < len(s); i++ {
		c := s[i]
		if inString {
			if escaped {
				escaped = false
			} else if c == '\\' {
				escaped = true
			} else if c == '"' {
				inString = false
			}
			continue
		}
		switch c {
		case '"':
			inString = true
		case '{':
			stack = append(stack, '}')
		case '[':
			stack = append(stack, ']')
		case '}', ']':
			if len(stack) > 0 && stack[len(stack)-1] == c {
				stack = stack[:len(stack)-1]
			}
		}
	}

	if len(stack) == 0 {
		return s, false
	}

	var out strings.Builder
	out.WriteString(strings.TrimRightFunc(s, unicode.IsSpace))
	for i := len(stack) - 1; i >= 0; i-- {
		out.WriteByte(stack[i])
	}
	return out.String(), true
}
