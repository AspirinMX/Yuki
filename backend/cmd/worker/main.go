package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/AspirinMX/yuki/internal/app"
)

func main() {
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

	errCh := make(chan error, 1)
	go func() {
		workerApp.Logger.Info("yuki temporal worker starting",
			"address", cfg.TemporalAddress,
			"namespace", cfg.TemporalNamespace,
			"task_queue", cfg.TemporalTaskQueue,
		)
		if err := workerApp.Worker.Run(nil); err != nil {
			errCh <- err
		}
		close(errCh)
	}()

	select {
	case <-ctx.Done():
		workerApp.Logger.Info("shutdown signal received, stopping temporal worker")
		workerApp.Worker.Stop()
	case err := <-errCh:
		if err != nil {
			workerApp.Logger.Error("temporal worker failed", "error", err)
		}
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	workerApp.Close(shutdownCtx)
	workerApp.Logger.Info("yuki worker stopped cleanly")
}
