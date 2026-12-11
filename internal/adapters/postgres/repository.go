// Package postgres is the adapter for the application's own Postgres tables.
package postgres

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/mpya-digital/research-agent/internal/services"
)

type Repository interface {
	StoreDocuments(ctx context.Context, docs []services.Document) error
}

type repository struct {
	pool *pgxpool.Pool
}

func NewRepository(pool *pgxpool.Pool) Repository {
	return &repository{pool: pool}
}

// StoreDocuments inserts docs, or updates them when they were stored before.
// Nil Authors or Metadata are stored as empty.
func (r *repository) StoreDocuments(ctx context.Context, docs []services.Document) error {
	var batch pgx.Batch
	for _, d := range docs {
		batch.Queue(`
			insert into documents (source, external_id, title, summary, content, url, authors, published_at, metadata)
			values ($1, $2, $3, $4, $5, $6, coalesce($7::text[], '{}'), $8, coalesce($9::jsonb, '{}'))
			on conflict (source, external_id) do update set
				title = excluded.title,
				summary = excluded.summary,
				content = excluded.content,
				url = excluded.url,
				authors = excluded.authors,
				published_at = excluded.published_at,
				metadata = excluded.metadata,
				fetched_at = now()`,
			d.Source, d.ExternalID, d.Title, d.Summary, d.Content, d.URL, d.Authors, d.PublishedAt, d.Metadata)
	}
	return r.pool.SendBatch(ctx, &batch).Close()
}
