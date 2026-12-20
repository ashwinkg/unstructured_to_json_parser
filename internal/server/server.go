package server

import (
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"unstructured_to_json_parser/internal/config"
	"unstructured_to_json_parser/internal/handlers"
	"unstructured_to_json_parser/web"
)

// New builds and configures the main HTTP handler for JSONForge.
func New(cfg config.Config, logger *slog.Logger) http.Handler {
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

	pages := handlers.NewPageHandler()
	toolkit := handlers.NewToolkitHandler()
	converter := handlers.NewConvertHandler()

	r.Get("/", pages.Home)
	r.Get("/converters", pages.Converters)

	r.Route("/api/toolkit", func(r chi.Router) {
		r.Post("/validate", toolkit.Validate)
		r.Post("/format", toolkit.Format)
		r.Post("/minify", toolkit.Minify)
		r.Post("/single-line", toolkit.Minify)
		r.Post("/fix", toolkit.Fix)
	})

	r.Post("/api/convert", converter.Convert)

	return r
}
