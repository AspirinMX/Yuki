package main

import (
	"context"
	"flag"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/google/uuid"

	"github.com/AspirinMX/yuki/internal/adapter/elasticsearch"
	"github.com/AspirinMX/yuki/internal/adapter/kafka"
	"github.com/AspirinMX/yuki/internal/adapter/postgres"
	"github.com/AspirinMX/yuki/internal/adapter/redis"
	"github.com/AspirinMX/yuki/internal/adapter/telemetry"
	"github.com/AspirinMX/yuki/internal/app"
	"github.com/AspirinMX/yuki/internal/core/memory/indexer"
	"github.com/AspirinMX/yuki/internal/core/memory/search"
)

func main() {
	os.Exit(run())
}

func run() int {
	reindexMode := flag.Bool("reindex", false, "scan authoritative PostgreSQL tables and rebuild Elasticsearch indices")
	userIDFlag := flag.String("user-id", "", "optional user UUID filter when running --reindex")
	dropLegacy := flag.Bool("drop-legacy-archive", false, "delete the retired yuki_archive_v1 index before indexing")
	flag.Parse()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	cfg, err := app.LoadConfig()
	if err != nil {
		slog.Error("load config failed", "error", err)
		return 1
	}
	logger := telemetry.NewLogger(cfg.LogLevel, cfg.AppEnv)

	db, err := postgres.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		logger.Error("open postgres failed", "error", err)
		return 1
	}
	defer db.Close()

	esClient, err := elasticsearch.NewClient(elasticsearch.Config{
		Addresses:     cfg.ElasticsearchURLs,
		Username:      cfg.ElasticsearchUsername,
		Password:      cfg.ElasticsearchPassword,
		EpisodicIndex: cfg.ESEpisodicIndex,
		SummaryIndex:  cfg.ESSummaryIndex,
		ContextIndex:  cfg.ESContextIndex,
		EmbeddingDims: cfg.OpenAIEmbeddingDims,
	})
	if err != nil {
		logger.Error("init elasticsearch client failed", "error", err)
		return 1
	}
	if *dropLegacy {
		if err := esClient.DeleteIndex(ctx, elasticsearch.LegacyArchiveIndex); err != nil {
			logger.Error("drop legacy archive index failed", "error", err)
			return 1
		}
		logger.Info("dropped legacy archive index", "index", elasticsearch.LegacyArchiveIndex)
	}
	if err := esClient.EnsureIndices(ctx); err != nil {
		logger.Warn("ensure elasticsearch indices failed (will retry on writes)", "error", err)
	}

	rdb, err := redis.Open(ctx, cfg.RedisAddr, cfg.RedisPassword, cfg.RedisDB)
	if err != nil {
		logger.Warn("redis unavailable; continuing without embedding cache", "error", err)
	} else {
		defer rdb.Close()
	}

	providerSvc := app.BuildProviderService(db, cfg)
	accountRepo := postgres.NewAccountRepository(db)
	embedder := app.BuildDynamicEmbeddingClient(providerSvc, accountRepo, cfg, rdb)

	if *reindexMode {
		var filterUID *uuid.UUID
		if *userIDFlag != "" {
			parsed, err := uuid.Parse(*userIDFlag)
			if err != nil {
				logger.Error("invalid --user-id", "error", err)
				return 1
			}
			filterUID = &parsed
		}

		proc := indexer.NewProcessor(embedder, esClient, nil)
		epRepo := postgres.NewEpisodicRepository(db)
		sumRepo := postgres.NewSummaryRepository(db)

		logger.Info("starting full memory reindex from PostgreSQL to Elasticsearch")
		if err := epRepo.ScanAllForReindex(ctx, filterUID, 64, func(batch []search.OutboxEvent) error {
			return proc.ProcessBatch(ctx, batch)
		}); err != nil {
			logger.Error("episodic reindex failed", "error", err)
			return 1
		}
		if err := sumRepo.ScanSummariesForReindex(ctx, filterUID, 64, func(batch []search.OutboxEvent) error {
			return proc.ProcessBatch(ctx, batch)
		}); err != nil {
			logger.Error("summary reindex failed", "error", err)
			return 1
		}
		if err := sumRepo.ScanContextItemsForReindex(ctx, filterUID, 64, func(batch []search.OutboxEvent) error {
			return proc.ProcessBatch(ctx, batch)
		}); err != nil {
			logger.Error("context item reindex failed", "error", err)
			return 1
		}
		logger.Info("memory reindex completed")
		return 0
	}

	consumer, err := kafka.NewMemoryConsumer(kafka.Config{
		Brokers:       cfg.KafkaBrokers,
		Topic:         cfg.KafkaMemoryTopic,
		DLQTopic:      cfg.KafkaMemoryDLQTopic,
		ConsumerGroup: cfg.KafkaConsumerGroup,
	}, logger)
	if err != nil {
		logger.Error("init kafka memory consumer failed", "error", err)
		return 1
	}
	defer consumer.Close()

	proc := indexer.NewProcessor(embedder, esClient, consumer)
	logger.Info("starting Yuki memory Kafka -> OpenAI Embeddings -> Elasticsearch indexer",
		"topic", cfg.KafkaMemoryTopic, "dlq", cfg.KafkaMemoryDLQTopic, "group", cfg.KafkaConsumerGroup)

	if err := consumer.Run(ctx, proc); err != nil && ctx.Err() == nil {
		logger.Error("memory indexer stopped with error", "error", err)
		return 1
	}
	return 0
}
