package services

import (
	"context"
	"errors"
	"math"
	"strings"
)

var ErrNoQuestions = errors.New("questions are required")

// Coverage is a rough score (0-1) of how well the questions together
// represent the prompt: the cosine similarity between the prompt's vector and
// the mean of the questions' normalized vectors (RA-56, basic v1). It is for
// information only and nothing is stored.
func (s *ReasoningService) Coverage(ctx context.Context, prompt string, questions []string) (float64, error) {
	prompt = strings.TrimSpace(prompt)
	if prompt == "" {
		return 0, ErrEmptyPrompt
	}
	if len(questions) == 0 {
		return 0, ErrNoQuestions
	}
	res, err := s.embedder.Embed(ctx, append([]string{prompt}, questions...))
	if err != nil {
		return 0, err
	}
	promptVec := normalize(res.Vectors[0])
	mean := make([]float64, res.Dimensions)
	for _, v := range res.Vectors[1:] {
		for i, x := range normalize(v) {
			mean[i] += x / float64(len(questions))
		}
	}
	score := dot(promptVec, normalize64(mean))
	return math.Max(0, math.Min(1, score)), nil
}

func normalize(v []float32) []float64 {
	out := make([]float64, len(v))
	for i, x := range v {
		out[i] = float64(x)
	}
	return normalize64(out)
}

func normalize64(v []float64) []float64 {
	length := math.Sqrt(dot(v, v))
	if length == 0 {
		return v
	}
	out := make([]float64, len(v))
	for i, x := range v {
		out[i] = x / length
	}
	return out
}

func dot(a, b []float64) float64 {
	var sum float64
	for i := range a {
		sum += a[i] * b[i]
	}
	return sum
}
