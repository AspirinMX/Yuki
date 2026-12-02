package clickhouse_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/AspirinMX/yuki/internal/adapter/clickhouse"
	"github.com/AspirinMX/yuki/internal/core/audit"
)

type spySink struct {
	batches int
	total   int
	err     error
}

func (s *spySink) WriteBatch(_ context.Context, events []audit.Event) error {
	s.batches++
	s.total += len(events)
	return s.err
}

func TestMapRowsAndMultiSink(t *testing.T) {
	evID := uuid.New()
	ts := time.Date(2026, 12, 2, 6, 0, 0, 0, time.UTC)
	metaBytes, _ := json.Marshal(audit.LLMRawAuditMeta{
		UserID:          "u-1",
		AssistantID:     "a-1",
		RunID:           "r-1",
		StepNo:          3,
		Model:           "gpt-6.2-astra",
		ReasoningEffort: "medium",
		PromptCacheKey:  "yuki:a-1",
		StatusCode:      200,
		LatencyMS:       842,
		InputTokens:     1200,
		CachedTokens:    900,
		OutputTokens:    150,
		ReasoningTokens: 64,
		RedactedBase64N: 2,
	})

	ev := audit.Event{
		ID:           evID,
		Timestamp:    ts,
		Category:     audit.CategoryLLMRawRequest,
		Action:       "llm.responses.request",
		Severity:     audit.SeverityInfo,
		Outcome:      audit.OutcomeSuccess,
		ActorType:    audit.ActorAgent,
		ActorID:      "u-1",
		TargetUserID: "u-1",
		AssistantID:  "a-1",
		RunID:        "r-1",
		PayloadRef:   "audit/llm-raw/2026/12/02/u-1/r-1/test.json.gz",
		PayloadSHA:   "deadbeef",
		PayloadBytes: 512,
		Metadata:     metaBytes,
	}

	arow := clickhouse.MapAuditLogRow(ev)
	if arow.EventID != evID.String() || arow.PayloadRef != ev.PayloadRef {
		t.Fatalf("unexpected audit row: %+v", arow)
	}

	lrow, ok := clickhouse.MapLLMRequestRow(ev)
	if !ok {
		t.Fatalf("expected llm row mapping to succeed")
	}
	if lrow.Model != "gpt-6.2-astra" || lrow.RedactedBase64N != 2 || lrow.CachedTokens != 900 || lrow.PayloadRustFSKey != ev.PayloadRef {
		t.Fatalf("unexpected llm row: %+v", lrow)
	}

	if _, ok := clickhouse.MapLLMRequestRow(audit.Event{Category: audit.CategorySandboxCall}); ok {
		t.Fatalf("non-llm event should not map to llm_request_logs")
	}

	s1 := &spySink{}
	s2 := &spySink{err: errors.New("rustfs temporary outage")}
	multi := clickhouse.NewMultiSink(s1, nil, s2)
	err := multi.WriteBatch(context.Background(), []audit.Event{ev})
	if err == nil {
		t.Fatalf("expected aggregated error from failing second sink")
	}
	if s1.total != 1 || s2.total != 1 {
		t.Fatalf("expected both sinks to be called even when one fails: s1=%d s2=%d", s1.total, s2.total)
	}
}
