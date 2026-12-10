package risk

import (
	"context"

	"github.com/google/uuid"

	"github.com/AspirinMX/yuki/internal/core/audit"
)

// Repository abstracts PostgreSQL persistence for versioned risk_policies with atomic
// control-plane audit logging and audit_outbox_events emission.
type Repository interface {
	GetActivePolicy(ctx context.Context) (Policy, error)
	ListPolicies(ctx context.Context, limit int) ([]Policy, error)
	DispatchPolicy(
		ctx context.Context,
		spec PolicySpec,
		note string,
		actorID uuid.UUID,
		auditEvent audit.Event,
	) (Policy, audit.Event, error)
}

// PolicyBroadcaster notifies other API/Worker nodes (via Redis Pub/Sub) when a new
// risk policy version has been persisted to PostgreSQL.
type PolicyBroadcaster interface {
	PublishRiskPolicyVersion(ctx context.Context, version int64) error
}
