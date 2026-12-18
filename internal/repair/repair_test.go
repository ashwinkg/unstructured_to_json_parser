package repair

import (
	"encoding/json"
	"testing"
)

func TestRepair(t *testing.T) {
	tests := []struct {
		name      string
		input     string
		wantValid bool
		wantJSON  string
	}{
		{
			name:      "already valid",
			input:     `{"a":1,"b":[true,null]}`,
			wantValid: true,
			wantJSON:  `{"a":1,"b":[true,null]}`,
		},
		{
			name:      "markdown code fences",
			input:     "```json\n{\"name\": \"Alice\"}\n```",
			wantValid: true,
			wantJSON:  `{"name":"Alice"}`,
		},
		{
			name:      "prose with embedded code fence",
			input:     "Here is your JSON:\n```json\n{\"ok\": true}\n```\nHope this helps!",
			wantValid: true,
			wantJSON:  `{"ok":true}`,
		},
		{
			name:      "trailing commas in object and array",
			input:     `{"a": [1, 2, 3,], "b": {"c": 4,},}`,
			wantValid: true,
			wantJSON:  `{"a":[1,2,3],"b":{"c":4}}`,
		},
		{
			name:      "single quotes and escaped single quote",
			input:     `{'name': 'O\'Brien', 'quote': 'say "hi"'}`,
			wantValid: true,
			wantJSON:  `{"name":"O'Brien","quote":"say \"hi\""}`,
		},
		{
			name:      "unquoted object keys",
			input:     `{merchant: "Cafe", total_amount: 12.50, paid: true}`,
			wantValid: true,
			wantJSON:  `{"merchant":"Cafe","paid":true,"total_amount":12.5}`,
		},
		{
			name:      "single-line and multi-line comments",
			input:     "{\n  // merchant name\n  \"merchant\": \"Cafe\", /* inline */\n  \"total\": 5\n}",
			wantValid: true,
			wantJSON:  `{"merchant":"Cafe","total":5}`,
		},
		{
			name:      "python literals",
			input:     `{"active": True, "deleted": False, "tax": None}`,
			wantValid: true,
			wantJSON:  `{"active":true,"deleted":false,"tax":null}`,
		},
		{
			name:      "unescaped newline inside string",
			input:     "{\"note\": \"line1\nline2\"}",
			wantValid: true,
			wantJSON:  `{"note":"line1\nline2"}`,
		},
		{
			name:      "truncated array and object",
			input:     `{"items": [{"id": 1}, {"id": 2`,
			wantValid: true,
			wantJSON:  `{"items":[{"id":1},{"id":2}]}`,
		},
		{
			name:      "truncated string inside object",
			input:     `{"title": "hello wor`,
			wantValid: true,
			wantJSON:  `{"title":"hello wor"}`,
		},
		{
			name:      "empty input",
			input:     "   ",
			wantValid: false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			res := Repair(tc.input)
			if res.Valid != tc.wantValid {
				t.Fatalf("Repair(%q).Valid = %v, want %v (output=%q)", tc.input, res.Valid, tc.wantValid, res.Output)
			}
			if !tc.wantValid {
				return
			}
			var gotAny, wantAny any
			if err := json.Unmarshal([]byte(res.Output), &gotAny); err != nil {
				t.Fatalf("repaired output is not valid JSON: %v (output=%q)", err, res.Output)
			}
			if err := json.Unmarshal([]byte(tc.wantJSON), &wantAny); err != nil {
				t.Fatalf("wantJSON invalid: %v", err)
			}
			gotBytes, _ := json.Marshal(gotAny)
			wantBytes, _ := json.Marshal(wantAny)
			if string(gotBytes) != string(wantBytes) {
				t.Fatalf("repaired JSON mismatch:\n got: %s\nwant: %s", gotBytes, wantBytes)
			}
		})
	}
}
