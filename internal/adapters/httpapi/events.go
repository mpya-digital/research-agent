package httpapi

import (
	"context"
	"log/slog"
	"net/http"
	"regexp"
	"time"

	"github.com/mpya-digital/research-agent/internal/services"
)

// StatusSource is what the status stream reads from.
type StatusSource interface {
	// Subscribe returns status changes for a set until stop is called; the
	// channel is closed if the subscriber falls too far behind.
	Subscribe(setID string) (changes <-chan services.QuestionStatus, stop func())
	// SetStatuses returns the current status of every question in a set.
	SetStatuses(ctx context.Context, setID string) (statuses []services.QuestionStatus, found bool, err error)
}

var uuidPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// keepAlive is how often an idle stream sends a comment, so proxies don't close it.
const keepAlive = 15 * time.Second

// questionEvents streams the embedding status of an approved set (RA-63):
//
//	event: snapshot  data: {"questions": [{"questionId","status","error"}]}
//	event: status    data: {"questionId","status","error"}
//	event: complete  data: {}   (every question is done or failed)
func (h *handlers) questionEvents(w http.ResponseWriter, r *http.Request) {
	setID := r.PathValue("id")
	if !uuidPattern.MatchString(setID) {
		writeError(w, http.StatusNotFound, "unknown question set")
		return
	}

	// Subscribe before reading the snapshot, so no change can fall in between.
	changes, stop := h.statuses.Subscribe(setID)
	defer stop()
	statuses, found, err := h.statuses.SetStatuses(r.Context(), setID)
	if err != nil {
		slog.Error("read question statuses", "set", setID, "error", err)
		writeError(w, http.StatusInternalServerError, "could not read the question set")
		return
	}
	if !found {
		writeError(w, http.StatusNotFound, "unknown question set")
		return
	}

	stream, err := startSSE(w)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	open := map[string]bool{} // questions not yet done or failed
	for _, s := range statuses {
		if !s.Status.Finished() {
			open[s.QuestionID] = true
		}
	}
	if stream.send("snapshot", map[string]any{"questions": statuses}) != nil {
		return
	}

	ticker := time.NewTicker(keepAlive)
	defer ticker.Stop()
	for len(open) > 0 {
		select {
		case <-r.Context().Done():
			return
		case <-ticker.C:
			if stream.comment("keep-alive") != nil {
				return
			}
		case s, ok := <-changes:
			if !ok {
				return // fell behind; the browser reconnects and gets a fresh snapshot
			}
			if stream.send("status", s) != nil {
				return
			}
			if s.Status.Finished() {
				delete(open, s.QuestionID)
			}
		}
	}
	stream.send("complete", struct{}{})
}
