// Package services holds the application's business logic.
package services

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// DefaultEvidenceLimit is the maximum number of passages retrieved per question.
const DefaultEvidenceLimit = 10

// ErrEmptyQuestionID is returned when ResearchQuestion is called without a question ID.
var ErrEmptyQuestionID = errors.New("question id is required")

// ResearchQuestion is an approved sub-question ready to be researched.
type ResearchQuestion struct {
	ID    string
	SetID string
	Text  string
}

// EvidencePassage is a retrieved article or paragraph passage matched against a question.
type EvidencePassage struct {
	Source     string
	ExternalID string
	Title      string
	URL        string
	Content    string
	Score      float64
}

// Citation links a claim in a Finding back to a specific source document.
type Citation struct {
	Source     string
	ExternalID string
	URL        string
	Quote      string
}

// Finding is the Researcher's draft answer for a single sub-question.
type Finding struct {
	QuestionID  string
	SetID       string
	Summary     string
	Assumptions []string
	Confidence  string
	Citations   []Citation
}

// QuestionReader loads a question to be researched.
type QuestionReader interface {
	GetQuestion(ctx context.Context, questionID string) (*ResearchQuestion, error)
}

// EvidenceRetriever fetches relevant articles or paragraph passages for a question.
type EvidenceRetriever interface {
	RetrieveEvidence(ctx context.Context, q ResearchQuestion, limit int) ([]EvidencePassage, error)
}

// FindingSynthesizer interprets retrieved evidence to answer a sub-question.
type FindingSynthesizer interface {
	SynthesizeFinding(ctx context.Context, q ResearchQuestion, evidence []EvidencePassage) (*Finding, error)
}

// FindingStore persists a researched finding for downstream consolidation.
type FindingStore interface {
	SaveFinding(ctx context.Context, finding Finding) error
}

// ResearcherService orchestrates evidence retrieval and synthesis for a question.
type ResearcherService struct {
	questions     QuestionReader
	retriever     EvidenceRetriever
	synthesizer   FindingSynthesizer
	findings      FindingStore
	evidenceLimit int
}

func NewResearcherService(
	questions QuestionReader,
	retriever EvidenceRetriever,
	synthesizer FindingSynthesizer,
	findings FindingStore,
) *ResearcherService {
	return &ResearcherService{
		questions:     questions,
		retriever:     retriever,
		synthesizer:   synthesizer,
		findings:      findings,
		evidenceLimit: DefaultEvidenceLimit,
	}
}

// ResearchQuestion runs the end-to-end research pipeline for a single question:
// load question -> retrieve evidence -> synthesize finding -> persist finding.
func (s *ResearcherService) ResearchQuestion(ctx context.Context, questionID, setID string) (*Finding, error) {
	questionID = strings.TrimSpace(questionID)
	setID = strings.TrimSpace(setID)
	if questionID == "" {
		return nil, ErrEmptyQuestionID
	}

	q, err := s.questions.GetQuestion(ctx, questionID)
	if err != nil {
		return nil, fmt.Errorf("load question %s: %w", questionID, err)
	}
	if q.ID == "" {
		q.ID = questionID
	}
	if q.SetID == "" {
		q.SetID = setID
	}

	evidence, err := s.retriever.RetrieveEvidence(ctx, *q, s.evidenceLimit)
	if err != nil {
		return nil, fmt.Errorf("retrieve evidence for question %s: %w", questionID, err)
	}

	finding, err := s.synthesizer.SynthesizeFinding(ctx, *q, evidence)
	if err != nil {
		return nil, fmt.Errorf("synthesize finding for question %s: %w", questionID, err)
	}
	finding.QuestionID = q.ID
	finding.SetID = q.SetID

	if err := s.findings.SaveFinding(ctx, *finding); err != nil {
		return nil, fmt.Errorf("save finding for question %s: %w", questionID, err)
	}
	return finding, nil
}
