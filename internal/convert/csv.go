package convert

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"unstructured_to_json_parser/internal/tools"
)

// CSVOptions configures JSON <-> CSV/TSV conversion and nested JSON flattening.
type CSVOptions struct {
	Delimiter    rune   // ',' for CSV, '\t' for TSV
	FlattenSep   string // Key separator for nested objects (default ".")
	ArrayMode    string // "index" (tags.0), "join" (a; b), or "json" (["a","b"])
	ArrayJoinSep string // Separator when ArrayMode == "join" (default "; ")
	Unflatten    bool   // Reconstruct nested objects when converting CSV/TSV -> JSON
}

func (o CSVOptions) withDefaults(defaultDelim rune) CSVOptions {
	if o.Delimiter == 0 {
		o.Delimiter = defaultDelim
	}
	if o.FlattenSep == "" {
		o.FlattenSep = "."
	}
	if o.ArrayMode == "" {
		o.ArrayMode = "index"
	}
	if o.ArrayJoinSep == "" {
		o.ArrayJoinSep = "; "
	}
	return o
}

// JSONToCSV converts JSON (object or array of objects/primitives) into CSV with nested flattening.
func JSONToCSV(input string, opts CSVOptions) (string, error) {
	return jsonToDelimited(input, opts.withDefaults(','))
}

// JSONToTSV converts JSON into tab-separated values with nested flattening.
func JSONToTSV(input string, opts CSVOptions) (string, error) {
	opts.Delimiter = '\t'
	return jsonToDelimited(input, opts.withDefaults('\t'))
}

// CSVToJSON converts CSV (first row as headers) into a formatted JSON array of objects.
func CSVToJSON(input string, opts CSVOptions, indent string) (string, error) {
	return delimitedToJSON(input, opts.withDefaults(','), indent)
}

// TSVToJSON converts TSV (first row as headers) into a formatted JSON array of objects.
func TSVToJSON(input string, opts CSVOptions, indent string) (string, error) {
	opts.Delimiter = '\t'
	return delimitedToJSON(input, opts.withDefaults('\t'), indent)
}

func jsonToDelimited(input string, opts CSVOptions) (string, error) {
	vr := tools.Validate(input)
	if !vr.Valid {
		return "", fmt.Errorf("%s %s", vr.Message, vr.Hint)
	}

	var data any
	dec := json.NewDecoder(strings.NewReader(input))
	dec.UseNumber()
	if err := dec.Decode(&data); err != nil {
		return "", fmt.Errorf("failed to decode JSON: %w", err)
	}

	var rows []map[string]string
	switch v := data.(type) {
	case []any:
		if len(v) == 0 {
			return "", nil
		}
		for _, item := range v {
			flat := make(map[string]string)
			if obj, ok := item.(map[string]any); ok {
				flattenValue("", obj, flat, opts)
			} else {
				flattenValue("value", item, flat, opts)
			}
			rows = append(rows, flat)
		}
	case map[string]any:
		flat := make(map[string]string)
		flattenValue("", v, flat, opts)
		rows = append(rows, flat)
	default:
		flat := map[string]string{"value": scalarToString(v)}
		rows = append(rows, flat)
	}

	headerSet := make(map[string]struct{})
	for _, r := range rows {
		for k := range r {
			headerSet[k] = struct{}{}
		}
	}
	headers := make([]string, 0, len(headerSet))
	for k := range headerSet {
		headers = append(headers, k)
	}
	sort.Strings(headers)

	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	w.Comma = opts.Delimiter

	if err := w.Write(headers); err != nil {
		return "", fmt.Errorf("failed to write header row: %w", err)
	}
	for _, r := range rows {
		record := make([]string, len(headers))
		for i, h := range headers {
			record[i] = r[h]
		}
		if err := w.Write(record); err != nil {
			return "", fmt.Errorf("failed to write data row: %w", err)
		}
	}
	w.Flush()
	if err := w.Error(); err != nil {
		return "", fmt.Errorf("failed to flush delimited output: %w", err)
	}
	return strings.TrimRight(buf.String(), "\n"), nil
}

