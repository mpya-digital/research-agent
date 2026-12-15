package config

import (
	"os"
	"testing"
)

func TestLoadConfigurationOllamaDefaults(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://x")
	t.Setenv("CORE_API_KEY", "key")
	for _, name := range []string{"OLLAMA_URL", "GENERATION_MODEL", "EMBEDDING_MODEL"} {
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
}

func TestLoadConfigurationOllamaOverrides(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://x")
	t.Setenv("CORE_API_KEY", "key")
	t.Setenv("OLLAMA_URL", "http://host.docker.internal:11434")
	t.Setenv("GENERATION_MODEL", "qwen3:8b")
	t.Setenv("EMBEDDING_MODEL", "other-embedder")

	cfg, err := LoadConfiguration()
	if err != nil {
		t.Fatalf("LoadConfiguration() error = %v", err)
	}
	if cfg.OllamaURL != "http://host.docker.internal:11434" || cfg.GenerationModel != "qwen3:8b" || cfg.EmbeddingModel != "other-embedder" {
		t.Errorf("overrides not applied: %+v", cfg)
	}
}
