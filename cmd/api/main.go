package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/mpya-digital/research-agent/internal/adapters/httpapi"
	"github.com/mpya-digital/research-agent/internal/adapters/ollama"
	"github.com/mpya-digital/research-agent/internal/adapters/postgres"
	appriver "github.com/mpya-digital/research-agent/internal/adapters/river"
	"github.com/mpya-digital/research-agent/internal/config"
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

	models := ollama.NewClient(ollama.Config{
		BaseURL:          cfg.OllamaURL,
		GenerationURL:    cfg.GenerationURL,
		GenerationAPIKey: cfg.GenerationAPIKey,
		GenerationModel:  cfg.GenerationModel,
		EmbeddingModel:   cfg.EmbeddingModel,
		ReasoningEffort:  cfg.GenerationReasoningEffort,
		Timeout:          cfg.GenerationTimeout,
	}, &http.Client{})
	reasoning := services.NewReasoningService(models, models)
	tables := postgres.NewReasoningTables(pool)

	client, err := appriver.NewClient(pool, appriver.NewEmbedQuestionWorker(tables, models))
	if err != nil {
		return err
	}
	if err := client.Start(ctx); err != nil {
		return err
	}

	listener := postgres.NewStatusListener(pool)
	go listener.Run(ctx)

	server := &http.Server{
		Addr: fmt.Sprintf(":%d", cfg.HTTPPort),
		Handler: httpapi.NewHandler(httpapi.Deps{
			Reasoning: reasoning,
			Approvals: postgres.NewApprovalStore(tables, client),
			Statuses: struct {
				*postgres.StatusListener
				*postgres.ReasoningTables
			}{listener, tables},
		}),
		ReadHeaderTimeout: 10 * time.Second,
	}
	serverErr := make(chan error, 1)
	go func() {
		if err := server.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
			serverErr <- err
		}
	}()
	slog.Info("started", "http", server.Addr)

	var runErr error
	select {
	case <-ctx.Done():
	case runErr = <-serverErr:
	}

	// ctx may already be cancelled, so give open requests and running jobs their own time to finish.
	stopCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return errors.Join(runErr, server.Shutdown(stopCtx), client.Stop(stopCtx))
}
