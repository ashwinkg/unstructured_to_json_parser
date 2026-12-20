package tools

import (
	"encoding/json"
	"fmt"
	"strings"
)

// Stringify compacts valid JSON (if valid) and encodes it as an escaped JSON string literal.
func Stringify(input string) (string, error) {
	if strings.TrimSpace(input) == "" {
		return "", fmt.Errorf("input is empty")
	}
	target := input
	if minified, vr := Minify(input); vr.Valid {
		target = minified
	}
	b, err := json.Marshal(target)
	if err != nil {
		return "", fmt.Errorf("failed to stringify input: %w", err)
	}
	return string(b), nil
}

// Unescape parses an escaped JSON string literal (or raw escaped text) and formats the inner JSON if valid.
func Unescape(input string, indentSpec string) (string, error) {
	trimmed := strings.TrimSpace(input)
	if trimmed == "" {
		return "", fmt.Errorf("input is empty")
	}

	var unescaped string
	if strings.HasPrefix(trimmed, `"`) && strings.HasSuffix(trimmed, `"`) {
		if err := json.Unmarshal([]byte(trimmed), &unescaped); err != nil {
			return "", fmt.Errorf("invalid escaped JSON string: %w", err)
		}
	} else {
		// Try wrapping in quotes if the user pasted the interior of an escaped string.
		if err := json.Unmarshal([]byte(`"`+trimmed+`"`), &unescaped); err != nil {
			return "", fmt.Errorf("failed to unescape string: %w", err)
		}
	}

	if formatted, vr := Format(unescaped, indentSpec); vr.Valid {
		return formatted, nil
	}
	return unescaped, nil
}
