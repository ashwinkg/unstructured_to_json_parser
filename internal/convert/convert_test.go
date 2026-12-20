package convert

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func mustUnmarshal(t *testing.T, s string) any {
	t.Helper()
	var v any
	if err := json.Unmarshal([]byte(s), &v); err != nil {
		t.Fatalf("failed to unmarshal JSON %q: %v", s, err)
	}
	return v
}

func TestYAML_RoundTrip(t *testing.T) {
	tests := []struct {
		name  string
		input string
	}{
		{
			name:  "nested object and array",
			input: `{"merchant":"Cafe","total":12.5,"paid":true,"tax":null,"items":[{"name":"Latte","qty":2}]}`,
		},
		{
			name:  "top-level array",
			input: `[1, "two", {"three": 3}]`,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			yml, err := JSONToYAML(tc.input)
			if err != nil {
				t.Fatalf("JSONToYAML failed: %v", err)
			}
			back, err := YAMLToJSON(yml, "2")
			if err != nil {
				t.Fatalf("YAMLToJSON failed: %v", err)
			}
			if !reflect.DeepEqual(mustUnmarshal(t, tc.input), mustUnmarshal(t, back)) {
				t.Fatalf("round-trip mismatch:\nwant: %s\n got: %s", tc.input, back)
			}
		})
	}

	if _, err := YAMLToJSON("  ", "2"); err == nil {
		t.Error("expected error on empty YAML")
	}
	if _, err := JSONToYAML("{bad}"); err == nil {
		t.Error("expected error on invalid JSON")
	}
}

func TestXML_RoundTrip(t *testing.T) {
	tests := []struct {
		name  string
		input string
	}{
		{
			name:  "single root with attributes and children",
			input: `{"receipt":{"@currency":"USD","merchant":"Blue Bottle","total":9.75,"paid":true,"item":["Latte","Muffin"]}}`,
		},
		{
			name:  "nested objects and null",
			input: `{"order":{"id":42,"customer":{"name":"Ada","zip":"02139"},"notes":null}}`,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			xmlOut, err := JSONToXML(tc.input, "")
			if err != nil {
				t.Fatalf("JSONToXML failed: %v", err)
			}
			back, err := XMLToJSON(xmlOut, "2")
			if err != nil {
				t.Fatalf("XMLToJSON failed: %v (xml=%s)", err, xmlOut)
			}
			if !reflect.DeepEqual(mustUnmarshal(t, tc.input), mustUnmarshal(t, back)) {
				t.Fatalf("XML round-trip mismatch:\nwant: %s\n got: %s\nxml:\n%s", tc.input, back, xmlOut)
			}
		})
	}

	if _, err := XMLToJSON("<unclosed>", "2"); err == nil {
		t.Error("expected error on malformed XML")
	}
}

