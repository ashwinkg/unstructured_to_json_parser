package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

// ErrNotFound is returned when a snippet does not exist or has expired.
var ErrNotFound = errors.New("snippet not found or expired")

// Snippet represents a saved, publicly shareable JSON snippet.
type Snippet struct {
	ID          string     `json:"id"`
	Title       string     `json:"title"`
	Tags        []string   `json:"tags"`
	Description string     `json:"description"`
	Content     string     `json:"content"`
	CreatedAt   time.Time  `json:"created_at"`
	ExpiresAt   *time.Time `json:"expires_at,omitempty"`
}

// SaveInput holds parameters for creating a new snippet.
type SaveInput struct {
	Title       string
	Tags        []string
	Description string
	Content     string
	Expiry      string // "1h", "8h", "24h", "7d", "15d", "30d", "never"
}

// SQLiteStore persists shared JSON snippets in SQLite.
type SQLiteStore struct {
	db *sql.DB
}

// OpenSQLite opens (or creates) a SQLite database at path (or ":memory:") and runs migrations.
func OpenSQLite(path string) (*SQLiteStore, error) {
	if strings.TrimSpace(path) == "" {
		path = ":memory:"
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, fmt.Errorf("open sqlite %q: %w", path, err)
	}
	db.SetMaxOpenConns(1) // SQLite works best with a single writer connection

	const schemaSQL = `
	CREATE TABLE IF NOT EXISTS snippets (
		id TEXT PRIMARY KEY,
		title TEXT NOT NULL DEFAULT '',
		tags TEXT NOT NULL DEFAULT '',
		description TEXT NOT NULL DEFAULT '',
		content TEXT NOT NULL,
		created_at INTEGER NOT NULL,
		expires_at INTEGER
	);
	CREATE INDEX IF NOT EXISTS idx_snippets_expires_at ON snippets(expires_at);
	`
	if _, err := db.Exec(schemaSQL); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("migrate sqlite schema: %w", err)
	}
	return &SQLiteStore{db: db}, nil
}

// Close closes the underlying SQLite connection.
func (s *SQLiteStore) Close() error {
	if s == nil || s.db == nil {
		return nil
	}
	return s.db.Close()
}

// ParseExpiry converts an expiry code ("1h", "8h", "24h", "7d", "15d", "30d", "never") into a duration.
// Returns (0, nil) for "never".
func ParseExpiry(code string) (time.Duration, error) {
	switch strings.ToLower(strings.TrimSpace(code)) {
	case "", "24h":
		return 24 * time.Hour, nil
	case "1h":
		return time.Hour, nil
	case "8h":
		return 8 * time.Hour, nil
	case "7d":
		return 7 * 24 * time.Hour, nil
	case "15d":
		return 15 * 24 * time.Hour, nil
	case "30d":
		return 30 * 24 * time.Hour, nil
	case "never":
		return 0, nil
	default:
		return 0, fmt.Errorf("unsupported expiry %q (allowed: 1h, 8h, 24h, 7d, 15d, 30d, never)", code)
	}
}

// Save stores a new snippet and returns it with its generated short ID.
func (s *SQLiteStore) Save(ctx context.Context, in SaveInput) (Snippet, error) {
	if strings.TrimSpace(in.Content) == "" {
		return Snippet{}, fmt.Errorf("snippet content cannot be empty")
	}
	dur, err := ParseExpiry(in.Expiry)
	if err != nil {
		return Snippet{}, err
	}

	now := time.Now().UTC()
	var expPtr *time.Time
	var expUnix any
	if dur > 0 {
		exp := now.Add(dur)
		expPtr = &exp
		expUnix = exp.Unix()
	}

	cleanTags := normalizeTags(in.Tags)
	id := generateShortID()

	_, err = s.db.ExecContext(ctx,
		`INSERT INTO snippets (id, title, tags, description, content, created_at, expires_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		id,
		truncate(strings.TrimSpace(in.Title), 140),
		strings.Join(cleanTags, ","),
		truncate(strings.TrimSpace(in.Description), 500),
		in.Content,
		now.Unix(),
		expUnix,
	)
	if err != nil {
		return Snippet{}, fmt.Errorf("insert snippet: %w", err)
	}

	return Snippet{
		ID:          id,
		Title:       truncate(strings.TrimSpace(in.Title), 140),
		Tags:        cleanTags,
		Description: truncate(strings.TrimSpace(in.Description), 500),
		Content:     in.Content,
		CreatedAt:   now,
		ExpiresAt:   expPtr,
	}, nil
}

// Get retrieves a snippet by ID, returning ErrNotFound if missing or expired.
func (s *SQLiteStore) Get(ctx context.Context, id string) (Snippet, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return Snippet{}, ErrNotFound
	}

	var (
		sn        Snippet
		tagsRaw   string
		createdAt int64
		expiresAt sql.NullInt64
	)

	err := s.db.QueryRowContext(ctx,
		`SELECT id, title, tags, description, content, created_at, expires_at FROM snippets WHERE id = ?`,
		id,
	).Scan(&sn.ID, &sn.Title, &tagsRaw, &sn.Description, &sn.Content, &createdAt, &expiresAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Snippet{}, ErrNotFound
	}
	if err != nil {
		return Snippet{}, fmt.Errorf("query snippet: %w", err)
	}

	sn.CreatedAt = time.Unix(createdAt, 0).UTC()
	if tagsRaw != "" {
		sn.Tags = strings.Split(tagsRaw, ",")
	} else {
		sn.Tags = []string{}
	}

	if expiresAt.Valid {
		exp := time.Unix(expiresAt.Int64, 0).UTC()
		if time.Now().UTC().After(exp) {
			_, _ = s.db.ExecContext(ctx, `DELETE FROM snippets WHERE id = ?`, id)
			return Snippet{}, ErrNotFound
		}
		sn.ExpiresAt = &exp
	}

	return sn, nil
}

// PruneExpired deletes all expired snippets from SQLite.
func (s *SQLiteStore) PruneExpired(ctx context.Context) (int64, error) {
	res, err := s.db.ExecContext(ctx, `DELETE FROM snippets WHERE expires_at IS NOT NULL AND expires_at <= ?`, time.Now().UTC().Unix())
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func generateShortID() string {
	b := make([]byte, 5) // 10 hex chars
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func normalizeTags(tags []string) []string {
	var out []string
	seen := make(map[string]bool)
	for _, t := range tags {
		t = strings.TrimSpace(t)
		if t == "" || seen[t] {
			continue
		}
		seen[t] = true
		out = append(out, truncate(t, 32))
		if len(out) >= 10 {
			break
		}
	}
	if out == nil {
		return []string{}
	}
	return out
}

func truncate(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max]
}
