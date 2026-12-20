package tools

import (
	"encoding/json"
	"fmt"
	"strings"
)

// Stats holds structural counts for a JSON document.
type Stats struct {
	Objects   int `json:"objects"`
	Arrays    int `json:"arrays"`
	Keys      int `json:"keys"`
	Values    int `json:"values"`
	Strings   int `json:"strings"`
	Numbers   int `json:"numbers"`
	Booleans  int `json:"booleans"`
	Nulls     int `json:"nulls"`
	MaxDepth  int `json:"max_depth"`
	SizeBytes int `json:"size_bytes"`
}

// ComputeStats counts objects, arrays, keys, primitive values, max nesting depth, and byte size.
func ComputeStats(input string) (Stats, error) {
	vr := Validate(input)
	if !vr.Valid {
		return Stats{}, fmt.Errorf("%s %s", vr.Message, vr.Hint)
	}

	var data any
	dec := json.NewDecoder(strings.NewReader(input))
	dec.UseNumber()
	if err := dec.Decode(&data); err != nil {
		return Stats{}, fmt.Errorf("failed to decode JSON: %w", err)
	}

	st := Stats{SizeBytes: len(input)}
	walkStats(data, 0, &st)
	return st, nil
}

func walkStats(v any, depth int, st *Stats) {
	if depth > st.MaxDepth {
		st.MaxDepth = depth
	}
	switch val := v.(type) {
	case map[string]any:
		st.Objects++
		st.Keys += len(val)
		for _, child := range val {
			walkStats(child, depth+1, st)
		}
	case []any:
		st.Arrays++
		for _, elem := range val {
			walkStats(elem, depth+1, st)
		}
	case string:
		st.Values++
		st.Strings++
	case json.Number, float64, int64:
		st.Values++
		st.Numbers++
	case bool:
		st.Values++
		st.Booleans++
	case nil:
		st.Values++
		st.Nulls++
	}
}
