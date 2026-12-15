package ollama

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/mpya-digital/research-agent/internal/services"
)

type recorded struct {
	method, path string
	body         map[string]any
}

// serve starts a fake model server that records the last request and replies with status/body.
func serve(t *testing.T, cfg Config, status int, body string) (*Client, *recorded) {
	t.Helper()
	var got recorded
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		got = recorded{method: r.Method, path: r.URL.Path}
		json.Unmarshal(raw, &got.body)
		w.WriteHeader(status)
		w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	cfg.BaseURL = srv.URL + "/" // trailing slash is trimmed
	if cfg.GenerationModel == "" {
		cfg.GenerationModel = "gen-model"
	}
	if cfg.EmbeddingModel == "" {
		cfg.EmbeddingModel = "embed-model"
	}
	return NewClient(cfg, srv.Client()), &got
}

// sse builds a streamed chat response from delta objects.
func sse(deltas ...string) string {
	var b strings.Builder
	for _, d := range deltas {
		b.WriteString(`data: {"choices":[{"index":0,"delta":` + d + `}]}` + "\n\n")
	}
	b.WriteString("data: [DONE]\n\n")
	return b.String()
}

func collect(c *Client, ctx context.Context) ([]services.GenerationChunk, error) {
	var chunks []services.GenerationChunk
	err := c.Generate(ctx, []services.Message{{Role: "user", Content: "Hi"}}, func(ch services.GenerationChunk) error {
		chunks = append(chunks, ch)
		return nil
	})
	return chunks, err
}

func join(chunks []services.GenerationChunk) (answer, reasoning string) {
	for _, c := range chunks {
		answer += c.Answer
		reasoning += c.Reasoning
	}
	return
}

func TestGenerateRequest(t *testing.T) {
	c, req := serve(t, Config{}, http.StatusOK, sse(`{"content":"ok"}`))
	err := c.Generate(context.Background(), []services.Message{{Role: "system", Content: "Be brief"}, {Role: "user", Content: "Hi"}},
		func(services.GenerationChunk) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	if req.method != http.MethodPost || req.path != "/v1/chat/completions" {
		t.Errorf("request = %s %s", req.method, req.path)
	}
	want := map[string]any{
		"model":  "gen-model",
		"stream": true,
		"messages": []any{
			map[string]any{"role": "system", "content": "Be brief"},
			map[string]any{"role": "user", "content": "Hi"},
		},
	}
	if !reflect.DeepEqual(req.body, want) {
		t.Errorf("body = %v, want %v (no reasoning_effort when unset)", req.body, want)
	}
}

func TestGenerateSendsReasoningEffortWhenSet(t *testing.T) {
	c, req := serve(t, Config{ReasoningEffort: "none"}, http.StatusOK, sse(`{"content":"ok"}`))
	if _, err := collect(c, context.Background()); err != nil {
		t.Fatal(err)
	}
	if req.body["reasoning_effort"] != "none" {
		t.Errorf("reasoning_effort = %v, want none", req.body["reasoning_effort"])
	}
}

func TestGenerateStreamsAnswer(t *testing.T) {
	c, _ := serve(t, Config{}, http.StatusOK, sse(`{"role":"assistant","content":""}`, `{"content":"Mit"}`, `{"content":"sui"}`))
	chunks, err := collect(c, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(chunks) != 2 {
		t.Errorf("got %d chunks, want 2 (empty deltas are skipped): %+v", len(chunks), chunks)
	}
	if answer, reasoning := join(chunks); answer != "Mitsui" || reasoning != "" {
		t.Errorf("answer %q, reasoning %q", answer, reasoning)
	}
}

func TestGenerateSeparatesReasoning(t *testing.T) {
	tests := map[string]string{
		"ollama reasoning field": sse(`{"reasoning":"hmm "}`, `{"reasoning":"ok"}`, `{"content":"Answer"}`),
		"vllm reasoning_content": sse(`{"reasoning_content":"hmm "}`, `{"reasoning_content":"ok"}`, `{"content":"Answer"}`),
		"think tags in content":  sse(`{"content":"<think>hmm "}`, `{"content":"ok</think>\n\n"}`, `{"content":"Answer"}`),
	}
	for name, body := range tests {
		t.Run(name, func(t *testing.T) {
			c, _ := serve(t, Config{}, http.StatusOK, body)
			chunks, err := collect(c, context.Background())
			if err != nil {
				t.Fatal(err)
			}
			if answer, reasoning := join(chunks); answer != "Answer" || reasoning != "hmm ok" {
				t.Errorf("answer %q, reasoning %q", answer, reasoning)
			}
		})
	}
}

func TestGenerateErrors(t *testing.T) {
	tests := []struct {
		name, body, wantErr string
		status              int
	}{
		{"status", `{"error":{"message":"model 'x' not found"}}`, "unexpected status 404: " + `{"error":{"message":"model 'x' not found"}}`, http.StatusNotFound},
		{"error in stream", `data: {"error":{"message":"out of memory"}}` + "\n\n", "model error: out of memory", http.StatusOK},
		{"bad json", "data: {nope\n\n", "decode stream", http.StatusOK},
		{"cut off", `data: {"choices":[{"delta":{"content":"Mit"}}]}` + "\n\n", "stream ended before [DONE]", http.StatusOK},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, _ := serve(t, Config{}, tt.status, tt.body)
			_, err := collect(c, context.Background())
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("err = %v, want it to contain %q", err, tt.wantErr)
			}
		})
	}
}

