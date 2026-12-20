package llm

import (
	"context"
	"fmt"
	"sync"
)

// FakeResponse represents a single scripted response or error for FakeProvider.
type FakeResponse struct {
	RawText string
	Err     error
}

// FakeProvider is a deterministic Provider used in tests of the retry/repair loop
// and golden-file extraction tests.
type FakeProvider struct {
	mu        sync.Mutex
	responses []FakeResponse
	Calls     []ExtractRequest
}

// NewFakeProvider creates a FakeProvider that returns the given responses in order.
func NewFakeProvider(responses ...FakeResponse) *FakeProvider {
	return &FakeProvider{responses: responses}
}

func (f *FakeProvider) Name() string { return "fake" }

func (f *FakeProvider) Extract(_ context.Context, req ExtractRequest) (ExtractResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	idx := len(f.Calls)
	f.Calls = append(f.Calls, req)

	if idx >= len(f.responses) {
		return ExtractResult{}, fmt.Errorf("fake provider received unexpected call #%d", idx+1)
	}

	r := f.responses[idx]
	if r.Err != nil {
		return ExtractResult{}, r.Err
	}
	return ExtractResult{
		RawText:          r.RawText,
		Provider:         "fake",
		Model:            "fake-deterministic",
		UsedNativeSchema: true,
	}, nil
}
