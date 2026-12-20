package schema

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

// ValidationError represents a single JSON Schema violation with an RFC 6901 JSON Pointer path.
type ValidationError struct {
	Path    string `json:"path"`
	Message string `json:"message"`
}

// Compiled wraps a compiled draft 2020-12 JSON Schema along with its raw map representation
// for post-processing (defaults, additionalProperties stripping, report generation).
type Compiled struct {
	schema    *jsonschema.Schema
	RawMap    map[string]any
	RawString string
}

// Compile compiles a JSON Schema string (supporting draft 2020-12) with format assertions enabled.
func Compile(schemaJSON string) (*Compiled, error) {
	trimmed := strings.TrimSpace(schemaJSON)
	if trimmed == "" {
		return nil, fmt.Errorf("JSON Schema is empty")
	}

	var rawMap map[string]any
	if err := json.Unmarshal([]byte(trimmed), &rawMap); err != nil {
		return nil, fmt.Errorf("invalid JSON Schema syntax: %w", err)
	}

	doc, err := jsonschema.UnmarshalJSON(strings.NewReader(trimmed))
	if err != nil {
		return nil, fmt.Errorf("failed to parse JSON Schema: %w", err)
	}

	c := jsonschema.NewCompiler()
	c.DefaultDraft(jsonschema.Draft2020)
	c.AssertFormat()

	const resourceName = "user-schema.json"
	if err := c.AddResource(resourceName, doc); err != nil {
		return nil, fmt.Errorf("failed to register JSON Schema: %w", err)
	}
	sch, err := c.Compile(resourceName)
	if err != nil {
		return nil, fmt.Errorf("failed to compile JSON Schema: %w", err)
	}

	return &Compiled{
		schema:    sch,
		RawMap:    rawMap,
		RawString: trimmed,
	}, nil
}

// Validate validates an unmarshaled JSON value against the compiled schema,
// returning all leaf validation errors with RFC 6901 JSON Pointer paths.
func (c *Compiled) Validate(data any) []ValidationError {
	err := c.schema.Validate(data)
	if err == nil {
		return nil
	}

	var ve *jsonschema.ValidationError
	if !errors.As(err, &ve) {
		return []ValidationError{{Path: "/", Message: err.Error()}}
	}

	var errs []ValidationError
	collectLeafErrors(ve, &errs)
	if len(errs) == 0 {
		errs = append(errs, ValidationError{
			Path:    formatPointer(ve.InstanceLocation),
			Message: ve.Error(),
		})
	}
	sort.Slice(errs, func(i, j int) bool {
		if errs[i].Path != errs[j].Path {
			return errs[i].Path < errs[j].Path
		}
		return errs[i].Message < errs[j].Message
	})
	return errs
}

func collectLeafErrors(ve *jsonschema.ValidationError, out *[]ValidationError) {
	if len(ve.Causes) == 0 {
		msg := ve.Error()
		// Extract the concise leaf message if ErrorKind is present.
		if ve.ErrorKind != nil {
			msg = fmt.Sprint(ve.ErrorKind)
		}
		*out = append(*out, ValidationError{
			Path:    formatPointer(ve.InstanceLocation),
			Message: msg,
		})
		return
	}
	for _, cause := range ve.Causes {
		collectLeafErrors(cause, out)
	}
}

// FormatPointer converts path segments into an RFC 6901 JSON Pointer (e.g. "/line_items/0/total").
func FormatPointer(segments []string) string {
	return formatPointer(segments)
}

func formatPointer(segments []string) string {
	if len(segments) == 0 {
		return "/"
	}
	var b strings.Builder
	for _, s := range segments {
		b.WriteByte('/')
		s = strings.ReplaceAll(s, "~", "~0")
		s = strings.ReplaceAll(s, "/", "~1")
		b.WriteString(s)
	}
	return b.String()
}

// JoinPointer appends a segment to an existing JSON Pointer.
func JoinPointer(base, segment string) string {
	esc := strings.ReplaceAll(segment, "~", "~0")
	esc = strings.ReplaceAll(esc, "/", "~1")
	if base == "" || base == "/" {
		return "/" + esc
	}
	return base + "/" + esc
}

// StripAdditionalProperties removes properties not declared in schema.properties
// wherever additionalProperties is explicitly false. Returns JSON Pointer paths of dropped fields.
func StripAdditionalProperties(schemaMap map[string]any, data any) []string {
	var dropped []string
	stripAdditionalRec(schemaMap, data, "", &dropped)
	sort.Strings(dropped)
	return dropped
}

