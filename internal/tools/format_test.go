package tools

import (
	"strings"
	"testing"
)

func TestValidate(t *testing.T) {
	tests := []struct {
		name      string
		input     string
		wantValid bool
		wantLine  int
		wantCol   int
	}{
		{
			name:      "valid object",
			input:     `{"name": "JSONForge", "version": 1}`,
			wantValid: true,
		},
		{
			name:      "empty input",
			input:     "   ",
			wantValid: false,
			wantLine:  1,
			wantCol:   1,
		},
		{
			name:      "trailing comma on line 3",
			input:     "{\n  \"a\": 1,\n}",
			wantValid: false,
			wantLine:  3,
			wantCol:   1,
		},
		{
			name:      "single quotes",
			input:     "{'a': 1}",
			wantValid: false,
			wantLine:  1,
			wantCol:   2,
		},
		{
			name:      "truncated object",
			input:     "{\n  \"a\": 1",
			wantValid: false,
			wantLine:  2,
		},
		{
			name:      "trailing extra value",
			input:     `{"a":1} {"b":2}`,
			wantValid: false,
			wantLine:  1,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			res := Validate(tc.input)
			if res.Valid != tc.wantValid {
				t.Fatalf("Validate(%q).Valid = %v, want %v (msg=%q)", tc.input, res.Valid, tc.wantValid, res.Message)
			}
			if !tc.wantValid {
				if tc.wantLine > 0 && res.Line != tc.wantLine {
					t.Errorf("Line = %d, want %d (msg=%q)", res.Line, tc.wantLine, res.Message)
				}
				if tc.wantCol > 0 && res.Column != tc.wantCol {
					t.Errorf("Column = %d, want %d (msg=%q)", res.Column, tc.wantCol, res.Message)
				}
				if strings.TrimSpace(res.Hint) == "" {
					t.Errorf("expected actionable Hint for invalid JSON")
				}
			}
		})
	}
}

func TestFormatAndMinify(t *testing.T) {
	input := `{"b":2,"a":[1,true,null]}`

	formatted2, vr := Format(input, "2")
	if !vr.Valid {
		t.Fatalf("Format(2) unexpected error: %s", vr.Message)
	}
	if !strings.Contains(formatted2, "\n  \"b\": 2,") {
		t.Fatalf("expected 2-space indent, got:\n%s", formatted2)
	}

	formatted4, vr := Format(input, "4")
	if !vr.Valid || !strings.Contains(formatted4, "\n    \"b\": 2,") {
		t.Fatalf("expected 4-space indent, got:\n%s", formatted4)
	}

	formattedTab, vr := Format(input, "tab")
	if !vr.Valid || !strings.Contains(formattedTab, "\n\t\"b\": 2,") {
		t.Fatalf("expected tab indent, got:\n%s", formattedTab)
	}

	minified, vr := Minify(formatted2)
	if !vr.Valid {
		t.Fatalf("Minify unexpected error: %s", vr.Message)
	}
	if minified != input {
		t.Fatalf("Minify = %q, want %q", minified, input)
	}
}
