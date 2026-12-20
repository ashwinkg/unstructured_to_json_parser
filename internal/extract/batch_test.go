package extract

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"

	"unstructured_to_json_parser/internal/llm"
)

func TestSplitByDelimiter(t *testing.T) {
	raw := "Doc 1\n---\nDoc 2\n---\n\n---\nDoc 3"
	docs := SplitByDelimiter(raw, "---")
	if len(docs) != 3 {
		t.Fatalf("got %d docs, want 3", len(docs))
	}
	if docs[0].Text != "Doc 1" || docs[2].Text != "Doc 3" {
		t.Fatalf("unexpected split docs: %+v", docs)
	}
}

func TestRunBatch_BoundedPoolAndProgress(t *testing.T) {
	receiptSchema := mustPresetSchema(t, "receipt")
	validOut := `{"merchant":"Cafe","line_items":[{"description":"Coffee","total":4}],"tax":null,"total":4}`

	fake := llm.NewFakeProvider(
		llm.FakeResponse{RawText: validOut},
		llm.FakeResponse{RawText: validOut},
		llm.FakeResponse{RawText: validOut},
	)

	ext := NewExtractor(fake, 100*1024, 1)
	docs := []BatchDocument{
		{Index: 0, Name: "r1.txt", Text: "Cafe Coffee 4"},
		{Index: 1, Name: "r2.txt", Text: "Cafe Coffee 4"},
		{Index: 2, Name: "r3.txt", Text: "Cafe Coffee 4"},
	}

	var progressCount atomic.Int32
	summary := ext.RunBatch(context.Background(), BatchRequest{
		Documents:   docs,
		SchemaJSON:  receiptSchema,
		Strict:      true,
		Concurrency: 2,
	}, func(item BatchItemResult) {
		progressCount.Add(1)
	})

	if summary.Total != 3 || summary.ValidCount != 3 || summary.ErrorCount != 0 {
		t.Fatalf("unexpected batch summary: %+v", summary)
	}
	if progressCount.Load() != 3 {
		t.Fatalf("progress callbacks = %d, want 3", progressCount.Load())
	}

	ndjson, err := FormatBatchNDJSON(summary.Results)
	if err != nil {
		t.Fatalf("FormatBatchNDJSON error = %v", err)
	}
	lines := strings.Split(strings.TrimSpace(ndjson), "\n")
	if len(lines) != 3 {
		t.Fatalf("expected 3 NDJSON lines, got %d", len(lines))
	}
}
