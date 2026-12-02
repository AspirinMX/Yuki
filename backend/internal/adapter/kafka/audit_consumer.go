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
		c.client.Close()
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
				c.logger.Warn("kafka audit fetch error", "topic", fe.Topic, "partition", fe.Partition, "error", fe.Err)
			}
		}

		var (
			events  []audit.Event
			rawRecs []*kgo.Record
			dlqRecs []*kgo.Record
		)

		iter := fetches.RecordIter()
		for !iter.Done() {
			rec := iter.Next()
			rawRecs = append(rawRecs, rec)
			ev, err := DecodeAuditEvent(rec.Value)
			if err != nil {
				c.logger.Warn("invalid audit kafka record routed to dlq", "offset", rec.Offset, "error", err)
				dlqRecs = append(dlqRecs, c.buildDLQRecord(rec.Key, rec.Value, "decode: "+err.Error()))
				continue
			}
			events = append(events, ev)
		}

		if len(rawRecs) == 0 {
			continue
		}

		if len(events) > 0 && sink != nil {
			if err := sink.WriteBatch(ctx, events); err != nil {
				c.logger.Error("audit sink batch write failed; routing batch to dlq", "count", len(events), "error", err)
				for _, ev := range events {
					raw, _ := json.Marshal(ev)
					dlqRecs = append(dlqRecs, c.buildDLQRecord([]byte(ev.ActorID), raw, "sink: "+err.Error()))
				}
			}
		}

		if len(dlqRecs) > 0 {
			if err := c.client.ProduceSync(ctx, dlqRecs...).FirstErr(); err != nil {
				c.logger.Error("publish audit dlq failed", "count", len(dlqRecs), "error", err)
			}
		}

		if err := c.client.CommitRecords(ctx, rawRecs...); err != nil {
			c.logger.Error("kafka commit audit records failed", "error", err)
		}
	}
}

func (c *AuditSinkConsumer) buildDLQRecord(key, raw []byte, reason string) *kgo.Record {
	body, _ := json.Marshal(map[string]any{
		"error":     reason,
		"failed_at": time.Now().UTC(),
		"raw":       string(raw),
	})
	return &kgo.Record{
		Topic: c.dlqTopic,
		Key:   key,
		Value: body,
	}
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
