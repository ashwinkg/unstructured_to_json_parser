package llm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
)

// OllamaConfig configures the local Ollama adapter.
type OllamaConfig struct {
	BaseURL     string
	Model       string
	Timeout     time.Duration
	MaxRetries  int
	BaseBackoff time.Duration
	HTTPClient  *http.Client
}

// OllamaProvider calls a local Ollama /api/chat endpoint using the native
// format parameter with the user's JSON Schema and temperature 0.
type OllamaProvider struct {
	cfg    OllamaConfig
	client *http.Client
}

func NewOllamaProvider(cfg OllamaConfig) *OllamaProvider {
	if cfg.BaseURL == "" {
		cfg.BaseURL = "http://localhost:11434"
	}
	cfg.BaseURL = strings.TrimRight(cfg.BaseURL, "/")
	if cfg.Model == "" {
		cfg.Model = "llama3.1"
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = 120 * time.Second
	}
	client := cfg.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: cfg.Timeout}
	}
	return &OllamaProvider{cfg: cfg, client: client}
}

func (p *OllamaProvider) Name() string { return "ollama" }

func (p *OllamaProvider) Extract(ctx context.Context, req ExtractRequest) (ExtractResult, error) {
	model := strings.TrimSpace(req.Model)
	if model == "" {
		model = p.cfg.Model
	}
	endpoint := p.cfg.BaseURL + "/api/chat"

	nativePayload := buildOllamaPayload(model, req.SystemPrompt, req.UserPrompt, req.Schema)
	respBytes, _, err := doJSONWithRetry(ctx, p.client, p.cfg.MaxRetries, p.cfg.BaseBackoff, endpoint, nil, nativePayload)
	usedNative := true

	if err != nil {
		var statusErr *httpStatusError
		if errors.As(err, &statusErr) && statusErr.StatusCode == http.StatusBadRequest && req.Schema != nil {
			fallbackSystem := promptWithEmbeddedSchema(req.SystemPrompt, req.SchemaJSON)
			fallbackPayload := buildOllamaPayload(model, fallbackSystem, req.UserPrompt, "json")
			respBytes, _, err = doJSONWithRetry(ctx, p.client, p.cfg.MaxRetries, p.cfg.BaseBackoff, endpoint, nil, fallbackPayload)
			usedNative = false
		}
		if err != nil {
			return ExtractResult{}, fmt.Errorf("ollama extract failed: %w", err)
		}
	}

	return parseOllamaResponse(respBytes, model, usedNative)
}

func buildOllamaPayload(model, systemPrompt, userPrompt string, format any) map[string]any {
	payload := map[string]any{
		"model":  model,
		"stream": false,
		"options": map[string]any{
			"temperature": 0,
		},
		"messages": []map[string]string{
			{"role": "system", "content": systemPrompt},
			{"role": "user", "content": userPrompt},
		},
	}
	if format != nil {
		payload["format"] = format
	}
	return payload
}

func parseOllamaResponse(raw []byte, model string, usedNative bool) (ExtractResult, error) {
	var parsed struct {
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
		PromptEvalCount int `json:"prompt_eval_count"`
		EvalCount       int `json:"eval_count"`
	}

	if err := json.Unmarshal(raw, &parsed); err != nil {
		return ExtractResult{}, fmt.Errorf("decode ollama response: %w", err)
	}

	return ExtractResult{
		RawText:          parsed.Message.Content,
		Provider:         "ollama",
		Model:            model,
		UsedNativeSchema: usedNative,
		Usage: Usage{
			PromptTokens:     parsed.PromptEvalCount,
			CompletionTokens: parsed.EvalCount,
			TotalTokens:      parsed.PromptEvalCount + parsed.EvalCount,
		},
	}, nil
}
