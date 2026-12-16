package services

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
)

// ReasoningService breaks a research prompt into questions (the Reasoning
// step of the CORE design).
type ReasoningService struct {
	generator Generator
	embedder  Embedder
}

func NewReasoningService(generator Generator, embedder Embedder) *ReasoningService {
	return &ReasoningService{generator: generator, embedder: embedder}
}

// Decompose asks the model for research questions and calls onQuestion for
// each one as soon as its line is complete.
func (s *ReasoningService) Decompose(ctx context.Context, prompt string, onQuestion func(GeneratedQuestion) error) error {
	prompt = strings.TrimSpace(prompt)
	if prompt == "" {
		return ErrEmptyPrompt
	}
	messages := []Message{
		{Role: "system", Content: decomposeInstructions},
		{Role: "user", Content: prompt},
	}
	return s.streamQuestions(ctx, messages, onQuestion)
}

var ErrEmptyPrompt = errors.New("prompt is required")

// streamQuestions runs the model and turns its answer, one JSON object per
// line, into questions as each line completes.
func (s *ReasoningService) streamQuestions(ctx context.Context, messages []Message, onQuestion func(GeneratedQuestion) error) error {
	var lines lineSplitter
	handle := func(line string) error {
		q, ok := parseQuestionLine(line)
		if !ok {
			return nil
		}
		return onQuestion(q)
	}
	err := s.generator.Generate(ctx, messages, func(chunk GenerationChunk) error {
		for _, line := range lines.push(chunk.Answer) {
			if err := handle(line); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	if rest := lines.flush(); rest != "" {
		return handle(rest)
	}
	return nil
}

// parseQuestionLine reads one line of the model's answer. Blank lines are
// skipped quietly; lines that aren't a usable question are skipped and logged.
func parseQuestionLine(line string) (GeneratedQuestion, bool) {
	line = strings.TrimSpace(line)
	if line == "" {
		return GeneratedQuestion{}, false
	}
	var q GeneratedQuestion
	if err := json.Unmarshal([]byte(line), &q); err != nil || strings.TrimSpace(q.Text) == "" {
		slog.Warn("skipping model output that is not a question", "line", truncate(line, 200))
		return GeneratedQuestion{}, false
	}
	q.Text = strings.TrimSpace(q.Text)
	q.Rationale = strings.TrimSpace(q.Rationale)
	q.Aspect = strings.TrimSpace(q.Aspect)
	q.Level = Level(strings.ToLower(strings.TrimSpace(string(q.Level))))
	if !q.Level.Valid() {
		// Pending decision: what to do with a missing or unknown level.
		q.Level = LevelCore
	}
	return q, true
}

// lineSplitter collects streamed text and hands back complete lines.
type lineSplitter struct {
	buffer string
}

func (l *lineSplitter) push(text string) []string {
	l.buffer += text
	parts := strings.Split(l.buffer, "\n")
	l.buffer = parts[len(parts)-1]
	return parts[:len(parts)-1]
}

func (l *lineSplitter) flush() string {
	rest := l.buffer
	l.buffer = ""
	return rest
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}

// QuestionToReplace is a question the user selected for regeneration.
type QuestionToReplace struct {
	ID string
	GeneratedQuestion
}

// A new question whose vector is closer than this to the rejected question
// (or to an earlier too-close attempt) counts as a copy and is not sent on.
const regenerateMaxSimilarity = 0.9

// How many times the model is asked in total for questions it has not yet
// replaced with something different enough.
const regenerateMaxAttempts = 3

// Regenerate asks the model for one new question per rejected question in
// replace, without repeating the kept ones, and calls onReplacement with the
// id of the question each one replaces. New questions are matched to replace
// by order. Each new question is embedded and compared with the question it
// replaces; one that is too similar is dropped and asked for again, with the
// copy listed as rejected too, up to regenerateMaxAttempts calls.
func (s *ReasoningService) Regenerate(ctx context.Context, prompt string, kept []GeneratedQuestion, replace []QuestionToReplace,
	onReplacement func(replaces string, q GeneratedQuestion) error) error {
	prompt = strings.TrimSpace(prompt)
	if prompt == "" {
		return ErrEmptyPrompt
	}
	if len(replace) == 0 {
		return ErrNothingToReplace
	}

	texts := make([]string, len(replace))
	for i, q := range replace {
		texts[i] = q.Text
	}
	res, err := s.embedder.Embed(ctx, texts)
	if err != nil {
		return err
	}

	// rejected[i] holds the user's rejected question and every too-similar
	// attempt at replacing it, with their vectors.
	type rejection struct {
		texts   []string
		vectors [][]float32
	}
	rejected := make([]rejection, len(replace))
	for i := range replace {
		rejected[i] = rejection{texts: []string{replace[i].Text}, vectors: [][]float32{res.Vectors[i]}}
	}
	pending := make([]int, len(replace)) // indexes into replace still waiting
	for i := range pending {
		pending[i] = i
	}

	for attempt := 1; attempt <= regenerateMaxAttempts && len(pending) > 0; attempt++ {
		var b strings.Builder
		fmt.Fprintf(&b, "Prompt: %s\n\nKept:\n", prompt)
		if len(kept) == 0 {
			b.WriteString("(none)\n")
		}
		for _, q := range kept {
			fmt.Fprintf(&b, "- %s\n", q.Text)
		}
		fmt.Fprintf(&b, "\nRejected (%d):\n", len(pending))
		for n, i := range pending {
			fmt.Fprintf(&b, "%d. %s\n", n+1, rejected[i].texts[0])
			for _, t := range rejected[i].texts[1:] {
				fmt.Fprintf(&b, "   Also rejected, too close: %s\n", t)
			}
		}
		messages := []Message{
			{Role: "system", Content: regenerateInstructions},
			{Role: "user", Content: b.String()},
		}

		var still []int
		next := 0
		err := s.streamQuestions(ctx, messages, func(q GeneratedQuestion) error {
			if next >= len(pending) {
				return nil // more than asked for: extra questions are ignored
			}
			i := pending[next]
			next++
			emb, err := s.embedder.Embed(ctx, []string{q.Text})
			if err != nil {
				return err
			}
			v := emb.Vectors[0]
			for _, r := range rejected[i].vectors {
				if sim := cosine(v, r); sim > regenerateMaxSimilarity {
					slog.Info("regenerate: dropped a question too close to a rejected one",
						"similarity", sim, "rejected", replace[i].Text, "new", q.Text, "attempt", attempt)
					rejected[i].texts = append(rejected[i].texts, q.Text)
					rejected[i].vectors = append(rejected[i].vectors, v)
					still = append(still, i)
					return nil
				}
			}
			return onReplacement(replace[i].ID, q)
		})
		if err != nil {
			return err
		}
		pending = append(still, pending[next:]...)
		slices.Sort(pending)
	}
	if len(pending) > 0 {
		// Pending decision: what the user sees when not every question is replaced.
		return fmt.Errorf("the model gave %d of %d different enough replacements after %d attempts",
			len(replace)-len(pending), len(replace), regenerateMaxAttempts)
	}
	return nil
}

var ErrNothingToReplace = errors.New("no questions selected to replace")
