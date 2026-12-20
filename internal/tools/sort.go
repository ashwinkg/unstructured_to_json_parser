package tools

import (
	"bytes"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

// SortKeys recursively sorts all JSON object keys ascending (descending=false)
// or descending (descending=true) and formats with the given indent.
func SortKeys(input string, descending bool, indentSpec string) (string, error) {
	vr := Validate(input)
	if !vr.Valid {
		return "", fmt.Errorf("%s %s", vr.Message, vr.Hint)
	}

	var data any
	dec := json.NewDecoder(strings.NewReader(input))
	dec.UseNumber()
	if err := dec.Decode(&data); err != nil {
		return "", fmt.Errorf("failed to decode JSON: %w", err)
	}

	var buf bytes.Buffer
	if err := writeSortedJSON(&buf, data, descending); err != nil {
		return "", err
	}

	formatted, fvr := Format(buf.String(), indentSpec)
	if !fvr.Valid {
		return buf.String(), nil
	}
	return formatted, nil
}

func writeSortedJSON(buf *bytes.Buffer, v any, descending bool) error {
	switch val := v.(type) {
	case map[string]any:
		keys := make([]string, 0, len(val))
		for k := range val {
			keys = append(keys, k)
		}
		sort.Slice(keys, func(i, j int) bool {
			if descending {
				return keys[i] > keys[j]
			}
			return keys[i] < keys[j]
		})
		buf.WriteByte('{')
		for i, k := range keys {
			if i > 0 {
				buf.WriteByte(',')
			}
			kb, _ := json.Marshal(k)
			buf.Write(kb)
			buf.WriteByte(':')
			if err := writeSortedJSON(buf, val[k], descending); err != nil {
				return err
			}
		}
		buf.WriteByte('}')
		return nil

	case []any:
		buf.WriteByte('[')
		for i, elem := range val {
			if i > 0 {
				buf.WriteByte(',')
			}
			if err := writeSortedJSON(buf, elem, descending); err != nil {
				return err
			}
		}
		buf.WriteByte(']')
		return nil

	case json.Number:
		buf.WriteString(val.String())
		return nil

	default:
		b, err := json.Marshal(val)
		if err != nil {
			return err
		}
		buf.Write(b)
		return nil
	}
}
