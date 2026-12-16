package httpapi

import (
	"net/http"
	"strings"

	"github.com/mpya-digital/research-agent/internal/services"
)

type regenerateRequest struct {
	Prompt  string                       `json:"prompt"`
	Kept    []services.GeneratedQuestion `json:"kept"`
	Replace []struct {
		ID string `json:"id"`
		services.GeneratedQuestion
	} `json:"replace"`
}

type replacement struct {
	services.GeneratedQuestion
	Replaces string `json:"replaces"`
}

// regenerate streams one replacement per selected question (RA-57):
//
//	event: question  data: {"text","rationale","aspect","level","replaces"}
//	event: done      data: {}
//	event: error     data: {"error": "..."}
func (h *handlers) regenerate(w http.ResponseWriter, r *http.Request) {
	var req regenerateRequest
	if !readJSON(w, r, &req) {
		return
	}
	if strings.TrimSpace(req.Prompt) == "" {
		writeError(w, http.StatusBadRequest, "prompt is required")
		return
	}
	if len(req.Replace) == 0 {
		writeError(w, http.StatusBadRequest, "replace is required")
		return
	}
	replace := make([]services.QuestionToReplace, len(req.Replace))
	for i, q := range req.Replace {
		if q.ID == "" {
			writeError(w, http.StatusBadRequest, "every question in replace needs an id")
			return
		}
		replace[i] = services.QuestionToReplace{ID: q.ID, GeneratedQuestion: q.GeneratedQuestion}
	}

	stream, err := startSSE(w)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	err = h.reasoning.Regenerate(r.Context(), req.Prompt, req.Kept, replace, func(replaces string, q services.GeneratedQuestion) error {
		return stream.send("question", replacement{GeneratedQuestion: q, Replaces: replaces})
	})
	finishStream(r, stream, err)
}
