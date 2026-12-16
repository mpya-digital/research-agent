package services

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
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

// Regenerate asks the model for one new question per question in replace,
// without repeating the kept ones, and calls onReplacement with the id of the
// question each one replaces. New questions are matched to replace by order.
func (s *ReasoningService) Regenerate(ctx context.Context, prompt string, kept []GeneratedQuestion, replace []QuestionToReplace,
	onReplacement func(replaces string, q GeneratedQuestion) error) error {
	prompt = strings.TrimSpace(prompt)
	if prompt == "" {
		return ErrEmptyPrompt
	}
	if len(replace) == 0 {
		return ErrNothingToReplace
	}

	var b strings.Builder
	fmt.Fprintf(&b, "Prompt: %s\n\nKept questions:\n", prompt)
	if len(kept) == 0 {
		b.WriteString("(none)\n")
	}
	for _, q := range kept {
		fmt.Fprintf(&b, "- %s\n", q.Text)
	}
	fmt.Fprintf(&b, "\nReplace (%d):\n", len(replace))
	for i, q := range replace {
		fmt.Fprintf(&b, "%d. %s\n", i+1, q.Text)
	}
	messages := []Message{
		{Role: "system", Content: regenerateInstructions},
		{Role: "user", Content: b.String()},
	}

	next := 0
	err := s.streamQuestions(ctx, messages, func(q GeneratedQuestion) error {
		if next >= len(replace) {
			return nil // more than asked for: extra questions are ignored
		}
		id := replace[next].ID
		next++
		return onReplacement(id, q)
	})
	if err != nil {
		return err
	}
	if next < len(replace) {
		// Pending decision: what the user sees when fewer replacements come back.
		return fmt.Errorf("the model returned %d of %d replacements", next, len(replace))
	}
	return nil
}

var ErrNothingToReplace = errors.New("no questions selected to replace")
