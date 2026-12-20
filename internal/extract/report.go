package extract

import (
	"sort"
	"strconv"

	"unstructured_to_json_parser/internal/schema"
)

// Report summarizes missing, null, coerced, dropped, and defaulted fields with JSON Pointer paths.
type Report struct {
	MissingRequired    []string `json:"missing_required"`
	MissingOptional    []string `json:"missing_optional"`
	NullFields         []string `json:"null_fields"`
	TypeCoerced        []string `json:"type_coerced"`
	ExtraFieldsDropped []string `json:"extra_fields_dropped"`
	Defaulted          []string `json:"defaulted"`
}

// ComputeReport walks the schema and extracted JSON value to classify absent and null fields,
// and combines them with the lists of coerced, dropped, and defaulted paths.
func ComputeReport(schemaMap map[string]any, data any, coerced, dropped, defaulted []string) Report {
	rep := Report{
		MissingRequired:    []string{},
		MissingOptional:    []string{},
		NullFields:         []string{},
		TypeCoerced:        nonNilSlice(coerced),
		ExtraFieldsDropped: nonNilSlice(dropped),
		Defaulted:          nonNilSlice(defaulted),
	}

	walkForReport(schemaMap, data, "", &rep)
	sort.Strings(rep.MissingRequired)
	sort.Strings(rep.MissingOptional)
	sort.Strings(rep.NullFields)
	return rep
}

func walkForReport(sch map[string]any, data any, ptr string, rep *Report) {
	if sch == nil {
		return
	}
	if data == nil {
		if ptr != "" {
			rep.NullFields = append(rep.NullFields, ptr)
		}
		return
	}

	switch v := data.(type) {
	case map[string]any:
		reqSet := make(map[string]bool)
		if reqRaw, ok := sch["required"].([]any); ok {
			for _, r := range reqRaw {
				if s, ok := r.(string); ok {
					reqSet[s] = true
				}
			}
		}
		props, _ := sch["properties"].(map[string]any)
		for k, rawProp := range props {
			propSchema, _ := rawProp.(map[string]any)
			childPtr := schema.JoinPointer(ptr, k)
			val, exists := v[k]
			if !exists {
				if reqSet[k] {
					rep.MissingRequired = append(rep.MissingRequired, childPtr)
				} else {
					rep.MissingOptional = append(rep.MissingOptional, childPtr)
				}
				continue
			}
			if val == nil {
				rep.NullFields = append(rep.NullFields, childPtr)
				continue
			}
			walkForReport(propSchema, val, childPtr, rep)
		}

	case []any:
		if itemSchema, ok := sch["items"].(map[string]any); ok {
			for i, elem := range v {
				walkForReport(itemSchema, elem, schema.JoinPointer(ptr, strconv.Itoa(i)), rep)
			}
		}
	}
}

func nonNilSlice(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}
