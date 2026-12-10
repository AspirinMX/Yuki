package app

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/AspirinMX/yuki/internal/adapter/elasticsearch"
	"github.com/AspirinMX/yuki/internal/adapter/postgres"
	"github.com/AspirinMX/yuki/internal/adapter/redis"
	"github.com/AspirinMX/yuki/internal/adapter/rustfs"
	"github.com/AspirinMX/yuki/internal/adapter/telemetry"
	"github.com/AspirinMX/yuki/internal/adapter/xray"
	"github.com/AspirinMX/yuki/internal/core/audit"
	"github.com/AspirinMX/yuki/internal/core/memory/indexer"
	"github.com/AspirinMX/yuki/internal/core/memory/search"
)

const (
	memoryOutboxBatchSize = 64
	auditOutboxBatchSize  = 200
	outboxLeaseDuration   = 60 * time.Second
	outboxIdlePollDelay   = 500 * time.Millisecond
)

// ReindexOptions configures one-shot PostgreSQL -> Elasticsearch memory reindexing.
type ReindexOptions struct {
	UserID            string
	DropLegacyArchive bool
}

// RunMemoryReindex scans PostgreSQL memory tables and rebuilds Elasticsearch indices, then exits.
func RunMemoryReindex(ctx context.Context, cfg Config, opts ReindexOptions) error {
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

	var filterUID *uuid.UUID
	if opts.UserID != "" {
		parsed, err := uuid.Parse(opts.UserID)
		if err != nil {
			return fmt.Errorf("invalid --user-id: %w", err)
		}
		filterUID = &parsed
	}

	providerSvc := BuildProviderService(db, cfg)
	accountRepo := postgres.NewAccountRepository(db)
	embedder := BuildDynamicEmbeddingClient(providerSvc, accountRepo, cfg, rdb)

	proc := indexer.NewProcessor(embedder, esClient, nil)
	epRepo := postgres.NewEpisodicRepository(db)
	sumRepo := postgres.NewSummaryRepository(db)

	logger.Info("starting full memory reindex from PostgreSQL to Elasticsearch")
	if err := epRepo.ScanAllForReindex(ctx, filterUID, memoryOutboxBatchSize, func(batch []search.OutboxEvent) error {
		return proc.ProcessBatch(ctx, batch)
	}); err != nil {
		return fmt.Errorf("episodic reindex: %w", err)
	}
	if err := sumRepo.ScanSummariesForReindex(ctx, filterUID, memoryOutboxBatchSize, func(batch []search.OutboxEvent) error {
		return proc.ProcessBatch(ctx, batch)
	}); err != nil {
		return fmt.Errorf("summary reindex: %w", err)
	}
	if err := sumRepo.ScanContextItemsForReindex(ctx, filterUID, memoryOutboxBatchSize, func(batch []search.OutboxEvent) error {
		return proc.ProcessBatch(ctx, batch)
	}); err != nil {
		return fmt.Errorf("context item reindex: %w", err)
	}
	logger.Info("memory reindex completed")
	return nil
}

// ReplayOutboxDeadLetters resets all dead-lettered rows in memory_outbox_events and
// audit_outbox_events so yuki-worker retries them immediately.
func ReplayOutboxDeadLetters(ctx context.Context, db *postgres.DB) (memCount, auditCount int64, err error) {
	repo := postgres.NewOutboxRepository(db)
	memCount, err = repo.ReplayDeadLetterMemory(ctx)
	if err != nil {
		return 0, 0, err
	}
	auditCount, err = repo.ReplayDeadLetterAudit(ctx)
	if err != nil {
		return memCount, 0, err
	}
	return memCount, auditCount, nil
}

type batchFailureCollector struct {
	mu       sync.Mutex
	failures map[uuid.UUID]string
}

func (c *batchFailureCollector) PublishDLQ(_ context.Context, failed []indexer.FailedOp) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.failures == nil {
		c.failures = make(map[uuid.UUID]string, len(failed))
	}
	for _, f := range failed {
		c.failures[f.Event.EventID] = f.Error
	}
	return nil
}

func (c *batchFailureCollector) reset() {
	c.mu.Lock()
	c.failures = make(map[uuid.UUID]string)
	c.mu.Unlock()
}

func (c *batchFailureCollector) snapshot() map[uuid.UUID]string {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make(map[uuid.UUID]string, len(c.failures))
	for k, v := range c.failures {
		out[k] = v
	}
	return out
}

