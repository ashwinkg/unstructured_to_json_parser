package tools

import (
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"unstructured_to_json_parser/internal/repair"
)

var (
	reHexNum        = regexp.MustCompile(`(^|[\s,:\[])([+-]?0[xX][0-9a-fA-F]+)([\s,\]\}]|$)`)
	reLeadingDot    = regexp.MustCompile(`(^|[\s,:\[])([+-]?)\.(\d+)([\s,\]\}]|$)`)
	reTrailingDot   = regexp.MustCompile(`(^|[\s,:\[])([+-]?\d+)\.([\s,\]\}]|$)`)
	reLeadingPlus   = regexp.MustCompile(`(^|[\s,:\[])\+(\d+(?:\.\d+)?)([\s,\]\}]|$)`)
	reSimpleIdent   = regexp.MustCompile(`^[A-Za-z_$][A-Za-z0-9_$]*$`)
)

// ParseJSON5OrJSONC parses JSON5 or JSONC (comments, trailing commas, single quotes,
// unquoted keys, hex numbers, leading/trailing decimals) and outputs standard JSON, JSON5, or JSONC.
func ParseJSON5OrJSONC(input, outputMode, indentSpec string) (string, error) {
	trimmed := strings.TrimSpace(input)
	if trimmed == "" {
		return "", fmt.Errorf("input is empty")
	}

	// 1. Convert JSON5-specific numeric literals (hex, .5, 5., +5) outside strings.
	preprocessed := normalizeJSON5Numbers(trimmed)

	// 2. Run our string-aware repairer (strips comments, converts single quotes, quotes keys, removes trailing commas).
	res := repair.Repair(preprocessed)
	if !res.Valid {
		vr := Validate(res.Output)
		return "", fmt.Errorf("failed to parse JSON5/JSONC: %s %s", vr.Message, vr.Hint)
	}

	switch strings.ToLower(strings.TrimSpace(outputMode)) {
	case "json5":
		var data any
		dec := json.NewDecoder(strings.NewReader(res.Output))
		dec.UseNumber()
		if err := dec.Decode(&data); err != nil {
			return "", err
		}
		return formatJSON5(data, 0, resolveIndent(indentSpec)), nil
	case "jsonc":
		formatted, _ := Format(res.Output, indentSpec)
		return "// JSONC output (formatted by JSONForge)\n" + formatted, nil
	default: // "json"
		formatted, _ := Format(res.Output, indentSpec)
		return formatted, nil
	}
}

func normalizeJSON5Numbers(s string) string {
	// Split around quoted strings so we never rewrite hex/decimals inside string literals.
	var out strings.Builder
	var seg strings.Builder

	flushSeg := func() {
		if seg.Len() == 0 {
			return
		}
		chunk := seg.String()
		chunk = reHexNum.ReplaceAllStringFunc(chunk, func(m string) string {
			sub := reHexNum.FindStringSubmatch(m)
			if len(sub) != 4 {
				return m
			}
			v, err := strconv.ParseInt(sub[2], 0, 64)
			if err != nil {
				return m
			}
			return sub[1] + strconv.FormatInt(v, 10) + sub[3]
		})
		chunk = reLeadingDot.ReplaceAllString(chunk, "${1}${2}0.${3}${4}")
		chunk = reTrailingDot.ReplaceAllString(chunk, "${1}${2}.0${3}")
		chunk = reLeadingPlus.ReplaceAllString(chunk, "${1}${2}${3}")
		out.WriteString(chunk)
		seg.Reset()
	}

	n := len(s)
	for i := 0; i < n; i++ {
		c := s[i]
		if c == '"' || c == '\'' {
			flushSeg()
			quote := c
			out.WriteByte(c)
			i++
			for i < n {
				ch := s[i]
				out.WriteByte(ch)
				if ch == '\\' && i+1 < n {
					i++
					out.WriteByte(s[i])
					i++
					continue
				}
				if ch == quote {
					break
				}
				i++
			}
			continue
		}
		seg.WriteByte(c)
	}
	flushSeg()
	return out.String()
}

func formatJSON5(v any, depth int, indent string) string {
	pad := strings.Repeat(indent, depth)
	childPad := strings.Repeat(indent, depth+1)

	switch val := v.(type) {
	case map[string]any:
		if len(val) == 0 {
			return "{}"
		}
		keys := make([]string, 0, len(val))
		for k := range val {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		var b strings.Builder
		b.WriteString("{\n")
		for _, k := range keys {
			b.WriteString(childPad)
			if reSimpleIdent.MatchString(k) {
				b.WriteString(k)
			} else {
				kb, _ := json.Marshal(k)
				b.Write(kb)
			}
			b.WriteString(": ")
			b.WriteString(formatJSON5(val[k], depth+1, indent))
			b.WriteString(",\n")
		}
		b.WriteString(pad)
		b.WriteByte('}')
		return b.String()

	case []any:
		if len(val) == 0 {
			return "[]"
		}
		var b strings.Builder
		b.WriteString("[\n")
		for _, elem := range val {
			b.WriteString(childPad)
			b.WriteString(formatJSON5(elem, depth+1, indent))
			b.WriteString(",\n")
		}
		b.WriteString(pad)
		b.WriteByte(']')
		return b.String()

	case json.Number:
		return val.String()

	default:
		b, _ := json.Marshal(val)
		return string(b)
	}
}
