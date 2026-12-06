package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/AspirinMX/yuki/internal/adapter/clickhouse"
	"github.com/AspirinMX/yuki/internal/adapter/kafka"
	"github.com/AspirinMX/yuki/internal/adapter/postgres"
	"github.com/AspirinMX/yuki/internal/adapter/rustfs"
	"github.com/AspirinMX/yuki/internal/adapter/telemetry"
	"github.com/AspirinMX/yuki/internal/adapter/xray"
	"github.com/AspirinMX/yuki/internal/app"
	"github.com/AspirinMX/yuki/internal/core/audit"
	"github.com/AspirinMX/yuki/internal/core/risk"
)

func main() {
	os.Exit(run())
}

func run() int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	cfg, err := app.LoadConfig()
	if err != nil {
		slog.Error("load config failed", "error", err)
		return 1
	}
	logger := telemetry.NewLogger(cfg.LogLevel, cfg.AppEnv)

	// 1. Configure dual audit batch destinations: ClickHouse (90d OLAP) + RustFS (365d gzipped JSONL cold archive).
	var sinks []audit.BatchSink

	if cfg.ClickHouseEnabled {
		chSink, err := clickhouse.Open(ctx, clickhouse.Config{
			Addr:     cfg.ClickHouseAddr,
			Database: cfg.ClickHouseDB,
			Username: cfg.ClickHouseUser,
			Password: cfg.ClickHousePassword,
		})
		if err != nil {
			logger.Error("connect clickhouse failed", "addr", cfg.ClickHouseAddr, "error", err)
			return 1
		}
		defer chSink.Close()
		if err := chSink.EnsureSchema(ctx); err != nil {
			logger.Warn("ensure clickhouse audit schema failed", "error", err)
		}
		sinks = append(sinks, chSink)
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
		logger.Warn("init rustfs archive sink failed; continuing without cold jsonl archive", "error", err)
	} else {
		if err := rfs.EnsureBucket(ctx); err != nil {
			logger.Warn("ensure rustfs bucket failed", "error", err)
		}
		sinks = append(sinks, rustfs.NewAuditArchiveSink(rfs, "audit/archive"))
	}

	if len(sinks) == 0 {
		logger.Error("no audit batch destination is available")
		return 1
	}
	multiSink := clickhouse.NewMultiSink(sinks...)

	auditConsumer, err := kafka.NewAuditSinkConsumer(kafka.AuditSinkConfig{
		Brokers:       cfg.KafkaBrokers,
		Topic:         cfg.KafkaAuditTopic,
		DLQTopic:      cfg.KafkaAuditDLQTopic,
		ConsumerGroup: cfg.KafkaAuditConsumerGroup,
	}, logger)
	if err != nil {
		logger.Error("init kafka audit sink consumer failed", "error", err)
		return 1
	}
	defer auditConsumer.Close()

	// 2. Connect to external Xray gRPC API for StatsService collection & RoutingService policy sync.
	var xrayClient *xray.Client
	if cfg.XrayAPIAddr != "" {
		xc, err := xray.Dial(cfg.XrayAPIAddr)
		if err != nil {
			logger.Warn("dial xray grpc api failed; egress collector & policy sync disabled", "addr", cfg.XrayAPIAddr, "error", err)
		} else {
			xrayClient = xc
			defer xrayClient.Close()
		}
	}

	// Best-effort initial Xray egress sync from PG active risk policy on startup.
	if xrayClient != nil {
		if db, err := postgres.Open(ctx, cfg.DatabaseURL); err == nil {
			riskRepo := postgres.NewRiskRepository(db)
			if activePol, err := riskRepo.GetActivePolicy(ctx); err == nil {
				if err := xrayClient.ApplyEgressPolicy(ctx, activePol.Spec.SandboxEgress); err != nil {
					logger.Warn("initial xray egress policy sync failed", "version", activePol.Version, "error", err)
				} else {
					logger.Info("synced initial risk policy to external xray", "version", activePol.Version)
				}
			}
			db.Close()
		}
	}

	var wg sync.WaitGroup
	consumerErr := make(chan error, 1)

	// Worker A: Kafka yuki.audit.events.v1 -> ClickHouse + RustFS cold archive
	wg.Add(1)
	go func() {
		defer wg.Done()
		logger.Info("starting Yuki audit data lake sink",
			"topic", cfg.KafkaAuditTopic, "dlq", cfg.KafkaAuditDLQTopic,
			"group", cfg.KafkaAuditConsumerGroup, "clickhouse_enabled", cfg.ClickHouseEnabled)
		consumerErr <- auditConsumer.Run(ctx, multiSink)
	}()

	// Worker B: Periodic Xray gRPC StatsService collector -> Kafka yuki.audit.events.v1
	if xrayClient != nil {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ticker := time.NewTicker(30 * time.Second)
			defer ticker.Stop()
			logger.Info("starting Xray gRPC StatsService telemetry collector", "addr", cfg.XrayAPIAddr)
			for {
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
					pollCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
					events, err := xrayClient.CollectAuditEvents(pollCtx, "", true)
					if err != nil {
						logger.Warn("xray QueryStats collection failed", "error", err)
						cancel()
						continue
					}
					if len(events) > 0 {
						if err := auditConsumer.PublishEvents(pollCtx, events); err != nil {
							logger.Warn("publish xray_egress events to kafka failed", "count", len(events), "error", err)
						}
					}
					cancel()
				}
			}
		}()

		// Worker C: Kafka yuki.risk.policy.v1 -> Xray gRPC RoutingService dynamic blacklist sync
		policyWatcher, err := kafka.NewPolicyWatcher(kafka.PolicyWatcherConfig{
			Brokers:       cfg.KafkaBrokers,
			Topic:         cfg.KafkaRiskPolicyTopic,
			ConsumerGroup: cfg.KafkaRiskXrayGroup,
			FromStart:     true,
		}, logger)
		if err != nil {
			logger.Warn("init kafka xray policy watcher failed", "error", err)
		} else {
			defer policyWatcher.Close()
			wg.Add(1)
			go func() {
				defer wg.Done()
				var lastSyncedVer int64
				logger.Info("starting Kafka -> Xray dynamic egress policy watcher",
					"topic", cfg.KafkaRiskPolicyTopic, "group", cfg.KafkaRiskXrayGroup)
				err := policyWatcher.Run(ctx, func(callCtx context.Context, pol risk.Policy) error {
					if pol.Version <= lastSyncedVer {
						return nil
					}
					if err := xrayClient.ApplyEgressPolicy(callCtx, pol.Spec.SandboxEgress); err != nil {
						return err
					}
					lastSyncedVer = pol.Version
					logger.Info("applied dynamic sandbox egress policy to external xray",
						"version", pol.Version,
						"blocked_domains", len(pol.Spec.SandboxEgress.BlockedDomains),
						"blocked_ips", len(pol.Spec.SandboxEgress.BlockedIPs))
					return nil
				})
				if err != nil && err != context.Canceled {
					logger.Error("xray policy watcher stopped with error", "error", err)
				}
			}()
		}
	}

	exitCode := 0
	select {
	case <-ctx.Done():
	case err := <-consumerErr:
		if ctx.Err() == nil {
			logger.Error("audit sink loop stopped with error", "error", err)
			exitCode = 1
		}
	}
	stop()
	wg.Wait()
	return exitCode
}
