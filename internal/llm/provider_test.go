package llm

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestGeminiProvider_NativeAndRetry(t *testing.T) {
	var attempts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-goog-api-key") != "test-key" {
			t.Errorf("missing x-goog-api-key header")
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		genCfg := body["generationConfig"].(map[string]any)
		if genCfg["temperature"].(float64) != 0 {
			t.Errorf("expected temperature 0, got %v", genCfg["temperature"])
		}
		if genCfg["responseMimeType"] != "application/json" {
			t.Errorf("expected responseMimeType application/json")
		}
		if _, ok := genCfg["responseJsonSchema"]; !ok {
			t.Errorf("expected responseJsonSchema in native request")
		}

		if attempts.Add(1) == 1 {
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"error":"rate limited"}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"candidates":[{"content":{"parts":[{"text":"{\"ok\":true}"}]}}],"usageMetadata":{"promptTokenCount":10,"candidatesTokenCount":5,"totalTokenCount":15}}`))
	}))
	defer srv.Close()

	p := NewGeminiProvider(GeminiConfig{
		APIKey:      "test-key",
		BaseURL:     srv.URL,
		Model:       "gemini-2.5-flash",
		MaxRetries:  2,
		BaseBackoff: 5 * time.Millisecond,
	})

	res, err := p.Extract(context.Background(), ExtractRequest{
		SystemPrompt: "Extract",
		UserPrompt:   "Input",
		Schema:       map[string]any{"type": "object"},
		SchemaJSON:   `{"type":"object"}`,
	})
	if err != nil {
		t.Fatalf("Gemini Extract failed: %v", err)
	}
	if attempts.Load() != 2 {
		t.Errorf("expected 2 attempts (1 retry on 429), got %d", attempts.Load())
	}
	if res.RawText != `{"ok":true}` || !res.UsedNativeSchema || res.Usage.TotalTokens != 15 {
		t.Fatalf("unexpected Gemini result: %+v", res)
	}
}

func TestOpenAIProvider_NativeSchema(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer sk-test" {
			t.Errorf("expected Bearer token")
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		rf := body["response_format"].(map[string]any)
		if rf["type"] != "json_schema" {
			t.Errorf("expected response_format.type=json_schema, got %v", rf["type"])
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"{\"a\":1}"}}],"usage":{"prompt_tokens":8,"completion_tokens":3,"total_tokens":11}}`))
	}))
	defer srv.Close()

	p := NewOpenAIProvider(OpenAIConfig{
		APIKey:  "sk-test",
		BaseURL: srv.URL,
		Model:   "gpt-4o-mini",
	})
	res, err := p.Extract(context.Background(), ExtractRequest{
		SystemPrompt: "Extract",
		UserPrompt:   "Input",
		Schema:       map[string]any{"type": "object"},
		SchemaJSON:   `{"type":"object"}`,
	})
	if err != nil {
		t.Fatalf("OpenAI Extract failed: %v", err)
	}
	if res.RawText != `{"a":1}` || !res.UsedNativeSchema {
		t.Fatalf("unexpected OpenAI result: %+v", res)
	}
}

func TestOllamaProvider_NativeFormatAndFallback(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		if calls.Add(1) == 1 {
			// Simulate older Ollama rejecting schema object in format
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":"invalid format"}`))
			return
		}
		if body["format"] != "json" {
			t.Errorf("expected fallback format=\"json\", got %v", body["format"])
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"message":{"content":"{\"fallback\":true}"}}`))
	}))
	defer srv.Close()

	p := NewOllamaProvider(OllamaConfig{
		BaseURL: srv.URL,
		Model:   "llama3.1",
	})
	res, err := p.Extract(context.Background(), ExtractRequest{
		SystemPrompt: "Extract",
		UserPrompt:   "Input",
		Schema:       map[string]any{"type": "object"},
		SchemaJSON:   `{"type":"object"}`,
	})
	if err != nil {
		t.Fatalf("Ollama Extract failed: %v", err)
	}
	if res.RawText != `{"fallback":true}` || res.UsedNativeSchema {
		t.Fatalf("unexpected Ollama fallback result: %+v", res)
	}
}
