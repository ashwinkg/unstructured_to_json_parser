package server

import (
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"unstructured_to_json_parser/internal/config"
	"unstructured_to_json_parser/internal/handlers"
	"unstructured_to_json_parser/internal/schema"
	"unstructured_to_json_parser/internal/store"
	"unstructured_to_json_parser/web"
)

// Options allows injecting test doubles (such as a FakeProvider factory or in-memory SQLite store).
type Options struct {
	ProviderFactory handlers.ProviderFactory
	Store           *store.SQLiteStore
}

// New builds and configures the main HTTP handler for JSONForge.
func New(cfg config.Config, logger *slog.Logger) http.Handler {
	return NewWithOptions(cfg, logger, Options{})
}

// NewWithOptions builds the HTTP handler with optional dependency overrides.
func NewWithOptions(cfg config.Config, logger *slog.Logger, opts Options) http.Handler {
	r := chi.NewRouter()

	r.Use(middleware.Recoverer)
	r.Use(SecurityHeaders)
	r.Use(RequestLogger(logger))
	r.Use(RateLimiter(cfg.RateLimitPerMin))
	r.Use(BodyLimit(cfg.MaxBodyBytes))
	r.Use(CSRFProtect)

	// Embedded static assets (vendored CodeMirror 6, HTMX, Alpine.js, Tailwind CSS, app.js).
	staticHandler := http.StripPrefix("/static/", http.FileServer(http.FS(web.StaticFS())))
	r.Handle("/static/*", staticHandler)

	// Health check
	r.Get("/healthz", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	})

	reg, err := schema.NewRegistry()
	if err != nil {
		panic("failed to load embedded schemas: " + err.Error())
	}

	pages := handlers.NewPageHandler()
	toolkit := handlers.NewToolkitHandler()
	converter := handlers.NewConvertHandler()
	extractor := handlers.NewExtractHandler(cfg, reg, opts.ProviderFactory)
	toolsHandler := handlers.NewToolsHandler()

	snippetStore := opts.Store
	if snippetStore == nil {
		var stErr error
		snippetStore, stErr = store.OpenSQLite(cfg.DBPath)
		if stErr != nil {
			logger.Warn("sqlite store unavailable; share disabled", "err", stErr)
		}
	}
	shareHandler := handlers.NewShareHandler(snippetStore)

	r.Get("/", pages.Home)
	r.Get("/converters", pages.Converters)
	r.Get("/tools", pages.Tools)
	r.Get("/ai", pages.AIExtract)
	r.Get("/batch", pages.Batch)
	r.Get("/s/{id}", shareHandler.ViewPage)

	r.Route("/api/toolkit", func(r chi.Router) {
		r.Post("/validate", toolkit.Validate)
		r.Post("/format", toolkit.Format)
		r.Post("/minify", toolkit.Minify)
		r.Post("/single-line", toolkit.Minify)
		r.Post("/fix", toolkit.Fix)
		r.Get("/fetch-url", toolsHandler.FetchURL)
	})

	r.Route("/api/tools", func(r chi.Router) {
		r.Post("/compare", toolsHandler.Compare)
		r.Post("/sort", toolsHandler.Sort)
		r.Post("/query", toolsHandler.Query)
		r.Post("/stats", toolsHandler.Stats)
		r.Post("/stringify", toolsHandler.Stringify)
		r.Post("/unescape", toolsHandler.Unescape)
		r.Post("/json5", toolsHandler.JSON5)
		r.Post("/curl", toolsHandler.Curl)
		r.Post("/infer-schema", toolsHandler.InferSchema)
		r.Post("/to-go", toolsHandler.ToGoStruct)
	})

	r.Post("/api/convert", converter.Convert)

	r.Get("/api/schemas", extractor.ListSchemas)
	r.Get("/api/extract/providers", extractor.ListProviders)
	r.Post("/api/extract/ingest", extractor.IngestFile)
	r.Post("/api/extract", extractor.ExtractSingle)
	r.Post("/api/extract/batch", extractor.ExtractBatchSSE)

	r.Post("/api/share", shareHandler.Save)
	r.Get("/api/share/{id}", shareHandler.GetJSON)

	return r
}
