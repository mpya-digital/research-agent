//go:build integration

package postgres

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/testcontainers/testcontainers-go"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"

	"github.com/mpya-digital/research-agent/internal/services"
)

func TestRepositoryIntegration(t *testing.T) {
	ctx := context.Background()
	ctr, err := tcpostgres.Run(ctx, "pgvector/pgvector:pg17", tcpostgres.BasicWaitStrategies())
	testcontainers.CleanupContainer(t, ctr)
	if err != nil {
		t.Fatal(err)
	}
	connString, err := ctr.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		t.Fatal(err)
	}
	if err := Migrate(connString); err != nil {
		t.Fatalf("Migrate: %v", err)
	}
	pool, err := pgxpool.New(ctx, connString)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	repo := NewRepository(pool)

	published := time.Date(2024, 3, 1, 0, 0, 0, 0, time.UTC)
	docs := []services.Document{
		{Source: "core", ExternalID: "1", Title: "One", Summary: "s1", Content: "c1", URL: "u1",
			Authors: []string{"Ada", "Bob"}, Metadata: map[string]any{"doi": "10.1/x", "citationCount": 3}},
		{Source: "core", ExternalID: "2", Title: "Two", Summary: "s2", Content: "c2", URL: "u2",
			PublishedAt: &published}, // nil Authors and Metadata are stored as empty
	}
	if err := repo.StoreDocuments(ctx, docs); err != nil {
		t.Fatalf("StoreDocuments: %v", err)
	}

	type row struct {
		Title, Summary, Content, URL, DOI string
		Authors                           []string
		PublishedAt                       *time.Time
		Citations                         *int
		FetchedAt                         time.Time
	}
	read := func(id string) row {
		t.Helper()
		var r row
		err := pool.QueryRow(ctx, `select title, summary, content, url, coalesce(metadata->>'doi', ''), authors,
			published_at, (metadata->>'citationCount')::int, fetched_at
			from documents where source = 'core' and external_id = $1`, id).
			Scan(&r.Title, &r.Summary, &r.Content, &r.URL, &r.DOI, &r.Authors, &r.PublishedAt, &r.Citations, &r.FetchedAt)
		if err != nil {
			t.Fatalf("read %s: %v", id, err)
		}
		return r
	}

	r1 := read("1")
	if r1.Title != "One" || r1.Summary != "s1" || r1.Content != "c1" || r1.URL != "u1" || r1.DOI != "10.1/x" ||
		!reflect.DeepEqual(r1.Authors, []string{"Ada", "Bob"}) || r1.PublishedAt != nil ||
		r1.Citations == nil || *r1.Citations != 3 {
		t.Errorf("doc 1 = %+v", r1)
	}
	r2 := read("2")
	if r2.Title != "Two" || r2.PublishedAt == nil || !r2.PublishedAt.Equal(published) || r2.DOI != "" || len(r2.Authors) != 0 {
		t.Errorf("doc 2 = %+v", r2)
	}

	t.Run("upsert updates existing row", func(t *testing.T) {
		changed := docs[0]
		changed.Title = "One (revised)"
		if err := repo.StoreDocuments(ctx, []services.Document{changed}); err != nil {
			t.Fatalf("StoreDocuments: %v", err)
		}
		var n int
		if err := pool.QueryRow(ctx, `select count(*) from documents where source = 'core' and external_id = '1'`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		got := read("1")
		if n != 1 || got.Title != "One (revised)" || got.FetchedAt.Before(r1.FetchedAt) {
			t.Errorf("rows = %d, title = %q, fetched_at %v before %v", n, got.Title, got.FetchedAt, r1.FetchedAt)
		}
	})

	t.Run("migrate again is a no-op", func(t *testing.T) {
		if err := Migrate(connString); err != nil {
			t.Errorf("second Migrate: %v", err)
		}
	})
}
