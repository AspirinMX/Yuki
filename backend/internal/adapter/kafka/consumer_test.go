package kafka_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/AspirinMX/yuki/internal/adapter/kafka"
	"github.com/AspirinMX/yuki/internal/core/memory/search"
	"github.com/AspirinMX/yuki/pkg/id"
)

func TestDecodeOutboxPayloadHandlesPlainQuotedAndDebeziumEnvelope(t *testing.T) {
	orig := search.OutboxEvent{
		EventID:     id.New(),
		EventType:   search.EventEpisodicUpsert,
		ID:          id.New(),
		UserID:      id.New(),
		AssistantID: id.New(),
		Content:     "User prefers Gin",
		Tags:        []string{"golang"},
		IsActive:    true,
	}
	plainBytes, err := json.Marshal(orig)
	require.NoError(t, err)

	// 1. Plain JSON.
	ev1, err := kafka.DecodeOutboxPayload(plainBytes)
	require.NoError(t, err)
	require.Equal(t, orig.ID, ev1.ID)
	require.Equal(t, orig.EventType, ev1.EventType)

	// 2. Debezium StringConverter double-quoted JSON string.
	quotedBytes, err := json.Marshal(string(plainBytes))
	require.NoError(t, err)
	ev2, err := kafka.DecodeOutboxPayload(quotedBytes)
	require.NoError(t, err)
	require.Equal(t, orig.ID, ev2.ID)
	require.Equal(t, "User prefers Gin", ev2.Content)

	// 3. Debezium {"schema":..., "payload": "..."} envelope.
	envBytes, err := json.Marshal(map[string]any{
		"schema":  map[string]any{"type": "string"},
		"payload": string(plainBytes),
	})
	require.NoError(t, err)
	ev3, err := kafka.DecodeOutboxPayload(envBytes)
	require.NoError(t, err)
	require.Equal(t, orig.ID, ev3.ID)
}

func TestDecodeOutboxPayloadRejectsUnsupportedEvents(t *testing.T) {
	_, err := kafka.DecodeOutboxPayload([]byte(`{"event_type":"future.event","payload":{"value":"retain for replay"}}`))
	require.ErrorContains(t, err, "unsupported outbox event_type")
}