func flattenValue(prefix string, val any, out map[string]string, opts CSVOptions) {
	switch v := val.(type) {
	case map[string]any:
		if len(v) == 0 && prefix != "" {
			out[prefix] = "{}"
			return
		}
		for k, child := range v {
			nextKey := k
			if prefix != "" {
				nextKey = prefix + opts.FlattenSep + k
			}
			flattenValue(nextKey, child, out, opts)
		}
	case []any:
		switch strings.ToLower(opts.ArrayMode) {
		case "join":
			parts := make([]string, len(v))
			for i, elem := range v {
				switch elem.(type) {
				case map[string]any, []any:
					b, _ := json.Marshal(elem)
					parts[i] = string(b)
				default:
					parts[i] = scalarToString(elem)
				}
			}
			key := prefix
			if key == "" {
				key = "value"
			}
			out[key] = strings.Join(parts, opts.ArrayJoinSep)
		case "json":
			b, _ := json.Marshal(v)
			key := prefix
			if key == "" {
				key = "value"
			}
			out[key] = string(b)
		default: // "index"
			if len(v) == 0 && prefix != "" {
				out[prefix] = "[]"
				return
			}
			for i, elem := range v {
				idxStr := strconv.Itoa(i)
				nextKey := idxStr
				if prefix != "" {
					nextKey = prefix + opts.FlattenSep + idxStr
				}
				flattenValue(nextKey, elem, out, opts)
			}
		}
	case nil:
		if prefix != "" {
			out[prefix] = ""
		}
	default:
		key := prefix
		if key == "" {
			key = "value"
		}
		out[key] = scalarToString(v)
	}
}

func delimitedToJSON(input string, opts CSVOptions, indent string) (string, error) {
	trimmed := strings.TrimSpace(input)
	if trimmed == "" {
		return "", fmt.Errorf("input is empty; paste or upload CSV/TSV data with a header row")
	}

	r := csv.NewReader(strings.NewReader(trimmed))
	r.Comma = opts.Delimiter
	r.FieldsPerRecord = -1 // Allow ragged rows gracefully

	records, err := r.ReadAll()
	if err != nil {
		return "", fmt.Errorf("failed to parse delimited input: %w", err)
	}
	if len(records) == 0 {
		return "[]", nil
	}

	headers := records[0]
	result := make([]map[string]any, 0, len(records)-1)

	for _, row := range records[1:] {
		obj := make(map[string]any, len(headers))
		for i, h := range headers {
			header := strings.TrimSpace(h)
			if header == "" {
				header = fmt.Sprintf("col_%d", i)
			}
			var rawVal string
			if i < len(row) {
				rawVal = row[i]
			}
			var val any
			if rawVal == "" {
				val = nil
			} else {
				val = parseScalar(rawVal)
			}
			if opts.Unflatten && opts.FlattenSep != "" && strings.Contains(header, opts.FlattenSep) {
				setNestedKey(obj, strings.Split(header, opts.FlattenSep), val)
			} else {
				obj[header] = val
			}
		}
		result = append(result, obj)
	}

	raw, err := json.Marshal(result)
	if err != nil {
		return "", fmt.Errorf("failed to encode JSON: %w", err)
	}
	formatted, vr := tools.Format(string(raw), indent)
	if !vr.Valid {
		return string(raw), nil
	}
	return formatted, nil
}

func setNestedKey(target map[string]any, parts []string, val any) {
	curr := target
	for i := 0; i < len(parts)-1; i++ {
		p := parts[i]
		next, ok := curr[p].(map[string]any)
		if !ok {
			next = make(map[string]any)
			curr[p] = next
		}
		curr = next
	}
	curr[parts[len(parts)-1]] = val
}
