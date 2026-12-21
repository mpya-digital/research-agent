package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/mpya-digital/research-agent/internal/adapters/postgres"
	appriver "github.com/mpya-digital/research-agent/internal/adapters/river"
	"github.com/mpya-digital/research-agent/internal/config"
	"github.com/mpya-digital/research-agent/internal/jobs"
	"github.com/mpya-digital/research-agent/internal/services"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := run(ctx); err != nil {
		slog.Error("exiting", "error", err)
		os.Exit(1)
	}
}

func run(ctx context.Context) error {
	cfg, err := config.LoadConfiguration()
	if err != nil {
		return err
	}

	if err := postgres.Migrate(cfg.DatabaseURL); err != nil {
		return err
	}

	pool, err := pgxpool.New(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()

	if err := appriver.Migrate(ctx, pool); err != nil {
		return err
	}

	stubs := &stubPorts{}
	researcher := services.NewResearcherService(stubs, stubs, stubs, stubs)

	client, err := appriver.NewResearcherClient(pool, appriver.NewQuestionReadyWorker(researcher))
	if err != nil {
		return err
	}
	if err := client.Start(ctx); err != nil {
		return err
	}
	slog.Info("researcher started", "queue", jobs.ResearcherQueue)

	<-ctx.Done()
	// ctx is already cancelled, so give running jobs their own time to finish.
	stopCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return client.Stop(stopCtx)
}

// shortcut: walking-skeleton placeholders replaced in RA-45 (DB) and RA-46 (LLM + store).
type stubPorts struct{}

var (
	_ services.QuestionReader     = (*stubPorts)(nil)
	_ services.EvidenceRetriever  = (*stubPorts)(nil)
	_ services.FindingSynthesizer = (*stubPorts)(nil)
	_ services.FindingStore       = (*stubPorts)(nil)
)

func (s *stubPorts) GetQuestion(ctx context.Context, questionID string) (*services.ResearchQuestion, error) {
	slog.InfoContext(ctx, "stub: get question", "questionId", questionID)
	return &services.ResearchQuestion{ID: questionID}, nil
}

func (s *stubPorts) RetrieveEvidence(ctx context.Context, q services.ResearchQuestion, limit int) ([]services.EvidencePassage, error) {
	slog.InfoContext(ctx, "stub: retrieve evidence", "questionId", q.ID, "limit", limit)
	return nil, nil
}

func (s *stubPorts) SynthesizeFinding(ctx context.Context, q services.ResearchQuestion, evidence []services.EvidencePassage) (*services.Finding, error) {
	slog.InfoContext(ctx, "stub: synthesize finding", "questionId", q.ID, "passages", len(evidence))
	return &services.Finding{QuestionID: q.ID, SetID: q.SetID, Confidence: "low"}, nil
}

func (s *stubPorts) SaveFinding(ctx context.Context, finding services.Finding) error {
	slog.InfoContext(ctx, "stub: save finding", "questionId", finding.QuestionID, "setId", finding.SetID)
	return nil
}
