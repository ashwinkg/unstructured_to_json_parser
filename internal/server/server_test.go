package server

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"unstructured_to_json_parser/internal/config"
	"unstructured_to_json_parser/internal/extract"
	"unstructured_to_json_parser/internal/handlers"
	"unstructured_to_json_parser/internal/llm"
)

func newTestServer() http.Handler {
	cfg := config.Load()
	cfg.DBPath = ":memory:"
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	return New(cfg, logger)
}

func getCSRFCookie(t *testing.T, srv http.Handler) *http.Cookie {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET / status = %d, want 200", rec.Code)
	}
	for _, c := range rec.Result().Cookies() {
		if c.Name == csrfCookieName {
			return c
		}
	}
	t.Fatalf("expected %s cookie on GET /", csrfCookieName)
	return nil
}

func TestHomeAndSecurityHeaders(t *testing.T) {
	srv := newTestServer()
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("GET / status = %d, want 200", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "JSONForge") {
		t.Fatalf("expected JSONForge in HTML body")
	}
	if csp := rec.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "default-src 'self'") {
		t.Fatalf("expected strict CSP header, got %q", csp)
	}
	if rec.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("expected nosniff header")
	}
}

func TestCSRFProtection(t *testing.T) {
	srv := newTestServer()

	// POST without CSRF cookie/header must be rejected with 403.
	req := httptest.NewRequest(http.MethodPost, "/api/toolkit/validate", strings.NewReader(`{"input":"{}"}`))
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("POST without CSRF status = %d, want 403", rec.Code)
	}
}

func TestToolkitEndpoints(t *testing.T) {
	srv := newTestServer()
	csrf := getCSRFCookie(t, srv)

	postJSON := func(path string, payload handlers.ToolkitRequest) handlers.ToolkitResponse {
		t.Helper()
		b, _ := json.Marshal(payload)
		req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(b))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set(csrfHeaderName, csrf.Value)
		req.AddCookie(csrf)
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("POST %s status = %d, want 200 (body=%s)", path, rec.Code, rec.Body.String())
		}
		var resp handlers.ToolkitResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatalf("decode response: %v", err)
		}
		return resp
	}

	// Format
	fmtResp := postJSON("/api/toolkit/format", handlers.ToolkitRequest{Input: `{"a":1}`, Indent: "4"})
	if !fmtResp.Valid || !strings.Contains(fmtResp.Output, "    \"a\": 1") {
		t.Fatalf("unexpected format response: %+v", fmtResp)
	}

	// Minify
	minResp := postJSON("/api/toolkit/minify", handlers.ToolkitRequest{Input: "{\n  \"a\": 1\n}"})
	if !minResp.Valid || minResp.Output != `{"a":1}` {
		t.Fatalf("unexpected minify response: %+v", minResp)
	}

	// Validate invalid
	valResp := postJSON("/api/toolkit/validate", handlers.ToolkitRequest{Input: "{\n  \"a\": 1,\n}"})
	if valResp.Valid || valResp.Line != 3 || valResp.Hint == "" {
		t.Fatalf("unexpected validate error response: %+v", valResp)
	}

	// Fix
	fixResp := postJSON("/api/toolkit/fix", handlers.ToolkitRequest{Input: "{a: 'hello',}", Indent: "2"})
	if !fixResp.Valid || !strings.Contains(fixResp.Output, `"a": "hello"`) || len(fixResp.Fixes) == 0 {
		t.Fatalf("unexpected fix response: %+v", fixResp)
	}
}

func TestEmbeddedStaticAssets(t *testing.T) {
	srv := newTestServer()
	for _, path := range []string{
		"/static/css/app.css",
		"/static/js/app.js",
		"/static/js/vendor/codemirror.bundle.js",
		"/static/js/vendor/htmx.min.js",
		"/static/js/vendor/alpine.min.js",
	} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK || rec.Body.Len() == 0 {
			t.Errorf("GET %s = %d (len=%d), want 200 non-empty", path, rec.Code, rec.Body.Len())
		}
	}
}

func TestConvertEndpoints(t *testing.T) {
	srv := newTestServer()
	csrf := getCSRFCookie(t, srv)

	// Converters page renders
	pageReq := httptest.NewRequest(http.MethodGet, "/converters", nil)
	pageRec := httptest.NewRecorder()
	srv.ServeHTTP(pageRec, pageReq)
	if pageRec.Code != http.StatusOK || !strings.Contains(pageRec.Body.String(), "JSON → YAML") {
		t.Fatalf("GET /converters status=%d, expected converter UI", pageRec.Code)
	}

	b, _ := json.Marshal(handlers.ConvertRequest{
		Input:      `[{"a":1,"nested":{"b":"hi"}}]`,
		Mode:       "json-to-csv",
		FlattenSep: ".",
	})
	req := httptest.NewRequest(http.MethodPost, "/api/convert", bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(csrfHeaderName, csrf.Value)
	req.AddCookie(csrf)
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/convert status=%d, want 200", rec.Code)
	}
	var resp handlers.ConvertResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode convert response: %v", err)
	}
	if !resp.Valid || !strings.Contains(resp.Output, "a,nested.b") {
		t.Fatalf("unexpected convert response: %+v", resp)
	}
}

