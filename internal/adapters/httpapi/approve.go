package httpapi

import (
	"errors"
	"log/slog"
	"net/http"

	"github.com/mpya-digital/research-agent/internal/services"
)

type approveRequest struct {
	Prompt    string                      `json:"prompt"`
	Questions []services.ApprovedQuestion `json:"questions"`
}

type approveResponse struct {
	SetID       string   `json:"setId"`
	QuestionIDs []string `json:"questionIds"`
}

// approve saves the final question set and queues one embedding job per
// question (RA-58). It answers right away; embedding runs in the background.
func (h *handlers) approve(w http.ResponseWriter, r *http.Request) {
	var req approveRequest
	if !readJSON(w, r, &req) {
		return
	}
	setID, ids, err := h.reasoning.Approve(r.Context(), h.approvals, req.Prompt, req.Questions)
	var invalid *services.ValidationError
	switch {
	case errors.As(err, &invalid):
		writeError(w, http.StatusBadRequest, invalid.Msg)
	case err != nil:
		slog.Error("approve failed", "error", err)
		writeError(w, http.StatusInternalServerError, "could not save the question set")
	default:
		writeJSON(w, http.StatusCreated, approveResponse{SetID: setID, QuestionIDs: ids})
	}
}
