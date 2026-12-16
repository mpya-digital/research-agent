package river

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"github.com/mpya-digital/research-agent/internal/adapters/postgres"
	"github.com/mpya-digital/research-agent/internal/jobs"
	"github.com/mpya-digital/research-agent/internal/services"
)

// EmbedQuestionWorker embeds one approved question (RA-60): status
// processing → vector stored → status done, and in the same transaction as
// "done" a question.ready job for the Researcher. After the last failed
// attempt the question is marked failed.
type EmbedQuestionWorker struct {
	river.WorkerDefaults[jobs.EmbedQuestionArgs]
	tables   *postgres.ReasoningTables
	embedder services.Embedder
}

func NewEmbedQuestionWorker(tables *postgres.ReasoningTables, embedder services.Embedder) *EmbedQuestionWorker {
	return &EmbedQuestionWorker{tables: tables, embedder: embedder}
}

func (w *EmbedQuestionWorker) Work(ctx context.Context, job *river.Job[jobs.EmbedQuestionArgs]) error {
	id := job.Args.QuestionID
	text, setID, err := w.tables.QuestionText(ctx, id)
	if err != nil {
		return fmt.Errorf("load question %s: %w", id, err)
	}
	if err := w.setStatus(ctx, id, services.StatusProcessing, ""); err != nil {
		return err
	}

	res, err := w.embedder.Embed(ctx, []string{text})
	if err != nil {
		if job.Attempt >= job.MaxAttempts {
			if markErr := w.setStatus(ctx, id, services.StatusFailed, err.Error()); markErr != nil {
				slog.ErrorContext(ctx, "mark question failed", "question", id, "error", markErr)
			}
		}
		return fmt.Errorf("embed question %s (attempt %d of %d): %w", id, job.Attempt, job.MaxAttempts, err)
	}

	client := river.ClientFromContext[pgx.Tx](ctx)
	return pgx.BeginFunc(ctx, w.tables.Pool(), func(tx pgx.Tx) error {
		if err := w.tables.InsertEmbedding(ctx, tx, id, res.Model, res.Vectors[0]); err != nil {
			return err
		}
		if err := w.tables.SetStatus(ctx, tx, id, services.StatusDone, ""); err != nil {
			return err
		}
		_, err := client.InsertTx(ctx, tx, jobs.QuestionReadyArgs{QuestionID: id, SetID: setID}, nil)
		return err
	})
}

func (w *EmbedQuestionWorker) setStatus(ctx context.Context, id string, status services.EmbeddingStatus, errMsg string) error {
	return pgx.BeginFunc(ctx, w.tables.Pool(), func(tx pgx.Tx) error {
		return w.tables.SetStatus(ctx, tx, id, status, errMsg)
	})
}
