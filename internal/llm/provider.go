package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"strings"
	"time"

	"unstructured_to_json_parser/internal/config"
)

// ErrProviderNotConfigured is returned when an API key or endpoint is missing.
var ErrProviderNotConfigured = errors.New("LLM provider is not configured")

// ExtractRequest carries the zero-shot prompt and schema for a single LLM extraction call.
type ExtractRequest struct {
	SystemPrompt string
	UserPrompt   string
	Schema       map[string]any // Target JSON Schema (or wrapped schema when confidence is enabled)
	SchemaJSON   string         // Raw JSON Schema string for fallback prompting
	Model        string         // Optional model override
}

// Usage tracks token usage when reported by the provider.
type Usage struct {
	PromptTokens     int `json:"prompt_tokens,omitempty"`
	CompletionTokens int `json:"completion_tokens,omitempty"`
	TotalTokens      int `json:"total_tokens,omitempty"`
}

// ExtractResult holds the raw model output and call metadata.
type ExtractResult struct {
	RawText          string `json:"raw_text"`
	Provider         string `json:"provider"`
	Model            string `json:"model"`
	UsedNativeSchema bool   `json:"used_native_schema"`
	Usage            Usage  `json:"usage,omitempty"`
}

// Provider is the unified interface implemented by all LLM adapters.
type Provider interface {
	Name() string
	Extract(ctx context.Context, req ExtractRequest) (ExtractResult, error)
}

// NewProvider constructs the requested provider ("gemini", "openai", "ollama") from config.
func NewProvider(cfg config.Config, name string) (Provider, error) {
	if strings.TrimSpace(name) == "" {
		name = cfg.DefaultProvider
	}
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "gemini", "antigravity", "google":
		if strings.TrimSpace(cfg.GeminiAPIKey) == "" {
			return nil, fmt.Errorf("%w: set GEMINI_API_KEY (or ANTIGRAVITY_API_KEY) in the server environment", ErrProviderNotConfigured)
		}
		return NewGeminiProvider(GeminiConfig{
			APIKey:     cfg.GeminiAPIKey,
			BaseURL:    cfg.GeminiBaseURL,
			Model:      cfg.GeminiModel,
			Timeout:    cfg.LLMTimeout,
			MaxRetries: cfg.LLMMaxRetries,
		}), nil
	case "openai":
		if strings.TrimSpace(cfg.OpenAIAPIKey) == "" {
			return nil, fmt.Errorf("%w: set OPENAI_API_KEY in the server environment", ErrProviderNotConfigured)
		}
		return NewOpenAIProvider(OpenAIConfig{
			APIKey:     cfg.OpenAIAPIKey,
			BaseURL:    cfg.OpenAIBaseURL,
			Model:      cfg.OpenAIModel,
			Timeout:    cfg.LLMTimeout,
			MaxRetries: cfg.LLMMaxRetries,
		}), nil
	case "ollama":
		return NewOllamaProvider(OllamaConfig{
			BaseURL:    cfg.OllamaBaseURL,
			Model:      cfg.OllamaModel,
			Timeout:    cfg.LLMTimeout,
			MaxRetries: cfg.LLMMaxRetries,
		}), nil
	default:
		return nil, fmt.Errorf("unknown LLM provider %q (supported: gemini, openai, ollama)", name)
	}
}

type httpStatusError struct {
	StatusCode int
	Body       string
}

func (e *httpStatusError) Error() string {
	snippet := strings.TrimSpace(e.Body)
	if len(snippet) > 300 {
		snippet = snippet[:300] + "..."
	}
	return fmt.Sprintf("provider returned HTTP %d: %s", e.StatusCode, snippet)
}

func isRetryableStatus(code int) bool {
	return code == http.StatusTooManyRequests || code >= 500
}

func doJSONWithRetry(
	ctx context.Context,
	client *http.Client,
	maxRetries int,
	baseBackoff time.Duration,
	url string,
	headers map[string]string,
	payload any,
) ([]byte, int, error) {
	if maxRetries < 0 {
		maxRetries = 0
	}
	if baseBackoff <= 0 {
		baseBackoff = 500 * time.Millisecond
	}

	bodyBytes, err := json.Marshal(payload)
	if err != nil {
		return nil, 0, fmt.Errorf("marshal provider request: %w", err)
	}

	var lastErr error
	var lastStatus int

	for attempt := 0; attempt <= maxRetries; attempt++ {
		if attempt > 0 {
			wait := time.Duration(float64(baseBackoff) * math.Pow(2, float64(attempt-1)))
			if wait > 10*time.Second {
				wait = 10 * time.Second
			}
			select {
			case <-ctx.Done():
				return nil, 0, ctx.Err()
			case <-time.After(wait):
			}
		}

		req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(bodyBytes))
		if err != nil {
			return nil, 0, fmt.Errorf("create provider request: %w", err)
		}
		req.Header.Set("Content-Type", "application/json")
		for k, v := range headers {
			req.Header.Set(k, v)
		}

		resp, err := client.Do(req)
		if err != nil {
			lastErr = err
			if ctx.Err() != nil {
				return nil, 0, ctx.Err()
			}
			continue
		}

		respBytes, readErr := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
		_ = resp.Body.Close()
		lastStatus = resp.StatusCode

		if readErr != nil {
			lastErr = readErr
			continue
		}

		if resp.StatusCode >= 200 && resp.StatusCode < 300 {
			return respBytes, resp.StatusCode, nil
		}

		lastErr = &httpStatusError{StatusCode: resp.StatusCode, Body: string(respBytes)}
		if !isRetryableStatus(resp.StatusCode) {
			return respBytes, resp.StatusCode, lastErr
		}
	}

	if lastErr == nil {
		lastErr = fmt.Errorf("provider request failed after %d attempts", maxRetries+1)
	}
	return nil, lastStatus, lastErr
}

// promptWithEmbeddedSchema appends the JSON Schema to the system prompt for fallback mode.
func promptWithEmbeddedSchema(systemPrompt, schemaJSON string) string {
	return systemPrompt + "\n\nYou MUST output a single valid JSON object conforming strictly to this JSON Schema (output raw JSON only, no markdown fences or commentary):\n" + schemaJSON
}
