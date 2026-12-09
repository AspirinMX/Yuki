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
	backfill := flag.Bool("backfill-summaries", false, "enqueue L3 summaries for already-closed epochs before serving")
	flag.Parse()

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	cfg, err := app.LoadConfig()
	if err != nil {
		slog.Error("load config failed", "error", err)
		os.Exit(1)
	}

	workerApp, err := app.BuildWorker(ctx, cfg)
	if err != nil {
		slog.Error("build worker failed", "error", err)
		os.Exit(1)
	}
	if *backfill {
		count, err := workerApp.SummaryRepo.EnsureClosedEpochJobs(ctx, 500)
		if err != nil {
			workerApp.Logger.Error("summary backfill failed", "error", err)
			workerApp.Close(context.Background())
			os.Exit(1)
		}
		workerApp.Logger.Info("summary backfill enqueued closed epochs", "count", count)
	}

	if err := workerApp.Run(ctx); err != nil {
		workerApp.Logger.Error("temporal workers failed", "error", err)
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	workerApp.Close(shutdownCtx)
	workerApp.Logger.Info("yuki worker stopped cleanly")
}
