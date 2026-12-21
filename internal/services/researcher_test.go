package services

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

type fakeQuestionReader struct {
	question *ResearchQuestion
	err      error
	log      *[]string
}

func (r *fakeQuestionReader) GetQuestion(_ context.Context, id string) (*ResearchQuestion, error) {
	*r.log = append(*r.log, fmt.Sprintf("get_question %s", id))
	if r.err != nil {
		return nil, r.err
	}
	q := *r.question
	return &q, nil
}

type fakeEvidenceRetriever struct {
	passages []EvidencePassage
	err      error
	log      *[]string
}

func (r *fakeEvidenceRetriever) RetrieveEvidence(_ context.Context, q ResearchQuestion, limit int) ([]EvidencePassage, error) {
	*r.log = append(*r.log, fmt.Sprintf("retrieve %s limit=%d", q.ID, limit))
	if r.err != nil {
		return nil, r.err
	}
	return r.passages, nil
}

type fakeFindingSynthesizer struct {
	finding *Finding
	err     error
	log     *[]string
}

func (s *fakeFindingSynthesizer) SynthesizeFinding(_ context.Context, q ResearchQuestion, evidence []EvidencePassage) (*Finding, error) {
	*s.log = append(*s.log, fmt.Sprintf("synthesize %s passages=%d", q.ID, len(evidence)))
	if s.err != nil {
		return nil, s.err
	}
	f := *s.finding
	return &f, nil
}

type fakeFindingStore struct {
	saved []Finding
	err   error
	log   *[]string
}

func (s *fakeFindingStore) SaveFinding(_ context.Context, f Finding) error {
	*s.log = append(*s.log, fmt.Sprintf("save_finding %s set=%s", f.QuestionID, f.SetID))
	if s.err != nil {
		return s.err
	}
	s.saved = append(s.saved, f)
	return nil
}

