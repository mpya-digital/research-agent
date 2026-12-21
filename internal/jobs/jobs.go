// Package jobs holds the River job arguments that are passed between nodes.
package jobs

import "github.com/riverqueue/river"

// ResearcherQueue is worked by the Researcher, not by cmd/api, so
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
