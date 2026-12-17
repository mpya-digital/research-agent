// Package config loads settings from environment variables, and from .env when present.
package config

import (
	"errors"
	"io/fs"
	"time"

	"github.com/joho/godotenv"
	"github.com/plaid/go-envvar/envvar"
)

// Config fields without a default tag are required.
type Config struct {
	DatabaseURL string `envvar:"DATABASE_URL"`
	CoreAPIKey  string `envvar:"CORE_API_KEY"`

	// Ollama serves the language and embedding models (RA-48).
	OllamaURL       string `envvar:"OLLAMA_URL" default:"http://localhost:11434"`
	GenerationModel string `envvar:"GENERATION_MODEL" default:"qwen3:4b-instruct"`
	EmbeddingModel  string `envvar:"EMBEDDING_MODEL" default:"bge-m3"`

	// RA-71. Another OpenAI-compatible server for the generation model, e.g.
	// https://api.anthropic.com for Claude. Empty GENERATION_URL means Ollama;
	// GENERATION_API_KEY is sent as a bearer token when set. Embeddings stay
	// on Ollama.
	GenerationURL    string `envvar:"GENERATION_URL" default:""`
	GenerationAPIKey string `envvar:"GENERATION_API_KEY" default:""`

	// RA-49. Empty GENERATION_REASONING_EFFORT sends nothing; set it (e.g. "none",
	// "low") for a thinking model. GENERATION_TIMEOUT caps every model call.
	GenerationReasoningEffort string        `envvar:"GENERATION_REASONING_EFFORT" default:""`
	GenerationTimeout         time.Duration `envvar:"GENERATION_TIMEOUT" default:"5m"`

	// RA-50. Port of the HTTP server that serves /api.
	HTTPPort int `envvar:"HTTP_PORT" default:"8080"`
}

func LoadConfiguration() (*Config, error) {
	// .env only exists locally; it never overrides variables that are already set.
	if err := godotenv.Load(); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	var cfg Config
	if err := envvar.Parse(&cfg); err != nil {
		return nil, err
	}
	return &cfg, nil
}
