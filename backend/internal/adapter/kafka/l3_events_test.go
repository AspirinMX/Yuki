package kafka_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/AspirinMX/yuki/internal/adapter/kafka"
	"github.com/AspirinMX/yuki/internal/core/memory/search"
	"github.com/AspirinMX/yuki/pkg/id"
)

func TestDecodeOutboxPayloadAcceptsL3Events(t *testing.T) {
	summaryID := id.New()
	orig := search.OutboxEvent{
		EventID: id.New(), EventType: search.EventSummaryChunkUpsert, ID: id.New(),
		UserID: id.New(), AssistantID: id.New(), SummaryID: &summaryID, Epoch: 3, ChunkIndex: 1, Content: "work log",
	}
	b, err := json.Marshal(orig)
	require.NoError(t, err)
	got, err := kafka.DecodeOutboxPayload(b)
	require.NoError(t, err)
	require.Equal(t, orig.EventType, got.EventType)
	require.Equal(t, orig.SummaryID, got.SummaryID)
	require.Equal(t, 3, got.Epoch)
	ctx := search.OutboxEvent{EventID: id.New(), EventType: search.EventContextDelete, ID: id.New(), UserID: id.New(), AssistantID: id.New()}
	b, err = json.Marshal(ctx)
	require.NoError(t, err)
	_, err = kafka.DecodeOutboxPayload(b)
	require.NoError(t, err)
}
