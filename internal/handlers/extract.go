package handlers

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

	"unstructured_to_json_parser/internal/config"
	"unstructured_to_json_parser/internal/extract"
	"unstructured_to_json_parser/internal/llm"
	"unstructured_to_json_parser/internal/schema"
)

// ProviderFactory builds an LLM provider by name (injectable for deterministic tests).
type ProviderFactory func(name string) (llm.Provider, error)

// ExtractHandler serves single and batch AI extraction endpoints, schema presets,
// provider status (without exposing secrets), and document text ingestion.
type ExtractHandler struct {
	cfg             config.Config
	registry        *schema.Registry
	providerFactory ProviderFactory
}

func NewExtractHandler(cfg config.Config, reg *schema.Registry, factory ProviderFactory) *ExtractHandler {
	if factory == nil {
		factory = func(name string) (llm.Provider, error) {
			return llm.NewProvider(cfg, name)
		}
	}
	return &ExtractHandler{
		cfg:             cfg,
		registry:        reg,
		providerFactory: factory,
	}
}

type ProviderInfo struct {
	ID           string `json:"id"`
	Label        string `json:"label"`
	DefaultModel string `json:"default_model"`
	Configured   bool   `json:"configured"`
}

func (h *ExtractHandler) ListSchemas(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"presets": h.registry.List(),
	})
}

func (h *ExtractHandler) ListProviders(w http.ResponseWriter, r *http.Request) {
	providers := []ProviderInfo{
		{
			ID:           "gemini",
			Label:        "Google Gemini / Antigravity API",
			DefaultModel: h.cfg.GeminiModel,
			Configured:   strings.TrimSpace(h.cfg.GeminiAPIKey) != "",
		},
		{
			ID:           "openai",
			Label:        "OpenAI-Compatible API",
			DefaultModel: h.cfg.OpenAIModel,
			Configured:   strings.TrimSpace(h.cfg.OpenAIAPIKey) != "",
		},
		{
			ID:           "ollama",
			Label:        "Ollama (Local)",
			DefaultModel: h.cfg.OllamaModel,
			Configured:   strings.TrimSpace(h.cfg.OllamaBaseURL) != "",
		},
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"default_provider": h.cfg.DefaultProvider,
		"providers":        providers,
		"max_input_bytes":  h.cfg.MaxInputBytes,
	})
}

func (h *ExtractHandler) IngestFile(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseMultipartForm(h.cfg.MaxBodyBytes); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"valid":   false,
			"message": "Failed to read uploaded file.",
			"hint":    "Upload a single .txt, .md, .html, .eml, or .pdf file under the size limit.",
		})
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"valid":   false,
			"message": "No file provided.",
			"hint":    "Choose a file using the upload picker or drag-and-drop it.",
		})
		return
	}
	defer func() { _ = file.Close() }()

	raw, err := io.ReadAll(io.LimitReader(file, h.cfg.MaxBodyBytes))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"valid":   false,
			"message": "Could not read file contents.",
			"hint":    "Retry uploading the file.",
		})
		return
	}

	text, err := extract.IngestDocument(header.Filename, raw)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"valid":   false,
			"message": err.Error(),
			"hint":    "Upload a supported text-based file (.txt, .md, .html, .eml, or text-based .pdf).",
		})
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"valid":    true,
		"filename": header.Filename,
		"text":     text,
	})
}

// ExtractAPIRequest is the JSON body for POST /api/extract.
type ExtractAPIRequest struct {
	Text              string `json:"text"`
	SchemaID          string `json:"schema_id,omitempty"`
	SchemaJSON        string `json:"schema_json,omitempty"`
	Provider          string `json:"provider,omitempty"`
	Model             string `json:"model,omitempty"`
	Strict            bool   `json:"strict"`
	IncludeConfidence bool   `json:"include_confidence"`
}

func (h *ExtractHandler) ExtractSingle(w http.ResponseWriter, r *http.Request) {
	var req ExtractAPIRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			writeJSON(w, http.StatusRequestEntityTooLarge, map[string]any{
				"error": "Request body exceeds maximum allowed size.",
				"hint":  "Shorten the input document or increase JSONFORGE_MAX_BODY_BYTES.",
			})
			return
		}
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"error": "Malformed extraction request payload.",
			"hint":  "Provide JSON with \"text\" and either \"schema_id\" or \"schema_json\".",
		})
		return
	}

	schemaJSON, err := h.resolveSchema(req.SchemaID, req.SchemaJSON)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"error": err.Error(),
			"hint":  "Select a built-in schema preset or supply a valid draft 2020-12 JSON Schema.",
		})
		return
	}

	provider, err := h.providerFactory(req.Provider)
	if err != nil {
		status := http.StatusBadRequest
		hint := "Select a configured provider or set the required API key environment variable on the server."
		if errors.Is(err, llm.ErrProviderNotConfigured) {
			status = http.StatusServiceUnavailable
			hint = "Set GEMINI_API_KEY (or ANTIGRAVITY_API_KEY), OPENAI_API_KEY, or run Ollama locally and restart JSONForge."
		}
		writeJSON(w, status, map[string]any{
			"error": err.Error(),
			"hint":  hint,
		})
		return
	}

	ext := extract.NewExtractor(provider, h.cfg.MaxInputBytes, h.cfg.ExtractMaxRepair)
	resp, err := ext.Run(r.Context(), extract.Request{
		Text:              req.Text,
		SchemaJSON:        schemaJSON,
		Model:             req.Model,
		Strict:            req.Strict,
		IncludeConfidence: req.IncludeConfidence,
	})
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{
			"error": err.Error(),
			"hint":  "Verify your provider credentials, model name, and network connectivity, then retry.",
		})
		return
	}

	writeJSON(w, http.StatusOK, resp)
}

