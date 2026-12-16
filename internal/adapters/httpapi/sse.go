package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"
)

// sseStream writes Server-Sent Events: "event: <name>\ndata: <json>\n\n".
type sseStream struct {
	w       http.ResponseWriter
	flusher http.Flusher
}

// startSSE sends the event-stream headers. Call it before the first event;
// errors before that can still be sent as a normal JSON error.
func startSSE(w http.ResponseWriter) (*sseStream, error) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		return nil, fmt.Errorf("streaming not supported")
	}
	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-cache")
	h.Set("Connection", "keep-alive")
	h.Set("X-Accel-Buffering", "no") // don't let proxies hold events back
	w.WriteHeader(http.StatusOK)
	flusher.Flush()
	return &sseStream{w: w, flusher: flusher}, nil
}

// send writes one event and flushes it. An error means the client is gone.
func (s *sseStream) send(event string, data any) error {
	payload, err := json.Marshal(data)
	if err != nil {
		return err
	}
	if _, err := fmt.Fprintf(s.w, "event: %s\ndata: %s\n\n", event, payload); err != nil {
		return err
	}
	s.flusher.Flush()
	return nil
}

// comment writes an SSE comment line, which browsers ignore; used to keep the connection open.
func (s *sseStream) comment(text string) error {
	if _, err := fmt.Fprintf(s.w, ": %s\n\n", text); err != nil {
		return err
	}
	s.flusher.Flush()
	return nil
}