func TestCSV_And_Flattening(t *testing.T) {
	nested := `[
		{"id":1,"user":{"name":"Alice","city":"NYC"},"tags":["go","json"]},
		{"id":2,"user":{"name":"Bob","city":"SF"},"tags":["web"]}
	]`

	t.Run("index array mode with custom delimiter", func(t *testing.T) {
		csvOut, err := JSONToCSV(nested, CSVOptions{FlattenSep: "_", ArrayMode: "index"})
		if err != nil {
			t.Fatalf("JSONToCSV failed: %v", err)
		}
		if !strings.Contains(csvOut, "id,tags_0,tags_1,user_city,user_name") {
			t.Fatalf("unexpected headers in CSV:\n%s", csvOut)
		}
		if !strings.Contains(csvOut, "1,go,json,NYC,Alice") {
			t.Fatalf("unexpected row 1 in CSV:\n%s", csvOut)
		}
	})

	t.Run("join array mode", func(t *testing.T) {
		csvOut, err := JSONToCSV(nested, CSVOptions{FlattenSep: ".", ArrayMode: "join", ArrayJoinSep: "|"})
		if err != nil {
			t.Fatalf("JSONToCSV failed: %v", err)
		}
		if !strings.Contains(csvOut, "go|json") {
			t.Fatalf("expected joined array in CSV:\n%s", csvOut)
		}
	})

	t.Run("json array mode", func(t *testing.T) {
		csvOut, err := JSONToCSV(nested, CSVOptions{FlattenSep: ".", ArrayMode: "json"})
		if err != nil {
			t.Fatalf("JSONToCSV failed: %v", err)
		}
		if !strings.Contains(csvOut, `"[""go"",""json""]"`) {
			t.Fatalf("expected JSON-encoded array in CSV:\n%s", csvOut)
		}
	})

	t.Run("round-trip nested objects with unflatten", func(t *testing.T) {
		src := `[{"id":1,"user":{"name":"Alice","active":true}},{"id":2,"user":{"name":"Bob","active":false}}]`
		csvOut, err := JSONToCSV(src, CSVOptions{FlattenSep: "."})
		if err != nil {
			t.Fatalf("JSONToCSV failed: %v", err)
		}
		back, err := CSVToJSON(csvOut, CSVOptions{FlattenSep: ".", Unflatten: true}, "2")
		if err != nil {
			t.Fatalf("CSVToJSON failed: %v", err)
		}
		if !reflect.DeepEqual(mustUnmarshal(t, src), mustUnmarshal(t, back)) {
			t.Fatalf("CSV round-trip mismatch:\nwant: %s\n got: %s", src, back)
		}
	})

	t.Run("TSV round-trip", func(t *testing.T) {
		src := `[{"a":"hello","b":10},{"a":"world","b":20}]`
		tsvOut, err := JSONToTSV(src, CSVOptions{})
		if err != nil {
			t.Fatalf("JSONToTSV failed: %v", err)
		}
		if !strings.Contains(tsvOut, "a\tb") {
			t.Fatalf("expected tab-delimited header, got:\n%s", tsvOut)
		}
		back, err := TSVToJSON(tsvOut, CSVOptions{}, "2")
		if err != nil {
			t.Fatalf("TSVToJSON failed: %v", err)
		}
		if !reflect.DeepEqual(mustUnmarshal(t, src), mustUnmarshal(t, back)) {
			t.Fatalf("TSV round-trip mismatch:\nwant: %s\n got: %s", src, back)
		}
	})
}

func TestBase64_And_URL_RoundTrip(t *testing.T) {
	src := `{"hello":"world & friends","count":3}`

	b64, err := JSONToBase64(src)
	if err != nil {
		t.Fatalf("JSONToBase64 failed: %v", err)
	}
	fromB64, err := Base64ToJSON(b64, "2")
	if err != nil {
		t.Fatalf("Base64ToJSON failed: %v", err)
	}
	if !reflect.DeepEqual(mustUnmarshal(t, src), mustUnmarshal(t, fromB64)) {
		t.Fatalf("Base64 round-trip mismatch:\nwant: %s\n got: %s", src, fromB64)
	}

	if _, err := Base64ToJSON("not-valid-base64!!!", "2"); err == nil {
		t.Error("expected error on invalid Base64")
	}

	encoded, err := JSONToURLEncoded(src)
	if err != nil {
		t.Fatalf("JSONToURLEncoded failed: %v", err)
	}
	fromURL, err := URLDecodedToJSON(encoded, "2")
	if err != nil {
		t.Fatalf("URLDecodedToJSON failed: %v", err)
	}
	if !reflect.DeepEqual(mustUnmarshal(t, src), mustUnmarshal(t, fromURL)) {
		t.Fatalf("URL round-trip mismatch:\nwant: %s\n got: %s", src, fromURL)
	}

	if _, err := URLDecodedToJSON("%ZZ", "2"); err == nil {
		t.Error("expected error on invalid URL escape")
	}
}
