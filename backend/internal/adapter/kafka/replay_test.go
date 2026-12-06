package kafka_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/twmb/franz-go/pkg/kgo"

	"github.com/AspirinMX/yuki/internal/adapter/kafka"
	"github.com/AspirinMX/yuki/internal/core/audit"
	"github.com/AspirinMX/yuki/internal/core/memory/indexer"
	"github.com/AspirinMX/yuki/internal/core/risk"
	"github.com/AspirinMX/yuki/pkg/id"
)

type auditSinkFunc func(context.Context, []audit.Event) error

func (f auditSinkFunc) WriteBatch(ctx context.Context, events []audit.Event) error {
	return f(ctx, events)
}

func testKafkaBroker(t *testing.T) (context.Context, string, *kgo.Client) {
	t.Helper()
	broker := os.Getenv("YUKI_TEST_KAFKA_BROKER")
	if broker == "" {
		t.Skip("set YUKI_TEST_KAFKA_BROKER to a disposable broker")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	t.Cleanup(cancel)
	producer, err := kgo.NewClient(kgo.SeedBrokers(broker), kgo.AllowAutoTopicCreation())
	require.NoError(t, err)
	t.Cleanup(producer.Close)
	return ctx, broker, producer
}

func TestAuditBatchReplaysAfterSinkFailure(t *testing.T) {
	ctx, broker, producer := testKafkaBroker(t)
	name := "yuki-test-audit-" + id.New().String()
	cfg := kafka.AuditSinkConfig{Brokers: []string{broker}, Topic: name, ConsumerGroup: name}
	require.NoError(t, producer.ProduceSync(ctx, &kgo.Record{Topic: name, Value: []byte(`{"action":"recorded"}`)}).FirstErr())

	sinkErr := errors.New("temporary sink failure")
	first, err := kafka.NewAuditSinkConsumer(cfg, nil)
	require.NoError(t, err)
	err = first.Run(ctx, auditSinkFunc(func(context.Context, []audit.Event) error { return sinkErr }))
	first.Close()
	require.ErrorIs(t, err, sinkErr)

	second, err := kafka.NewAuditSinkConsumer(cfg, nil)
	require.NoError(t, err)
	defer second.Close()
	replayed, cancel := context.WithCancel(ctx)
	defer cancel()
	err = second.Run(replayed, auditSinkFunc(func(_ context.Context, batch []audit.Event) error {
		require.Len(t, batch, 1)
		require.Equal(t, "recorded", batch[0].Action)
		cancel()
		return nil
	}))
	require.ErrorIs(t, err, context.Canceled)
}

func TestMemoryBatchReplaysAfterDeadLetterFailure(t *testing.T) {
	ctx, broker, producer := testKafkaBroker(t)
	name := "yuki-test-index-" + id.New().String()
	cfg := kafka.Config{Brokers: []string{broker}, Topic: name, ConsumerGroup: name, DLQTopic: "invalid topic"}
	require.NoError(t, producer.ProduceSync(ctx, &kgo.Record{Topic: name, Key: []byte("original"), Value: []byte("invalid JSON")}).FirstErr())

	first, err := kafka.NewMemoryConsumer(cfg, nil)
	require.NoError(t, err)
	err = first.Run(ctx, indexer.NewProcessor(nil, nil, first))
	first.Close()
	require.ErrorContains(t, err, "publish invalid memory records")

	cfg.DLQTopic = name + "-dlq"
	second, err := kafka.NewMemoryConsumer(cfg, nil)
	require.NoError(t, err)
	defer second.Close()
	replayed, cancel := context.WithCancel(ctx)
	defer cancel()
	result := make(chan error, 1)
	go func() { result <- second.Run(replayed, indexer.NewProcessor(nil, nil, second)) }()
	defer func() {
		cancel()
		require.ErrorIs(t, <-result, context.Canceled)
	}()

	dlq, err := kgo.NewClient(kgo.SeedBrokers(broker), kgo.ConsumeTopics(cfg.DLQTopic), kgo.AllowAutoTopicCreation())
	require.NoError(t, err)
	defer dlq.Close()
	fetched := dlq.PollRecords(ctx, 1)
	require.NoError(t, fetched.Err())
	records := fetched.Records()
	require.Len(t, records, 1)
	require.Equal(t, "original", string(records[0].Key))
	var payload struct {
		Raw string `json:"raw"`
	}
	require.NoError(t, json.Unmarshal(records[0].Value, &payload))
	require.Equal(t, "invalid JSON", payload.Raw)
}

func TestPolicyReplaysAfterApplyFailure(t *testing.T) {
	ctx, broker, producer := testKafkaBroker(t)
	name := "yuki-test-risk-" + id.New().String()
	cfg := kafka.PolicyWatcherConfig{Brokers: []string{broker}, Topic: name, ConsumerGroup: name, FromStart: true}
	require.NoError(t, producer.ProduceSync(ctx, &kgo.Record{Topic: name, Value: []byte(`{"version":4,"spec":{}}`)}).FirstErr())

	applyErr := errors.New("temporary policy destination failure")
	first, err := kafka.NewPolicyWatcher(cfg, nil)
	require.NoError(t, err)
	err = first.Run(ctx, func(context.Context, risk.Policy) error { return applyErr })
	first.Close()
	require.ErrorIs(t, err, applyErr)

	second, err := kafka.NewPolicyWatcher(cfg, nil)
	require.NoError(t, err)
	defer second.Close()
	replayed, cancel := context.WithCancel(ctx)
	defer cancel()
	err = second.Run(replayed, func(_ context.Context, policy risk.Policy) error {
		require.Equal(t, int64(4), policy.Version)
		cancel()
		return nil
	})
	require.ErrorIs(t, err, context.Canceled)
}
