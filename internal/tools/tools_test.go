package tools

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"strings"
	"testing"

	"unstructured_to_json_parser/internal/schema"
)

func TestCompare_SemanticVsTextual(t *testing.T) {
	left := `{"b": 2, "a": 1, "nested": {"y": true, "x": false}}`
	right := `{"a": 1, "b": 2, "nested": {"x": false, "y": true}}`

	sem, err := Compare(left, right, true)
	if err != nil {
		t.Fatalf("Compare(semantic) error = %v", err)
	}
	if !sem.Equal || len(sem.Differences) != 0 {
		t.Fatalf("expected semantically equal, got diffs: %+v", sem.Differences)
	}

	txt, err := Compare(left, right, false)
	if err != nil {
		t.Fatalf("Compare(textual) error = %v", err)
	}
	if txt.Equal {
		t.Fatalf("expected textual diff when key order differs")
	}

	diffRes, err := Compare(`{"a":1,"b":2}`, `{"a":1,"b":3,"c":4}`, true)
	if err != nil {
		t.Fatalf("Compare(diff) error = %v", err)
	}
	if diffRes.Equal || len(diffRes.Differences) != 2 {
		t.Fatalf("expected 2 semantic diffs, got %+v", diffRes.Differences)
	}
}

func TestSortKeys(t *testing.T) {
	in := `{"z":1,"a":{"d":4,"b":2}}`
	asc, err := SortKeys(in, false, "2")
	if err != nil {
		t.Fatalf("SortKeys(asc) error = %v", err)
	}
	if strings.Index(asc, `"a"`) > strings.Index(asc, `"z"`) || strings.Index(asc, `"b"`) > strings.Index(asc, `"d"`) {
		t.Fatalf("expected ascending recursive sort, got:\n%s", asc)
	}

	desc, err := SortKeys(in, true, "2")
	if err != nil {
		t.Fatalf("SortKeys(desc) error = %v", err)
	}
	if strings.Index(desc, `"z"`) > strings.Index(desc, `"a"`) || strings.Index(desc, `"d"`) > strings.Index(desc, `"b"`) {
		t.Fatalf("expected descending recursive sort, got:\n%s", desc)
	}
}

func TestQueryJSONPath(t *testing.T) {
	doc := `{"items":[{"name":"Latte","price":5.5},{"name":"Muffin","price":3.5}]}`
	out, count, err := QueryJSONPath(doc, "$.items[*].name", "2")
	if err != nil {
		t.Fatalf("QueryJSONPath error = %v", err)
	}
	if count != 2 || !strings.Contains(out, `"Latte"`) || !strings.Contains(out, `"Muffin"`) {
		t.Fatalf("unexpected query result: count=%d out=%s", count, out)
	}
}

func TestComputeStats(t *testing.T) {
	doc := `{"a":[1,true,null,{"b":"hi"}]}`
	st, err := ComputeStats(doc)
	if err != nil {
		t.Fatalf("ComputeStats error = %v", err)
	}
	if st.Objects != 2 || st.Arrays != 1 || st.Keys != 2 || st.Values != 4 || st.MaxDepth != 3 {
		t.Fatalf("unexpected stats: %+v", st)
	}
}

func TestStringifyAndUnescape(t *testing.T) {
	src := `{"hello": "world", "n": 1}`
	esc, err := Stringify(src)
	if err != nil {
		t.Fatalf("Stringify error = %v", err)
	}
	if !strings.HasPrefix(esc, `"`) || !strings.Contains(esc, `\"hello\"`) {
		t.Fatalf("unexpected stringified output: %s", esc)
	}
	back, err := Unescape(esc, "2")
	if err != nil {
		t.Fatalf("Unescape error = %v", err)
	}
	if !strings.Contains(back, `"hello": "world"`) {
		t.Fatalf("unexpected unescaped output: %s", back)
	}
}