// startMemoryIndexerLoop drains PostgreSQL memory_outbox_events via FOR UPDATE SKIP LOCKED,
// computes OpenAI Embeddings, and writes batches to Elasticsearch.
// Failures are isolated with bounded exponential backoff so ES outages never crash yuki-worker.
func startMemoryIndexerLoop(
	parentCtx context.Context,
	outboxRepo *postgres.OutboxRepository,
	esClient *elasticsearch.Client,
	embedder search.Embedder,
	logger *slog.Logger,
) func() {
	if outboxRepo == nil || esClient == nil {
		if logger != nil {
			logger.Warn("elasticsearch unavailable; memory outbox indexer loop disabled")
		}
		return func() {}
	}

	loopCtx, cancel := context.WithCancel(parentCtx)
	done := make(chan struct{})

	go func() {
		defer close(done)
		if err := esClient.EnsureIndices(loopCtx); err != nil && loopCtx.Err() == nil && logger != nil {
			logger.Warn("ensure elasticsearch indices failed (will retry on writes)", "error", err)
		}

		collector := &batchFailureCollector{}
		proc := indexer.NewProcessor(embedder, esClient, collector)
		errBackoff := time.Second

		if logger != nil {
			logger.Info("starting PostgreSQL outbox -> Elasticsearch memory indexer loop")
		}

		for loopCtx.Err() == nil {
			rows, err := outboxRepo.ClaimMemoryBatch(loopCtx, memoryOutboxBatchSize, outboxLeaseDuration)
			if err != nil {
				if loopCtx.Err() != nil {
					return
				}
				if logger != nil {
					logger.Warn("claim memory_outbox_events failed", "error", err, "retry_in", errBackoff)
				}
				sleepCtx(loopCtx, errBackoff)
				errBackoff = nextLoopBackoff(errBackoff)
				continue
			}
			if len(rows) == 0 {
				errBackoff = time.Second
				sleepCtx(loopCtx, outboxIdlePollDelay)
				continue
			}

			rowByID := make(map[uuid.UUID]postgres.MemoryOutboxRow, len(rows))
			events := make([]search.OutboxEvent, 0, len(rows))
			for _, row := range rows {
				ev, decErr := postgres.DecodeMemoryOutboxRow(row)
				if decErr != nil {
					if logger != nil {
						logger.Warn("dead-lettering malformed memory outbox row", "id", row.ID, "error", decErr)
					}
					_ = outboxRepo.FailMemoryEvent(loopCtx, row.ID, postgres.DefaultOutboxMaxAttempts, postgres.DefaultOutboxMaxAttempts, decErr.Error())
					continue
				}
				rowByID[ev.EventID] = row
				events = append(events, ev)
			}

			if len(events) == 0 {
				continue
			}

			collector.reset()
			if err := proc.ProcessBatch(loopCtx, events); err != nil {
				if loopCtx.Err() != nil {
					return
				}
				if logger != nil {
					logger.Warn("memory outbox batch failed; scheduling retry", "count", len(events), "error", err)
				}
				for _, ev := range events {
					row := rowByID[ev.EventID]
					_ = outboxRepo.FailMemoryEvent(loopCtx, row.ID, row.Attempts, postgres.DefaultOutboxMaxAttempts, err.Error())
				}
				sleepCtx(loopCtx, errBackoff)
				errBackoff = nextLoopBackoff(errBackoff)
				continue
			}

			errBackoff = time.Second
			failedMap := collector.snapshot()
			ackIDs := make([]uuid.UUID, 0, len(events))
			for _, ev := range events {
				row := rowByID[ev.EventID]
				if errMsg, failed := failedMap[ev.EventID]; failed {
					if logger != nil {
						logger.Warn("memory outbox item failed ES bulk; scheduling retry", "id", row.ID, "attempts", row.Attempts, "error", errMsg)
					}
					_ = outboxRepo.FailMemoryEvent(loopCtx, row.ID, row.Attempts, postgres.DefaultOutboxMaxAttempts, errMsg)
				} else {
					ackIDs = append(ackIDs, row.ID)
				}
			}
			if err := outboxRepo.AckMemoryBatch(loopCtx, ackIDs); err != nil && loopCtx.Err() == nil && logger != nil {
				logger.Warn("ack memory_outbox_events failed", "count", len(ackIDs), "error", err)
			}

			if len(rows) < memoryOutboxBatchSize {
				sleepCtx(loopCtx, outboxIdlePollDelay)
			}
		}
	}()

	return func() {
		cancel()
		<-done
	}
}

