package tools

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
)

// ValidationResult describes the outcome of JSON syntax validation.
type ValidationResult struct {
	Valid   bool   `json:"valid"`
	Message string `json:"message"`
	Hint    string `json:"hint,omitempty"`
	Line    int    `json:"line,omitempty"`
	Column  int    `json:"column,omitempty"`
	Offset  int64  `json:"offset,omitempty"`
}

// Validate checks whether input is a single valid JSON value and returns
// line- and column-accurate diagnostics with an actionable fix hint on error.
func Validate(input string) ValidationResult {
	trimmed := strings.TrimSpace(input)
	if trimmed == "" {
		return ValidationResult{
			Valid:   false,
			Message: "Input is empty.",
			Hint:    "Paste or upload a JSON object (e.g. {\"key\": \"value\"}) or array.",
			Line:    1,
			Column:  1,
		}
	}

	raw := []byte(input)
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()

	var v any
	if err := dec.Decode(&v); err != nil {
		return syntaxErrorToResult(raw, err)
	}

	// Ensure there are no trailing tokens after the first JSON value.
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		if err == nil {
			offset := dec.InputOffset()
			line, col := offsetToLineCol(raw, offset)
			return ValidationResult{
				Valid:   false,
				Message: fmt.Sprintf("Unexpected extra JSON value at line %d, column %d.", line, col),
				Hint:    "Wrap multiple JSON values in an array [...] or remove trailing data.",
				Line:    line,
				Column:  col,
				Offset:  offset,
			}
		}
		return syntaxErrorToResult(raw, err)
	}

	return ValidationResult{
		Valid:   true,
		Message: "Valid JSON",
	}
}

// Format pretty-prints valid JSON using the requested indent string ("2", "3", "4", or "tab").
// It preserves key order and exact numeric literals.
func Format(input string, indentSpec string) (string, ValidationResult) {
	vr := Validate(input)
	if !vr.Valid {
		return "", vr
	}

	indent := resolveIndent(indentSpec)
	var buf bytes.Buffer
	if err := json.Indent(&buf, []byte(strings.TrimSpace(input)), "", indent); err != nil {
		return "", syntaxErrorToResult([]byte(input), err)
	}
	return buf.String(), vr
}

// Minify compacts valid JSON into a single line with no unnecessary whitespace.
func Minify(input string) (string, ValidationResult) {
	vr := Validate(input)
	if !vr.Valid {
		return "", vr
	}

	var buf bytes.Buffer
	if err := json.Compact(&buf, []byte(strings.TrimSpace(input))); err != nil {
		return "", syntaxErrorToResult([]byte(input), err)
	}
	return buf.String(), vr
}

func resolveIndent(spec string) string {
	switch strings.ToLower(strings.TrimSpace(spec)) {
	case "tab", "\t":
		return "\t"
	case "3":
		return "   "
	case "4":
		return "    "
	default:
		return "  "
	}
}

func syntaxErrorToResult(raw []byte, err error) ValidationResult {
	var synErr *json.SyntaxError
	if errors.As(err, &synErr) {
		offset := synErr.Offset
		if offset > int64(len(raw)) {
			offset = int64(len(raw))
		}
		line, col := offsetToLineCol(raw, offset)
		hint := buildHint(raw, offset, synErr.Error())
		return ValidationResult{
			Valid:   false,
			Message: fmt.Sprintf("JSON syntax error at line %d, column %d: %s", line, col, synErr.Error()),
			Hint:    hint,
			Line:    line,
			Column:  col,
			Offset:  offset,
		}
	}

	if errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, io.EOF) {
		line, col := offsetToLineCol(raw, int64(len(raw)))
		return ValidationResult{
			Valid:   false,
			Message: fmt.Sprintf("Unexpected end of JSON input at line %d, column %d.", line, col),
			Hint:    "Check for an unclosed string quote, object brace '}', or array bracket ']'. Try Auto-Fix to close truncated structures.",
			Line:    line,
			Column:  col,
			Offset:  int64(len(raw)),
		}
	}

	return ValidationResult{
		Valid:   false,
		Message: err.Error(),
		Hint:    "Check JSON syntax or click Auto-Fix to repair common formatting issues.",
		Line:    1,
		Column:  1,
	}
}

func offsetToLineCol(raw []byte, offset int64) (int, int) {
	if offset <= 0 {
		return 1, 1
	}
	if int(offset) > len(raw) {
		offset = int64(len(raw))
	}
	line := 1
	col := 1
	// Offset from encoding/json is 1-based byte position of the offending byte.
	limit := int(offset) - 1
	if limit < 0 {
		limit = 0
	}
	for i := 0; i < limit && i < len(raw); i++ {
		if raw[i] == '\n' {
			line++
			col = 1
		} else {
			col++
		}
	}
	return line, col
}

func buildHint(raw []byte, offset int64, msg string) string {
	lower := strings.ToLower(msg)
	switch {
	case strings.Contains(lower, `invalid character '\''`):
		return "JSON requires double quotes (\") instead of single quotes ('). Replace single quotes or click Auto-Fix."
	case strings.Contains(lower, "invalid character '}' looking for beginning of object key string"),
		strings.Contains(lower, "invalid character ']' looking for beginning of value"):
		return "Remove the trailing comma before the closing '}' or ']', or click Auto-Fix."
	case strings.Contains(lower, "looking for beginning of object key string"):
		return "Object keys must be wrapped in double quotes (e.g. \"key\": value). Click Auto-Fix to quote keys automatically."
	case strings.Contains(lower, "in string literal"):
		return "Escape control characters (like newlines as \\n or tabs as \\t) inside string values, or click Auto-Fix."
	case strings.Contains(lower, "unexpected end of json input"):
		return "Close any unclosed quotes, braces '}', or brackets ']'. Click Auto-Fix to repair truncated JSON."
	case strings.Contains(lower, "invalid character '/'"):
		return "Standard JSON does not allow // or /* */ comments. Remove comments or click Auto-Fix."
	default:
		if offset > 0 && int(offset) <= len(raw) && raw[offset-1] == ',' {
			return "Check for a stray or missing comma near this position."
		}
		return "Check for missing commas, quotes, or brackets near the highlighted position, or click Auto-Fix."
	}
}
