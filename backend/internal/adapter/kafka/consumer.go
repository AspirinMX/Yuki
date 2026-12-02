package kafka

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/twmb/franz-go/pkg/kgo"

	"github.com/AspirinMX/yuki/internal/core/memory/indexer"
	"github.com/AspirinMX/yuki/internal/core/memory/search"
)

const (
	defaultMaxBatchSize = 64
	defaultFlushWindow  = 200 * time.Millisecond
)

// Config configures the pure-Go franz-go Kafka KRaft consumer & DLQ producer.
type Config struct {
	Brokers       []string
	Topic         string
	DLQTopic      string
	ConsumerGroup string
	MaxBatchSize  int
	FlushWindow   time.Duration
}

// MemoryConsumer consumes Debezium Outbox CDC events from Kafka, batches up to 64 records,
// invokes indexer.Processor, commits offsets, and publishes unrecoverable items to DLQ.
type MemoryConsumer struct {
	client       *kgo.Client
	dlqTopic     string
	maxBatchSize int
	flushWindow  time.Duration
	logger       *slog.Logger
}

// NewMemoryConsumer constructs a franz-go consumer/producer pair for the memory indexing pipeline.
func NewMemoryConsumer(cfg Config, logger *slog.Logger) (*MemoryConsumer, error) {
	if len(cfg.Brokers) == 0 {
		return nil, fmt.Errorf("kafka brokers are required")
	}
	if strings.TrimSpace(cfg.Topic) == "" {
		cfg.Topic = "yuki.memory.index.v1"
	}
	if strings.TrimSpace(cfg.DLQTopic) == "" {
		cfg.DLQTopic = "yuki.memory.index.dlq"
	}
	if strings.TrimSpace(cfg.ConsumerGroup) == "" {
		cfg.ConsumerGroup = "yuki-memory-indexer"
	}
	if cfg.MaxBatchSize <= 0 {
		cfg.MaxBatchSize = defaultMaxBatchSize
	}
	if cfg.FlushWindow <= 0 {
		cfg.FlushWindow = defaultFlushWindow
	}
	if logger == nil {
		logger = slog.Default()
	}

	cl, err := kgo.NewClient(
		kgo.SeedBrokers(cfg.Brokers...),
		kgo.ConsumerGroup(cfg.ConsumerGroup),
		kgo.ConsumeTopics(cfg.Topic),
		kgo.DisableAutoCommit(),
		kgo.AllowAutoTopicCreation(),
	)
	if err != nil {
		return nil, fmt.Errorf("create franz-go kafka client: %w", err)
	}

	return &MemoryConsumer{
		client:       cl,
		dlqTopic:     cfg.DLQTopic,
		maxBatchSize: cfg.MaxBatchSize,
		flushWindow:  cfg.FlushWindow,
		logger:       logger,
	}, nil
}

// Close closes the underlying Kafka connections cleanly.
func (c *MemoryConsumer) Close() {
	if c.client != nil {
		c.client.Close()
	}
}

// PublishDLQ implements indexer.DLQPublisher, sending failed events to yuki.memory.index.dlq keyed by user_id.
func (c *MemoryConsumer) PublishDLQ(ctx context.Context, failed []indexer.FailedOp) error {
	if len(failed) == 0 || c.client == nil {
		return nil
	}
	records := make([]*kgo.Record, 0, len(failed))
	for _, f := range failed {
		payload, err := json.Marshal(map[string]any{
			"error":      f.Error,
			"failed_at":  time.Now().UTC(),
			"event":      f.Event,
		})
		if err != nil {
			continue
		}
		records = append(records, &kgo.Record{
			Topic: c.dlqTopic,
			Key:   []byte(f.Event.UserID.String()),
			Value: payload,
		})
	}
	if len(records) == 0 {
		return nil
	}
	return c.client.ProduceSync(ctx, records...).FirstErr()
}

// Run loops until ctx is cancelled, micro-batching Kafka records and driving proc.ProcessBatch.
func (c *MemoryConsumer) Run(ctx context.Context, proc *indexer.Processor) error {
	for {
		if ctx.Err() != nil {
			return ctx.Err()
		}

		fetchCtx, cancel := context.WithTimeout(ctx, c.flushWindow)
		fetches := c.client.PollRecords(fetchCtx, c.maxBatchSize)
		cancel()

		if errs := fetches.Errors(); len(errs) > 0 {
			for _, fe := range errs {
				if fe.Err == context.DeadlineExceeded || fe.Err == context.Canceled {
					continue
				}
				c.logger.Warn("kafka fetch error", "topic", fe.Topic, "partition", fe.Partition, "error", fe.Err)
			}
		}

		var (
			events   []search.OutboxEvent
			rawRecs  []*kgo.Record
			poisoned []indexer.FailedOp
		)

		iter := fetches.RecordIter()
		for !iter.Done() {
			rec := iter.Next()
			rawRecs = append(rawRecs, rec)
			ev, err := DecodeOutboxPayload(rec.Value)
			if err != nil {
				c.logger.Warn("invalid outbox kafka record routed to dlq", "offset", rec.Offset, "error", err)
				poisoned = append(poisoned, indexer.FailedOp{Error: "decode: " + err.Error()})
				continue
			}
			events = append(events, ev)
		}

		if len(rawRecs) == 0 {
			continue
		}

		if len(poisoned) > 0 {
			_ = c.PublishDLQ(ctx, poisoned)
		}

		if len(events) > 0 {
			if err := proc.ProcessBatch(ctx, events); err != nil {
				c.logger.Error("memory indexer batch failed", "count", len(events), "error", err)
			}
		}

		if err := c.client.CommitRecords(ctx, rawRecs...); err != nil {
			c.logger.Error("kafka commit records failed", "error", err)
		}
	}
}

// DecodeOutboxPayload parses both plain OutboxEvent JSON and Debezium EventRouter double-encoded JSON strings
// (or Debezium {"schema":..., "payload": "..."} envelopes).
func DecodeOutboxPayload(raw []byte) (search.OutboxEvent, error) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" {
		return search.OutboxEvent{}, fmt.Errorf("empty outbox payload")
	}

	// Case 1: Double-encoded JSON string produced by Debezium StringConverter on JSONB payload column.
	if strings.HasPrefix(trimmed, `"`) {
		var inner string
		if err := json.Unmarshal([]byte(trimmed), &inner); err != nil {
			return search.OutboxEvent{}, fmt.Errorf("unquote outbox payload: %w", err)
		}
		trimmed = strings.TrimSpace(inner)
	}

	// Case 2: Debezium envelope {"payload": ...} without unwrap SMT.
	var probe struct {
		EventType string          `json:"event_type"`
		Payload   json.RawMessage `json:"payload"`
	}
	if err := json.Unmarshal([]byte(trimmed), &probe); err != nil {
		return search.OutboxEvent{}, fmt.Errorf("parse outbox json: %w", err)
	}
	if probe.EventType == "" && len(probe.Payload) > 0 {
		return DecodeOutboxPayload(probe.Payload)
	}

	var ev search.OutboxEvent
	if err := json.Unmarshal([]byte(trimmed), &ev); err != nil {
		return search.OutboxEvent{}, fmt.Errorf("decode outbox event: %w", err)
	}
	if ev.EventType == "" {
		return search.OutboxEvent{}, fmt.Errorf("missing event_type in outbox payload")
	}
	return ev, nil
}
