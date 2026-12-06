package kafka

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/twmb/franz-go/pkg/kgo"

	"github.com/AspirinMX/yuki/internal/core/audit"
)

const (
	defaultAuditBatchSize   = 200
	defaultAuditFlushWindow = time.Second
)

// AuditSinkConfig configures the Kafka -> ClickHouse + RustFS audit consumer and optional publisher.
type AuditSinkConfig struct {
	Brokers       []string
	Topic         string
	DLQTopic      string
	ConsumerGroup string
	MaxBatchSize  int
	FlushWindow   time.Duration
}

// AuditSinkConsumer consumes yuki.audit.events.v1 in micro-batches, writes to an audit.BatchSink
// (ClickHouse + RustFS cold archive), commits offsets, and publishes failed records to DLQ.
type AuditSinkConsumer struct {
	client       *kgo.Client
	topic        string
	dlqTopic     string
	maxBatchSize int
	flushWindow  time.Duration
	logger       *slog.Logger
}

// NewAuditSinkConsumer initializes a franz-go consumer/producer client for the audit data lake pipeline.
func NewAuditSinkConsumer(cfg AuditSinkConfig, logger *slog.Logger) (*AuditSinkConsumer, error) {
	if len(cfg.Brokers) == 0 {
		return nil, fmt.Errorf("kafka brokers are required")
	}
	if strings.TrimSpace(cfg.Topic) == "" {
		cfg.Topic = audit.DefaultAuditTopic
	}
	if strings.TrimSpace(cfg.DLQTopic) == "" {
		cfg.DLQTopic = "yuki.audit.events.dlq"
	}
	if strings.TrimSpace(cfg.ConsumerGroup) == "" {
		cfg.ConsumerGroup = "yuki-audit-sink"
	}
	if cfg.MaxBatchSize <= 0 {
		cfg.MaxBatchSize = defaultAuditBatchSize
	}
	if cfg.FlushWindow <= 0 {
		cfg.FlushWindow = defaultAuditFlushWindow
	}
	if logger == nil {
		logger = slog.Default()
	}

	cl, err := kgo.NewClient(
		kgo.SeedBrokers(cfg.Brokers...),
		kgo.ConsumerGroup(cfg.ConsumerGroup),
		kgo.ConsumeTopics(cfg.Topic),
		kgo.DisableAutoCommit(),
		kgo.BlockRebalanceOnPoll(),
		kgo.AllowAutoTopicCreation(),
	)
	if err != nil {
		return nil, fmt.Errorf("create franz-go audit sink client: %w", err)
	}

	return &AuditSinkConsumer{
		client:       cl,
		topic:        cfg.Topic,
		dlqTopic:     cfg.DLQTopic,
		maxBatchSize: cfg.MaxBatchSize,
		flushWindow:  cfg.FlushWindow,
		logger:       logger,
	}, nil
}

// Close shuts down the Kafka client cleanly.
func (c *AuditSinkConsumer) Close() {
	if c != nil && c.client != nil {
		c.client.CloseAllowingRebalance()
	}
}

// PublishEvents produces audit events directly to the configured audit topic (used by the Xray gRPC stats collector).
func (c *AuditSinkConsumer) PublishEvents(ctx context.Context, events []audit.Event) error {
	if c == nil || c.client == nil || len(events) == 0 {
		return nil
	}
	recs := make([]*kgo.Record, 0, len(events))
	for _, ev := range events {
		raw, err := json.Marshal(ev)
		if err != nil {
			continue
		}
		key := ev.TargetUserID
		if key == "" {
			key = ev.ActorID
		}
		recs = append(recs, &kgo.Record{
			Topic: c.topic,
			Key:   []byte(key),
			Value: raw,
		})
	}
	if len(recs) == 0 {
		return nil
	}
	return c.client.ProduceSync(ctx, recs...).FirstErr()
}

// Run loops until ctx is cancelled, batching Kafka audit records and flushing them to sink.
func (c *AuditSinkConsumer) Run(ctx context.Context, sink audit.BatchSink) error {
	if sink == nil {
		return fmt.Errorf("audit sink is required")
	}
	return consumeBatches(ctx, c.client, c.logger, c.maxBatchSize, c.flushWindow, func(ctx context.Context, records []*kgo.Record) error {
		var events []audit.Event
		var dlqRecs []*kgo.Record
		for _, rec := range records {
			ev, err := DecodeAuditEvent(rec.Value)
			if err != nil {
				dlqRecs = append(dlqRecs, undecodableRecord(c.dlqTopic, rec, err))
				continue
			}
			events = append(events, ev)
		}
		if len(dlqRecs) > 0 {
			if err := c.client.ProduceSync(ctx, dlqRecs...).FirstErr(); err != nil {
				return fmt.Errorf("publish invalid audit records to dead-letter topic: %w", err)
			}
		}
		if len(events) > 0 {
			if err := sink.WriteBatch(ctx, events); err != nil {
				return fmt.Errorf("write audit batch: %w", err)
			}
		}
		return nil
	})
}

// DecodeAuditEvent unwraps plain JSON, Debezium StringConverter double-encoded JSON strings,
// and Debezium {"schema":..., "payload": ...} envelopes into an audit.Event.
func DecodeAuditEvent(raw []byte) (audit.Event, error) {
	unwrapped, err := unwrapDebeziumJSON(raw)
	if err != nil {
		return audit.Event{}, err
	}
	var ev audit.Event
	if err := json.Unmarshal(unwrapped, &ev); err != nil {
		return audit.Event{}, fmt.Errorf("decode audit event: %w", err)
	}
	if ev.Action == "" && ev.Category == "" {
		return audit.Event{}, fmt.Errorf("audit event missing action and category")
	}
	return ev, nil
}

func unwrapDebeziumJSON(raw []byte) ([]byte, error) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" {
		return nil, fmt.Errorf("empty kafka payload")
	}
	if strings.HasPrefix(trimmed, `"`) {
		var inner string
		if err := json.Unmarshal([]byte(trimmed), &inner); err != nil {
			return nil, fmt.Errorf("unquote debezium json string: %w", err)
		}
		trimmed = strings.TrimSpace(inner)
	}
	var env struct {
		Schema  json.RawMessage `json:"schema"`
		Payload json.RawMessage `json:"payload"`
	}
	if err := json.Unmarshal([]byte(trimmed), &env); err == nil && len(env.Payload) > 0 && len(env.Schema) > 0 {
		return unwrapDebeziumJSON(env.Payload)
	}
	return []byte(trimmed), nil
}
