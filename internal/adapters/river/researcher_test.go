package river

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"

	"github.com/mpya-digital/research-agent/internal/jobs"
	"github.com/mpya-digital/research-agent/internal/services"
)

type fakeQuestionResearcher struct {
	gotQuestionID string
	gotSetID      string
	err           error
}

func (f *fakeQuestionResearcher) ResearchQuestion(_ context.Context, questionID, setID string) (*services.Finding, error) {
	f.gotQuestionID = questionID
	f.gotSetID = setID
	if f.err != nil {
		return nil, f.err
	}
	return &services.Finding{QuestionID: questionID, SetID: setID}, nil
}

func TestQuestionReadyArgsContract(t *testing.T) {
	args := jobs.QuestionReadyArgs{QuestionID: "q-1", SetID: "set-1"}
	if args.Kind() != "question.ready" {
		t.Errorf("Kind() = %q, want %q", args.Kind(), "question.ready")
	}
	if opts := args.InsertOpts(); opts.Queue != "researcher" {
		t.Errorf("InsertOpts().Queue = %q, want %q", opts.Queue, "researcher")
	}
}

func TestQuestionReadyWorker(t *testing.T) {
	errTransient := errors.New("db timeout")

	t.Run("delegates questionId and setId to researcher service", func(t *testing.T) {
		fake := &fakeQuestionResearcher{}
		w := NewQuestionReadyWorker(fake)

		job := &river.Job[jobs.QuestionReadyArgs]{
			JobRow: &rivertype.JobRow{ID: 42, Attempt: 1},
			Args:   jobs.QuestionReadyArgs{QuestionID: "q-123", SetID: "set-456"},
		}
		if err := w.Work(context.Background(), job); err != nil {
			t.Fatalf("Work() unexpected error: %v", err)
		}
		if fake.gotQuestionID != "q-123" || fake.gotSetID != "set-456" {
			t.Errorf("got (%q, %q), want (%q, %q)", fake.gotQuestionID, fake.gotSetID, "q-123", "set-456")
		}
	})

	t.Run("returns retryable error on transient failure", func(t *testing.T) {
		fake := &fakeQuestionResearcher{err: errTransient}
		w := NewQuestionReadyWorker(fake)

		job := &river.Job[jobs.QuestionReadyArgs]{
			JobRow: &rivertype.JobRow{ID: 43, Attempt: 2},
			Args:   jobs.QuestionReadyArgs{QuestionID: "q-123", SetID: "set-456"},
		}
		err := w.Work(context.Background(), job)
		if !errors.Is(err, errTransient) {
			t.Fatalf("err = %v, want %v", err, errTransient)
		}
		var cancelErr *rivertype.JobCancelError
		if errors.As(err, &cancelErr) {
			t.Fatalf("transient error should not cancel job: %v", err)
		}
		if !strings.Contains(err.Error(), "attempt 2") {
			t.Errorf("err = %q, want attempt count", err.Error())
		}
	})

	t.Run("cancels job immediately when questionId is missing", func(t *testing.T) {
		fake := &fakeQuestionResearcher{err: services.ErrEmptyQuestionID}
		w := NewQuestionReadyWorker(fake)

		job := &river.Job[jobs.QuestionReadyArgs]{
			JobRow: &rivertype.JobRow{ID: 44, Attempt: 1},
			Args:   jobs.QuestionReadyArgs{SetID: "set-456"},
		}
		err := w.Work(context.Background(), job)
		var cancelErr *rivertype.JobCancelError
		if !errors.As(err, &cancelErr) {
			t.Fatalf("err = %T (%v), want *rivertype.JobCancelError", err, err)
		}
	})
}

func TestNewResearcherClient(t *testing.T) {
	pool, err := pgxpool.New(context.Background(), "postgres://research:research@localhost:5433/research")
	if err != nil {
		t.Fatalf("pgxpool.New() unexpected error: %v", err)
	}
	defer pool.Close()

	w := NewQuestionReadyWorker(&fakeQuestionResearcher{})
	client, err := NewResearcherClient(pool, w)
	if err != nil {
		t.Fatalf("NewResearcherClient() unexpected error: %v", err)
	}
	if err := client.Queues().Add(jobs.ResearcherQueue, river.QueueConfig{MaxWorkers: 1}); err == nil {
		t.Errorf("expected %q queue to already be configured on researcher client", jobs.ResearcherQueue)
	}
}

