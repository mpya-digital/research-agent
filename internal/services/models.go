package services

import "context"

// Message is one chat message sent to a Generator.
type Message struct {
	Role    string // "system", "user" or "assistant"
	Content string
}

// GenerationChunk is one piece of a streamed answer. Answer and Reasoning are
// kept apart: callers use Answer; Reasoning is the model's thinking, when a
// thinking model is used, and is never part of the answer.
type GenerationChunk struct {
	Answer    string
	Reasoning string
}

// Generator is a language model that streams its answer.
type Generator interface {
	// Generate calls onChunk for each piece of the answer, in order, until the
	// model is done. An error from onChunk stops the generation and is returned.
	Generate(ctx context.Context, messages []Message, onChunk func(GenerationChunk) error) error
}

// Embeddings are the vectors for a list of texts, in the same order.
type Embeddings struct {
	Model      string // the model that made them; vectors from different models can't be compared
	Dimensions int
	Vectors    [][]float32
}

// Embedder turns texts into vectors. Questions and paragraphs must use the same model.
type Embedder interface {
	Embed(ctx context.Context, texts []string) (*Embeddings, error)
}
