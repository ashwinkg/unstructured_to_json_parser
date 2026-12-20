package handlers

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"unstructured_to_json_parser/internal/convert"
)

// ConvertRequest describes a bidirectional conversion request.
type ConvertRequest struct {
	Input        string `json:"input"`
	Mode         string `json:"mode"`
	Indent       string `json:"indent,omitempty"`
	RootName     string `json:"root_name,omitempty"`
	FlattenSep   string `json:"flatten_sep,omitempty"`
	ArrayMode    string `json:"array_mode,omitempty"`
	ArrayJoinSep string `json:"array_join_sep,omitempty"`
	Unflatten    bool   `json:"unflatten,omitempty"`
}

// ConvertResponse is returned by POST /api/convert.
type ConvertResponse struct {
	Valid   bool   `json:"valid"`
	Output  string `json:"output,omitempty"`
	Message string `json:"message"`
	Hint    string `json:"hint,omitempty"`
}

// ConvertHandler serves bidirectional data format conversions.
type ConvertHandler struct{}

func NewConvertHandler() *ConvertHandler {
	return &ConvertHandler{}
}

func (h *ConvertHandler) Convert(w http.ResponseWriter, r *http.Request) {
	var req ConvertRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			writeJSON(w, http.StatusRequestEntityTooLarge, ConvertResponse{
				Valid:   false,
				Message: "Input exceeds maximum allowed payload size.",
				Hint:    "Split the file into smaller chunks or increase JSONFORGE_MAX_BODY_BYTES.",
			})
			return
		}
		writeJSON(w, http.StatusBadRequest, ConvertResponse{
			Valid:   false,
			Message: "Malformed conversion request.",
			Hint:    "Send a JSON payload with \"input\" and \"mode\" fields.",
		})
		return
	}

	csvOpts := convert.CSVOptions{
		FlattenSep:   req.FlattenSep,
		ArrayMode:    req.ArrayMode,
		ArrayJoinSep: req.ArrayJoinSep,
		Unflatten:    req.Unflatten,
	}

	var (
		out string
		err error
	)

	mode := strings.ToLower(strings.TrimSpace(req.Mode))
	switch mode {
	case "json-to-yaml":
		out, err = convert.JSONToYAML(req.Input)
	case "yaml-to-json":
		out, err = convert.YAMLToJSON(req.Input, req.Indent)
	case "json-to-xml":
		out, err = convert.JSONToXML(req.Input, req.RootName)
	case "xml-to-json":
		out, err = convert.XMLToJSON(req.Input, req.Indent)
	case "json-to-csv":
		out, err = convert.JSONToCSV(req.Input, csvOpts)
	case "csv-to-json":
		out, err = convert.CSVToJSON(req.Input, csvOpts, req.Indent)
	case "json-to-tsv":
		out, err = convert.JSONToTSV(req.Input, csvOpts)
	case "tsv-to-json":
		out, err = convert.TSVToJSON(req.Input, csvOpts, req.Indent)
	case "json-to-base64":
		out, err = convert.JSONToBase64(req.Input)
	case "base64-to-json":
		out, err = convert.Base64ToJSON(req.Input, req.Indent)
	case "json-to-url":
		out, err = convert.JSONToURLEncoded(req.Input)
	case "url-to-json":
		out, err = convert.URLDecodedToJSON(req.Input, req.Indent)
	default:
		writeJSON(w, http.StatusBadRequest, ConvertResponse{
			Valid:   false,
			Message: "Unsupported conversion mode: " + req.Mode,
			Hint:    "Choose one of the supported formats (YAML, XML, CSV, TSV, Base64, URL).",
		})
		return
	}

	if err != nil {
		writeJSON(w, http.StatusOK, ConvertResponse{
			Valid:   false,
			Message: err.Error(),
			Hint:    hintForMode(mode),
		})
		return
	}

	writeJSON(w, http.StatusOK, ConvertResponse{
		Valid:   true,
		Output:  out,
		Message: "Converted successfully (" + mode + ")",
	})
}

func hintForMode(mode string) string {
	switch {
	case strings.HasPrefix(mode, "json-to-"):
		return "Ensure the input is valid JSON (try running Auto-Fix in the JSON Toolkit tab first)."
	case mode == "yaml-to-json":
		return "Check YAML indentation (spaces, not tabs) and colon spacing."
	case mode == "xml-to-json":
		return "Ensure XML tags are properly nested and closed with a single root element."
	case mode == "csv-to-json" || mode == "tsv-to-json":
		return "Ensure the first line contains column headers and quoted fields are balanced."
	case mode == "base64-to-json":
		return "Provide valid Base64 whose decoded content is valid JSON."
	case mode == "url-to-json":
		return "Provide a valid percent-encoded string whose decoded content is valid JSON."
	default:
		return "Check the input format and retry."
	}
}
