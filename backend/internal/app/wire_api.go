package app

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"

	"github.com/AspirinMX/dot/internal/adapter/postgres"
	"github.com/AspirinMX/dot/internal/adapter/redis"
	"github.com/AspirinMX/dot/internal/adapter/rustfs"
	"github.com/AspirinMX/dot/internal/adapter/telemetry"
	"github.com/AspirinMX/dot/internal/adapter/temporal"
	"github.com/AspirinMX/dot/internal/delivery/httpapi"
)

// APIApp holds wired dependencies for cmd/api.
type APIApp struct {
	Config     Config
	Logger     *slog.Logger
	Server     *http.Server
	DB         *postgres.DB
	Redis      *redis.Client
	RustFS     *rustfs.Store
	Temporal   *temporal.Client
	StopTracer func(context.Context) error
}

// BuildAPI constructs and wires the HTTP + WebSocket API process.
func BuildAPI(ctx context.Context, cfg Config) (*APIApp, error) {
	logger := telemetry.NewLogger(cfg.LogLevel, cfg.AppEnv)
	stopTracer, err := telemetry.InitTracer(ctx, cfg.OTELServiceName+"-api", cfg.OTELEnabled)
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
	if err := rfs.EnsureBucket(ctx); err != nil {
		logger.Warn("rustfs ensure bucket failed at startup", "bucket", cfg.RustFSBucket, "error", err)
	}

	tc, err := temporal.Dial(cfg.TemporalAddress, cfg.TemporalNamespace, cfg.TemporalTaskQueue, logger)
	if err != nil {
		_ = rdb.Close()
		db.Close()
		_ = stopTracer(ctx)
		return nil, err
	}

	engine := httpapi.NewEngine(httpapi.ServerOptions{
		AppEnv:             cfg.AppEnv,
		CORSAllowedOrigins: cfg.CORSAllowedOrigins,
		Logger:             logger,
		ReadinessChecks: []httpapi.ReadinessCheck{
			{Name: "postgres", Check: db.Ping},
			{Name: "redis", Check: rdb.Ping},
			{Name: "rustfs", Check: rfs.Ping},
			{Name: "temporal", Check: tc.Ping},
		},
	})

	srv := &http.Server{
		Addr:    cfg.APIAddr,
		Handler: engine,
	}

	return &APIApp{
		Config:     cfg,
		Logger:     logger,
		Server:     srv,
		DB:         db,
		Redis:      rdb,
		RustFS:     rfs,
		Temporal:   tc,
		StopTracer: stopTracer,
	}, nil
}

// Close releases all infrastructure connections gracefully.
func (a *APIApp) Close(ctx context.Context) {
	if a.Temporal != nil {
		a.Temporal.Close()
	}
	if a.Redis != nil {
		_ = a.Redis.Close()
	}
	if a.DB != nil {
		a.DB.Close()
	}
	if a.StopTracer != nil {
		_ = a.StopTracer(ctx)
	}
}
