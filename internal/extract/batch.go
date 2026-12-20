package extract

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"

	"golang.org/x/sync/errgroup"
)

// BatchDocument represents a single input document in a batch extraction job.
type BatchDocument struct {
	Index int    `json:"index"`
	Name  string `json:"name"`
	Text  string `json:"text"`
}

// BatchRequest configures a multi-document batch extraction run.
type BatchRequest struct {
	Documents         []BatchDocument
	SchemaJSON        string
	Model             string
	Strict            bool
	IncludeConfidence bool
	MaxRetries        int
	Concurrency       int
}

// BatchItemResult is the outcome of extracting a single document in a batch.
type BatchItemResult struct {
	Index    int       `json:"index"`
	Name     string    `json:"name"`
	Status   string    `json:"status"` // "valid", "invalid", or "error"
	Response *Response `json:"response,omitempty"`
	Error    string    `json:"error,omitempty"`
}

// BatchSummary summarizes a completed batch run.
type BatchSummary struct {
	Total        int               `json:"total"`
	ValidCount   int               `json:"valid_count"`
	InvalidCount int               `json:"invalid_count"`
	ErrorCount   int               `json:"error_count"`
	Results      []BatchItemResult `json:"results"`
}

// SplitByDelimiter splits a single text blob into BatchDocuments using a delimiter line (default "---").
func SplitByDelimiter(rawText, delimiter string) []BatchDocument {
	if strings.TrimSpace(delimiter) == "" {
		delimiter = "---"
	}
	parts := strings.Split(rawText, delimiter)
	var docs []BatchDocument
	for _, p := range parts {
		trimmed := strings.TrimSpace(p)
		if trimmed == "" {
			continue
		}
		idx := len(docs)
		docs = append(docs, BatchDocument{
			Index: idx,
			Name:  fmt.Sprintf("document_%d.txt", idx+1),
			Text:  trimmed,
		})
	}
	return docs
}

// RunBatch processes multiple documents using a bounded errgroup worker pool,
// invoking onItem safely as each document completes.
func (e *Extractor) RunBatch(ctx context.Context, req BatchRequest, onItem func(BatchItemResult)) BatchSummary {
	total := len(req.Documents)
	results := make([]BatchItemResult, total)
	if total == 0 {
		return BatchSummary{Results: results}
	}

	concurrency := req.Concurrency
	if concurrency <= 0 {
		concurrency = 4
	}
	if concurrency > 8 {
		concurrency = 8
	}

	var cbMu sync.Mutex
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(concurrency)

	for i, doc := range req.Documents {
		i, doc := i, doc
		g.Go(func() error {
			name := doc.Name
			if strings.TrimSpace(name) == "" {
				name = fmt.Sprintf("document_%d", i+1)
			}

			resp, err := e.Run(gctx, Request{
				Text:              doc.Text,
				SchemaJSON:        req.SchemaJSON,
				Model:             req.Model,
				Strict:            req.Strict,
				IncludeConfidence: req.IncludeConfidence,
				MaxRetries:        req.MaxRetries,
			})

			var itemRes BatchItemResult
			if err != nil {
				itemRes = BatchItemResult{
					Index:  i,
					Name:   name,
					Status: "error",
					Error:  err.Error(),
				}
			} else {
				respCopy := resp
				itemRes = BatchItemResult{
					Index:    i,
					Name:     name,
					Status:   resp.Status,
					Response: &respCopy,
				}
			}

			results[i] = itemRes
			if onItem != nil {
				cbMu.Lock()
				onItem(itemRes)
				cbMu.Unlock()
			}
			return nil
		})
	}

	_ = g.Wait()

	summary := BatchSummary{
		Total:   total,
		Results: results,
	}
	for _, r := range results {
		switch r.Status {
		case "valid":
			summary.ValidCount++
		case "invalid":
			summary.InvalidCount++
		default:
			summary.ErrorCount++
		}
	}
	return summary
}

// FormatBatchNDJSON renders batch results as newline-delimited JSON.
func FormatBatchNDJSON(results []BatchItemResult) (string, error) {
	var b strings.Builder
	for i, r := range results {
		row := map[string]any{
			"index":  r.Index,
			"name":   r.Name,
			"status": r.Status,
		}
		if r.Response != nil {
			row["data"] = r.Response.Data
			if len(r.Response.ValidationErrors) > 0 {
				row["validation_errors"] = r.Response.ValidationErrors
			}
		}
		if r.Error != "" {
			row["error"] = r.Error
		}
		line, err := json.Marshal(row)
		if err != nil {
			return "", err
		}
		if i > 0 {
			b.WriteByte('\n')
		}
		b.Write(line)
	}
	return b.String(), nil
}
