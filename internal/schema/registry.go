package schema

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"unstructured_to_json_parser/schemas"
)

// Preset describes a built-in embedded JSON Schema.
type Preset struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	Description string `json:"description"`
	SchemaJSON  string `json:"schema_json"`
}

// Registry holds the built-in embedded schemas.
type Registry struct {
	presets map[string]Preset
	order   []string
}

// NewRegistry loads all embedded schemas/*.json files.
func NewRegistry() (*Registry, error) {
	entries, err := schemas.FS.ReadDir(".")
	if err != nil {
		return nil, fmt.Errorf("read embedded schemas: %w", err)
	}

	reg := &Registry{
		presets: make(map[string]Preset),
	}

	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		raw, err := schemas.FS.ReadFile(e.Name())
		if err != nil {
			return nil, fmt.Errorf("read schema %s: %w", e.Name(), err)
		}
		id := strings.TrimSuffix(e.Name(), ".json")

		var meta struct {
			Title       string `json:"title"`
			Description string `json:"description"`
		}
		_ = json.Unmarshal(raw, &meta)
		if meta.Title == "" {
			meta.Title = id
		}

		reg.presets[id] = Preset{
			ID:          id,
			Title:       meta.Title,
			Description: meta.Description,
			SchemaJSON:  string(raw),
		}
		reg.order = append(reg.order, id)
	}
	sort.Strings(reg.order)
	return reg, nil
}

// List returns all built-in schema presets sorted by ID.
func (r *Registry) List() []Preset {
	out := make([]Preset, 0, len(r.order))
	for _, id := range r.order {
		out = append(out, r.presets[id])
	}
	return out
}

// Get returns a built-in preset by ID ("receipt", "resume", "review").
func (r *Registry) Get(id string) (Preset, bool) {
	p, ok := r.presets[strings.ToLower(strings.TrimSpace(id))]
	return p, ok
}
