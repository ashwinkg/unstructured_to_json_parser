package tools

import (
	"encoding/json"
	"fmt"
	"net/mail"
	"net/url"
	"sort"
	"strings"
	"time"
)

// InferJSONSchema generates a draft 2020-12 JSON Schema from a sample JSON document.
func InferJSONSchema(input string, title string, indentSpec string) (string, error) {
	vr := Validate(input)
	if !vr.Valid {
		return "", fmt.Errorf("%s %s", vr.Message, vr.Hint)
	}

	var data any
	dec := json.NewDecoder(strings.NewReader(input))
	dec.UseNumber()
	if err := dec.Decode(&data); err != nil {
		return "", fmt.Errorf("failed to decode JSON: %w", err)
	}

	sch := inferNodeSchema(data)
	sch["$schema"] = "https://json-schema.org/draft/2020-12/schema"
	if strings.TrimSpace(title) != "" {
		sch["title"] = strings.TrimSpace(title)
	} else {
		sch["title"] = "GeneratedSchema"
	}

	raw, err := json.Marshal(sch)
	if err != nil {
		return "", err
	}
	formatted, _ := Format(string(raw), indentSpec)
	return formatted, nil
}

func inferNodeSchema(v any) map[string]any {
	switch val := v.(type) {
	case nil:
		return map[string]any{"type": "null"}
	case bool:
		return map[string]any{"type": "boolean"}
	case json.Number:
		if _, err := val.Int64(); err == nil && !strings.ContainsAny(val.String(), ".eE") {
			return map[string]any{"type": "integer"}
		}
		return map[string]any{"type": "number"}
	case string:
		node := map[string]any{"type": "string"}
		if format := detectStringFormat(val); format != "" {
			node["format"] = format
		}
		return node
	case map[string]any:
		props := make(map[string]any, len(val))
		required := make([]string, 0, len(val))
		keys := make([]string, 0, len(val))
		for k := range val {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			props[k] = inferNodeSchema(val[k])
			required = append(required, k)
		}
		return map[string]any{
			"type":                 "object",
			"additionalProperties": false,
			"required":             required,
			"properties":           props,
		}
	case []any:
		node := map[string]any{"type": "array"}
		if len(val) == 0 {
			return node
		}
		merged := inferNodeSchema(val[0])
		for _, elem := range val[1:] {
			merged = mergeSchemas(merged, inferNodeSchema(elem))
		}
		node["items"] = merged
		return node
	default:
		return map[string]any{}
	}
}

func mergeSchemas(a, b map[string]any) map[string]any {
	ta := extractTypes(a["type"])
	tb := extractTypes(b["type"])

	// Merge two object schemas by unioning properties and intersecting required fields.
	if hasOnlyType(ta, "object") && hasOnlyType(tb, "object") {
		ap, _ := a["properties"].(map[string]any)
		bp, _ := b["properties"].(map[string]any)
		props := make(map[string]any)
		for k, v := range ap {
			props[k] = v
		}
		for k, v := range bp {
			if existing, ok := props[k].(map[string]any); ok {
				if vm, ok2 := v.(map[string]any); ok2 {
					props[k] = mergeSchemas(existing, vm)
					continue
				}
			}
			props[k] = v
		}
		reqA := toStringSet(a["required"])
		reqB := toStringSet(b["required"])
		var req []string
		for k := range reqA {
			if reqB[k] {
				req = append(req, k)
			}
		}
		sort.Strings(req)
		return map[string]any{
			"type":                 "object",
			"additionalProperties": false,
			"required":             req,
			"properties":           props,
		}
	}

	typeSet := make(map[string]bool)
	for _, t := range ta {
		typeSet[t] = true
	}
	for _, t := range tb {
		typeSet[t] = true
	}
	if typeSet["integer"] && typeSet["number"] {
		delete(typeSet, "integer")
	}
	types := make([]string, 0, len(typeSet))
	for t := range typeSet {
		types = append(types, t)
	}
	sort.Strings(types)

	out := map[string]any{}
	if len(types) == 1 {
		out["type"] = types[0]
	} else if len(types) > 1 {
		out["type"] = types
	}
	return out
}

func extractTypes(raw any) []string {
	switch t := raw.(type) {
	case string:
		return []string{t}
	case []string:
		return t
	case []any:
		var out []string
		for _, v := range t {
			if s, ok := v.(string); ok {
				out = append(out, s)
			}
		}
		return out
	default:
		return nil
	}
}

func hasOnlyType(types []string, target string) bool {
	return len(types) == 1 && types[0] == target
}

func toStringSet(raw any) map[string]bool {
	set := make(map[string]bool)
	switch v := raw.(type) {
	case []string:
		for _, s := range v {
			set[s] = true
		}
	case []any:
		for _, e := range v {
			if s, ok := e.(string); ok {
				set[s] = true
			}
		}
	}
	return set
}

func detectStringFormat(s string) string {
	s = strings.TrimSpace(s)
	if len(s) == 10 && s[4] == '-' && s[7] == '-' {
		if _, err := time.Parse("2006-01-02", s); err == nil {
			return "date"
		}
	}
	if len(s) >= 20 && strings.Contains(s, "T") {
		if _, err := time.Parse(time.RFC3339, s); err == nil {
			return "date-time"
		}
	}
	if strings.Contains(s, "@") && !strings.Contains(s, " ") {
		if addr, err := mail.ParseAddress(s); err == nil && addr.Address == s {
			return "email"
		}
	}
	if strings.HasPrefix(s, "http://") || strings.HasPrefix(s, "https://") {
		if u, err := url.ParseRequestURI(s); err == nil && u.Host != "" {
			return "uri"
		}
	}
	return ""
}