func TestAIExtractAndBatchSSEEndpoints(t *testing.T) {
	cfg := config.Load()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	validReceipt := `{"merchant":"Cafe","line_items":[{"description":"Latte","total":5.5}],"tax":null,"total":5.5,"currency":"USD"}`

	srv := NewWithOptions(cfg, logger, Options{
		ProviderFactory: func(name string) (llm.Provider, error) {
			return llm.NewFakeProvider(
				llm.FakeResponse{RawText: validReceipt},
				llm.FakeResponse{RawText: validReceipt},
			), nil
		},
	})
	csrf := getCSRFCookie(t, srv)

	// Pages render
	for _, p := range []string{"/ai", "/batch", "/api/schemas", "/api/extract/providers"} {
		req := httptest.NewRequest(http.MethodGet, p, nil)
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s = %d, want 200", p, rec.Code)
		}
	}

	// Single extraction
	singleBody, _ := json.Marshal(handlers.ExtractAPIRequest{
		Text:     "Cafe Latte 5.50 USD",
		SchemaID: "receipt",
		Strict:   true,
	})
	req := httptest.NewRequest(http.MethodPost, "/api/extract", bytes.NewReader(singleBody))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(csrfHeaderName, csrf.Value)
	req.AddCookie(csrf)
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/extract = %d (body=%s)", rec.Code, rec.Body.String())
	}
	var extResp extract.Response
	if err := json.Unmarshal(rec.Body.Bytes(), &extResp); err != nil {
		t.Fatalf("decode extract response: %v", err)
	}
	if extResp.Status != "valid" {
		t.Fatalf("expected status=valid, got %q", extResp.Status)
	}

	// Batch SSE
	batchBody, _ := json.Marshal(handlers.BatchAPIRequest{
		RawText:   "Cafe 1\n---\nCafe 2",
		Delimiter: "---",
		SchemaID:  "receipt",
		Strict:    true,
	})
	breq := httptest.NewRequest(http.MethodPost, "/api/extract/batch", bytes.NewReader(batchBody))
	breq.Header.Set("Content-Type", "application/json")
	breq.Header.Set(csrfHeaderName, csrf.Value)
	breq.AddCookie(csrf)
	brec := httptest.NewRecorder()
	srv.ServeHTTP(brec, breq)
	if brec.Code != http.StatusOK {
		t.Fatalf("POST /api/extract/batch = %d (body=%s)", brec.Code, brec.Body.String())
	}
	if !strings.Contains(brec.Header().Get("Content-Type"), "text/event-stream") {
		t.Fatalf("expected text/event-stream, got %q", brec.Header().Get("Content-Type"))
	}
	bodyStr := brec.Body.String()
	if !strings.Contains(bodyStr, "event: start") || !strings.Contains(bodyStr, "event: item") || !strings.Contains(bodyStr, "event: done") {
		t.Fatalf("expected start/item/done SSE events, got:\n%s", bodyStr)
	}
}

func TestToolsAndSSRFEndpoints(t *testing.T) {
	srv := newTestServer()
	csrf := getCSRFCookie(t, srv)

	// /tools page renders
	pageReq := httptest.NewRequest(http.MethodGet, "/tools", nil)
	pageRec := httptest.NewRecorder()
	srv.ServeHTTP(pageRec, pageReq)
	if pageRec.Code != http.StatusOK {
		t.Fatalf("GET /tools = %d, want 200", pageRec.Code)
	}

	// SSRF guard blocks loopback via HTTP endpoint
	ssrfReq := httptest.NewRequest(http.MethodGet, "/api/toolkit/fetch-url?url=http://127.0.0.1:8080/healthz", nil)
	ssrfRec := httptest.NewRecorder()
	srv.ServeHTTP(ssrfRec, ssrfReq)
	if ssrfRec.Code != http.StatusBadRequest || !strings.Contains(ssrfRec.Body.String(), "SSRF") {
		t.Fatalf("expected 400 SSRF block, got %d body=%s", ssrfRec.Code, ssrfRec.Body.String())
	}

	// JSON -> Go struct endpoint
	req := httptest.NewRequest(http.MethodPost, "/api/tools/to-go", strings.NewReader(`{"input":"{\"id\":1,\"name\":\"Go\"}","root_name":"Lang","omitempty":true}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(csrfHeaderName, csrf.Value)
	req.AddCookie(csrf)
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "type Lang struct") {
		t.Fatalf("POST /api/tools/to-go = %d body=%s", rec.Code, rec.Body.String())
	}
}

func TestShareEndpoints(t *testing.T) {
	srv := newTestServer()
	csrf := getCSRFCookie(t, srv)

	saveBody := `{"title":"Demo","tags":["go","json"],"description":"Test snippet","expiry":"24h","content":"{\"ok\":true}"}`
	req := httptest.NewRequest(http.MethodPost, "/api/share", strings.NewReader(saveBody))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(csrfHeaderName, csrf.Value)
	req.AddCookie(csrf)
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST /api/share = %d body=%s", rec.Code, rec.Body.String())
	}

	var saveResp struct {
		Valid bool   `json:"valid"`
		ID    string `json:"id"`
		URL   string `json:"url"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &saveResp); err != nil || !saveResp.Valid || saveResp.ID == "" {
		t.Fatalf("unexpected share response: %s", rec.Body.String())
	}

	// View HTML page /s/{id}
	viewReq := httptest.NewRequest(http.MethodGet, saveResp.URL, nil)
	viewRec := httptest.NewRecorder()
	srv.ServeHTTP(viewRec, viewReq)
	if viewRec.Code != http.StatusOK || !strings.Contains(viewRec.Body.String(), "Demo") || !strings.Contains(viewRec.Body.String(), "Public Snippet") {
		t.Fatalf("GET %s = %d", saveResp.URL, viewRec.Code)
	}

	// Missing snippet returns 404
	missReq := httptest.NewRequest(http.MethodGet, "/s/nonexistent", nil)
	missRec := httptest.NewRecorder()
	srv.ServeHTTP(missRec, missReq)
	if missRec.Code != http.StatusNotFound {
		t.Fatalf("GET /s/nonexistent = %d, want 404", missRec.Code)
	}
}
