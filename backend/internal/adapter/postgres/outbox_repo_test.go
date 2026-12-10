package postgres

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/AspirinMX/yuki/internal/core/audit"
	"github.com/AspirinMX/yuki/internal/core/memory/search"
)

func TestOutboxRetryBackoffBounds(t *testing.T) {
	if got := OutboxRetryBackoff(1); got != 2*time.Second {
		t.Fatalf("attempt 1 backoff = %v, want 2s", got)
	}
	if got := OutboxRetryBackoff(2); got != 4*time.Second {
		t.Fatalf("attempt 2 backoff = %v, want 4s", got)
	}
	if got := OutboxRetryBackoff(20); got != 10*time.Minute {
		t.Fatalf("attempt 20 backoff = %v, want 10m cap", got)
	}
}

func TestDecodeMemoryOutboxRow(t *testing.T) {
	rowID := uuid.New()
	uid := uuid.New()
	aid := uuid.New()
	payload, _ := json.Marshal(search.OutboxEvent{
		ID:          uuid.New(),
		UserID:      uid,
		AssistantID: aid,
		Content:     "User prefers dark mode",
	})

	ev, err := DecodeMemoryOutboxRow(MemoryOutboxRow{
		ID:        rowID,
		EventType: search.EventEpisodicUpsert,
		Payload:   payload,
		Attempts:  1,
	})
	if err != nil {
		t.Fatalf("DecodeMemoryOutboxRow failed: %v", err)
	}
	if ev.EventID != rowID {
		t.Fatalf("EventID = %s, want fallback %s", ev.EventID, rowID)
	}
	if ev.EventType != search.EventEpisodicUpsert {
		t.Fatalf("EventType = %q, want %q", ev.EventType, search.EventEpisodicUpsert)
	}
	if !ev.NeedsEmbedding() {
		t.Fatal("expected episodic.upsert to need embedding")
	}
}

func TestDecodeAuditOutboxRow(t *testing.T) {
	rowID := uuid.New()
	payload, _ := json.Marshal(audit.Event{
		Action:  "tool.avc.allow",
		Outcome: audit.OutcomeSuccess,
	})

	ev, err := DecodeAuditOutboxRow(AuditOutboxRow{
		ID:        rowID,
		EventType: audit.CategoryToolCallAVC,
		Payload:   payload,
		Attempts:  1,
	})
	if err != nil {
		t.Fatalf("DecodeAuditOutboxRow failed: %v", err)
	}
	if ev.ID != rowID {
		t.Fatalf("ID = %s, want fallback %s", ev.ID, rowID)
	}
	if ev.Category != audit.CategoryToolCallAVC {
		t.Fatalf("Category = %q, want %q", ev.Category, audit.CategoryToolCallAVC)
	}
	if ev.Timestamp.IsZero() {
		t.Fatal("expected non-zero timestamp fallback")
	}
}
