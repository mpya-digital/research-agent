// Package river runs background jobs on the River job queue (riverqueue.com).
package river

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/riverqueue/river/rivermigrate"
)

// Migrate creates or updates River's tables.
func Migrate(ctx context.Context, pool *pgxpool.Pool) error {
	migrator, err := rivermigrate.New(riverpgxv5.New(pool), nil)
	if err != nil {
		return err
	}
	_, err = migrator.Migrate(ctx, rivermigrate.DirectionUp, nil)
	return err
}

// NewClient returns a River client that works the default queue once started.
// The researcher queue is not worked here.
func NewClient(pool *pgxpool.Pool, embedWorker *EmbedQuestionWorker) (*river.Client[pgx.Tx], error) {
	workers := river.NewWorkers()
	river.AddWorker(workers, embedWorker)

	return river.NewClient(riverpgxv5.New(pool), &river.Config{
		Queues: map[string]river.QueueConfig{
			river.QueueDefault: {MaxWorkers: 10},
		},
		Workers: workers,
		// Jobs for other nodes (e.g. question.ready for the Researcher) are
		// inserted here but worked by another client, so don't require a
		// worker for every kind this client inserts.
		SkipUnknownJobCheck: true,
	})
}
