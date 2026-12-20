package tools

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/ohler55/ojg/jp"
	"github.com/ohler55/ojg/oj"
)

// QueryJSONPath evaluates a JSONPath expression (via ojg/jp) against valid JSON input.
func QueryJSONPath(input, exprStr, indentSpec string) (string, int, error) {
	vr := Validate(input)
	if !vr.Valid {
		return "", 0, fmt.Errorf("%s %s", vr.Message, vr.Hint)
	}
	exprStr = strings.TrimSpace(exprStr)
	if exprStr == "" {
		return "", 0, fmt.Errorf("JSONPath expression is empty; try e.g. $..name or $.items[0]")
	}

	expr, err := jp.ParseString(exprStr)
	if err != nil {
		return "", 0, fmt.Errorf("invalid JSONPath expression %q: %w", exprStr, err)
	}

	parsed, err := oj.ParseString(input)
	if err != nil {
		return "", 0, fmt.Errorf("failed to parse JSON for query: %w", err)
	}

	results := expr.Get(parsed)
	if results == nil {
		results = []any{}
	}

	raw, err := json.Marshal(results)
	if err != nil {
		return "", 0, fmt.Errorf("failed to encode query results: %w", err)
	}
	formatted, fvr := Format(string(raw), indentSpec)
	if !fvr.Valid {
		return string(raw), len(results), nil
	}
	return formatted, len(results), nil
}
