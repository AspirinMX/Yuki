package app

import (
	"context"
	"fmt"
	"log/slog"
	"sync"

	sdkworker "go.temporal.io/sdk/worker"
)

// runTemporalWorkers runs every worker in the list and stops all of them when
// the context is cancelled or any worker fails. Temporal workers are created
// per task queue, so one process may host both the agent and summary queues.
func runTemporalWorkers(ctx context.Context, logger *slog.Logger, workers []sdkworker.Worker, queues []string) error {
	if len(workers) == 0 {
		return nil
	}
	if logger == nil {
		logger = slog.Default()
	}

	errCh := make(chan error, len(workers))
	var wg sync.WaitGroup
	for i, worker := range workers {
		queue := ""
		if i < len(queues) {
			queue = queues[i]
		}
		wg.Add(1)
		go func(worker sdkworker.Worker, queue string) {
			defer wg.Done()
			logger.Info("temporal worker starting", "task_queue", queue)
			if err := worker.Run(nil); err != nil {
				errCh <- fmt.Errorf("temporal worker %q: %w", queue, err)
				return
			}
			errCh <- nil
		}(worker, queue)
	}

	var runErr error
	select {
	case <-ctx.Done():
		logger.Info("shutdown signal received, stopping temporal workers")
	case err := <-errCh:
		runErr = err
		if err != nil {
			logger.Error("temporal worker failed", "error", err)
		}
	}

	// Stop both queues concurrently so one long agent activity cannot delay
	// stopping the summary worker (and vice versa).
	var stopWG sync.WaitGroup
	for _, worker := range workers {
		stopWG.Add(1)
		go func(worker sdkworker.Worker) {
			defer stopWG.Done()
			worker.Stop()
		}(worker)
	}
	stopWG.Wait()
	wg.Wait()
	return runErr
}
