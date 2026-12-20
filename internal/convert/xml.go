package convert

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"unstructured_to_json_parser/internal/tools"
)

// JSONToXML converts valid JSON into well-formed, indented XML.
// If the top-level JSON is an object with a single key, that key becomes the root element
// unless rootName is explicitly provided; otherwise rootName (default "root") wraps it.
func JSONToXML(input string, rootName string) (string, error) {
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

	var buf bytes.Buffer
	buf.WriteString(xml.Header)
	enc := xml.NewEncoder(&buf)
	enc.Indent("", "  ")

	if obj, ok := data.(map[string]any); ok && len(obj) == 1 && strings.TrimSpace(rootName) == "" {
		for k, v := range obj {
			if err := writeXMLElement(enc, sanitizeXMLTag(k), v); err != nil {
				return "", err
			}
		}
	} else {
		root := sanitizeXMLTag(rootName)
		if root == "" {
			root = "root"
		}
		if err := writeXMLElement(enc, root, data); err != nil {
			return "", err
		}
	}

	if err := enc.Flush(); err != nil {
		return "", fmt.Errorf("failed to flush XML: %w", err)
	}
	return strings.TrimRight(buf.String(), "\n"), nil
}

func writeXMLElement(enc *xml.Encoder, tag string, val any) error {
	switch v := val.(type) {
	case nil:
		start := xml.StartElement{Name: xml.Name{Local: tag}}
		if err := enc.EncodeToken(start); err != nil {
			return err
		}
		return enc.EncodeToken(start.End())

	case map[string]any:
		var attrs []xml.Attr
		var textVal any
		var childKeys []string

		for k, cv := range v {
			switch {
			case strings.HasPrefix(k, "@") && len(k) > 1:
				attrs = append(attrs, xml.Attr{
					Name:  xml.Name{Local: sanitizeXMLTag(k[1:])},
					Value: scalarToString(cv),
				})
			case k == "#text":
				textVal = cv
			default:
				childKeys = append(childKeys, k)
			}
		}
		sort.Slice(attrs, func(i, j int) bool { return attrs[i].Name.Local < attrs[j].Name.Local })
		sort.Strings(childKeys)

		start := xml.StartElement{Name: xml.Name{Local: tag}, Attr: attrs}
		if err := enc.EncodeToken(start); err != nil {
			return err
		}
		if textVal != nil {
			if err := enc.EncodeToken(xml.CharData(scalarToString(textVal))); err != nil {
				return err
			}
		}
		for _, k := range childKeys {
			childTag := sanitizeXMLTag(k)
			cv := v[k]
			if arr, ok := cv.([]any); ok {
				for _, elem := range arr {
					if err := writeXMLElement(enc, childTag, elem); err != nil {
						return err
					}
				}
			} else {
				if err := writeXMLElement(enc, childTag, cv); err != nil {
					return err
				}
			}
		}
		return enc.EncodeToken(start.End())

	case []any:
		start := xml.StartElement{Name: xml.Name{Local: tag}}
		if err := enc.EncodeToken(start); err != nil {
			return err
		}
		for _, elem := range v {
			if err := writeXMLElement(enc, "item", elem); err != nil {
				return err
			}
		}
		return enc.EncodeToken(start.End())

	default:
		start := xml.StartElement{Name: xml.Name{Local: tag}}
		if err := enc.EncodeToken(start); err != nil {
			return err
		}
		if err := enc.EncodeToken(xml.CharData(scalarToString(v))); err != nil {
			return err
		}
		return enc.EncodeToken(start.End())
	}
}

type xmlNode struct {
	name     string
	attrs    map[string]string
	children []*xmlNode
	text     strings.Builder
}

// XMLToJSON parses well-formed XML into a formatted JSON object.
func XMLToJSON(input string, indent string) (string, error) {
	trimmed := strings.TrimSpace(input)
	if trimmed == "" {
		return "", fmt.Errorf("XML input is empty; paste or upload an XML document")
	}

	dec := xml.NewDecoder(strings.NewReader(trimmed))
	var stack []*xmlNode
	var root *xmlNode

	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", fmt.Errorf("invalid XML syntax: %w", err)
		}

		switch t := tok.(type) {
		case xml.StartElement:
			node := &xmlNode{name: t.Name.Local}
			if len(t.Attr) > 0 {
				node.attrs = make(map[string]string, len(t.Attr))
				for _, a := range t.Attr {
					node.attrs["@"+a.Name.Local] = a.Value
				}
			}
			if len(stack) > 0 {
				parent := stack[len(stack)-1]
				parent.children = append(parent.children, node)
			} else {
				root = node
			}
			stack = append(stack, node)

		case xml.CharData:
			if len(stack) > 0 {
				stack[len(stack)-1].text.Write(t)
			}

		case xml.EndElement:
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
		}
	}

	if root == nil {
		return "", fmt.Errorf("no XML root element found")
	}

	result := map[string]any{
		root.name: xmlNodeToValue(root),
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

func xmlNodeToValue(n *xmlNode) any {
	text := strings.TrimSpace(n.text.String())

	// Leaf node with no attributes or children
	if len(n.attrs) == 0 && len(n.children) == 0 {
		if text == "" {
			return nil
		}
		return parseScalar(text)
	}

	obj := make(map[string]any)
	for k, v := range n.attrs {
		obj[k] = v
	}
	if text != "" {
		obj["#text"] = parseScalar(text)
	}

	for _, child := range n.children {
		val := xmlNodeToValue(child)
		if existing, exists := obj[child.name]; exists {
			if slice, ok := existing.([]any); ok {
				obj[child.name] = append(slice, val)
			} else {
				obj[child.name] = []any{existing, val}
			}
		} else {
			obj[child.name] = val
		}
	}

	return obj
}

func sanitizeXMLTag(name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return "item"
	}
	var out strings.Builder
	for i, r := range name {
		if i == 0 {
			if unicode.IsLetter(r) || r == '_' {
				out.WriteRune(r)
			} else {
				out.WriteByte('_')
				if unicode.IsDigit(r) || r == '-' || r == '.' {
					out.WriteRune(r)
				}
			}
			continue
		}
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '-' || r == '.' {
			out.WriteRune(r)
		} else {
			out.WriteByte('_')
		}
	}
	return out.String()
}

func scalarToString(v any) string {
	switch t := v.(type) {
	case nil:
		return ""
	case string:
		return t
	case json.Number:
		return t.String()
	case bool:
		return strconv.FormatBool(t)
	default:
		return fmt.Sprint(t)
	}
}

func parseScalar(s string) any {
	switch s {
	case "true":
		return true
	case "false":
		return false
	case "null":
		return nil
	}
	// Preserve strings with leading zeros (e.g. zip codes "02139", IDs "007")
	if len(s) > 1 && s[0] == '0' && s[1] != '.' {
		return s
	}
	if i, err := strconv.ParseInt(s, 10, 64); err == nil {
		return i
	}
	if f, err := strconv.ParseFloat(s, 64); err == nil && !strings.ContainsAny(s, "iInN") {
		return f
	}
	return s
}
