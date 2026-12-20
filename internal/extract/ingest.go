package extract

import (
	"bytes"
	"fmt"
	"html"
	"io"
	"net/mail"
	"path/filepath"
	"regexp"
	"strings"
)

var (
	reScriptStyle = regexp.MustCompile(`(?is)<(script|style)[^>]*>.*?</(script|style)>`)
	reHTMLTags    = regexp.MustCompile(`<[^>]+>`)
	reMultiBlank  = regexp.MustCompile(`\n{3,}`)
	rePDFTextLit  = regexp.MustCompile(`\(([^()\\]*(?:\\.[^()\\]*)*)\)\s*Tj`)
)

// IngestDocument extracts plain text from supported upload formats (.txt, .md, .html, .eml, .pdf).
func IngestDocument(filename string, raw []byte) (string, error) {
	ext := strings.ToLower(filepath.Ext(strings.TrimSpace(filename)))
	switch ext {
	case "", ".txt", ".md", ".markdown", ".csv", ".log":
		return strings.TrimSpace(string(raw)), nil
	case ".html", ".htm":
		return extractHTMLText(string(raw)), nil
	case ".eml":
		return extractEMLText(raw)
	case ".pdf":
		return extractPDFText(raw)
	default:
		// Treat unknown text-like extensions as plain text if valid UTF-8 without NUL bytes.
		if bytes.IndexByte(raw, 0) != -1 {
			return "", fmt.Errorf("unsupported binary file format %q (supported: .txt, .md, .html, .eml, .pdf)", ext)
		}
		return strings.TrimSpace(string(raw)), nil
	}
}

func extractHTMLText(src string) string {
	cleaned := reScriptStyle.ReplaceAllString(src, "\n")
	cleaned = strings.ReplaceAll(cleaned, "<br>", "\n")
	cleaned = strings.ReplaceAll(cleaned, "<br/>", "\n")
	cleaned = strings.ReplaceAll(cleaned, "<br />", "\n")
	cleaned = strings.ReplaceAll(cleaned, "</p>", "\n")
	cleaned = strings.ReplaceAll(cleaned, "</div>", "\n")
	cleaned = strings.ReplaceAll(cleaned, "</tr>", "\n")
	cleaned = strings.ReplaceAll(cleaned, "</li>", "\n")
	cleaned = reHTMLTags.ReplaceAllString(cleaned, " ")
	cleaned = html.UnescapeString(cleaned)

	lines := strings.Split(cleaned, "\n")
	var out []string
	for _, line := range lines {
		t := strings.Join(strings.Fields(line), " ")
		if t != "" {
			out = append(out, t)
		}
	}
	return reMultiBlank.ReplaceAllString(strings.Join(out, "\n"), "\n\n")
}

func extractEMLText(raw []byte) (string, error) {
	msg, err := mail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		return "", fmt.Errorf("failed to parse .eml message: %w", err)
	}
	body, err := io.ReadAll(msg.Body)
	if err != nil {
		return "", fmt.Errorf("failed to read .eml body: %w", err)
	}
	var b strings.Builder
	for _, hdr := range []string{"From", "To", "Date", "Subject"} {
		if v := strings.TrimSpace(msg.Header.Get(hdr)); v != "" {
			fmt.Fprintf(&b, "%s: %s\n", hdr, v)
		}
	}
	b.WriteString("\n")
	bodyStr := string(body)
	if strings.Contains(strings.ToLower(msg.Header.Get("Content-Type")), "text/html") {
		bodyStr = extractHTMLText(bodyStr)
	}
	b.WriteString(strings.TrimSpace(bodyStr))
	return strings.TrimSpace(b.String()), nil
}

// extractPDFText performs lightweight stdlib extraction of literal text strings from
// uncompressed PDF text operators. Encrypted or scanned-image PDFs return an actionable error.
func extractPDFText(raw []byte) (string, error) {
	if !bytes.HasPrefix(raw, []byte("%PDF")) {
		return "", fmt.Errorf("file does not appear to be a valid PDF")
	}
	matches := rePDFTextLit.FindAllSubmatch(raw, -1)
	if len(matches) == 0 {
		return "", fmt.Errorf("no uncompressed text streams found in PDF; copy-paste text or convert scanned/compressed PDFs to .txt first")
	}
	var parts []string
	for _, m := range matches {
		s := string(m[1])
		s = strings.ReplaceAll(s, `\n`, "\n")
		s = strings.ReplaceAll(s, `\r`, "\r")
		s = strings.ReplaceAll(s, `\t`, "\t")
		s = strings.ReplaceAll(s, `\(`, "(")
		s = strings.ReplaceAll(s, `\)`, ")")
		s = strings.ReplaceAll(s, `\\`, `\`)
		if trimmed := strings.TrimSpace(s); trimmed != "" {
			parts = append(parts, trimmed)
		}
	}
	return strings.Join(parts, "\n"), nil
}
