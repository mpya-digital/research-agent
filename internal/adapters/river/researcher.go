package river

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"

	"github.com/mpya-digital/research-agent/internal/jobs"
	"github.com/mpya-digital/research-agent/internal/services"
)

// QuestionResearcher processes a single ready sub-question.
type QuestionResearcher interface {
	ResearchQuestion(ctx context.Context, questionID, setID string) (*services.Finding, error)
}

// QuestionReadyWorker consumes question.ready jobs from the researcher queue.
type QuestionReadyWorker struct {
	river.WorkerDefaults[jobs.QuestionReadyArgs]
	researcher QuestionResearcher
}

func NewQuestionReadyWorker(researcher QuestionResearcher) *QuestionReadyWorker {
	return &QuestionReadyWorker{researcher: researcher}
}

func (w *QuestionReadyWorker) Work(ctx context.Context, job *river.Job[jobs.QuestionReadyArgs]) error {
	slog.InfoContext(ctx, "researching question",
		"job", job.ID,
		"questionId", job.Args.QuestionID,
		"setId", job.Args.SetID,
		"attempt", job.Attempt,
	)
	if _, err := w.researcher.ResearchQuestion(ctx, job.Args.QuestionID, job.Args.SetID); err != nil {
		if errors.Is(err, services.ErrEmptyQuestionID) {
			return river.JobCancel(err)
		}
		return fmt.Errorf("research question %s (attempt %d): %w", job.Args.QuestionID, job.Attempt, err)
	}
	return nil
}

// NewResearcherClient returns a River client configured to work the researcher queue.
func NewResearcherClient(pool *pgxpool.Pool, worker *QuestionReadyWorker) (*river.Client[pgx.Tx], error) {
	workers := river.NewWorkers()
	river.AddWorker(workers, worker)

	return river.NewClient(riverpgxv5.New(pool), &river.Config{
		Queues: map[string]river.QueueConfig{
			jobs.ResearcherQueue: {MaxWorkers: 10},
		},
		Workers: workers,
	})
}
