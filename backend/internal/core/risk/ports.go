package risk

import (
	"context"

	"github.com/google/uuid"

	"github.com/AspirinMX/yuki/internal/core/audit"
)

// Repository abstracts PostgreSQL persistence for versioned risk_policies with atomic
// control-plane audit logging and dual-topic Debezium audit_outbox_events emission.
type Repository interface {
	GetActivePolicy(ctx context.Context) (Policy, error)
	ListPolicies(ctx context.Context, limit int) ([]Policy, error)
	DispatchPolicy(
		ctx context.Context,
		spec PolicySpec,
		note string,
		actorID uuid.UUID,
		auditEvent audit.Event,
		auditTopic string,
		riskTopic string,
	) (Policy, audit.Event, error)
}
