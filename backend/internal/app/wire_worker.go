package app

import (
	"context"
	"fmt"
	"log/slog"

	sdkworker "go.temporal.io/sdk/worker"

	"github.com/AspirinMX/dot/internal/adapter/postgres"
	"github.com/AspirinMX/dot/internal/adapter/redis"
	"github.com/AspirinMX/dot/internal/adapter/rustfs"
	"github.com/AspirinMX/dot/internal/adapter/telemetry"
	"github.com/AspirinMX/dot/internal/adapter/temporal"
)

// WorkerApp holds wired dependencies for cmd/worker.
type WorkerApp struct {
	Config     Config
	Logger     *slog.Logger
	DB         *postgres.DB
	Redis      *redis.Client
	RustFS     *rustfs.Store
	Temporal   *temporal.Client
	Worker     sdkworker.Worker
	StopTracer func(context.Context) error
}

// BuildWorker constructs and wires the Temporal worker process.
func BuildWorker(ctx context.Context, cfg Config) (*WorkerApp, error) {
	logger := telemetry.NewLogger(cfg.LogLevel, cfg.AppEnv)
	stopTracer, err := telemetry.InitTracer(ctx, cfg.OTELServiceName+"-worker", cfg.OTELEnabled)
	if err != nil {
		return nil, fmt.Errorf("init tracer: %w", err)
	}

	db, err := postgres.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		_ = stopTracer(ctx)
		return nil, err
	}

	rdb, err := redis.Open(ctx, cfg.RedisAddr, cfg.RedisPassword, cfg.RedisDB)
	if err != nil {
		db.Close()
		_ = stopTracer(ctx)
		return nil, err
	}

	rfs, err := rustfs.New(ctx, rustfs.Config{
		Endpoint:       cfg.RustFSEndpoint,
		PublicEndpoint: cfg.RustFSPublicEndpoint,
		AccessKey:      cfg.RustFSAccessKey,
		SecretKey:      cfg.RustFSSecretKey,
		Region:         cfg.RustFSRegion,
		Bucket:         cfg.RustFSBucket,
	})
	if err != nil {
		_ = rdb.Close()
		db.Close()
		_ = stopTracer(ctx)
		return nil, err
	}

	tc, err := temporal.Dial(cfg.TemporalAddress, cfg.TemporalNamespace, cfg.TemporalTaskQueue, logger)
	if err != nil {
		_ = rdb.Close()
		db.Close()
		_ = stopTracer(ctx)
		return nil, err
	}

	w := sdkworker.New(tc.SDK, cfg.TemporalTaskQueue, sdkworker.Options{})

	return &WorkerApp{
		Config:     cfg,
		Logger:     logger,
		DB:         db,
		Redis:      rdb,
		RustFS:     rfs,
		Temporal:   tc,
		Worker:     w,
		StopTracer: stopTracer,
	}, nil
}

// Close releases all infrastructure connections gracefully.
func (w *WorkerApp) Close(ctx context.Context) {
	if w.Temporal != nil {
		w.Temporal.Close()
	}
	if w.Redis != nil {
		_ = w.Redis.Close()
	}
	if w.DB != nil {
		w.DB.Close()
	}
	if w.StopTracer != nil {
		_ = w.StopTracer(ctx)
	}
}
