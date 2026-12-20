# JSONForge

A single-binary Go web application that:
1. Converts messy unstructured text (receipts, resumes, customer reviews) into JSON strictly conforming to a user-supplied JSON Schema.
2. Provides a complete, local-first JSON toolkit and bidirectional converter suite comparable to jsonformatter.org — with **zero API keys required** for all non-AI features.

## Features

### Implemented (Phases 1–2)
- **JSON Toolkit (`/`)**
  - Vendored **CodeMirror 6** two-pane editor (no CDN) with JSON syntax highlighting, live lint gutter, and line/column error markers.
  - **Validate** with exact line/column diagnostics and actionable fix hints.
  - **Format / Beautify** with selectable indentation (`2`, `3`, `4` spaces, or `Tab`).
  - **Minify / Single Line**.
  - **Auto-Fix ("JSON Fixer")**: deterministically repairs Markdown code fences, `//` & `/* */` comments, single quotes, unquoted keys, Python/JS literals (`True`, `False`, `None`, `undefined`), unescaped control characters, trailing commas, and truncated brackets/strings.
  - Debounced **Auto-Format** toggle, drag-and-drop/file upload, copy, download, `localStorage` persistence, dark/light theme, and keyboard shortcuts (`Ctrl+Shift+F`, `Ctrl+Shift+M`, `Ctrl+Enter`, `Ctrl+Shift+C`).
- **Bidirectional Converters (`/converters`)**
  - **JSON ↔ YAML** (`gopkg.in/yaml.v3`)
  - **JSON ↔ XML** (supports `@attr` attributes, `#text`, repeated elements, configurable root tag)
  - **JSON ↔ CSV & TSV** (`encoding/csv`) with nested JSON flattening, configurable key delimiter (`.`, `_`, `/`, `__`), array handling (`index`, `join`, `json`), and optional header unflattening
  - **JSON ↔ Base64** and **JSON ↔ URL Encode/Decode**
- **Security & Single-Binary Packaging**
  - All templates (`templ`), Tailwind CSS, and vendored JS (`CodeMirror 6`, `HTMX`, `Alpine.js`) are embedded via Go `embed`.
  - Strict CSP headers, double-submit CSRF protection, per-IP rate limiting, request body size limits, and structured `log/slog` logging that never logs document contents or API keys.

### Planned (Phases 3–6)
- **Phase 3**: LLM provider layer (Google Gemini / Antigravity API, OpenAI-compatible, Ollama), embedded draft 2020-12 schemas (`receipt`, `resume`, `review`), validation/repair/retry loop, and missing-field report.
- **Phase 4**: "Parse with AI" UI & Batch mode (`errgroup` worker pool + SSE progress streaming).
- **Phase 5**: Tree/Graph/Print views, Compare/Diff, Sorter, JSONPath query, Counter, Stringify/Unescape, JSON5/JSONC, cURL formatter, JSON → JSON Schema, JSON → Go structs, and SSRF-guarded URL loader.
- **Phase 6**: Save & Share snippets (SQLite via `modernc.org/sqlite`), Dockerfile, and Makefile.

## Quick Start

### Prerequisites
- Go 1.22+ (developed with Go 1.26)

### Run locally
```bash
go run ./cmd/jsonforge
```
Then open **http://localhost:8080**.

### Build single binary
```bash
go build -o jsonforge ./cmd/jsonforge
./jsonforge
```

### Run tests & vet
```bash
go vet ./...
go test -v -race ./...
```

## Configuration (Environment Variables)

| Variable | Default | Description |
|---|---|---|
| `JSONFORGE_ADDR` | `:8080` | HTTP listen address |
| `JSONFORGE_LOG_LEVEL` | `info` | `debug`, `info`, `warn`, `error` |
| `JSONFORGE_MAX_BODY_BYTES` | `5242880` (5 MB) | Max HTTP request body size |
| `JSONFORGE_MAX_INPUT_BYTES` | `102400` (100 KB) | Max text input size for AI extraction |
| `JSONFORGE_RATE_LIMIT_PER_MIN` | `120` | Per-IP requests per minute |
| `JSONFORGE_LLM_PROVIDER` | `gemini` | `gemini`, `openai`, or `ollama` |
| `GEMINI_API_KEY` / `ANTIGRAVITY_API_KEY` | *(empty)* | API key for Google Gemini / Antigravity API |
| `GEMINI_BASE_URL` / `ANTIGRAVITY_API_BASE_URL` | `https://generativelanguage.googleapis.com/v1beta` | Base URL for Gemini / Antigravity API |
| `GEMINI_MODEL` | `gemini-2.5-flash` | Default Gemini model |
| `OPENAI_API_KEY` | *(empty)* | API key for OpenAI-compatible provider |
| `OPENAI_BASE_URL` | `https://api.openai.com/v1` | OpenAI-compatible base URL |
| `OLLAMA_BASE_URL` | `http://localhost:11434` | Local Ollama endpoint |

## Project Structure

```text
cmd/jsonforge/       # Entrypoint & graceful shutdown
internal/
  config/            # Environment variable configuration
  convert/           # Bidirectional YAML, XML, CSV/TSV, Base64, URL converters
  handlers/          # HTTP page & API handlers
  repair/            # Deterministic local JSON fixer
  server/            # chi router, CSRF, CSP, rate-limit, redacting slog middleware
  tools/             # Format, validate, minify (+ upcoming Phase 5 tools)
web/
  templates/         # templ HTML templates
  static/            # Compiled Tailwind CSS, app.js, vendored CodeMirror 6 / HTMX / Alpine.js
```

## License

MIT — see [LICENSE](LICENSE).
