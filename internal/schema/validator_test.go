package schema

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestRegistryLoadsBuiltInSchemas(t *testing.T) {
	reg, err := NewRegistry()
	if err != nil {
		t.Fatalf("NewRegistry() error = %v", err)
	}
	for _, id := range []string{"receipt", "resume", "review"} {
		p, ok := reg.Get(id)
		if !ok {
			t.Fatalf("expected preset %q to be loaded", id)
		}
		if _, err := Compile(p.SchemaJSON); err != nil {
			t.Fatalf("preset %q failed to compile: %v", id, err)
		}
	}
}

func TestValidateWithJSONPointerPaths(t *testing.T) {
	reg, err := NewRegistry()
	if err != nil {
		t.Fatalf("NewRegistry() error = %v", err)
	}
	receiptPreset, _ := reg.Get("receipt")
	compiled, err := Compile(receiptPreset.SchemaJSON)
	if err != nil {
		t.Fatalf("Compile(receipt) error = %v", err)
	}

	tests := []struct {
		name      string
		payload   string
		wantValid bool
		wantPath  string
	}{
		{
			name:      "valid receipt with null tax",
			payload:   `{"merchant":"Blue Bottle","date":"2026-12-18","line_items":[{"description":"Latte","quantity":1,"unit_price":5.5,"total":5.5}],"tax":null,"total":5.5,"currency":"USD"}`,
			wantValid: true,
		},
		{
			name:      "invalid date format",
			payload:   `{"merchant":"Blue Bottle","date":"18/12/2026","line_items":[],"total":5.5}`,
			wantValid: false,
			wantPath:  "/date",
		},
		{
			name:      "invalid nested line item unit_price type",
			payload:   `{"merchant":"Blue Bottle","line_items":[{"description":"Latte","unit_price":"five","total":5.5}],"total":5.5}`,
			wantValid: false,
			wantPath:  "/line_items/0/unit_price",
		},
		{
			name:      "missing required field",
			payload:   `{"merchant":"Blue Bottle"}`,
			wantValid: false,
			wantPath:  "/",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var v any
			if err := json.Unmarshal([]byte(tc.payload), &v); err != nil {
				t.Fatalf("unmarshal test payload: %v", err)
			}
			errs := compiled.Validate(v)
			if tc.wantValid && len(errs) > 0 {
				t.Fatalf("expected valid, got errors: %+v", errs)
			}
			if !tc.wantValid {
				if len(errs) == 0 {
					t.Fatalf("expected validation errors, got none")
				}
				found := false
				for _, e := range errs {
					if e.Path == tc.wantPath {
						found = true
						break
					}
				}
				if !found {
					t.Errorf("expected error at path %q, got %+v", tc.wantPath, errs)
				}
			}
		})
	}
}

func TestStripAdditionalPropertiesAndDefaultsAndCoerce(t *testing.T) {
	rawSchema := `{
		"$schema": "https://json-schema.org/draft/2020-12/schema",
		"type": "object",
		"additionalProperties": false,
		"properties": {
			"currency": { "type": "string", "default": "USD" },
			"total": { "type": ["number", "null"] },
			"paid": { "type": "boolean" }
		}
	}`
	compiled, err := Compile(rawSchema)
	if err != nil {
		t.Fatalf("Compile error: %v", err)
	}

	var data any
	_ = json.Unmarshal([]byte(`{"total": "$14.50", "paid": "true", "extra_junk": 123}`), &data)

	dropped := StripAdditionalProperties(compiled.RawMap, data)
	if !reflect.DeepEqual(dropped, []string{"/extra_junk"}) {
		t.Fatalf("dropped = %v, want [/extra_junk]", dropped)
	}

	coercedData, coerced := CoerceTypes(compiled.RawMap, data)
	if !reflect.DeepEqual(coerced, []string{"/paid", "/total"}) {
		t.Fatalf("coerced = %v, want [/paid /total]", coerced)
	}

	if errs := compiled.Validate(coercedData); len(errs) > 0 {
		t.Fatalf("expected valid after strip+coerce, got %+v", errs)
	}

	defaulted := ApplyDefaults(compiled.RawMap, coercedData)
	if !reflect.DeepEqual(defaulted, []string{"/currency"}) {
		t.Fatalf("defaulted = %v, want [/currency]", defaulted)
	}
	m := coercedData.(map[string]any)
	if m["currency"] != "USD" || m["total"] != 14.5 || m["paid"] != true {
		t.Fatalf("unexpected final data: %+v", m)
	}
}
