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

// OpenAIConfig configures the OpenAI-compatible chat completions adapter.
type OpenAIConfig struct {
	APIKey      string
	BaseURL     string
	Model       string
	Timeout     time.Duration
	MaxRetries  int
	BaseBackoff time.Duration
	HTTPClient  *http.Client
}

// OpenAIProvider calls OpenAI-compatible /chat/completions endpoints with
// response_format: json_schema (strict: true) and temperature 0.
type OpenAIProvider struct {
	cfg    OpenAIConfig
	client *http.Client
}

func NewOpenAIProvider(cfg OpenAIConfig) *OpenAIProvider {
	if cfg.BaseURL == "" {
		cfg.BaseURL = "https://api.openai.com/v1"
	}
	cfg.BaseURL = strings.TrimRight(cfg.BaseURL, "/")
	if cfg.Model == "" {
		cfg.Model = "gpt-4o-mini"
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = 60 * time.Second
	}
	client := cfg.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: cfg.Timeout}
	}
	return &OpenAIProvider{cfg: cfg, client: client}
}

func (p *OpenAIProvider) Name() string { return "openai" }

func (p *OpenAIProvider) Extract(ctx context.Context, req ExtractRequest) (ExtractResult, error) {
	model := strings.TrimSpace(req.Model)
	if model == "" {
		model = p.cfg.Model
	}
	endpoint := p.cfg.BaseURL + "/chat/completions"
	headers := map[string]string{
		"Authorization": "Bearer " + p.cfg.APIKey,
	}

	nativePayload := buildOpenAIPayload(model, req.SystemPrompt, req.UserPrompt, req.Schema)
	respBytes, _, err := doJSONWithRetry(ctx, p.client, p.cfg.MaxRetries, p.cfg.BaseBackoff, endpoint, headers, nativePayload)
	usedNative := true

	if err != nil {
		var statusErr *httpStatusError
		if errors.As(err, &statusErr) && statusErr.StatusCode == http.StatusBadRequest && req.Schema != nil {
			fallbackSystem := promptWithEmbeddedSchema(req.SystemPrompt, req.SchemaJSON)
			fallbackPayload := buildOpenAIPayload(model, fallbackSystem, req.UserPrompt, nil)
			respBytes, _, err = doJSONWithRetry(ctx, p.client, p.cfg.MaxRetries, p.cfg.BaseBackoff, endpoint, headers, fallbackPayload)
			usedNative = false
		}
		if err != nil {
			return ExtractResult{}, fmt.Errorf("openai extract failed: %w", err)
		}
	}

	return parseOpenAIResponse(respBytes, model, usedNative)
}

func buildOpenAIPayload(model, systemPrompt, userPrompt string, schemaMap map[string]any) map[string]any {
	payload := map[string]any{
		"model":       model,
		"temperature": 0,
		"messages": []map[string]string{
			{"role": "system", "content": systemPrompt},
			{"role": "user", "content": userPrompt},
		},
	}
	if schemaMap != nil {
		payload["response_format"] = map[string]any{
			"type": "json_schema",
			"json_schema": map[string]any{
				"name":   "jsonforge_extraction",
				"strict": true,
				"schema": schemaMap,
			},
		}
	}
	return payload
}

func parseOpenAIResponse(raw []byte, model string, usedNative bool) (ExtractResult, error) {
	var parsed struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
		Usage struct {
			PromptTokens     int `json:"prompt_tokens"`
			CompletionTokens int `json:"completion_tokens"`
			TotalTokens      int `json:"total_tokens"`
		} `json:"usage"`
	}

	if err := json.Unmarshal(raw, &parsed); err != nil {
		return ExtractResult{}, fmt.Errorf("decode openai response: %w", err)
	}
	if len(parsed.Choices) == 0 {
		return ExtractResult{}, fmt.Errorf("openai returned no choices")
	}

	return ExtractResult{
		RawText:          parsed.Choices[0].Message.Content,
		Provider:         "openai",
		Model:            model,
		UsedNativeSchema: usedNative,
		Usage: Usage{
			PromptTokens:     parsed.Usage.PromptTokens,
			CompletionTokens: parsed.Usage.CompletionTokens,
			TotalTokens:      parsed.Usage.TotalTokens,
		},
	}, nil
}