func TestGenerateStopsWhenCallbackFails(t *testing.T) {
	c, _ := serve(t, Config{}, http.StatusOK, sse(`{"content":"a"}`, `{"content":"b"}`))
	stop := errors.New("stop")
	calls := 0
	err := c.Generate(context.Background(), nil, func(services.GenerationChunk) error {
		calls++
		return stop
	})
	if !errors.Is(err, stop) || calls != 1 {
		t.Errorf("err = %v after %d calls, want stop after 1", err, calls)
	}
}

func TestTimeoutCap(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`data: {"choices":[{"delta":{"content":"slow"}}]}` + "\n\n"))
		w.(http.Flusher).Flush()
		select { // a model that hangs mid-answer
		case <-r.Context().Done():
		case <-time.After(5 * time.Second):
		}
	}))
	t.Cleanup(srv.Close)
	c := NewClient(Config{BaseURL: srv.URL, GenerationModel: "m", Timeout: 50 * time.Millisecond}, srv.Client())

	start := time.Now()
	_, err := collect(c, context.Background())
	if err == nil || !strings.Contains(err.Error(), "longer than 50ms") {
		t.Errorf("err = %v, want the timeout cap", err)
	}
	if time.Since(start) > 2*time.Second {
		t.Errorf("took %s; the cap did not stop the call", time.Since(start))
	}
}

func TestNetworkError(t *testing.T) {
	c := NewClient(Config{BaseURL: "http://127.0.0.1:1", GenerationModel: "m", EmbeddingModel: "e"}, http.DefaultClient)
	if _, err := collect(c, context.Background()); err == nil || !strings.HasPrefix(err.Error(), "ollama: ") {
		t.Errorf("Generate err = %v", err)
	}
	if _, err := c.Embed(context.Background(), []string{"x"}); err == nil || !strings.HasPrefix(err.Error(), "ollama: ") {
		t.Errorf("Embed err = %v", err)
	}
}

func TestEmbed(t *testing.T) {
	// Out of order on purpose: vectors must come back in the order of the texts.
	c, req := serve(t, Config{}, http.StatusOK, `{"object":"list","model":"bge-m3","data":[
		{"object":"embedding","index":1,"embedding":[0.3,0.4]},
		{"object":"embedding","index":0,"embedding":[0.1,0.2]}]}`)
	res, err := c.Embed(context.Background(), []string{"first", "second"})
	if err != nil {
		t.Fatal(err)
	}
	if req.method != http.MethodPost || req.path != "/v1/embeddings" {
		t.Errorf("request = %s %s", req.method, req.path)
	}
	if want := map[string]any{"model": "embed-model", "input": []any{"first", "second"}}; !reflect.DeepEqual(req.body, want) {
		t.Errorf("body = %v, want %v", req.body, want)
	}
	want := &services.Embeddings{Model: "bge-m3", Dimensions: 2, Vectors: [][]float32{{0.1, 0.2}, {0.3, 0.4}}}
	if !reflect.DeepEqual(res, want) {
		t.Errorf("result = %+v, want %+v", res, want)
	}
}

func TestEmbedErrors(t *testing.T) {
	tests := []struct {
		name, body, wantErr string
		status              int
		texts               []string
	}{
		{"no texts", `{}`, "no texts to embed", http.StatusOK, nil},
		{"status", `model not found`, "unexpected status 404: model not found", http.StatusNotFound, []string{"a"}},
		{"too few vectors", `{"data":[{"index":0,"embedding":[1]}]}`, "got 1 embeddings for 2 texts", http.StatusOK, []string{"a", "b"}},
		{"different sizes", `{"data":[{"index":0,"embedding":[1,2]},{"index":1,"embedding":[1]}]}`, "embedding 1 has 1 dimensions, want 2", http.StatusOK, []string{"a", "b"}},
		{"duplicate index", `{"data":[{"index":0,"embedding":[1]},{"index":0,"embedding":[2]}]}`, "bad embedding index 0", http.StatusOK, []string{"a", "b"}},
		{"bad json", `{nope`, "decode embeddings", http.StatusOK, []string{"a"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, _ := serve(t, Config{}, tt.status, tt.body)
			_, err := c.Embed(context.Background(), tt.texts)
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("err = %v, want it to contain %q", err, tt.wantErr)
			}
		})
	}
}
