package extract

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"unstructured_to_json_parser/internal/llm"
	"unstructured_to_json_parser/internal/repair"
	"unstructured_to_json_parser/internal/schema"
	"unstructured_to_json_parser/internal/tools"
)

// FieldMeta holds optional per-field confidence and verbatim source snippet metadata,
// kept outside the user's schema so the schema stays strict.
type FieldMeta struct {
	Confidence string `json:"confidence"`
	SourceSpan string `json:"source_span"`
}

// Request configures a single unstructured-to-JSON extraction run.
type Request struct {
	Text              string `json:"text"`
	SchemaJSON        string `json:"schema_json"`
	Model             string `json:"model,omitempty"`
	Strict            bool   `json:"strict"`
	IncludeConfidence bool   `json:"include_confidence"`
	MaxRetries        int    `json:"max_retries,omitempty"`
}

// Response is the structured result returned by Extractor.Run.
type Response struct {
	Status           string                   `json:"status"` // "valid" or "invalid"
	Data             any                      `json:"data,omitempty"`
	FormattedJSON    string                   `json:"formatted_json,omitempty"`
	ValidationErrors []schema.ValidationError `json:"validation_errors,omitempty"`
	Report           Report                   `json:"report"`
	FieldMetadata    map[string]FieldMeta     `json:"field_metadata,omitempty"`
	RawOutputs       []string                 `json:"raw_outputs"`
	LocalFixes       []string                 `json:"local_fixes,omitempty"`
	Attempts         int                      `json:"attempts"`
	Provider         string                   `json:"provider"`
	Model            string                   `json:"model"`
	UsedNativeSchema bool                     `json:"used_native_schema"`
	PromptVersion    string                   `json:"prompt_version"`
	Usage            llm.Usage                `json:"usage,omitempty"`
}

// Extractor orchestrates LLM calls, local JSON repair, draft 2020-12 schema validation,
// retry loops, default application, and missing-field reporting.
type Extractor struct {
	provider      llm.Provider
	maxInputBytes int64
	defaultRetry  int
}

// NewExtractor constructs an Extractor with a provider, input size cap, and default retry count.
func NewExtractor(provider llm.Provider, maxInputBytes int64, defaultMaxRetries int) *Extractor {
	if maxInputBytes <= 0 {
		maxInputBytes = 100 * 1024
	}
	if defaultMaxRetries < 0 {
		defaultMaxRetries = 2
	}
	return &Extractor{
		provider:      provider,
		maxInputBytes: maxInputBytes,
		defaultRetry:  defaultMaxRetries,
	}
}

