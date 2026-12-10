package app

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/AspirinMX/yuki/internal/adapter/postgres"
	"github.com/AspirinMX/yuki/internal/core/agent"
	"github.com/AspirinMX/yuki/internal/core/memory/summary"
)

const summaryJobTimeout = 30 * time.Minute

// startSummaryWorkerPool launches a bounded pool of PostgreSQL SKIP LOCKED
// goroutines that drain closed epochs from context_summaries without Temporal.
// It reuses the worker process's audited LLM client and runtime settings cache.
func startSummaryWorkerPool(
	parentCtx context.Context,
	summaryRepo *postgres.SummaryRepository,
	llmClient agent.LLMClient,
	runtimeSettings *runtimeSettingsCache,
	cfg Config,
	logger *slog.Logger,
) func() {
	if summaryRepo == nil || llmClient == nil {
		return func() {}
	}
	concurrency := cfg.SummaryWorkerConcurrency
	if concurrency <= 0 {
		concurrency = 1
	}
	pollInterval := cfg.SummaryPollInterval
	if pollInterval <= 0 {
		pollInterval = 2 * time.Second
	}

	runner := summary.NewWorker(summaryRepo, summaryLLMBridge{llm: llmClient}, summary.WorkerConfig{
		Model:                  cfg.SummaryModel,
		ReasoningEffort:        cfg.SummaryReasoningEffort,
		ModelResolver:          runtimeSettings.SummaryModel,
		MaxSourceTokens:        cfg.SummaryMaxSourceTokens,
		MaxSummaryOutputTokens: cfg.SummaryMaxSummaryTokens,
	})

	loopCtx, cancel := context.WithCancel(parentCtx)
	var wg sync.WaitGroup

	if logger != nil {
		logger.Info("starting PostgreSQL L3 summary worker pool",
			"concurrency", concurrency,
			"poll_interval", pollInterval,
			"max_attempts", cfg.SummaryMaxAttempts)
	}

	for i := 0; i < concurrency; i++ {
		wg.Add(1)
		go func(slot int) {
			defer wg.Done()
			errBackoff := time.Second
			for loopCtx.Err() == nil {
				jobCtx, jobCancel := context.WithTimeout(loopCtx, summaryJobTimeout)
				claimed, err := runner.ClaimAndRunNext(jobCtx, cfg.SummaryMaxAttempts)
				jobCancel()
				if err != nil {
					if loopCtx.Err() != nil {
						return
					}
					if logger != nil {
						logger.Warn("epoch summary job failed", "worker_slot", slot, "error", err)
					}
					if !claimed {
						sleepCtx(loopCtx, errBackoff)
						errBackoff = nextLoopBackoff(errBackoff)
					}
					continue
				}
				errBackoff = time.Second
				if !claimed {
					sleepCtx(loopCtx, pollInterval)
				}
			}
		}(i)
	}

	return func() {
		cancel()
		wg.Wait()
	}
}