func TestResearchQuestion(t *testing.T) {
	errRead := errors.New("read boom")
	errRetrieve := errors.New("retrieve boom")
	errSynth := errors.New("synth boom")
	errSave := errors.New("save boom")

	samplePassages := []EvidencePassage{
		{Source: "core", ExternalID: "101", Title: "Solid-State Batteries", Content: "Energy density reaches 400 Wh/kg."},
		{Source: "core", ExternalID: "102", Title: "Sodium-Ion Scaling", Content: "Lower cost using abundant materials."},
	}
	sampleFinding := &Finding{
		Summary:     "Solid-state leads in energy density while sodium-ion leads on cost.",
		Assumptions: []string{"Lab prototypes translate to pack-level metrics"},
		Confidence:  "medium",
		Citations:   []Citation{{Source: "core", ExternalID: "101", Quote: "400 Wh/kg"}},
	}

	tests := []struct {
		name        string
		questionID  string
		setID       string
		question    *ResearchQuestion
		readErr     error
		passages    []EvidencePassage
		retrieveErr error
		finding     *Finding
		synthErr    error
		saveErr     error
		wantFinding *Finding
		wantLog     []string
		wantErr     error
		wantMsg     string
	}{
		{
			name:       "end-to-end happy path",
			questionID: "q-1",
			setID:      "set-9",
			question:   &ResearchQuestion{ID: "q-1", SetID: "set-9", Text: "Compare battery densities"},
			passages:   samplePassages,
			finding:    sampleFinding,
			wantFinding: &Finding{
				QuestionID:  "q-1",
				SetID:       "set-9",
				Summary:     sampleFinding.Summary,
				Assumptions: sampleFinding.Assumptions,
				Confidence:  sampleFinding.Confidence,
				Citations:   sampleFinding.Citations,
			},
			wantLog: []string{
				"get_question q-1",
				"retrieve q-1 limit=10",
				"synthesize q-1 passages=2",
				"save_finding q-1 set=set-9",
			},
		},
		{
			name:       "fills missing setID from caller and handles zero passages",
			questionID: "q-2",
			setID:      "set-fallback",
			question:   &ResearchQuestion{ID: "q-2", Text: "Unindexed topic"},
			finding:    &Finding{Summary: "Insufficient evidence.", Confidence: "low"},
			wantFinding: &Finding{
				QuestionID: "q-2",
				SetID:      "set-fallback",
				Summary:    "Insufficient evidence.",
				Confidence: "low",
			},
			wantLog: []string{
				"get_question q-2",
				"retrieve q-2 limit=10",
				"synthesize q-2 passages=0",
				"save_finding q-2 set=set-fallback",
			},
		},
		{
			name:       "empty questionID rejected before touching adapters",
			questionID: "   ",
			setID:      "set-1",
			wantErr:    ErrEmptyQuestionID,
			wantMsg:    "question id is required",
		},
		{
			name:       "question reader error stops pipeline",
			questionID: "q-1",
			readErr:    errRead,
			wantLog:    []string{"get_question q-1"},
			wantErr:    errRead,
			wantMsg:    "load question q-1",
		},
		{
			name:        "retriever error stops pipeline",
			questionID:  "q-1",
			question:    &ResearchQuestion{ID: "q-1", SetID: "s-1", Text: "q"},
			retrieveErr: errRetrieve,
			wantLog:     []string{"get_question q-1", "retrieve q-1 limit=10"},
			wantErr:     errRetrieve,
			wantMsg:     "retrieve evidence for question q-1",
		},
		{
			name:       "synthesizer error stops pipeline before save",
			questionID: "q-1",
			question:   &ResearchQuestion{ID: "q-1", SetID: "s-1", Text: "q"},
			passages:   samplePassages,
			synthErr:   errSynth,
			wantLog: []string{
				"get_question q-1",
				"retrieve q-1 limit=10",
				"synthesize q-1 passages=2",
			},
			wantErr: errSynth,
			wantMsg: "synthesize finding for question q-1",
		},
		{
			name:       "store error propagated",
			questionID: "q-1",
			question:   &ResearchQuestion{ID: "q-1", SetID: "s-1", Text: "q"},
			finding:    sampleFinding,
			saveErr:    errSave,
			wantLog: []string{
				"get_question q-1",
				"retrieve q-1 limit=10",
				"synthesize q-1 passages=0",
				"save_finding q-1 set=s-1",
			},
			wantErr: errSave,
			wantMsg: "save finding for question q-1",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var log []string
			reader := &fakeQuestionReader{question: tt.question, err: tt.readErr, log: &log}
			retriever := &fakeEvidenceRetriever{passages: tt.passages, err: tt.retrieveErr, log: &log}
			synth := &fakeFindingSynthesizer{finding: tt.finding, err: tt.synthErr, log: &log}
			store := &fakeFindingStore{err: tt.saveErr, log: &log}

			svc := NewResearcherService(reader, retriever, synth, store)
			got, err := svc.ResearchQuestion(context.Background(), tt.questionID, tt.setID)

			if !errors.Is(err, tt.wantErr) || (tt.wantErr == nil) != (err == nil) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}
			if err != nil && !strings.Contains(err.Error(), tt.wantMsg) {
				t.Errorf("err = %q, want it to mention %q", err.Error(), tt.wantMsg)
			}
			if !reflect.DeepEqual(got, tt.wantFinding) {
				t.Errorf("finding = %+v, want %+v", got, tt.wantFinding)
			}
			if !reflect.DeepEqual(log, tt.wantLog) {
				t.Errorf("call order = %v, want %v", log, tt.wantLog)
			}
			if tt.wantErr == nil && (len(store.saved) != 1 || !reflect.DeepEqual(&store.saved[0], tt.wantFinding)) {
				t.Errorf("saved = %+v, want [%+v]", store.saved, tt.wantFinding)
			}
		})
	}
}
