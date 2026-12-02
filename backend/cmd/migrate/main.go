package main

import (
	"context"
	"flag"
	"log/slog"
	"os"
	"time"

	"github.com/AspirinMX/yuki/internal/adapter/postgres"
	"github.com/AspirinMX/yuki/internal/adapter/telemetry"
	"github.com/AspirinMX/yuki/internal/app"
)

func main() {
	bootstrap := flag.Bool("bootstrap", true, "idempotently create initial admin user and seed invite code after migrating up")
	flag.Parse()

	action := "up"
	if flag.NArg() > 0 {
		action = flag.Arg(0)
	}

	cfg, err := app.LoadConfig()
	if err != nil {
		slog.Error("load config failed", "error", err)
		os.Exit(1)
	}
	logger := telemetry.NewLogger(cfg.LogLevel, cfg.AppEnv)

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	db, err := postgres.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		logger.Error("connect postgres failed", "error", err)
		os.Exit(1)
	}
	defer db.Close()

	if err := db.Migrate(ctx, action); err != nil {
		logger.Error("migration failed", "action", action, "error", err)
		os.Exit(1)
	}
	logger.Info("migration completed", "action", action)

	if action == "up" && *bootstrap {
		if err := db.BootstrapAdminAndInvite(ctx, postgres.BootstrapConfig{
			AdminEmail:    cfg.BootstrapAdminEmail,
			AdminUsername: cfg.BootstrapAdminUsername,
			AdminPassword: cfg.BootstrapAdminPassword,
			InviteCode:    cfg.BootstrapInviteCode,
		}); err != nil {
			logger.Error("bootstrap admin and invite failed", "error", err)
			os.Exit(1)
		}
		logger.Info("bootstrap admin and invite code verified",
			"admin_username", cfg.BootstrapAdminUsername,
			"invite_code", cfg.BootstrapInviteCode,
		)
	}
}
