//go:build integration

package postgres

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/testcontainers/testcontainers-go"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"

	"github.com/mpya-digital/research-agent/internal/services"
)

func TestResearcherStoreIntegration(t *testing.T) {
	ctx := context.Background()
	ctr, err := tcpostgres.Run(ctx, "postgres:17", tcpostgres.BasicWaitStrategies())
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
	store := NewResearcherStore(pool)

	docs := []services.Document{
		{
			Source: "core", ExternalID: "ss-1",
			Title:   "Solid-State Lithium Metal Batteries",
			Summary: "Review of solid electrolytes for electric vehicles.",
			Content: "General background on transport.\n\nSolid-state cells reach 450 Wh/kg gravimetric energy density.\n\nAppendix A.",
			URL:     "https://core.ac.uk/works/ss-1",
		},
		{
			Source: "core", ExternalID: "na-2",
			Title:   "Sodium-Ion Commercial Readiness",
			Summary: "Sodium-ion cells cut raw material cost using abundant precursors.",
			Content: "",
			URL:     "https://core.ac.uk/works/na-2",
		},
		{
			Source: "core", ExternalID: "bio-3",
			Title:   "Marine Plankton Biodiversity",
			Summary: "Oceanic sampling methods in northern latitudes.",
			Content: "Chlorophyll measurements across fjords.",
			URL:     "https://core.ac.uk/works/bio-3",
		},
	}
	if err := repo.StoreDocuments(ctx, docs); err != nil {
		t.Fatalf("StoreDocuments: %v", err)
	}

	t.Run("retrieves matching articles and paragraphs across comparison terms", func(t *testing.T) {
		q := services.ResearchQuestion{
			ID:   "q-1",
			Text: "Compare solid-state energy density and sodium-ion battery cost",
		}
		passages, err := store.RetrieveEvidence(ctx, q, 5)
		if err != nil {
			t.Fatalf("RetrieveEvidence: %v", err)
		}
		if len(passages) == 0 {
			t.Fatal("expected matching passages, got 0")
		}

		seenSources := make(map[string]bool)
		for _, p := range passages {
			seenSources[p.ExternalID] = true
			if p.ExternalID == "bio-3" {
				t.Errorf("unexpected unrelated document bio-3 in results: %+v", p)
			}
		}
		if !seenSources["ss-1"] || !seenSources["na-2"] {
			t.Errorf("expected both ss-1 and na-2 in passages, got %+v", passages)
		}
	})

	t.Run("returns empty slice for stopwords or unmatched terms", func(t *testing.T) {
		passages, err := store.RetrieveEvidence(ctx, services.ResearchQuestion{ID: "q-2", Text: "the and or"}, 5)
		if err != nil || len(passages) != 0 {
			t.Fatalf("stopwords: passages = %+v, err = %v", passages, err)
		}
		passages, err = store.RetrieveEvidence(ctx, services.ResearchQuestion{ID: "q-3", Text: "quantum gravity superconductivity"}, 5)
		if err != nil || len(passages) != 0 {
			t.Fatalf("unmatched: passages = %+v, err = %v", passages, err)
		}
	})

	t.Run("reads question row and reports missing questions", func(t *testing.T) {
		// Minimal questions table matching RA-54's columns so GetQuestion is verified before RA-54 merges.
		_, err := pool.Exec(ctx, `
			create table if not exists questions (
				id uuid primary key,
				set_id uuid not null,
				text text not null
			);
			insert into questions (id, set_id, text)
			values ('11111111-1111-1111-1111-111111111111', '22222222-2222-2222-2222-222222222222', 'What is solid-state cycle life?')`)
		if err != nil {
			t.Fatalf("seed questions: %v", err)
		}

		q, err := store.GetQuestion(ctx, "11111111-1111-1111-1111-111111111111")
		if err != nil {
			t.Fatalf("GetQuestion: %v", err)
		}
		if q.SetID != "22222222-2222-2222-2222-222222222222" || !strings.Contains(q.Text, "cycle life") {
			t.Errorf("got question = %+v", q)
		}

		_, err = store.GetQuestion(ctx, "non-existent-id")
		if !errors.Is(err, ErrQuestionNotFound) {
			t.Errorf("err = %v, want ErrQuestionNotFound", err)
		}
	})
}
