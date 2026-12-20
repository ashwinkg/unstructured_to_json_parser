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
	"unstructured_to_json_parser/internal/handlers"
)

func newTestServer() http.Handler {
	cfg := config.Load()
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
