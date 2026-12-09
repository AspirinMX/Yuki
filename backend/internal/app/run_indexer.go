package app

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/AspirinMX/yuki/internal/adapter/elasticsearch"
	"github.com/AspirinMX/yuki/internal/adapter/kafka"
	"github.com/AspirinMX/yuki/internal/adapter/postgres"
	"github.com/AspirinMX/yuki/internal/adapter/redis"
	"github.com/AspirinMX/yuki/internal/adapter/telemetry"
	"github.com/AspirinMX/yuki/internal/core/memory/indexer"
	"github.com/AspirinMX/yuki/internal/core/memory/search"
)

// IndexerOptions configures the memory indexer role.
type IndexerOptions struct {
	Reindex           bool
	UserID            string
	DropLegacyArchive bool
}

// RunIndexer consumes transactional-outbox memory events from Kafka, computes
// embeddings, and writes Elasticsearch. In reindex mode it scans PostgreSQL
// instead of consuming Kafka and exits when the scan completes.
func RunIndexer(ctx context.Context, cfg Config, opts IndexerOptions) error {
	logger := telemetry.NewLogger(cfg.LogLevel, cfg.AppEnv)

	db, err := postgres.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return fmt.Errorf("open postgres: %w", err)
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
		return fmt.Errorf("init elasticsearch: %w", err)
	}
	if opts.DropLegacyArchive {
		if err := esClient.DeleteIndex(ctx, elasticsearch.LegacyArchiveIndex); err != nil {
			return fmt.Errorf("drop legacy archive index: %w", err)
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

	providerSvc := BuildProviderService(db, cfg)
	accountRepo := postgres.NewAccountRepository(db)
	embedder := BuildDynamicEmbeddingClient(providerSvc, accountRepo, cfg, rdb)

	if opts.Reindex {
		var filterUID *uuid.UUID
		if opts.UserID != "" {
			parsed, err := uuid.Parse(opts.UserID)
			if err != nil {
				return fmt.Errorf("invalid --user-id: %w", err)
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
			return fmt.Errorf("episodic reindex: %w", err)
		}
		if err := sumRepo.ScanSummariesForReindex(ctx, filterUID, 64, func(batch []search.OutboxEvent) error {
			return proc.ProcessBatch(ctx, batch)
		}); err != nil {
			return fmt.Errorf("summary reindex: %w", err)
		}
		if err := sumRepo.ScanContextItemsForReindex(ctx, filterUID, 64, func(batch []search.OutboxEvent) error {
			return proc.ProcessBatch(ctx, batch)
		}); err != nil {
			return fmt.Errorf("context item reindex: %w", err)
		}
		logger.Info("memory reindex completed")
		return nil
	}

	consumer, err := kafka.NewMemoryConsumer(kafka.Config{
		Brokers:       cfg.KafkaBrokers,
		Topic:         cfg.KafkaMemoryTopic,
		DLQTopic:      cfg.KafkaMemoryDLQTopic,
		ConsumerGroup: cfg.KafkaConsumerGroup,
	}, logger)
	if err != nil {
		return fmt.Errorf("init kafka memory consumer: %w", err)
	}
	defer consumer.Close()

	proc := indexer.NewProcessor(embedder, esClient, consumer)
	logger.Info("starting Yuki memory Kafka -> OpenAI Embeddings -> Elasticsearch indexer",
		"topic", cfg.KafkaMemoryTopic, "dlq", cfg.KafkaMemoryDLQTopic, "group", cfg.KafkaConsumerGroup)

	if err := consumer.Run(ctx, proc); err != nil && ctx.Err() == nil {
		return fmt.Errorf("memory indexer: %w", err)
	}
	return nil
}
