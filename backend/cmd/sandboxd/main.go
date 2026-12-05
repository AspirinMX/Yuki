package main

import (
	"context"
	"flag"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/AspirinMX/yuki/internal/sandboxd"
)

func main() {
	addr := flag.String("addr", ":49990", "listen address inside the sandbox microVM")
	workspace := flag.String("workspace", "/workspace", "confined workspace root directory")
	tempDir := flag.String("temp-dir", "/tmp/yuki-sandboxd", "temp directory for command scripts")
	shellUID := flag.Int("shell-uid", 1000, "unprivileged UID for spawned shell sessions (-1 keeps current UID)")
	shellGID := flag.Int("shell-gid", 1000, "unprivileged GID for spawned shell sessions (-1 keeps current GID)")
	browserWorker := flag.String("browser-worker", "", "absolute path to the optional Playwright worker")
	browserNetworkReady := flag.String("browser-network-ready", "/run/yuki-tun/ready", "root-owned marker written after sandbox egress setup")
	auditLog := flag.String("audit-log", "", "read-only SELinux audit log path (defaults to /var/log/audit/audit.log)")
	flag.Parse()

	// Read per-sandbox random bearer token from env and immediately unset it from process env
	// so child processes can never inherit it even if misconfigured.
	authToken := os.Getenv("SANDBOX_AUTH_TOKEN")
	_ = os.Unsetenv("SANDBOX_AUTH_TOKEN")

	shells, err := sandboxd.NewShellManager(sandboxd.ShellConfig{
		WorkspaceRoot: *workspace,
		TempDir:       *tempDir,
		ShellUID:      *shellUID,
		ShellGID:      *shellGID,
	})
	if err != nil {
		slog.Error("init sandboxd shell manager failed", "error", err)
		os.Exit(1)
	}
	defer shells.CloseAll()

	files := sandboxd.NewFileManager(*workspace)
	handler := sandboxd.NewServer(authToken, shells, files).WithAuditLog(*auditLog)
	if *browserWorker != "" {
		browser := sandboxd.NewBrowserManager(shells, *browserWorker, *browserNetworkReady)
		handler.WithBrowser(browser)
	}

	srv := &http.Server{
		Addr:              *addr,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	go func() {
		<-ctx.Done()
		shutCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutCtx)
	}()

	slog.Info("yuki-sandboxd listening", "addr", *addr, "workspace", *workspace)
	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		slog.Error("yuki-sandboxd server error", "error", err)
		os.Exit(1)
	}
}