// Run executes the full extraction, repair, validation, and retry loop.
func (e *Extractor) Run(ctx context.Context, req Request) (Response, error) {
	if strings.TrimSpace(req.Text) == "" {
		return Response{}, fmt.Errorf("input text is empty")
	}
	if int64(len(req.Text)) > e.maxInputBytes {
		return Response{}, fmt.Errorf("input text (%d bytes) exceeds maximum allowed size (%d bytes)", len(req.Text), e.maxInputBytes)
	}

	compiled, err := schema.Compile(req.SchemaJSON)
	if err != nil {
		return Response{}, err
	}

	maxRetries := req.MaxRetries
	if maxRetries <= 0 {
		maxRetries = e.defaultRetry
	}

	targetSchemaMap := compiled.RawMap
	targetSchemaJSON := compiled.RawString
	if req.IncludeConfidence {
		targetSchemaMap, targetSchemaJSON = WrapSchemaWithConfidence(compiled.RawMap)
	}

	sysPrompt := BuildSystemPrompt(req.IncludeConfidence)
	userPrompt := BuildUserPrompt(req.Text)

	var (
		rawOutputs    []string
		localFixes    []string
		totalUsage    llm.Usage
		lastModel     string
		usedNative    bool
		bestData      any
		bestMeta      map[string]FieldMeta
		bestErrs      []schema.ValidationError
		bestCoerced   []string
		bestDropped   []string
		lastRawOutput string
	)

	for attempt := 0; attempt <= maxRetries; attempt++ {
		prompt := userPrompt
		if attempt > 0 {
			prompt = BuildRepairPrompt(req.Text, lastRawOutput, bestErrs)
		}

		res, err := e.provider.Extract(ctx, llm.ExtractRequest{
			SystemPrompt: sysPrompt,
			UserPrompt:   prompt,
			Schema:       targetSchemaMap,
			SchemaJSON:   targetSchemaJSON,
			Model:        req.Model,
		})
		if err != nil {
			return Response{}, err
		}

		rawOutputs = append(rawOutputs, res.RawText)
		lastRawOutput = res.RawText
		lastModel = res.Model
		usedNative = res.UsedNativeSchema
		totalUsage.PromptTokens += res.Usage.PromptTokens
		totalUsage.CompletionTokens += res.Usage.CompletionTokens
		totalUsage.TotalTokens += res.Usage.TotalTokens

		// Step 1: Parse JSON, falling back to deterministic local repair.
		candidate := strings.TrimSpace(res.RawText)
		if !json.Valid([]byte(candidate)) {
			repaired := repair.Repair(candidate)
			localFixes = appendUnique(localFixes, repaired.Fixes...)
			if repaired.Valid {
				candidate = repaired.Output
			} else {
				bestErrs = []schema.ValidationError{{
					Path:    "/",
					Message: "model output is not valid JSON even after local repair",
				}}
				continue
			}
		}

		var parsed any
		if err := json.Unmarshal([]byte(candidate), &parsed); err != nil {
			bestErrs = []schema.ValidationError{{
				Path:    "/",
				Message: "failed to parse JSON: " + err.Error(),
			}}
			continue
		}

		// Step 2: Unwrap parallel confidence metadata if enabled.
		dataVal := parsed
		var meta map[string]FieldMeta
		if req.IncludeConfidence {
			if wrapper, ok := parsed.(map[string]any); ok {
				if inner, hasData := wrapper["data"]; hasData {
					dataVal = inner
					meta = parseFieldMetadata(wrapper["field_metadata"])
				}
			}
		}

		// Step 3: Handle additionalProperties stripping & safe coercion.
		// In lenient mode, strip disallowed extra properties and coerce obvious stringified numbers/bools
		// so we can report what was dropped/coerced. In strict mode, let validation reject them.
		var dropped, coerced []string
		if !req.Strict {
			dropped = schema.StripAdditionalProperties(compiled.RawMap, dataVal)
			dataVal, coerced = schema.CoerceTypes(compiled.RawMap, dataVal)
		}

		// Step 4: Validate against the user's compiled schema.
		valErrs := compiled.Validate(dataVal)
		bestData = dataVal
		bestMeta = meta
		bestErrs = valErrs
		bestCoerced = coerced
		bestDropped = dropped

		if len(valErrs) == 0 {
			// Step 5: Apply schema default values post-validation.
			defaulted := schema.ApplyDefaults(compiled.RawMap, dataVal)
			rep := ComputeReport(compiled.RawMap, dataVal, coerced, dropped, defaulted)
			formatted := marshalPretty(dataVal)

			return Response{
				Status:           "valid",
				Data:             dataVal,
				FormattedJSON:    formatted,
				Report:           rep,
				FieldMetadata:    meta,
				RawOutputs:       rawOutputs,
				LocalFixes:       localFixes,
				Attempts:         attempt + 1,
				Provider:         e.provider.Name(),
				Model:            lastModel,
				UsedNativeSchema: usedNative,
				PromptVersion:    PromptVersion,
				Usage:            totalUsage,
			}, nil
		}
	}

	// Still invalid after all retries — NEVER mark as valid.
	rep := ComputeReport(compiled.RawMap, bestData, bestCoerced, bestDropped, nil)
	resp := Response{
		Status:           "invalid",
		ValidationErrors: bestErrs,
		Report:           rep,
		FieldMetadata:    bestMeta,
		RawOutputs:       rawOutputs,
		LocalFixes:       localFixes,
		Attempts:         len(rawOutputs),
		Provider:         e.provider.Name(),
		Model:            lastModel,
		UsedNativeSchema: usedNative,
		PromptVersion:    PromptVersion,
		Usage:            totalUsage,
	}

	if !req.Strict && bestData != nil {
		resp.Data = bestData
		resp.FormattedJSON = marshalPretty(bestData)
	}
	return resp, nil
}

func parseFieldMetadata(raw any) map[string]FieldMeta {
	m, ok := raw.(map[string]any)
	if !ok || len(m) == 0 {
		return nil
	}
	out := make(map[string]FieldMeta, len(m))
	for ptr, v := range m {
		entry, ok := v.(map[string]any)
		if !ok {
			continue
		}
		conf, _ := entry["confidence"].(string)
		span, _ := entry["source_span"].(string)
		if conf != "" || span != "" {
			out[ptr] = FieldMeta{
				Confidence: conf,
				SourceSpan: span,
			}
		}
	}
	return out
}

func marshalPretty(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return ""
	}
	formatted, vr := tools.Format(string(b), "2")
	if !vr.Valid {
		return string(b)
	}
	return formatted
}

func appendUnique(dst []string, items ...string) []string {
	for _, item := range items {
		found := false
		for _, existing := range dst {
			if existing == item {
				found = true
				break
			}
		}
		if !found {
			dst = append(dst, item)
		}
	}
	return dst
}
