package audit

import (
	"context"

	"github.com/google/uuid"
)

// Repository abstracts PostgreSQL low-frequency control-plane audit storage and
// audit_outbox_events persistence for asynchronous RustFS cold archiving.
type Repository interface {
	InsertControlPlaneWithOutbox(ctx context.Context, ev Event) (Event, error)
	InsertOutboxEvent(ctx context.Context, eventID uuid.UUID, routingKey, eventType string, payload []byte) error
	ListControlPlane(ctx context.Context, filter ListFilter) ([]Event, error)
}

// RawPayloadStore archives gzipped JSON payloads (such as Base64-stripped raw LLM requests)
// in RustFS for the Claim-Check pattern.
type RawPayloadStore interface {
	PutGzipJSON(ctx context.Context, key string, rawJSON []byte) (compressedBytes int64, sha256Hex string, err error)
}

// BatchSink receives batches of audit events drained from audit_outbox_events
// (implemented by RustFS gzipped JSONL cold archive).
type BatchSink interface {
	WriteBatch(ctx context.Context, events []Event) error
}
