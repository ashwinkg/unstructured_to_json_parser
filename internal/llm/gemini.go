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

// GeminiConfig configures the Google Gemini / Antigravity API adapter.
type GeminiConfig struct {
	APIKey      string
	BaseURL     string
	Model       string
	Timeout     time.Duration
	MaxRetries  int
	BaseBackoff time.Duration
	HTTPClient  *http.Client
}

// GeminiProvider calls Google's Gemini / Antigravity generateContent REST API
// with native structured JSON Schema enforcement (responseJsonSchema).
type GeminiProvider struct {
	cfg    GeminiConfig
	client *http.Client
}

func NewGeminiProvider(cfg GeminiConfig) *GeminiProvider {
	if cfg.BaseURL == "" {
		cfg.BaseURL = "https://generativelanguage.googleapis.com/v1beta"
	}
	cfg.BaseURL = strings.TrimRight(cfg.BaseURL, "/")
	if cfg.Model == "" {
		cfg.Model = "gemini-2.5-flash"
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = 60 * time.Second
	}
	client := cfg.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: cfg.Timeout}
	}
	return &GeminiProvider{cfg: cfg, client: client}
}

func (p *GeminiProvider) Name() string { return "gemini" }

func (p *GeminiProvider) Extract(ctx context.Context, req ExtractRequest) (ExtractResult, error) {
	model := strings.TrimSpace(req.Model)
	if model == "" {
		model = p.cfg.Model
	}
	endpoint := fmt.Sprintf("%s/models/%s:generateContent", p.cfg.BaseURL, model)
	headers := map[string]string{
		"x-goog-api-key": p.cfg.APIKey,
	}

	// 1. Try native structured output using responseJsonSchema + temperature 0.
	nativePayload := buildGeminiPayload(req.SystemPrompt, req.UserPrompt, req.Schema)
	respBytes, _, err := doJSONWithRetry(ctx, p.client, p.cfg.MaxRetries, p.cfg.BaseBackoff, endpoint, headers, nativePayload)
	usedNative := true

	if err != nil {
		var statusErr *httpStatusError
		if errors.As(err, &statusErr) && statusErr.StatusCode == http.StatusBadRequest && req.Schema != nil {
			// Fallback: prompt-embedded JSON Schema with responseMimeType: application/json.
			fallbackSystem := promptWithEmbeddedSchema(req.SystemPrompt, req.SchemaJSON)
			fallbackPayload := buildGeminiPayload(fallbackSystem, req.UserPrompt, nil)
			respBytes, _, err = doJSONWithRetry(ctx, p.client, p.cfg.MaxRetries, p.cfg.BaseBackoff, endpoint, headers, fallbackPayload)
			usedNative = false
		}
		if err != nil {
			return ExtractResult{}, fmt.Errorf("gemini extract failed: %w", err)
		}
	}

	return parseGeminiResponse(respBytes, model, usedNative)
}

func buildGeminiPayload(systemPrompt, userPrompt string, schemaMap map[string]any) map[string]any {
	genCfg := map[string]any{
		"temperature":      0,
		"responseMimeType": "application/json",
	}
	if schemaMap != nil {
		genCfg["responseJsonSchema"] = sanitizeGeminiSchema(schemaMap)
	}

	return map[string]any{
		"systemInstruction": map[string]any{
			"parts": []map[string]string{{"text": systemPrompt}},
		},
		"contents": []map[string]any{
			{
				"role":  "user",
				"parts": []map[string]string{{"text": userPrompt}},
			},
		},
		"generationConfig": genCfg,
	}
}

// sanitizeGeminiSchema removes top-level meta keywords ($schema, $id) that some
// Gemini API versions reject inside responseJsonSchema while preserving all constraints.
func sanitizeGeminiSchema(src map[string]any) map[string]any {
	out := make(map[string]any, len(src))
	for k, v := range src {
		if k == "$schema" || k == "$id" {
			continue
		}
		out[k] = v
	}
	return out
}

func parseGeminiResponse(raw []byte, model string, usedNative bool) (ExtractResult, error) {
	var parsed struct {
		Candidates []struct {
			Content struct {
				Parts []struct {
					Text string `json:"text"`
				} `json:"parts"`
			} `json:"content"`
		} `json:"candidates"`
		UsageMetadata struct {
			PromptTokenCount     int `json:"promptTokenCount"`
			CandidatesTokenCount int `json:"candidatesTokenCount"`
			TotalTokenCount      int `json:"totalTokenCount"`
		} `json:"usageMetadata"`
	}

	if err := json.Unmarshal(raw, &parsed); err != nil {
		return ExtractResult{}, fmt.Errorf("decode gemini response: %w", err)
	}
	if len(parsed.Candidates) == 0 || len(parsed.Candidates[0].Content.Parts) == 0 {
		return ExtractResult{}, fmt.Errorf("gemini returned no content candidates")
	}

	var text strings.Builder
	for _, part := range parsed.Candidates[0].Content.Parts {
		text.WriteString(part.Text)
	}

	return ExtractResult{
		RawText:          text.String(),
		Provider:         "gemini",
		Model:            model,
		UsedNativeSchema: usedNative,
		Usage: Usage{
			PromptTokens:     parsed.UsageMetadata.PromptTokenCount,
			CompletionTokens: parsed.UsageMetadata.CandidatesTokenCount,
			TotalTokens:      parsed.UsageMetadata.TotalTokenCount,
		},
	}, nil
}
