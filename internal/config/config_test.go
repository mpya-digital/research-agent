package config

import (
	"os"
	"testing"
	"time"
)

func TestLoadConfigurationOllamaDefaults(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://x")
	t.Setenv("CORE_API_KEY", "key")
	for _, name := range []string{"OLLAMA_URL", "GENERATION_MODEL", "EMBEDDING_MODEL", "GENERATION_REASONING_EFFORT", "GENERATION_TIMEOUT"} {
		t.Setenv(name, "") // restores the original value after the test
		os.Unsetenv(name)
	}

	cfg, err := LoadConfiguration()
	if err != nil {
		t.Fatalf("LoadConfiguration() error = %v", err)
	}
	if cfg.OllamaURL != "http://localhost:11434" {
		t.Errorf("OllamaURL = %q, want default", cfg.OllamaURL)
	}
	if cfg.GenerationModel != "qwen3:4b-instruct" {
		t.Errorf("GenerationModel = %q, want qwen3:4b-instruct", cfg.GenerationModel)
	}
	if cfg.EmbeddingModel != "bge-m3" {
		t.Errorf("EmbeddingModel = %q, want bge-m3", cfg.EmbeddingModel)
	}
	if cfg.GenerationReasoningEffort != "" {
		t.Errorf("GenerationReasoningEffort = %q, want empty", cfg.GenerationReasoningEffort)
	}
	if cfg.GenerationTimeout != 5*time.Minute {
		t.Errorf("GenerationTimeout = %s, want 5m", cfg.GenerationTimeout)
	}
}

func TestLoadConfigurationOllamaOverrides(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://x")
	t.Setenv("CORE_API_KEY", "key")
	t.Setenv("OLLAMA_URL", "http://host.docker.internal:11434")
	t.Setenv("GENERATION_MODEL", "qwen3:8b")
	t.Setenv("EMBEDDING_MODEL", "other-embedder")
	t.Setenv("GENERATION_REASONING_EFFORT", "low")
	t.Setenv("GENERATION_TIMEOUT", "90s")

	cfg, err := LoadConfiguration()
	if err != nil {
		t.Fatalf("LoadConfiguration() error = %v", err)
	}
	if cfg.OllamaURL != "http://host.docker.internal:11434" || cfg.GenerationModel != "qwen3:8b" || cfg.EmbeddingModel != "other-embedder" {
		t.Errorf("overrides not applied: %+v", cfg)
	}
	if cfg.GenerationReasoningEffort != "low" || cfg.GenerationTimeout != 90*time.Second {
		t.Errorf("reasoning/timeout overrides not applied: %+v", cfg)
	}
}
