package httpapi

import (
	"log/slog"
	"net/http"
	"strings"
)

type coverageRequest struct {
	Prompt    string   `json:"prompt"`
	Questions []string `json:"questions"`
}

type coverageResponse struct {
	Score float64 `json:"score"`
}

// coverage returns {"score": 0-1} for a prompt and its current questions (RA-56).
func (h *handlers) coverage(w http.ResponseWriter, r *http.Request) {
	var req coverageRequest
	if !readJSON(w, r, &req) {
		return
	}
	if strings.TrimSpace(req.Prompt) == "" {
		writeError(w, http.StatusBadRequest, "prompt is required")
		return
	}
	if len(req.Questions) == 0 {
		writeError(w, http.StatusBadRequest, "questions are required")
		return
	}
	score, err := h.reasoning.Coverage(r.Context(), req.Prompt, req.Questions)
	if err != nil {
		slog.Error("coverage failed", "error", err)
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, coverageResponse{Score: score})
}
