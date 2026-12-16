// Package httpapi is the HTTP adapter: the /api endpoints the frontend calls.
package httpapi

import (
	"encoding/json"
	"log/slog"
	"net/http"

	"github.com/mpya-digital/research-agent/internal/services"
)

// Deps are what the endpoints need.
type Deps struct {
	Reasoning *services.ReasoningService
	Approvals services.ApprovalStore
	Statuses  StatusSource
}

type handlers struct {
	reasoning *services.ReasoningService
	approvals services.ApprovalStore
	statuses  StatusSource
}

// NewHandler returns the router for all /api endpoints.
func NewHandler(deps Deps) *http.ServeMux {
	h := &handlers{reasoning: deps.Reasoning, approvals: deps.Approvals, statuses: deps.Statuses}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/health", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	mux.HandleFunc("POST /api/decompose", h.decompose)
	mux.HandleFunc("POST /api/regenerate", h.regenerate)
	mux.HandleFunc("POST /api/coverage", h.coverage)
	mux.HandleFunc("POST /api/question-sets", h.approve)
	mux.HandleFunc("GET /api/question-sets/{id}/events", h.questionEvents)
	return mux
}

// apiError is the error body every endpoint uses: {"error": "..."}.
type apiError struct {
	Error string `json:"error"`
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(body); err != nil {
		slog.Warn("write response", "error", err)
	}
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, apiError{Error: msg})
}
