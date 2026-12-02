package kafka

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"time"

	"github.com/twmb/franz-go/pkg/kgo"

	"github.com/AspirinMX/yuki/internal/core/audit"
	"github.com/AspirinMX/yuki/internal/core/risk"
	"github.com/AspirinMX/yuki/pkg/id"
)

// PolicyWatcherConfig configures a Kafka compacted-topic watcher for yuki.risk.policy.v1.
type PolicyWatcherConfig struct {
	Brokers       []string
	Topic         string
	ConsumerGroup string // Leave empty for unique per-instance broadcast group (api/worker hot reload)
	FromStart     bool   // True replays latest compacted snapshot on startup
}

// PolicyWatcher subscribes to the compacted Kafka topic yuki.risk.policy.v1 and notifies a handler
// whenever a new versioned risk policy is dispatched by the Admin Console.
type PolicyWatcher struct {
	client *kgo.Client
	group  string
	topic  string
	logger *slog.Logger
}

// NewPolicyWatcher constructs a franz-go consumer for risk policy propagation.
func NewPolicyWatcher(cfg PolicyWatcherConfig, logger *slog.Logger) (*PolicyWatcher, error) {
	if len(cfg.Brokers) == 0 {
		return nil, fmt.Errorf("kafka brokers are required")
	}
	if strings.TrimSpace(cfg.Topic) == "" {
		cfg.Topic = audit.DefaultRiskPolicyTopic
	}
	group := strings.TrimSpace(cfg.ConsumerGroup)
	if group == "" {
		host, _ := os.Hostname()
		if host == "" {
			host = "node"
		}
		group = fmt.Sprintf("yuki-risk-watch-%s-%s", host, id.New().String()[:8])
	}
	if logger == nil {
		logger = slog.Default()
	}

	opts := []kgo.Opt{
		kgo.SeedBrokers(cfg.Brokers...),
		kgo.ConsumerGroup(group),
		kgo.ConsumeTopics(cfg.Topic),
		kgo.DisableAutoCommit(),
		kgo.AllowAutoTopicCreation(),
	}
	if cfg.FromStart {
		opts = append(opts, kgo.ConsumeResetOffset(kgo.NewOffset().AtStart()))
	} else {
		opts = append(opts, kgo.ConsumeResetOffset(kgo.NewOffset().AtEnd()))
	}

	cl, err := kgo.NewClient(opts...)
	if err != nil {
		return nil, fmt.Errorf("create franz-go policy watcher client: %w", err)
	}
	return &PolicyWatcher{
		client: cl,
		group:  group,
		topic:  cfg.Topic,
		logger: logger,
	}, nil
}

// Close shuts down the Kafka watcher client cleanly.
func (w *PolicyWatcher) Close() {
	if w != nil && w.client != nil {
		w.client.Close()
	}
}

// Run consumes policy snapshots from yuki.risk.policy.v1 until ctx is cancelled, invoking onPolicy for each.
func (w *PolicyWatcher) Run(ctx context.Context, onPolicy func(context.Context, risk.Policy) error) error {
	for {
		if ctx.Err() != nil {
			return ctx.Err()
		}

		pollCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		fetches := w.client.PollFetches(pollCtx)
		cancel()

		if errs := fetches.Errors(); len(errs) > 0 {
			for _, fe := range errs {
				if fe.Err == context.DeadlineExceeded || fe.Err == context.Canceled {
					continue
				}
				w.logger.Warn("kafka risk policy fetch error", "topic", fe.Topic, "group", w.group, "error", fe.Err)
			}
		}

		var rawRecs []*kgo.Record
		iter := fetches.RecordIter()
		for !iter.Done() {
			rec := iter.Next()
			rawRecs = append(rawRecs, rec)

			pol, err := DecodeRiskPolicy(rec.Value)
			if err != nil {
				w.logger.Warn("invalid risk policy kafka message skipped", "offset", rec.Offset, "error", err)
				continue
			}
			if onPolicy != nil {
				if err := onPolicy(ctx, pol); err != nil {
					w.logger.Error("apply risk policy from kafka failed", "version", pol.Version, "error", err)
				}
			}
		}

		if len(rawRecs) > 0 {
			if err := w.client.CommitRecords(ctx, rawRecs...); err != nil {
				w.logger.Error("commit risk policy offsets failed", "group", w.group, "error", err)
			}
		}
	}
}

// DecodeRiskPolicy unwraps plain JSON, Debezium double-encoded JSON strings, and Debezium schema/payload envelopes.
func DecodeRiskPolicy(raw []byte) (risk.Policy, error) {
	unwrapped, err := unwrapDebeziumJSON(raw)
	if err != nil {
		return risk.Policy{}, err
	}
	var pol risk.Policy
	if err := json.Unmarshal(unwrapped, &pol); err != nil {
		return risk.Policy{}, fmt.Errorf("decode risk policy: %w", err)
	}
	if pol.Version <= 0 {
		return risk.Policy{}, fmt.Errorf("risk policy missing positive version")
	}
	return pol, nil
}
