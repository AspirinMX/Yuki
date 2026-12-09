package app

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	sdkworker "go.temporal.io/sdk/worker"

	"github.com/AspirinMX/yuki/internal/adapter/postgres"
	"github.com/AspirinMX/yuki/internal/adapter/telemetry"
	"github.com/AspirinMX/yuki/internal/adapter/temporal"
	"github.com/AspirinMX/yuki/internal/core/account"
	"github.com/AspirinMX/yuki/internal/core/memory/summary"
	delivtemporal "github.com/AspirinMX/yuki/internal/delivery/temporal"
)

// SummarizerApp hosts only the independent L3 summary Temporal worker.
type SummarizerApp struct {
	Config        Config
	Logger        *slog.Logger
	DB            *postgres.DB
	Temporal      *temporal.Client
	Worker        sdkworker.Worker
	SummaryRepo   *postgres.SummaryRepository
	Starter       summary.Starter
	stopReconcile func()
	StopTracer    func(context.Context) error
}

func BuildSummarizer(ctx context.Context, cfg Config) (*SummarizerApp, error) {
	logger := telemetry.NewLogger(cfg.LogLevel, cfg.AppEnv)
	stopTracer, err := telemetry.InitTracer(ctx, cfg.OTELServiceName+"-summarizer", cfg.OTELEnabled)
	if err != nil {
		return nil, fmt.Errorf("init tracer: %w", err)
	}
	db, err := postgres.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		_ = stopTracer(ctx)
		return nil, err
	}
	tc, err := temporal.Dial(cfg.TemporalAddress, cfg.TemporalNamespace, cfg.TemporalSummaryTaskQueue, logger)
	if err != nil {
		db.Close()
		_ = stopTracer(ctx)
		return nil, err
	}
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
	w := sdkworker.New(tc.SDK, cfg.TemporalSummaryTaskQueue, sdkworker.Options{
		MaxConcurrentActivityExecutionSize: cfg.SummaryWorkerConcurrency,
	})
	delivtemporal.RegisterSummary(w, acts)
	starter := temporal.NewSummaryStarter(tc, cfg.TemporalSummaryTaskQueue)
	stopReconcile := startSummaryReconciler(summaryRepo, starter, cfg, logger)
	return &SummarizerApp{
		Config: cfg, Logger: logger, DB: db, Temporal: tc, Worker: w,
		SummaryRepo: summaryRepo, Starter: starter, stopReconcile: stopReconcile, StopTracer: stopTracer,
	}, nil
}

// ReconcileOnce starts Temporal workflows for all currently pending summaries.
func (a *SummarizerApp) ReconcileOnce(ctx context.Context) error {
	pending, err := a.SummaryRepo.ListPending(ctx, 500, a.Config.SummaryMaxAttempts)
	if err != nil {
		return err
	}
	for _, in := range pending {
		if err := a.Starter.StartEpochSummary(ctx, in.UserID, in.AssistantID, in.Epoch); err != nil {
			return err
		}
	}
	return nil
}

func (a *SummarizerApp) Close(ctx context.Context) {
	if a.stopReconcile != nil {
		a.stopReconcile()
	}
	if a.Temporal != nil {
		a.Temporal.Close()
	}
	if a.DB != nil {
		a.DB.Close()
	}
	if a.StopTracer != nil {
		_ = a.StopTracer(ctx)
	}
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
