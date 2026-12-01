package main

import (
	"context"
	"flag"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/google/uuid"

	"github.com/AspirinMX/dot/internal/adapter/elasticsearch"
	"github.com/AspirinMX/dot/internal/adapter/kafka"
	"github.com/AspirinMX/dot/internal/adapter/openai"
	"github.com/AspirinMX/dot/internal/adapter/postgres"
	"github.com/AspirinMX/dot/internal/adapter/redis"
	"github.com/AspirinMX/dot/internal/adapter/telemetry"
	"github.com/AspirinMX/dot/internal/app"
	"github.com/AspirinMX/dot/internal/core/memory/indexer"
	"github.com/AspirinMX/dot/internal/core/memory/search"
)

func main() {
	reindexMode := flag.Bool("reindex", false, "scan authoritative PostgreSQL tables and rebuild Elasticsearch indices")
	userIDFlag := flag.String("user-id", "", "optional user UUID filter when running --reindex")
	flag.Parse()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	cfg, err := app.LoadConfig()
	if err != nil {
		slog.Error("load config failed", "error", err)
		os.Exit(1)
	}
	logger := telemetry.NewLogger(cfg.LogLevel, cfg.AppEnv)

	esClient, err := elasticsearch.NewClient(elasticsearch.Config{
		Addresses:     cfg.ElasticsearchURLs,
		Username:      cfg.ElasticsearchUsername,
		Password:      cfg.ElasticsearchPassword,
		EpisodicIndex: cfg.ESEpisodicIndex,
		ArchiveIndex:  cfg.ESArchiveIndex,
		EmbeddingDims: cfg.OpenAIEmbeddingDims,
	})
	if err != nil {
		logger.Error("init elasticsearch client failed", "error", err)
		os.Exit(1)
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

	oai := openai.NewClient(openai.Config{
		APIKey:  cfg.OpenAIAPIKey,
		BaseURL: cfg.OpenAIBaseURL,
	})
	embedder := openai.NewEmbeddingClient(oai, openai.EmbeddingConfig{
		Model:      cfg.OpenAIEmbeddingModel,
		Dimensions: cfg.OpenAIEmbeddingDims,
	}, rdb)

	if *reindexMode {
		db, err := postgres.Open(ctx, cfg.DatabaseURL)
		if err != nil {
			logger.Error("open postgres for reindex failed", "error", err)
			os.Exit(1)
		}
		defer db.Close()

		var filterUID *uuid.UUID
		if *userIDFlag != "" {
			parsed, err := uuid.Parse(*userIDFlag)
			if err != nil {
				logger.Error("invalid --user-id", "error", err)
				os.Exit(1)
			}
			filterUID = &parsed
		}

		proc := indexer.NewProcessor(embedder, esClient, nil)
		epRepo := postgres.NewEpisodicRepository(db)
		arRepo := postgres.NewArchiveRepository(db)

		logger.Info("starting full memory reindex from PostgreSQL to Elasticsearch")
		if err := epRepo.ScanAllForReindex(ctx, filterUID, 64, func(batch []search.OutboxEvent) error {
			return proc.ProcessBatch(ctx, batch)
		}); err != nil {
			logger.Error("episodic reindex failed", "error", err)
			os.Exit(1)
		}
		if err := arRepo.ScanChunksForReindex(ctx, filterUID, 64, func(batch []search.OutboxEvent) error {
			return proc.ProcessBatch(ctx, batch)
		}); err != nil {
			logger.Error("archive reindex failed", "error", err)
			os.Exit(1)
		}
		logger.Info("memory reindex completed")
		return
	}

	consumer, err := kafka.NewMemoryConsumer(kafka.Config{
		Brokers:       cfg.KafkaBrokers,
		Topic:         cfg.KafkaMemoryTopic,
		DLQTopic:      cfg.KafkaMemoryDLQTopic,
		ConsumerGroup: cfg.KafkaConsumerGroup,
	}, logger)
	if err != nil {
		logger.Error("init kafka memory consumer failed", "error", err)
		os.Exit(1)
	}
	defer consumer.Close()

	proc := indexer.NewProcessor(embedder, esClient, consumer)
	logger.Info("starting Dot memory Kafka -> OpenAI Embeddings -> Elasticsearch indexer",
		"topic", cfg.KafkaMemoryTopic, "dlq", cfg.KafkaMemoryDLQTopic, "group", cfg.KafkaConsumerGroup)

	if err := consumer.Run(ctx, proc); err != nil && err != context.Canceled {
		logger.Error("memory indexer stopped with error", "error", err)
		os.Exit(1)
	}
}
