package handlers

import (
	"encoding/json"
	"net/http"

	"unstructured_to_json_parser/internal/tools"
)

// ToolsHandler serves additional Phase 5 JSON utilities and the SSRF-guarded URL loader.
type ToolsHandler struct{}

func NewToolsHandler() *ToolsHandler {
	return &ToolsHandler{}
}

func (h *ToolsHandler) FetchURL(w http.ResponseWriter, r *http.Request) {
	rawURL := r.URL.Query().Get("url")
	if rawURL == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"valid":   false,
			"message": "Missing url query parameter.",
			"hint":    "Pass ?url=https://example.com/data.json",
		})
		return
	}

	body, err := tools.FetchURL(r.Context(), rawURL, 2*1024*1024)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"valid":   false,
			"message": err.Error(),
			"hint":    "Provide a publicly reachable http:// or https:// URL returning JSON (private and loopback addresses are blocked).",
		})
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"valid":   true,
		"output":  body,
		"message": "Loaded JSON from URL",
	})
}

func (h *ToolsHandler) Compare(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Left     string `json:"left"`
		Right    string `json:"right"`
		Semantic bool   `json:"semantic"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"valid": false, "message": "Malformed compare request."})
		return
	}
	res, err := tools.Compare(req.Left, req.Right, req.Semantic)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"valid": false, "message": err.Error(), "hint": "Ensure both left and right inputs are valid JSON."})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"valid":  true,
		"result": res,
	})
}

func (h *ToolsHandler) Sort(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Input      string `json:"input"`
		Descending bool   `json:"descending"`
		Indent     string `json:"indent"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"valid": false, "message": "Malformed sort request."})
		return
	}
	out, err := tools.SortKeys(req.Input, req.Descending, req.Indent)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"valid": false, "message": err.Error(), "hint": "Ensure input is valid JSON before sorting keys."})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"valid": true, "output": out, "message": "Keys sorted recursively"})
}

func (h *ToolsHandler) Query(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Input  string `json:"input"`
		Expr   string `json:"expr"`
		Indent string `json:"indent"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"valid": false, "message": "Malformed query request."})
		return
	}
	out, count, err := tools.QueryJSONPath(req.Input, req.Expr, req.Indent)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"valid": false, "message": err.Error(), "hint": "Use standard JSONPath syntax such as $.items[*].name or $..price."})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"valid": true, "output": out, "count": count, "message": "JSONPath query complete"})
}

func (h *ToolsHandler) Stats(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Input string `json:"input"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"valid": false, "message": "Malformed stats request."})
		return
	}
	st, err := tools.ComputeStats(req.Input)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"valid": false, "message": err.Error(), "hint": "Provide valid JSON to count nodes and depth."})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"valid": true, "stats": st, "message": "Stats calculated"})
}

func (h *ToolsHandler) Stringify(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Input string `json:"input"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"valid": false, "message": "Malformed request."})
		return
	}
	out, err := tools.Stringify(req.Input)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"valid": false, "message": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"valid": true, "output": out, "message": "Stringified & escaped"})
}

func (h *ToolsHandler) Unescape(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Input  string `json:"input"`
		Indent string `json:"indent"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"valid": false, "message": "Malformed request."})
		return
	}
	out, err := tools.Unescape(req.Input, req.Indent)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"valid": false, "message": err.Error(), "hint": "Paste an escaped JSON string literal (e.g. \"{\\\"a\\\":1}\")."})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"valid": true, "output": out, "message": "Unescaped successfully"})
}

func (h *ToolsHandler) JSON5(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Input      string `json:"input"`
		OutputMode string `json:"output_mode"`
		Indent     string `json:"indent"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"valid": false, "message": "Malformed request."})
		return
	}
	out, err := tools.ParseJSON5OrJSONC(req.Input, req.OutputMode, req.Indent)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"valid": false, "message": err.Error(), "hint": "Check JSON5/JSONC syntax (unquoted keys, single quotes, comments, trailing commas are supported)."})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"valid": true, "output": out, "message": "Parsed JSON5/JSONC"})
}

func (h *ToolsHandler) Curl(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Command string `json:"command"`
		Indent  string `json:"indent"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"valid": false, "message": "Malformed request."})
		return
	}
	res, err := tools.ParseCurl(req.Command, req.Indent)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"valid": false, "message": err.Error(), "hint": "Paste a cURL command containing a JSON body via -d, --data, --data-raw, or --json."})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"valid": true, "result": res, "output": res.FormattedBody, "message": "Formatted cURL JSON body"})
}

func (h *ToolsHandler) InferSchema(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Input  string `json:"input"`
		Title  string `json:"title"`
		Indent string `json:"indent"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"valid": false, "message": "Malformed request."})
		return
	}
	out, err := tools.InferJSONSchema(req.Input, req.Title, req.Indent)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"valid": false, "message": err.Error(), "hint": "Provide a valid JSON sample to infer its draft 2020-12 JSON Schema."})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"valid": true, "output": out, "message": "Inferred draft 2020-12 JSON Schema"})
}

func (h *ToolsHandler) ToGoStruct(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Input     string `json:"input"`
		RootName  string `json:"root_name"`
		OmitEmpty bool   `json:"omitempty"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"valid": false, "message": "Malformed request."})
		return
	}
	out, err := tools.JSONToGoStruct(req.Input, req.RootName, req.OmitEmpty)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"valid": false, "message": err.Error(), "hint": "Provide a valid JSON object or array."})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"valid": true, "output": out, "message": "Generated Go structs"})
}
