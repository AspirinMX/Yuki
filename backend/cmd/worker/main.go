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
	reindex := flag.Bool("reindex", false, "scan PostgreSQL and rebuild Elasticsearch memory indices, then exit")
	userID := flag.String("user-id", "", "optional user UUID filter for --reindex")
	dropLegacy := flag.Bool("drop-legacy-archive", false, "delete the retired yuki_archive_v1 index before --reindex")
	retryFailedOutbox := flag.Bool("retry-failed-outbox", false, "reset parked failed memory & audit outbox rows for retry before serving")
	flag.Parse()

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	cfg, err := app.LoadConfig()
	if err != nil {
		slog.Error("load config failed", "error", err)
		os.Exit(1)
	}

	if *reindex {
		if err := app.RunMemoryReindex(ctx, cfg, app.ReindexOptions{
			UserID:            *userID,
			DropLegacyArchive: *dropLegacy,
		}); err != nil {
			slog.Error("memory reindex failed", "error", err)
			os.Exit(1)
		}
		return
	}

	workerApp, err := app.BuildWorker(ctx, cfg)
	if err != nil {
		slog.Error("build worker failed", "error", err)
		os.Exit(1)
	}
	if *retryFailedOutbox {
		memN, audN, err := app.RetryFailedOutbox(ctx, workerApp.DB)
		if err != nil {
			workerApp.Logger.Error("outbox failed-row retry failed", "error", err)
			workerApp.Close(context.Background())
			os.Exit(1)
		}
		workerApp.Logger.Info("reset failed outbox rows for retry", "memory_rows", memN, "audit_rows", audN)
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
