package main

import (
	"context"
	"flag"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/AspirinMX/yuki/internal/app"
)

func main() {
	os.Exit(run())
}

func run() int {
	backfill := flag.Bool("backfill", false, "enqueue summaries for already-closed epochs before starting")
	flag.Parse()
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	cfg, err := app.LoadConfig()
	if err != nil {
		slog.Error("load config failed", "error", err)
		return 1
	}
	workerApp, err := app.BuildSummarizer(ctx, cfg)
	if err != nil {
		slog.Error("build summarizer failed", "error", err)
		return 1
	}
	if *backfill {
		count, err := workerApp.SummaryRepo.EnsureClosedEpochJobs(ctx, 500)
		if err != nil {
			workerApp.Logger.Error("summary backfill failed", "error", err)
			workerApp.Close(context.Background())
			return 1
		}
		workerApp.Logger.Info("summary backfill enqueued closed epochs", "count", count)
		if err := workerApp.ReconcileOnce(ctx); err != nil {
			workerApp.Logger.Error("start backfilled summaries failed", "error", err)
		}
	}
	errCh := make(chan error, 1)
	go func() {
		workerApp.Logger.Info("yuki summary worker starting",
			"address", cfg.TemporalAddress, "namespace", cfg.TemporalNamespace, "task_queue", cfg.TemporalSummaryTaskQueue)
		if err := workerApp.Worker.Run(nil); err != nil {
			errCh <- err
		}
		close(errCh)
	}()
	select {
	case <-ctx.Done():
		workerApp.Logger.Info("shutdown signal received, stopping summary worker")
		workerApp.Worker.Stop()
	case err := <-errCh:
		if err != nil {
			workerApp.Logger.Error("summary worker failed", "error", err)
		}
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	workerApp.Close(shutdownCtx)
	workerApp.Logger.Info("yuki summary worker stopped cleanly")
	return 0
}