func TestJSON5AndJSONC(t *testing.T) {
	src := `{
		// line comment
		unquoted: 'single',
		hex: 0x10,
		half: .5,
		whole: 5.,
		pos: +3,
		arr: [1, 2,], /* block comment */
	}`
	out, err := ParseJSON5OrJSONC(src, "json", "2")
	if err != nil {
		t.Fatalf("ParseJSON5OrJSONC error = %v", err)
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(out), &m); err != nil {
		t.Fatalf("output not valid JSON: %v\n%s", err, out)
	}
	if m["unquoted"] != "single" || m["hex"].(float64) != 16 || m["half"].(float64) != 0.5 || m["whole"].(float64) != 5 || m["pos"].(float64) != 3 {
		t.Fatalf("unexpected parsed JSON5 map: %+v", m)
	}

	as5, err := ParseJSON5OrJSONC(out, "json5", "2")
	if err != nil || !strings.Contains(as5, "unquoted:") {
		t.Fatalf("expected JSON5 unquoted keys, got err=%v out=%s", err, as5)
	}
}

func TestParseCurl(t *testing.T) {
	cmd := `curl -X POST https://api.example.com/v1/orders \
		-H 'Content-Type: application/json' \
		-H 'X-Test: 123' \
		-d '{"merchant":"Cafe","total":12.5}'`
	res, err := ParseCurl(cmd, "2")
	if err != nil {
		t.Fatalf("ParseCurl error = %v", err)
	}
	if res.Method != "POST" || res.URL != "https://api.example.com/v1/orders" || res.Headers["X-Test"] != "123" {
		t.Fatalf("unexpected curl metadata: %+v", res)
	}
	if !strings.Contains(res.FormattedBody, `"merchant": "Cafe"`) {
		t.Fatalf("unexpected formatted body: %s", res.FormattedBody)
	}
}

func TestInferJSONSchema_ValidatesSource(t *testing.T) {
	sample := `{"id":1,"email":"ada@example.com","date":"2026-12-18","items":[{"name":"Book","price":19.99},{"name":"Pen","price":2}]}`
	schJSON, err := InferJSONSchema(sample, "Order", "2")
	if err != nil {
		t.Fatalf("InferJSONSchema error = %v", err)
	}
	compiled, err := schema.Compile(schJSON)
	if err != nil {
		t.Fatalf("inferred schema failed to compile: %v\n%s", err, schJSON)
	}
	var sampleVal any
	_ = json.Unmarshal([]byte(sample), &sampleVal)
	if errs := compiled.Validate(sampleVal); len(errs) > 0 {
		t.Fatalf("sample failed validation against its own inferred schema: %+v\nschema:\n%s", errs, schJSON)
	}
}

func TestJSONToGoStruct(t *testing.T) {
	sample := `{"user_id":42,"api_url":"https://example.com","items":[{"title":"Go","price":9.99}]}`
	code, err := JSONToGoStruct(sample, "Order", true)
	if err != nil {
		t.Fatalf("JSONToGoStruct error = %v", err)
	}
	for _, want := range []string{
		"type Order struct {",
		"UserID int64 `json:\"user_id,omitempty\"`",
		"APIURL string `json:\"api_url,omitempty\"`",
		"Items []Item `json:\"items,omitempty\"`",
		"type Item struct {",
	} {
		if !strings.Contains(code, want) {
			t.Errorf("expected %q in generated Go struct:\n%s", want, code)
		}
	}
}

func TestSSRFGuard(t *testing.T) {
	blockedURLs := []string{
		"http://127.0.0.1/secret",
		"http://localhost:8080/healthz",
		"http://[::1]/admin",
		"http://10.0.0.1/internal",
		"http://172.16.5.10/api",
		"http://192.168.1.1/router",
		"http://169.254.169.254/latest/meta-data/",
		"http://100.64.0.1/cgnat",
		"file:///etc/passwd",
		"ftp://example.com/data.json",
	}

	for _, u := range blockedURLs {
		t.Run(u, func(t *testing.T) {
			_, err := FetchURL(context.Background(), u, 1024)
			if err == nil {
				t.Fatalf("expected SSRF error for %q, got nil", u)
			}
			if !errors.Is(err, ErrSSRFBlocked) {
				t.Fatalf("expected ErrSSRFBlocked for %q, got %v", u, err)
			}
		})
	}

	// Verify public IPs are NOT blocked by IsBlockedIP
	for _, ipStr := range []string{"8.8.8.8", "1.1.1.1", "93.184.216.34", "2606:2800:220:1:248:1893:25c8:1946"} {
		if IsBlockedIP(net.ParseIP(ipStr)) {
			t.Errorf("public IP %s was unexpectedly blocked", ipStr)
		}
	}
}
