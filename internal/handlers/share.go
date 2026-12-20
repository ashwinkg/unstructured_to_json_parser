package handlers

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"

	"unstructured_to_json_parser/internal/store"
	"unstructured_to_json_parser/internal/tools"
	"unstructured_to_json_parser/web/templates"
)

// ShareHandler manages saving and viewing public JSON snippets.
type ShareHandler struct {
	store *store.SQLiteStore
}

func NewShareHandler(st *store.SQLiteStore) *ShareHandler {
	return &ShareHandler{store: st}
}

// ShareRequest is the JSON body for POST /api/share.
type ShareRequest struct {
	Title       string   `json:"title"`
	Tags        []string `json:"tags"`
	Description string   `json:"description"`
	Content     string   `json:"content"`
	Expiry      string   `json:"expiry"` // 1h, 8h, 24h, 7d, 15d, 30d, never
}

func (h *ShareHandler) Save(w http.ResponseWriter, r *http.Request) {
	if h.store == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{
			"valid":   false,
			"message": "Snippet storage is unavailable.",
			"hint":    "Configure JSONFORGE_DB_PATH to a writable SQLite path.",
		})
		return
	}

	var req ShareRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"valid":   false,
			"message": "Malformed share request.",
			"hint":    "Provide JSON with content, optional title/tags/description, and expiry.",
		})
		return
	}

	content := strings.TrimSpace(req.Content)
	if content == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"valid":   false,
			"message": "Cannot share empty content.",
			"hint":    "Enter JSON in the editor before clicking Save & Share.",
		})
		return
	}

	// Pretty-print if valid JSON so shared links are easy to read.
	if formatted, vr := tools.Format(content, "2"); vr.Valid {
		content = formatted
	}

	sn, err := h.store.Save(r.Context(), store.SaveInput{
		Title:       req.Title,
		Tags:        req.Tags,
		Description: req.Description,
		Content:     content,
		Expiry:      req.Expiry,
	})
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"valid":   false,
			"message": err.Error(),
			"hint":    "Choose a valid expiry (1h, 8h, 24h, 7d, 15d, 30d, or never).",
		})
		return
	}

	writeJSON(w, http.StatusCreated, map[string]any{
		"valid":      true,
		"id":         sn.ID,
		"url":        "/s/" + sn.ID,
		"expires_at": sn.ExpiresAt,
		"message":    "Snippet saved! Anyone with this link can view it.",
	})
}

func (h *ShareHandler) GetJSON(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	sn, err := h.store.Get(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		writeJSON(w, http.StatusNotFound, map[string]any{
			"valid":   false,
			"message": "Snippet not found or expired.",
			"hint":    "Check the link or ask the author to create a new shared snippet.",
		})
		return
	}
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{
			"valid":   false,
			"message": "Failed to load snippet.",
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"valid":   true,
		"snippet": sn,
	})
}

func (h *ShareHandler) ViewPage(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	sn, err := h.store.Get(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusNotFound)
		_ = templates.ShareNotFoundPage(id).Render(r.Context(), w)
		return
	}
	if err != nil {
		http.Error(w, "Failed to load snippet", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = templates.ShareViewPage(sn).Render(r.Context(), w)
}
