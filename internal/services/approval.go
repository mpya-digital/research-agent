package services

import (
	"context"
	"fmt"
	"strings"
)

// ApprovalStore saves an approved question set and queues one embedding job
// per question, all in one transaction.
type ApprovalStore interface {
	SaveApprovedSet(ctx context.Context, prompt string, questions []ApprovedQuestion) (setID string, questionIDs []string, err error)
}

// ValidationError is a problem with the user's input.
type ValidationError struct{ Msg string }

func (e *ValidationError) Error() string { return e.Msg }

// Approve locks the question set: it is saved and every question is queued
// for embedding. The ids come back in the order of the questions.
func (s *ReasoningService) Approve(ctx context.Context, store ApprovalStore, prompt string, questions []ApprovedQuestion) (setID string, questionIDs []string, err error) {
	prompt = strings.TrimSpace(prompt)
	if prompt == "" {
		return "", nil, &ValidationError{"prompt is required"}
	}
	if len(questions) == 0 {
		return "", nil, &ValidationError{"questions are required"}
	}
	clean := make([]ApprovedQuestion, len(questions))
	for i, q := range questions {
		q.Text = strings.TrimSpace(q.Text)
		q.Rationale = strings.TrimSpace(q.Rationale)
		q.Aspect = strings.TrimSpace(q.Aspect)
		switch {
		case q.Text == "":
			return "", nil, &ValidationError{fmt.Sprintf("question %d has no text", i+1)}
		case !q.Level.Valid():
			return "", nil, &ValidationError{fmt.Sprintf("question %d has an unknown level %q", i+1, q.Level)}
		case !q.Origin.Valid():
			return "", nil, &ValidationError{fmt.Sprintf("question %d has an unknown origin %q", i+1, q.Origin)}
		}
		q.Position = i // the order of the list is the order of the set
		clean[i] = q
	}
	return store.SaveApprovedSet(ctx, prompt, clean)
}
