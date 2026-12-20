package convert

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"unstructured_to_json_parser/internal/tools"
)

// JSONToYAML converts valid JSON into 2-space indented YAML.
func JSONToYAML(input string) (string, error) {
	vr := tools.Validate(input)
	if !vr.Valid {
		return "", fmt.Errorf("%s %s", vr.Message, vr.Hint)
	}

	var data any
	dec := json.NewDecoder(strings.NewReader(input))
	dec.UseNumber()
	if err := dec.Decode(&data); err != nil {
		return "", fmt.Errorf("failed to decode JSON: %w", err)
	}
	data = normalizeJSONNumbers(data)

	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(data); err != nil {
		return "", fmt.Errorf("failed to encode YAML: %w", err)
	}
	_ = enc.Close()
	return strings.TrimRight(buf.String(), "\n"), nil
}

// YAMLToJSON converts YAML input into formatted JSON.
func YAMLToJSON(input string, indent string) (string, error) {
	if strings.TrimSpace(input) == "" {
		return "", fmt.Errorf("YAML input is empty; paste or upload a YAML document")
	}

	var data any
	if err := yaml.Unmarshal([]byte(input), &data); err != nil {
		return "", fmt.Errorf("invalid YAML syntax: %w", err)
	}

	normalized := normalizeYAMLValue(data)
	raw, err := json.Marshal(normalized)
	if err != nil {
		return "", fmt.Errorf("failed to encode JSON: %w", err)
	}

	formatted, vr := tools.Format(string(raw), indent)
	if !vr.Valid {
		return string(raw), nil
	}
	return formatted, nil
}

func normalizeJSONNumbers(v any) any {
	switch t := v.(type) {
	case json.Number:
		if i, err := t.Int64(); err == nil {
			return i
		}
		if f, err := t.Float64(); err == nil {
			return f
		}
		return t.String()
	case map[string]any:
		out := make(map[string]any, len(t))
		for k, val := range t {
			out[k] = normalizeJSONNumbers(val)
		}
		return out
	case []any:
		out := make([]any, len(t))
		for i, val := range t {
			out[i] = normalizeJSONNumbers(val)
		}
		return out
	default:
		return v
	}
}

func normalizeYAMLValue(v any) any {
	switch t := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(t))
		for k, val := range t {
			out[k] = normalizeYAMLValue(val)
		}
		return out
	case map[any]any:
		out := make(map[string]any, len(t))
		for k, val := range t {
			out[fmt.Sprint(k)] = normalizeYAMLValue(val)
		}
		return out
	case []any:
		out := make([]any, len(t))
		for i, val := range t {
			out[i] = normalizeYAMLValue(val)
		}
		return out
	case time.Time:
		return t.Format(time.RFC3339)
	default:
		return v
	}
}
