# JSONForge

A single-binary Go web application that:
1. Converts messy unstructured text (scraped receipts, resumes, customer reviews, emails, HTML, PDFs) into JSON that strictly conforms to a user-supplied draft 2020-12 JSON Schema.
2. Includes a complete local-first JSON toolkit and bidirectional converter suite comparable to jsonformatter.org — with **zero API keys required** for all non-AI features.

## Features

### Part A — Unstructured-to-JSON Parser (`/ai` & `/batch`)
- **Multi-format input**: Paste text or upload/drop `.txt`, `.md`, `.html`, `.eml`, or text-based `.pdf`.
- **Built-in embedded draft 2020-12 schemas**: `Receipt`, `Resume`, and `Customer Review` (`schemas/*.json`), plus full custom JSON Schema editing (and one-click import from **JSON → Schema**).
- **LLM Provider Layer**:
  - **Google Gemini / Antigravity API** (default): native `responseJsonSchema` + `temperature: 0`.
  - **OpenAI-compatible**: native `response_format` (`json_schema`, `strict: true`) + `temperature: 0`.
  - **Ollama (local)**: native `format: <schema>` + `temperature: 0`.
  - Zero-shot versioned system prompt with prompt-injection defense (`<unstructured_document>` delimiters), configurable timeouts, 100 KB default input cap, and exponential backoff retries on `429`/`5xx`.
- **Enforcement, Repair & Retry Loop**:
  - Deterministic local JSON repair pass (fences, comments, quotes, trailing commas, truncated brackets).
  - Draft 2020-12 validation (`santhosh-tekuri/jsonschema/v6`) with RFC 6901 JSON Pointer error paths.
  - Up to `N` error-guided retries (default 2), strict vs. lenient modes (`"status": "invalid"` on failure — never silently valid).
  - Structured report (`missing_required`, `missing_optional`, `null_fields`, `type_coerced`, `extra_fields_dropped`, `defaulted`) and optional parallel per-field `confidence` + `source_span` metadata.
- **Batch Mode (`/batch`)**: Multi-file upload or delimiter split, bounded `errgroup` worker pool, live SSE progress streaming, and combined JSON Array or NDJSON download.

### Part B — JSON Toolkit, Converters & Tools (`/`, `/converters`, `/tools`, `/s/{id}`)
- **Core Editor (`/`)**: Vendored **CodeMirror 6** (no CDN) with JSON mode, live lint gutter, line/column error markers, Format (`2`/`3`/`4` spaces, `Tab`), Minify / Single-Line, Validate, Auto-Fix, debounced Auto-Format, **Code / Tree (search, expand/collapse, copy path/value, image URL hover preview) / Graph (SVG) / Print** views, SSRF-guarded **Load from URL** (`?url=`), `localStorage` persistence, dark/light theme, and keyboard shortcuts (`Ctrl+Shift+F`, `Ctrl+Shift+M`, `Ctrl+Enter`, `Ctrl+Shift+C`).
- **Save & Share**: SQLite-backed (`modernc.org/sqlite`) anonymous public snippets with title, tags, description, expiry (`1h`, `8h`, `24h`, `7d`, `15d`, `30d`, `never`), short share links (`/s/{id}`), and a clear public-snippet warning.
- **Bidirectional Converters (`/converters`)**: JSON ↔ YAML, XML, CSV, TSV (with configurable nested-JSON flattening delimiter & array handling), Base64, and URL encode/decode.
- **JSON Tools (`/tools`)**: Compare (side-by-side + semantic mode), recursive Sorter, JSONPath query (`ojg`), Counter, Stringify/Unescape, JSON5/JSONC, cURL body formatter, JSON → JSON Schema, and JSON → Go structs.

### Security & Privacy
- Document contents and API keys are never logged and API keys never reach the browser.
- Strict CSP headers, double-submit CSRF protection, per-IP rate limiting, request body size caps, and SSRF protection blocking private/loopback/link-local/metadata IP ranges.

## Quick Start

### Run locally (no API key needed for non-AI features)
```bash
go run ./cmd/jsonforge
# or
make dev
```
Open **http://localhost:8080**.

### Enable AI Extraction (Google Gemini / Antigravity API)
```bash
export GEMINI_API_KEY="your-api-key"
# Optional:
# export GEMINI_MODEL="gemini-2.5-flash"
# export GEMINI_BASE_URL="https://generativelanguage.googleapis.com/v1beta"
go run ./cmd/jsonforge
```

### Build & Test
```bash
make test    # runs go vet ./... and go test -v -race ./...
make build   # compiles single embedded binary ./jsonforge
```

### Docker
```bash
docker build -t jsonforge .
docker run --rm -p 8080:8080 -e GEMINI_API_KEY="$GEMINI_API_KEY" jsonforge
```

## Environment Variables

| Variable | Default | Description |
|---|---|---|
| `JSONFORGE_ADDR` | `:8080` | HTTP listen address |
| `JSONFORGE_LOG_LEVEL` | `info` | `debug`, `info`, `warn`, `error` |
| `JSONFORGE_DB_PATH` | `jsonforge.db` | SQLite database path for shared snippets |
| `JSONFORGE_MAX_BODY_BYTES` | `5242880` (5 MB) | Max HTTP request body size |
| `JSONFORGE_MAX_INPUT_BYTES` | `102400` (100 KB) | Max text input size for AI extraction |
| `JSONFORGE_RATE_LIMIT_PER_MIN` | `120` | Per-IP requests per minute |
| `JSONFORGE_LLM_PROVIDER` | `gemini` | Default provider (`gemini`, `openai`, `ollama`) |
| `GEMINI_API_KEY` / `ANTIGRAVITY_API_KEY` | *(empty)* | Google Gemini / Antigravity API key |
| `GEMINI_BASE_URL` / `ANTIGRAVITY_API_BASE_URL` | `https://generativelanguage.googleapis.com/v1beta` | Gemini / Antigravity API base URL |
| `GEMINI_MODEL` | `gemini-2.5-flash` | Default Gemini model |
| `OPENAI_API_KEY` | *(empty)* | OpenAI-compatible API key |
| `OPENAI_BASE_URL` | `https://api.openai.com/v1` | OpenAI-compatible base URL |
| `OPENAI_MODEL` | `gpt-4o-mini` | Default OpenAI model |
| `OLLAMA_BASE_URL` | `http://localhost:11434` | Local Ollama endpoint |
| `OLLAMA_MODEL` | `llama3.1` | Default Ollama model |
| `JSONFORGE_LLM_TIMEOUT` | `60s` | Per-request LLM timeout |
| `JSONFORGE_EXTRACT_MAX_REPAIR` | `2` | Max schema-validation LLM retries |

## License

MIT — see [LICENSE](LICENSE).
