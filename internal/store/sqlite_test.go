package store

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestSQLiteStore_SaveGetAndExpiry(t *testing.T) {
	st, err := OpenSQLite(":memory:")
	if err != nil {
		t.Fatalf("OpenSQLite error = %v", err)
	}
	defer func() { _ = st.Close() }()

	ctx := context.Background()

	// Save with 24h expiry
	sn, err := st.Save(ctx, SaveInput{
		Title:       "Order Payload",
		Tags:        []string{"api", "order", "api"},
		Description: "Sample checkout JSON",
		Content:     `{"id":1}`,
		Expiry:      "24h",
	})
	if err != nil {
		t.Fatalf("Save error = %v", err)
	}
	if sn.ID == "" || sn.ExpiresAt == nil || len(sn.Tags) != 2 {
		t.Fatalf("unexpected saved snippet: %+v", sn)
	}

	got, err := st.Get(ctx, sn.ID)
	if err != nil {
		t.Fatalf("Get error = %v", err)
	}
	if got.Title != "Order Payload" || got.Content != `{"id":1}` {
		t.Fatalf("unexpected fetched snippet: %+v", got)
	}

	// Save with never expiry
	perm, err := st.Save(ctx, SaveInput{
		Title:   "Permanent",
		Content: `{"ok":true}`,
		Expiry:  "never",
	})
	if err != nil {
		t.Fatalf("Save(never) error = %v", err)
	}
	if perm.ExpiresAt != nil {
		t.Fatalf("expected nil ExpiresAt for never")
	}

	// Force-expire the first snippet and verify Get returns ErrNotFound
	past := time.Now().UTC().Add(-time.Hour).Unix()
	if _, err := st.db.Exec(`UPDATE snippets SET expires_at = ? WHERE id = ?`, past, sn.ID); err != nil {
		t.Fatalf("update expires_at: %v", err)
	}
	if _, err := st.Get(ctx, sn.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound for expired snippet, got %v", err)
	}

	// Invalid expiry rejected
	if _, err := st.Save(ctx, SaveInput{Content: `{}`, Expiry: "999y"}); err == nil {
		t.Errorf("expected error for invalid expiry")
	}
}
