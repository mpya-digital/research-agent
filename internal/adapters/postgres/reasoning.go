package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/mpya-digital/research-agent/internal/services"
)

// StatusChannel is the Postgres NOTIFY channel for question status changes.
// The payload is a statusNotice as JSON.
const StatusChannel = "question_status"

// ReasoningTables reads and writes prompts, question sets, questions and
// their vectors. Methods that take a pgx.Tx run inside the caller's
// transaction, so they can be combined with inserting River jobs.
type ReasoningTables struct {
	pool *pgxpool.Pool
}

func NewReasoningTables(pool *pgxpool.Pool) *ReasoningTables {
	return &ReasoningTables{pool: pool}
}

func (t *ReasoningTables) Pool() *pgxpool.Pool { return t.pool }

// InsertApprovedSet stores the prompt and the approved questions (status
// queued) and returns the set id and the question ids in the order given.
func (t *ReasoningTables) InsertApprovedSet(ctx context.Context, tx pgx.Tx, prompt string, questions []services.ApprovedQuestion) (setID string, questionIDs []string, err error) {
	var promptID string
	if err := tx.QueryRow(ctx, `insert into prompts (text) values ($1) returning id`, prompt).Scan(&promptID); err != nil {
		return "", nil, fmt.Errorf("insert prompt: %w", err)
	}
	if err := tx.QueryRow(ctx, `insert into question_sets (prompt_id) values ($1) returning id`, promptID).Scan(&setID); err != nil {
		return "", nil, fmt.Errorf("insert question set: %w", err)
	}
	for _, q := range questions {
		var id string
		err := tx.QueryRow(ctx, `
			insert into questions (set_id, position, text, rationale, aspect, level, origin)
			values ($1, $2, $3, $4, $5, $6, $7) returning id`,
			setID, q.Position, q.Text, q.Rationale, q.Aspect, q.Level, q.Origin).Scan(&id)
		if err != nil {
			return "", nil, fmt.Errorf("insert question %d: %w", q.Position, err)
		}
		questionIDs = append(questionIDs, id)
	}
	return setID, questionIDs, nil
}

// QuestionText returns the text and set of a question.
func (t *ReasoningTables) QuestionText(ctx context.Context, questionID string) (text, setID string, err error) {
	err = t.pool.QueryRow(ctx, `select text, set_id from questions where id = $1`, questionID).Scan(&text, &setID)
	return text, setID, err
}

// SetStatus changes a question's status and announces it on StatusChannel in
// the same transaction, so the notice is only sent if the change is saved.
func (t *ReasoningTables) SetStatus(ctx context.Context, tx pgx.Tx, questionID string, status services.EmbeddingStatus, errMsg string) error {
	var setID string
	err := tx.QueryRow(ctx, `
		update questions set status = $2, error = nullif($3, ''), updated_at = now()
		where id = $1 returning set_id`,
		questionID, status, errMsg).Scan(&setID)
	if err != nil {
		return fmt.Errorf("set status of %s: %w", questionID, err)
	}
	payload, err := json.Marshal(statusNotice{SetID: setID, QuestionID: questionID, Status: status, Error: errMsg})
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `select pg_notify($1, $2)`, StatusChannel, string(payload)); err != nil {
		return fmt.Errorf("notify status: %w", err)
	}
	return nil
}

// InsertEmbedding stores a question's vector for one model, replacing an
// earlier one for the same model (a retried job must not add a second).
func (t *ReasoningTables) InsertEmbedding(ctx context.Context, tx pgx.Tx, questionID, model string, vector []float32) error {
	_, err := tx.Exec(ctx, `
		insert into question_embeddings (question_id, model, dimensions, embedding)
		values ($1, $2, $3, $4::vector)
		on conflict (question_id, model) do update set
			dimensions = excluded.dimensions, embedding = excluded.embedding, created_at = now()`,
		questionID, model, len(vector), vectorLiteral(vector))
	if err != nil {
		return fmt.Errorf("insert embedding of %s: %w", questionID, err)
	}
	return nil
}

// SetStatuses returns the status of every question in a set, in order.
// found is false when the set doesn't exist.
func (t *ReasoningTables) SetStatuses(ctx context.Context, setID string) (statuses []services.QuestionStatus, found bool, err error) {
	if err := t.pool.QueryRow(ctx, `select exists (select 1 from question_sets where id = $1)`, setID).Scan(&found); err != nil {
		return nil, false, err
	}
	if !found {
		return nil, false, nil
	}
	rows, err := t.pool.Query(ctx, `
		select id, status, coalesce(error, '') from questions where set_id = $1 order by position`, setID)
	if err != nil {
		return nil, true, err
	}
	statuses, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (services.QuestionStatus, error) {
		s := services.QuestionStatus{SetID: setID}
		return s, row.Scan(&s.QuestionID, &s.Status, &s.Error)
	})
	return statuses, true, err
}

// statusNotice is the payload sent on StatusChannel.
type statusNotice struct {
	SetID      string                   `json:"setId"`
	QuestionID string                   `json:"questionId"`
	Status     services.EmbeddingStatus `json:"status"`
	Error      string                   `json:"error,omitempty"`
}

// ParseStatusNotice decodes a payload received on StatusChannel.
func ParseStatusNotice(payload string) (services.QuestionStatus, error) {
	var n statusNotice
	if err := json.Unmarshal([]byte(payload), &n); err != nil {
		return services.QuestionStatus{}, err
	}
	if n.SetID == "" || n.QuestionID == "" {
		return services.QuestionStatus{}, errors.New("status notice without set or question id")
	}
	return services.QuestionStatus{SetID: n.SetID, QuestionID: n.QuestionID, Status: n.Status, Error: n.Error}, nil
}

// vectorLiteral writes a vector in pgvector's text form, e.g. [0.1,0.2].
func vectorLiteral(v []float32) string {
	var b strings.Builder
	b.WriteByte('[')
	for i, x := range v {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(strconv.FormatFloat(float64(x), 'g', -1, 32))
	}
	b.WriteByte(']')
	return b.String()
}
