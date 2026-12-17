// Package ollama is an adapter for language and embedding models served over
// the OpenAI-compatible API (/v1/chat/completions, /v1/embeddings). Ollama
// serves it locally; other providers can be used by changing the base URL and
// model names in config.
package ollama

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/mpya-digital/research-agent/internal/services"
)

// Config holds the settings for Client. The zero value of ReasoningEffort
// means the field is not sent; a zero Timeout means no cap.
type Config struct {
	BaseURL string // e.g. http://localhost:11434
	// GenerationURL is another OpenAI-compatible server for Generate, e.g.
	// https://api.anthropic.com; empty means BaseURL. GenerationAPIKey is
	// sent there as a bearer token when set. Embed always uses BaseURL.
	GenerationURL    string
	GenerationAPIKey string
	GenerationModel  string
	EmbeddingModel   string
	ReasoningEffort  string        // sent as reasoning_effort when set, e.g. "none" or "low"
	Timeout          time.Duration // cap on every model call, on top of the caller's own deadline
}

// Client implements services.Generator and services.Embedder.
type Client struct {
	cfg    Config
	client *http.Client
}

var (
	_ services.Generator = (*Client)(nil)
	_ services.Embedder  = (*Client)(nil)
)

// NewClient takes an http.Client without its own Timeout: answers are streamed
// and can take minutes; Config.Timeout caps each call instead.
func NewClient(cfg Config, client *http.Client) *Client {
	cfg.BaseURL = strings.TrimSuffix(cfg.BaseURL, "/")
	cfg.GenerationURL = strings.TrimSuffix(cfg.GenerationURL, "/")
	if cfg.GenerationURL == "" {
		cfg.GenerationURL = cfg.BaseURL
	}
	return &Client{cfg: cfg, client: client}
}

type chatRequest struct {
	Model           string        `json:"model"`
	Messages        []chatMessage `json:"messages"`
	Stream          bool          `json:"stream"`
	ReasoningEffort string        `json:"reasoning_effort,omitempty"`
}

type chatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// chatChunk is one streamed event. Reasoning arrives as "reasoning" from
// Ollama and as "reasoning_content" from vLLM and DeepSeek.
type chatChunk struct {
	Choices []struct {
		Delta struct {
			Content          string `json:"content"`
			Reasoning        string `json:"reasoning"`
			ReasoningContent string `json:"reasoning_content"`
		} `json:"delta"`
	} `json:"choices"`
	Error *apiError `json:"error"`
}

type apiError struct {
	Message string `json:"message"`
}

func (c *Client) Generate(ctx context.Context, messages []services.Message, onChunk func(services.GenerationChunk) error) error {
	ctx, cancel := c.withCap(ctx)
	defer cancel()

	req := chatRequest{Model: c.cfg.GenerationModel, Stream: true, ReasoningEffort: c.cfg.ReasoningEffort}
	for _, m := range messages {
		req.Messages = append(req.Messages, chatMessage{Role: m.Role, Content: m.Content})
	}
	resp, err := c.post(ctx, c.cfg.GenerationURL+"/v1/chat/completions", c.cfg.GenerationAPIKey, req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	var think thinkSplitter
	emit := func(answer, reasoning string) error {
		if answer == "" && reasoning == "" {
			return nil
		}
		return onChunk(services.GenerationChunk{Answer: answer, Reasoning: reasoning})
	}

	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 64*1024), 1024*1024)
	for scanner.Scan() {
		data, ok := strings.CutPrefix(scanner.Text(), "data:")
		if !ok {
			continue // blank separators, comments, other SSE fields
		}
		data = strings.TrimSpace(data)
		if data == "[DONE]" {
			return emit(think.flush())
		}
		var chunk chatChunk
		if err := json.Unmarshal([]byte(data), &chunk); err != nil {
			return fmt.Errorf("ollama: decode stream: %w", err)
		}
		if chunk.Error != nil {
			return fmt.Errorf("ollama: model error: %s", chunk.Error.Message)
		}
		for _, choice := range chunk.Choices {
			answer, reasoning := think.push(choice.Delta.Content)
			reasoning += choice.Delta.Reasoning + choice.Delta.ReasoningContent
			if err := emit(answer, reasoning); err != nil {
				return err
			}
		}
	}
	if err := scanner.Err(); err != nil {
		return fmt.Errorf("ollama: read stream: %w", c.explain(ctx, err))
	}
	return errors.New("ollama: stream ended before [DONE]")
}

type embedRequest struct {
	Model string   `json:"model"`
	Input []string `json:"input"`
}

type embedResponse struct {
	Model string `json:"model"`
	Data  []struct {
		Index     int       `json:"index"`
		Embedding []float32 `json:"embedding"`
	} `json:"data"`
}

func (c *Client) Embed(ctx context.Context, texts []string) (*services.Embeddings, error) {
	if len(texts) == 0 {
		return nil, errors.New("ollama: no texts to embed")
	}
	ctx, cancel := c.withCap(ctx)
	defer cancel()

	resp, err := c.post(ctx, c.cfg.BaseURL+"/v1/embeddings", "", embedRequest{Model: c.cfg.EmbeddingModel, Input: texts})
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	var res embedResponse
	if err := json.NewDecoder(resp.Body).Decode(&res); err != nil {
		return nil, fmt.Errorf("ollama: decode embeddings: %w", c.explain(ctx, err))
	}
	if len(res.Data) != len(texts) {
		return nil, fmt.Errorf("ollama: got %d embeddings for %d texts", len(res.Data), len(texts))
	}

	vectors := make([][]float32, len(texts))
	for _, d := range res.Data {
		if d.Index < 0 || d.Index >= len(texts) || vectors[d.Index] != nil {
			return nil, fmt.Errorf("ollama: bad embedding index %d", d.Index)
		}
		vectors[d.Index] = d.Embedding
	}
	dims := len(vectors[0])
	for i, v := range vectors {
		if len(v) == 0 || len(v) != dims {
			return nil, fmt.Errorf("ollama: embedding %d has %d dimensions, want %d", i, len(v), dims)
		}
	}
	model := res.Model
	if model == "" {
		model = c.cfg.EmbeddingModel
	}
	return &services.Embeddings{Model: model, Dimensions: dims, Vectors: vectors}, nil
}

func (c *Client) withCap(ctx context.Context) (context.Context, context.CancelFunc) {
	if c.cfg.Timeout <= 0 {
		return context.WithCancel(ctx)
	}
	return context.WithTimeout(ctx, c.cfg.Timeout)
}

func (c *Client) post(ctx context.Context, url, apiKey string, body any) (*http.Response, error) {
	payload, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+apiKey)
	}

	resp, err := c.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("ollama: %w", c.explain(ctx, err))
	}
	if resp.StatusCode != http.StatusOK {
		defer resp.Body.Close()
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return nil, fmt.Errorf("ollama: unexpected status %d: %s", resp.StatusCode, msg)
	}
	return resp, nil
}

// explain says when an error came from the Timeout cap rather than the caller.
func (c *Client) explain(ctx context.Context, err error) error {
	if errors.Is(context.Cause(ctx), context.DeadlineExceeded) && c.cfg.Timeout > 0 {
		return fmt.Errorf("%w (model call took longer than %s)", err, c.cfg.Timeout)
	}
	return err
}