// startAuditArchiveLoop drains PostgreSQL audit_outbox_events into RustFS gzipped JSONL
// cold archive (and optionally polls external Xray StatsService every 30s).
// Failures are isolated with bounded backoff so storage blips never impact Agent execution.
func startAuditArchiveLoop(
	parentCtx context.Context,
	outboxRepo *postgres.OutboxRepository,
	rfs *rustfs.Store,
	xrayClient *xray.Client,
	logger *slog.Logger,
) func() {
	if outboxRepo == nil || rfs == nil {
		return func() {}
	}

	archiveSink := rustfs.NewAuditArchiveSink(rfs, "audit/archive")
	loopCtx, cancel := context.WithCancel(parentCtx)
	var wg sync.WaitGroup

	// Loop A: PostgreSQL audit_outbox_events -> RustFS gzipped JSONL cold archive.
	wg.Add(1)
	go func() {
		defer wg.Done()
		errBackoff := time.Second
		if logger != nil {
			logger.Info("starting PostgreSQL outbox -> RustFS audit archive loop")
		}

		for loopCtx.Err() == nil {
			rows, err := outboxRepo.ClaimAuditBatch(loopCtx, auditOutboxBatchSize, outboxLeaseDuration)
			if err != nil {
				if loopCtx.Err() != nil {
					return
				}
				if logger != nil {
					logger.Warn("claim audit_outbox_events failed", "error", err, "retry_in", errBackoff)
				}
				sleepCtx(loopCtx, errBackoff)
				errBackoff = nextLoopBackoff(errBackoff)
				continue
			}
			if len(rows) == 0 {
				errBackoff = time.Second
				sleepCtx(loopCtx, 2*time.Second)
				continue
			}

			events := make([]audit.Event, 0, len(rows))
			validRows := make([]postgres.AuditOutboxRow, 0, len(rows))
			for _, row := range rows {
				ev, decErr := postgres.DecodeAuditOutboxRow(row)
				if decErr != nil {
					_ = outboxRepo.FailAuditEvent(loopCtx, row.ID, postgres.DefaultOutboxMaxAttempts, postgres.DefaultOutboxMaxAttempts, decErr.Error())
					continue
				}
				events = append(events, ev)
				validRows = append(validRows, row)
			}

			if len(events) == 0 {
				continue
			}

			if err := archiveSink.WriteBatch(loopCtx, events); err != nil {
				if loopCtx.Err() != nil {
					return
				}
				if logger != nil {
					logger.Warn("write audit batch to rustfs failed; scheduling retry", "count", len(events), "error", err)
				}
				for _, row := range validRows {
					_ = outboxRepo.FailAuditEvent(loopCtx, row.ID, row.Attempts, postgres.DefaultOutboxMaxAttempts, err.Error())
				}
				sleepCtx(loopCtx, errBackoff)
				errBackoff = nextLoopBackoff(errBackoff)
				continue
			}

			errBackoff = time.Second
			ackIDs := make([]uuid.UUID, len(validRows))
			for i, row := range validRows {
				ackIDs[i] = row.ID
			}
			if err := outboxRepo.AckAuditBatch(loopCtx, ackIDs); err != nil && loopCtx.Err() == nil && logger != nil {
				logger.Warn("ack audit_outbox_events failed", "count", len(ackIDs), "error", err)
			}

			if len(rows) < auditOutboxBatchSize {
				sleepCtx(loopCtx, 2*time.Second)
			}
		}
	}()

	// Loop B (optional): periodic Xray gRPC StatsService collector -> RustFS cold archive.
	if xrayClient != nil {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ticker := time.NewTicker(30 * time.Second)
			defer ticker.Stop()
			if logger != nil {
				logger.Info("starting Xray gRPC StatsService telemetry collector")
			}
			for {
				select {
				case <-loopCtx.Done():
					return
				case <-ticker.C:
					pollCtx, pollCancel := context.WithTimeout(loopCtx, 10*time.Second)
					events, err := xrayClient.CollectAuditEvents(pollCtx, "", true)
					if err != nil {
						if logger != nil && loopCtx.Err() == nil {
							logger.Warn("xray QueryStats collection failed", "error", err)
						}
						pollCancel()
						continue
					}
					if len(events) > 0 {
						if err := archiveSink.WriteBatch(pollCtx, events); err != nil && logger != nil {
							logger.Warn("archive xray_egress events to rustfs failed", "count", len(events), "error", err)
						}
					}
					pollCancel()
				}
			}
		}()
	}

	return func() {
		cancel()
		wg.Wait()
	}
}

func nextLoopBackoff(cur time.Duration) time.Duration {
	next := cur * 2
	if next > 30*time.Second {
		return 30 * time.Second
	}
	return next
}

func sleepCtx(ctx context.Context, d time.Duration) {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
	case <-timer.C:
	}
}
