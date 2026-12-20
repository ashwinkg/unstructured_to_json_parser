package tools

import (
	"fmt"
	"strings"
)

// CurlResult holds parsed metadata and the pretty-printed JSON body from a cURL command.
type CurlResult struct {
	Method        string            `json:"method"`
	URL           string            `json:"url"`
	Headers       map[string]string `json:"headers"`
	FormattedBody string            `json:"formatted_body"`
	RawBody       string            `json:"raw_body"`
}

// ParseCurl parses a cURL command string and pretty-prints its JSON request body.
func ParseCurl(command string, indentSpec string) (CurlResult, error) {
	cleaned := strings.ReplaceAll(command, "\\\r\n", " ")
	cleaned = strings.ReplaceAll(cleaned, "\\\n", " ")
	tokens := splitShellTokens(cleaned)
	if len(tokens) == 0 {
		return CurlResult{}, fmt.Errorf("cURL command is empty")
	}

	res := CurlResult{
		Method:  "GET",
		Headers: make(map[string]string),
	}
	explicitMethod := false

	for i := 0; i < len(tokens); i++ {
		tok := tokens[i]
		if i == 0 && strings.EqualFold(tok, "curl") {
			continue
		}
		switch tok {
		case "-X", "--request":
			if i+1 < len(tokens) {
				i++
				res.Method = strings.ToUpper(tokens[i])
				explicitMethod = true
			}
		case "-H", "--header":
			if i+1 < len(tokens) {
				i++
				if k, v, ok := strings.Cut(tokens[i], ":"); ok {
					res.Headers[strings.TrimSpace(k)] = strings.TrimSpace(v)
				}
			}
		case "-d", "--data", "--data-raw", "--data-binary", "--data-ascii", "--json":
			if i+1 < len(tokens) {
				i++
				res.RawBody = tokens[i]
				if !explicitMethod {
					res.Method = "POST"
				}
			}
		default:
			if strings.HasPrefix(tok, "http://") || strings.HasPrefix(tok, "https://") {
				res.URL = tok
			} else if strings.HasPrefix(tok, "--data=") {
				res.RawBody = strings.TrimPrefix(tok, "--data=")
				if !explicitMethod {
					res.Method = "POST"
				}
			} else if strings.HasPrefix(tok, "--data-raw=") {
				res.RawBody = strings.TrimPrefix(tok, "--data-raw=")
				if !explicitMethod {
					res.Method = "POST"
				}
			}
		}
	}

	if strings.TrimSpace(res.RawBody) == "" {
		return res, fmt.Errorf("no request body (-d / --data / --data-raw / --json) found in cURL command")
	}

	formatted, vr := Format(res.RawBody, indentSpec)
	if !vr.Valid {
		return res, fmt.Errorf("cURL body is not valid JSON: %s %s", vr.Message, vr.Hint)
	}
	res.FormattedBody = formatted
	return res, nil
}

func splitShellTokens(s string) []string {
	var tokens []string
	var cur strings.Builder
	inSingle := false
	inDouble := false
	escaped := false

	flush := func() {
		if cur.Len() > 0 {
			tokens = append(tokens, cur.String())
			cur.Reset()
		}
	}

	for i := 0; i < len(s); i++ {
		c := s[i]
		if escaped {
			cur.WriteByte(c)
			escaped = false
			continue
		}
		if inSingle {
			if c == '\'' {
				inSingle = false
			} else {
				cur.WriteByte(c)
			}
			continue
		}
		if inDouble {
			if c == '\\' && i+1 < len(s) && (s[i+1] == '"' || s[i+1] == '\\' || s[i+1] == '$') {
				escaped = true
				continue
			}
			if c == '"' {
				inDouble = false
			} else {
				cur.WriteByte(c)
			}
			continue
		}

		switch c {
		case '\\':
			escaped = true
		case '\'':
			inSingle = true
		case '"':
			inDouble = true
		case ' ', '\t', '\n', '\r':
			flush()
		default:
			cur.WriteByte(c)
		}
	}
	flush()
	return tokens
}