func stripAdditionalRec(sch map[string]any, data any, ptr string, dropped *[]string) {
	if sch == nil || data == nil {
		return
	}
	switch v := data.(type) {
	case map[string]any:
		props, _ := sch["properties"].(map[string]any)
		addProps, hasAddProps := sch["additionalProperties"]
		forbidExtra := hasAddProps && addProps == false

		for k, childVal := range v {
			childPtr := JoinPointer(ptr, k)
			propSchema, isDeclared := props[k].(map[string]any)
			if !isDeclared && forbidExtra {
				delete(v, k)
				*dropped = append(*dropped, childPtr)
				continue
			}
			if isDeclared {
				stripAdditionalRec(propSchema, childVal, childPtr, dropped)
			} else if addSchema, ok := addProps.(map[string]any); ok {
				stripAdditionalRec(addSchema, childVal, childPtr, dropped)
			}
		}
	case []any:
		if itemSchema, ok := sch["items"].(map[string]any); ok {
			for i, elem := range v {
				stripAdditionalRec(itemSchema, elem, JoinPointer(ptr, strconv.Itoa(i)), dropped)
			}
		}
	}
}

// ApplyDefaults populates absent object properties that declare a "default" value in the schema.
// Returns JSON Pointer paths of fields populated with defaults.
func ApplyDefaults(schemaMap map[string]any, data any) []string {
	var defaulted []string
	applyDefaultsRec(schemaMap, data, "", &defaulted)
	sort.Strings(defaulted)
	return defaulted
}

func applyDefaultsRec(sch map[string]any, data any, ptr string, defaulted *[]string) {
	if sch == nil || data == nil {
		return
	}
	switch v := data.(type) {
	case map[string]any:
		props, _ := sch["properties"].(map[string]any)
		for k, rawProp := range props {
			propSchema, ok := rawProp.(map[string]any)
			if !ok {
				continue
			}
			childPtr := JoinPointer(ptr, k)
			existing, exists := v[k]
			if !exists {
				if defVal, hasDef := propSchema["default"]; hasDef {
					v[k] = deepCopy(defVal)
					*defaulted = append(*defaulted, childPtr)
				}
				continue
			}
			applyDefaultsRec(propSchema, existing, childPtr, defaulted)
		}
	case []any:
		if itemSchema, ok := sch["items"].(map[string]any); ok {
			for i, elem := range v {
				applyDefaultsRec(itemSchema, elem, JoinPointer(ptr, strconv.Itoa(i)), defaulted)
			}
		}
	}
}

// CoerceTypes safely coerces string-encoded numbers/booleans when the schema expects
// number, integer, or boolean (e.g. "12.50" -> 12.5). Returns JSON Pointer paths coerced.
func CoerceTypes(schemaMap map[string]any, data any) (any, []string) {
	var coerced []string
	out := coerceRec(schemaMap, data, "", &coerced)
	sort.Strings(coerced)
	return out, coerced
}

func coerceRec(sch map[string]any, data any, ptr string, coerced *[]string) any {
	if sch == nil || data == nil {
		return data
	}

	switch v := data.(type) {
	case map[string]any:
		props, _ := sch["properties"].(map[string]any)
		for k, childVal := range v {
			if propSchema, ok := props[k].(map[string]any); ok {
				v[k] = coerceRec(propSchema, childVal, JoinPointer(ptr, k), coerced)
			}
		}
		return v
	case []any:
		if itemSchema, ok := sch["items"].(map[string]any); ok {
			for i, elem := range v {
				v[i] = coerceRec(itemSchema, elem, JoinPointer(ptr, strconv.Itoa(i)), coerced)
			}
		}
		return v
	case string:
		trimmed := strings.TrimSpace(v)
		if schemaExpectsOnly(sch, "number") || schemaExpectsOnly(sch, "integer") {
			cleaned := strings.TrimLeft(trimmed, "$€£¥")
			cleaned = strings.ReplaceAll(cleaned, ",", "")
			if f, err := strconv.ParseFloat(cleaned, 64); err == nil && !math.IsNaN(f) && !math.IsInf(f, 0) {
				if schemaExpectsOnly(sch, "integer") && math.Trunc(f) == f {
					*coerced = append(*coerced, ptrOrRoot(ptr))
					return int64(f)
				}
				if schemaExpectsOnly(sch, "number") {
					*coerced = append(*coerced, ptrOrRoot(ptr))
					return f
				}
			}
		}
		if schemaExpectsOnly(sch, "boolean") {
			switch strings.ToLower(trimmed) {
			case "true":
				*coerced = append(*coerced, ptrOrRoot(ptr))
				return true
			case "false":
				*coerced = append(*coerced, ptrOrRoot(ptr))
				return false
			}
		}
		return data
	default:
		return data
	}
}

func ptrOrRoot(ptr string) string {
	if ptr == "" {
		return "/"
	}
	return ptr
}

func schemaExpectsOnly(sch map[string]any, target string) bool {
	t, ok := sch["type"]
	if !ok {
		return false
	}
	switch tv := t.(type) {
	case string:
		return tv == target
	case []any:
		hasTarget := false
		for _, elem := range tv {
			s, _ := elem.(string)
			if s == target {
				hasTarget = true
			} else if s != "null" {
				return false
			}
		}
		return hasTarget
	default:
		return false
	}
}

func deepCopy(v any) any {
	b, err := json.Marshal(v)
	if err != nil {
		return v
	}
	var out any
	if err := json.Unmarshal(b, &out); err != nil {
		return v
	}
	return out
}
