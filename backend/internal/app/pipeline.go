package app

import (
	"context"
	"fmt"
	"sync"

	"github.com/AspirinMX/yuki/internal/adapter/telemetry"
)

// PipelineOptions configures the data-plane process that hosts the memory
// indexer and the audit sink. The two consumers keep their own Kafka groups.
type PipelineOptions struct {
	Reindex           bool
	UserID            string
	DropLegacyArchive bool
}

// RunPipeline runs the memory indexer and audit sink in one process. A failure
// in either consumer cancels the other; Compose restarts the shared process.
func RunPipeline(ctx context.Context, cfg Config, opts PipelineOptions) error {
	if opts.Reindex {
		return RunIndexer(ctx, cfg, IndexerOptions{
			Reindex:           true,
			UserID:            opts.UserID,
			DropLegacyArchive: opts.DropLegacyArchive,
		})
	}

	logger := telemetry.NewLogger(cfg.LogLevel, cfg.AppEnv)
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	type roleResult struct {
		role string
		err  error
	}
	results := make(chan roleResult, 2)
	var wg sync.WaitGroup
	for _, role := range []string{"indexer", "audit"} {
		role := role
		wg.Add(1)
		go func() {
			defer wg.Done()
			logger.Info("starting pipeline role", "role", role)
			switch role {
			case "indexer":
				results <- roleResult{role: role, err: RunIndexer(runCtx, cfg, IndexerOptions{
					UserID:            opts.UserID,
					DropLegacyArchive: opts.DropLegacyArchive,
				})}
			case "audit":
				results <- roleResult{role: role, err: RunAuditSink(runCtx, cfg)}
			}
		}()
	}

	var runErr error
	select {
	case <-ctx.Done():
		logger.Info("shutdown signal received, stopping pipeline roles")
	case result := <-results:
		if result.err != nil {
			logger.Error("pipeline role failed", "role", result.role, "error", result.err)
			runErr = fmt.Errorf("pipeline role %s: %w", result.role, result.err)
		} else if ctx.Err() == nil {
			runErr = fmt.Errorf("pipeline role %s stopped unexpectedly", result.role)
		}
	}
	cancel()
	wg.Wait()
	return runErr
}