// BatchAPIRequest is the JSON payload for POST /api/extract/batch when not using multipart upload.
type BatchAPIRequest struct {
	Documents         []extract.BatchDocument `json:"documents,omitempty"`
	RawText           string                  `json:"raw_text,omitempty"`
	Delimiter         string                  `json:"delimiter,omitempty"`
	SchemaID          string                  `json:"schema_id,omitempty"`
	SchemaJSON        string                  `json:"schema_json,omitempty"`
	Provider          string                  `json:"provider,omitempty"`
	Model             string                  `json:"model,omitempty"`
	Strict            bool                    `json:"strict"`
	IncludeConfidence bool                    `json:"include_confidence"`
	Concurrency       int                     `json:"concurrency,omitempty"`
}

func (h *ExtractHandler) ExtractBatchSSE(w http.ResponseWriter, r *http.Request) {
	req, err := h.parseBatchRequest(r)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"error": err.Error(),
			"hint":  "Upload one or more files or provide text separated by a delimiter (default '---').",
		})
		return
	}

	schemaJSON, err := h.resolveSchema(req.SchemaID, req.SchemaJSON)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"error": err.Error(),
			"hint":  "Select a preset schema or provide a valid JSON Schema.",
		})
		return
	}

	docs := req.Documents
	if len(docs) == 0 && strings.TrimSpace(req.RawText) != "" {
		docs = extract.SplitByDelimiter(req.RawText, req.Delimiter)
	}
	if len(docs) == 0 {
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"error": "No documents found to process.",
			"hint":  "Upload files or paste documents separated by your delimiter.",
		})
		return
	}

	provider, err := h.providerFactory(req.Provider)
	if err != nil {
		status := http.StatusBadRequest
		if errors.Is(err, llm.ErrProviderNotConfigured) {
			status = http.StatusServiceUnavailable
		}
		writeJSON(w, status, map[string]any{
			"error": err.Error(),
			"hint":  "Configure GEMINI_API_KEY / ANTIGRAVITY_API_KEY, OPENAI_API_KEY, or Ollama on the server.",
		})
		return
	}

	// Switch to Server-Sent Events stream.
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	flusher, _ := w.(http.Flusher)
	sendSSE := func(event string, payload any) {
		b, err := json.Marshal(payload)
		if err != nil {
			return
		}
		_, _ = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event, b)
		if flusher != nil {
			flusher.Flush()
		}
	}

	sendSSE("start", map[string]any{"total": len(docs)})

	ext := extract.NewExtractor(provider, h.cfg.MaxInputBytes, h.cfg.ExtractMaxRepair)
	completed := 0
	summary := ext.RunBatch(r.Context(), extract.BatchRequest{
		Documents:         docs,
		SchemaJSON:        schemaJSON,
		Model:             req.Model,
		Strict:            req.Strict,
		IncludeConfidence: req.IncludeConfidence,
		Concurrency:       req.Concurrency,
	}, func(item extract.BatchItemResult) {
		completed++
		sendSSE("item", map[string]any{
			"completed": completed,
			"total":     len(docs),
			"item":      item,
		})
	})

	sendSSE("done", summary)
}

func (h *ExtractHandler) parseBatchRequest(r *http.Request) (BatchAPIRequest, error) {
	ct := r.Header.Get("Content-Type")
	if strings.HasPrefix(ct, "multipart/form-data") {
		if err := r.ParseMultipartForm(h.cfg.MaxBodyBytes); err != nil {
			return BatchAPIRequest{}, fmt.Errorf("failed to parse multipart batch upload: %w", err)
		}
		concurrency, _ := strconv.Atoi(r.FormValue("concurrency"))
		req := BatchAPIRequest{
			RawText:           r.FormValue("raw_text"),
			Delimiter:         r.FormValue("delimiter"),
			SchemaID:          r.FormValue("schema_id"),
			SchemaJSON:        r.FormValue("schema_json"),
			Provider:          r.FormValue("provider"),
			Model:             r.FormValue("model"),
			Strict:            r.FormValue("strict") == "true",
			IncludeConfidence: r.FormValue("include_confidence") == "true",
			Concurrency:       concurrency,
		}
		if r.MultipartForm != nil {
			for _, fh := range r.MultipartForm.File["files"] {
				f, err := fh.Open()
				if err != nil {
					continue
				}
				raw, readErr := io.ReadAll(io.LimitReader(f, h.cfg.MaxBodyBytes))
				_ = f.Close()
				if readErr != nil {
					continue
				}
				text, ingestErr := extract.IngestDocument(fh.Filename, raw)
				if ingestErr != nil {
					text = ""
				}
				req.Documents = append(req.Documents, extract.BatchDocument{
					Index: len(req.Documents),
					Name:  fh.Filename,
					Text:  text,
				})
			}
		}
		return req, nil
	}

	var req BatchAPIRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		return BatchAPIRequest{}, fmt.Errorf("malformed JSON batch payload: %w", err)
	}
	return req, nil
}

func (h *ExtractHandler) resolveSchema(schemaID, schemaJSON string) (string, error) {
	if strings.TrimSpace(schemaJSON) != "" {
		return schemaJSON, nil
	}
	if strings.TrimSpace(schemaID) != "" {
		preset, ok := h.registry.Get(schemaID)
		if !ok {
			return "", fmt.Errorf("unknown schema preset %q", schemaID)
		}
		return preset.SchemaJSON, nil
	}
	return "", fmt.Errorf("either schema_id or schema_json is required")
}
