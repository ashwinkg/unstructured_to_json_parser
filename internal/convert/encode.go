package convert

import (
	"encoding/base64"
	"fmt"
	"net/url"
	"strings"

	"unstructured_to_json_parser/internal/tools"
)

// JSONToBase64 validates JSON input and returns its Base64 encoding.
func JSONToBase64(input string) (string, error) {
	vr := tools.Validate(input)
	if !vr.Valid {
		return "", fmt.Errorf("%s %s", vr.Message, vr.Hint)
	}
	return base64.StdEncoding.EncodeToString([]byte(strings.TrimSpace(input))), nil
}

// Base64ToJSON decodes a Base64 string (standard, URL-safe, padded or unpadded),
// validates that the decoded payload is JSON, and formats it.
func Base64ToJSON(input string, indent string) (string, error) {
	cleaned := strings.Map(func(r rune) rune {
		if r == ' ' || r == '\n' || r == '\r' || r == '\t' {
			return -1
		}
		return r
	}, input)
	if cleaned == "" {
		return "", fmt.Errorf("Base64 input is empty; paste a Base64-encoded JSON string")
	}

	encodings := []*base64.Encoding{
		base64.StdEncoding,
		base64.RawStdEncoding,
		base64.URLEncoding,
		base64.RawURLEncoding,
	}

	var decoded []byte
	var lastErr error
	for _, enc := range encodings {
		b, err := enc.DecodeString(cleaned)
		if err == nil {
			decoded = b
			lastErr = nil
			break
		}
		lastErr = err
	}
	if lastErr != nil {
		return "", fmt.Errorf("invalid Base64 input: %w", lastErr)
	}

	formatted, vr := tools.Format(string(decoded), indent)
	if !vr.Valid {
		return "", fmt.Errorf("decoded Base64 is not valid JSON: %s %s", vr.Message, vr.Hint)
	}
	return formatted, nil
}

// JSONToURLEncoded validates JSON input and URL-encodes it.
func JSONToURLEncoded(input string) (string, error) {
	vr := tools.Validate(input)
	if !vr.Valid {
		return "", fmt.Errorf("%s %s", vr.Message, vr.Hint)
	}
	return url.QueryEscape(strings.TrimSpace(input)), nil
}

// URLDecodedToJSON URL-decodes input, validates that it is JSON, and formats it.
func URLDecodedToJSON(input string, indent string) (string, error) {
	trimmed := strings.TrimSpace(input)
	if trimmed == "" {
		return "", fmt.Errorf("URL-encoded input is empty; paste a URL-encoded JSON string")
	}
	decoded, err := url.QueryUnescape(trimmed)
	if err != nil {
		return "", fmt.Errorf("invalid URL-encoded string: %w", err)
	}
	formatted, vr := tools.Format(decoded, indent)
	if !vr.Valid {
		return "", fmt.Errorf("URL-decoded text is not valid JSON: %s %s", vr.Message, vr.Hint)
	}
	return formatted, nil
}
