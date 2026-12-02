package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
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

	apiApp, err := app.BuildAPI(ctx, cfg)
	if err != nil {
		slog.Error("build api failed", "error", err)
		os.Exit(1)
	}

	errCh := make(chan error, 1)
	go func() {
		apiApp.Logger.Info("yuki api listening", "addr", cfg.APIAddr, "env", cfg.AppEnv)
		if err := apiApp.Server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
		close(errCh)
	}()

	select {
	case <-ctx.Done():
		apiApp.Logger.Info("shutdown signal received")
	case err := <-errCh:
		if err != nil {
			apiApp.Logger.Error("api server error", "error", err)
		}
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := apiApp.Server.Shutdown(shutdownCtx); err != nil {
		apiApp.Logger.Error("graceful http shutdown failed", "error", err)
	}
	apiApp.Close(shutdownCtx)
	apiApp.Logger.Info("yuki api stopped cleanly")
}
