package handlers

import (
	"encoding/json"
	"errors"
	"net/http"

	"unstructured_to_json_parser/internal/repair"
	"unstructured_to_json_parser/internal/tools"
)

// ToolkitRequest is the JSON payload for core toolkit operations.
type ToolkitRequest struct {
	Input  string `json:"input"`
	Indent string `json:"indent,omitempty"`
}

// ToolkitResponse is the unified JSON response for format/validate/minify/fix.
type ToolkitResponse struct {
	Valid   bool     `json:"valid"`
	Output  string   `json:"output,omitempty"`
	Message string   `json:"message"`
	Hint    string   `json:"hint,omitempty"`
	Line    int      `json:"line,omitempty"`
	Column  int      `json:"column,omitempty"`
	Fixes   []string `json:"fixes,omitempty"`
}

// ToolkitHandler handles core JSON editor API endpoints.
type ToolkitHandler struct{}

func NewToolkitHandler() *ToolkitHandler {
	return &ToolkitHandler{}
}

func (h *ToolkitHandler) Validate(w http.ResponseWriter, r *http.Request) {
	req, ok := decodeToolkitRequest(w, r)
	if !ok {
		return
	}
	vr := tools.Validate(req.Input)
	writeJSON(w, http.StatusOK, ToolkitResponse{
		Valid:   vr.Valid,
		Message: vr.Message,
		Hint:    vr.Hint,
		Line:    vr.Line,
		Column:  vr.Column,
	})
}

func (h *ToolkitHandler) Format(w http.ResponseWriter, r *http.Request) {
	req, ok := decodeToolkitRequest(w, r)
	if !ok {
		return
	}
	out, vr := tools.Format(req.Input, req.Indent)
	if !vr.Valid {
		writeJSON(w, http.StatusOK, ToolkitResponse{
			Valid:   false,
			Message: vr.Message,
			Hint:    vr.Hint,
			Line:    vr.Line,
			Column:  vr.Column,
		})
		return
	}
	writeJSON(w, http.StatusOK, ToolkitResponse{
		Valid:   true,
		Output:  out,
		Message: "Formatted successfully",
	})
}

func (h *ToolkitHandler) Minify(w http.ResponseWriter, r *http.Request) {
	req, ok := decodeToolkitRequest(w, r)
	if !ok {
		return
	}
	out, vr := tools.Minify(req.Input)
	if !vr.Valid {
		writeJSON(w, http.StatusOK, ToolkitResponse{
			Valid:   false,
			Message: vr.Message,
			Hint:    vr.Hint,
			Line:    vr.Line,
			Column:  vr.Column,
		})
		return
	}
	writeJSON(w, http.StatusOK, ToolkitResponse{
		Valid:   true,
		Output:  out,
		Message: "Minified to single line",
	})
}

func (h *ToolkitHandler) Fix(w http.ResponseWriter, r *http.Request) {
	req, ok := decodeToolkitRequest(w, r)
	if !ok {
		return
	}
	res := repair.Repair(req.Input)
	if !res.Valid {
		vr := tools.Validate(res.Output)
		writeJSON(w, http.StatusOK, ToolkitResponse{
			Valid:   false,
			Output:  res.Output,
			Fixes:   res.Fixes,
			Message: "Auto-Fix could not fully repair this JSON: " + vr.Message,
			Hint:    vr.Hint,
			Line:    vr.Line,
			Column:  vr.Column,
		})
		return
	}

	formatted, _ := tools.Format(res.Output, req.Indent)
	if formatted == "" {
		formatted = res.Output
	}
	msg := "JSON is already valid"
	if len(res.Fixes) > 0 {
		msg = "Repaired JSON successfully"
	}
	writeJSON(w, http.StatusOK, ToolkitResponse{
		Valid:   true,
		Output:  formatted,
		Fixes:   res.Fixes,
		Message: msg,
	})
}

func decodeToolkitRequest(w http.ResponseWriter, r *http.Request) (ToolkitRequest, bool) {
	var req ToolkitRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			writeJSON(w, http.StatusRequestEntityTooLarge, ToolkitResponse{
				Valid:   false,
				Message: "Request payload exceeds the maximum allowed size.",
				Hint:    "Reduce the input size or increase JSONFORGE_MAX_BODY_BYTES.",
			})
			return req, false
		}
		writeJSON(w, http.StatusBadRequest, ToolkitResponse{
			Valid:   false,
			Message: "Malformed request payload.",
			Hint:    "Send a JSON body with an \"input\" string field.",
		})
		return req, false
	}
	return req, true
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}
