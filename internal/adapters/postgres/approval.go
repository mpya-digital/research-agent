package postgres

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"

	"github.com/mpya-digital/research-agent/internal/jobs"
	"github.com/mpya-digital/research-agent/internal/services"
)

// JobInserter is the part of the River client used to queue jobs inside a transaction.
type JobInserter interface {
	InsertTx(ctx context.Context, tx pgx.Tx, args river.JobArgs, opts *river.InsertOpts) (*rivertype.JobInsertResult, error)
	InsertManyTx(ctx context.Context, tx pgx.Tx, params []river.InsertManyParams) ([]*rivertype.JobInsertResult, error)
}

// ApprovalStore implements services.ApprovalStore.
type ApprovalStore struct {
	tables *ReasoningTables
	jobs   JobInserter
}

var _ services.ApprovalStore = (*ApprovalStore)(nil)

func NewApprovalStore(tables *ReasoningTables, jobs JobInserter) *ApprovalStore {
	return &ApprovalStore{tables: tables, jobs: jobs}
}

// SaveApprovedSet inserts the set and one embed_question job per question in
// one transaction, so there are never questions without jobs or the reverse.
func (s *ApprovalStore) SaveApprovedSet(ctx context.Context, prompt string, questions []services.ApprovedQuestion) (setID string, questionIDs []string, err error) {
	err = pgx.BeginFunc(ctx, s.tables.Pool(), func(tx pgx.Tx) error {
		setID, questionIDs, err = s.tables.InsertApprovedSet(ctx, tx, prompt, questions)
		if err != nil {
			return err
		}
		params := make([]river.InsertManyParams, len(questionIDs))
		for i, id := range questionIDs {
			params[i] = river.InsertManyParams{Args: jobs.EmbedQuestionArgs{QuestionID: id}}
		}
		_, err = s.jobs.InsertManyTx(ctx, tx, params)
		return err
	})
	if err != nil {
		return "", nil, err
	}
	return setID, questionIDs, nil
}
