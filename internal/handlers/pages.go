package handlers

import (
	"net/http"

	"unstructured_to_json_parser/web/templates"
)

// PageHandler renders server-side templ HTML pages.
type PageHandler struct{}

func NewPageHandler() *PageHandler {
	return &PageHandler{}
}

func (h *PageHandler) Home(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = templates.ToolkitPage().Render(r.Context(), w)
}

func (h *PageHandler) Converters(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = templates.ConvertersPage().Render(r.Context(), w)
}

func (h *PageHandler) AIExtract(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = templates.AIExtractPage().Render(r.Context(), w)
}

func (h *PageHandler) Batch(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = templates.BatchPage().Render(r.Context(), w)
}

func (h *PageHandler) Tools(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = templates.ToolsPage().Render(r.Context(), w)
}
