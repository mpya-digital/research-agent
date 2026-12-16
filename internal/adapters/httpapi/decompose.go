package httpapi

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/mpya-digital/research-agent/internal/services"
)

type decomposeRequest struct {
	Prompt string `json:"prompt"`
}

// decompose streams questions for a prompt (RA-55):
//
//	event: question  data: {"text","rationale","aspect","level"}
//	event: done      data: {}
//	event: error     data: {"error": "..."}
func (h *handlers) decompose(w http.ResponseWriter, r *http.Request) {
	var req decomposeRequest
	if !readJSON(w, r, &req) {
		return
	}
	if strings.TrimSpace(req.Prompt) == "" {
		writeError(w, http.StatusBadRequest, "prompt is required")
		return
	}

	stream, err := startSSE(w)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	err = h.reasoning.Decompose(r.Context(), req.Prompt, func(q services.GeneratedQuestion) error {
		return stream.send("question", q)
	})
	finishStream(r, stream, err)
}

// finishStream ends a question stream with done, or with an error event.
func finishStream(r *http.Request, stream *sseStream, err error) {
	if r.Context().Err() != nil {
		return // the client left; nobody to tell
	}
	if err != nil {
		slog.Error("question stream failed", "path", r.URL.Path, "error", err)
		stream.send("error", apiError{Error: err.Error()})
		return
	}
	stream.send("done", struct{}{})
}

// readJSON decodes the request body, or writes a 400 and returns false.
func readJSON(w http.ResponseWriter, r *http.Request, out any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	if err := dec.Decode(out); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			writeError(w, http.StatusRequestEntityTooLarge, "request body too large")
		} else {
			writeError(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
		}
		return false
	}
	return true
}
