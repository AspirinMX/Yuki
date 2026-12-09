package app

import (
	"context"
	"log/slog"
	"time"

	sdkworker "go.temporal.io/sdk/worker"

	"github.com/AspirinMX/yuki/internal/adapter/postgres"
	"github.com/AspirinMX/yuki/internal/adapter/temporal"
	"github.com/AspirinMX/yuki/internal/core/account"
	"github.com/AspirinMX/yuki/internal/core/memory/summary"
	delivtemporal "github.com/AspirinMX/yuki/internal/delivery/temporal"
)

// summaryWorkerRuntime bundles the L3 summary Temporal worker with its
// reconciler. It is hosted inside the main worker process on its own task
// queue, so summary generation stays asynchronous without a separate service.
type summaryWorkerRuntime struct {
	Worker        sdkworker.Worker
	SummaryRepo   *postgres.SummaryRepository
	stopReconcile func()
}

func newSummaryWorkerRuntime(db *postgres.DB, tc *temporal.Client, cfg Config, logger *slog.Logger) (*summaryWorkerRuntime, error) {
	providerSvc := BuildProviderService(db, cfg)
	accountRepo := postgres.NewAccountRepository(db)
	accountSvc := account.NewService(accountRepo, nil, account.Config{JWTSecret: cfg.JWTSecret})
	runtimeSettings := newRuntimeSettingsCache(accountSvc, providerSvc, cfg)
	llmClient := buildDynamicLLMClient(providerSvc, nil)
	summaryRepo := postgres.NewSummaryRepository(db)
	runner := summary.NewWorker(summaryRepo, summaryLLMBridge{llm: llmClient}, summary.WorkerConfig{
		Model:                  cfg.SummaryModel,
		ReasoningEffort:        cfg.SummaryReasoningEffort,
		ModelResolver:          runtimeSettings.SummaryModel,
		MaxSourceTokens:        cfg.SummaryMaxSourceTokens,
		MaxSummaryOutputTokens: cfg.SummaryMaxSummaryTokens,
	})
	acts := &delivtemporal.SummaryActivities{Runner: runner}
	worker := sdkworker.New(tc.SDK, cfg.TemporalSummaryTaskQueue, sdkworker.Options{
		MaxConcurrentActivityExecutionSize: cfg.SummaryWorkerConcurrency,
	})
	delivtemporal.RegisterSummary(worker, acts)
	starter := temporal.NewSummaryStarter(tc, cfg.TemporalSummaryTaskQueue)
	stopReconcile := startSummaryReconciler(summaryRepo, starter, cfg, logger)
	return &summaryWorkerRuntime{
		Worker: worker, SummaryRepo: summaryRepo, stopReconcile: stopReconcile,
	}, nil
}

func startSummaryReconciler(repo *postgres.SummaryRepository, starter summary.Starter, cfg Config, logger *slog.Logger) func() {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	run := func() {
		pending, err := repo.ListPending(ctx, 100, cfg.SummaryMaxAttempts)
		if err != nil {
			logger.Warn("list pending epoch summaries failed", "error", err)
			return
		}
		for _, in := range pending {
			if err := starter.StartEpochSummary(ctx, in.UserID, in.AssistantID, in.Epoch); err != nil {
				logger.Warn("start pending epoch summary failed", "assistant_id", in.AssistantID, "epoch", in.Epoch, "error", err)
			}
		}
	}
	go func() {
		defer close(done)
		run()
		ticker := time.NewTicker(cfg.SummaryReconcileInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				run()
			}
		}
	}()
	return func() {
		cancel()
		<-done
	}
}
