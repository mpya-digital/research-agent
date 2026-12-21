// Package jobs holds the River job arguments that are passed between nodes.
package jobs

import "github.com/riverqueue/river"

// EmbedQuestionArgs asks for one approved question to be embedded (RA-58, RA-60).
type EmbedQuestionArgs struct {
	QuestionID string `json:"questionId"`
}

func (EmbedQuestionArgs) Kind() string { return "embed_question" }

// embedQuestionMaxAttempts: after this many failed tries the question is marked failed.
// Pending decision (River's own default is 25 tries over many hours).
const embedQuestionMaxAttempts = 3

func (EmbedQuestionArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{MaxAttempts: embedQuestionMaxAttempts}
}

// ResearcherQueue is worked by the Researcher, not by this backend, so
// question.ready jobs wait there until the Researcher picks them up.
const ResearcherQueue = "researcher"

// QuestionReadyArgs says a question is embedded and ready to be researched
// (CORE design: one job per question, decision 2026-12-15).
type QuestionReadyArgs struct {
	QuestionID string `json:"questionId"`
	SetID      string `json:"setId"`
}

func (QuestionReadyArgs) Kind() string { return "question.ready" }

func (QuestionReadyArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{Queue: ResearcherQueue}
}
