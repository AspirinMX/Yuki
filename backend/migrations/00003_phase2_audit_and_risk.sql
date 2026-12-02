-- +goose Up
-- +goose StatementBegin

-- 1. Low-frequency, append-only, hash-chained control-plane security audit table
--    queried directly by frontend/admin (GET /api/v1/admin/audit-logs).
CREATE TABLE audit_events (
    seq            BIGSERIAL PRIMARY KEY,
    id             UUID NOT NULL UNIQUE,
    category       TEXT NOT NULL DEFAULT 'control_plane',
    action         TEXT NOT NULL,
    severity       TEXT NOT NULL DEFAULT 'info' CHECK (severity IN ('info', 'warn', 'high', 'critical')),
    outcome        TEXT NOT NULL DEFAULT 'success' CHECK (outcome IN ('success', 'denied', 'failure')),
    actor_type     TEXT NOT NULL CHECK (actor_type IN ('user', 'admin', 'agent', 'sandbox', 'system')),
    actor_id       TEXT NOT NULL DEFAULT '',
    target_user_id TEXT NOT NULL DEFAULT '',
    assistant_id   TEXT NOT NULL DEFAULT '',
    resource_type  TEXT NOT NULL DEFAULT '',
    resource_id    TEXT NOT NULL DEFAULT '',
    request_id     TEXT NOT NULL DEFAULT '',
    trace_id       TEXT NOT NULL DEFAULT '',
    ip             TEXT NOT NULL DEFAULT '',
    user_agent     TEXT NOT NULL DEFAULT '',
    metadata       JSONB NOT NULL DEFAULT '{}',
    prev_hash      TEXT NOT NULL DEFAULT '',
    event_hash     TEXT NOT NULL DEFAULT '',
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_audit_events_created ON audit_events (created_at DESC);
CREATE INDEX idx_audit_events_actor ON audit_events (actor_id, created_at DESC);
CREATE INDEX idx_audit_events_action ON audit_events (action, created_at DESC);
CREATE INDEX idx_audit_events_severity ON audit_events (severity, created_at DESC);

-- 2. Dedicated Debezium Outbox table streaming audit telemetry (yuki.audit.events.v1)
--    and versioned risk policies (yuki.risk.policy.v1) into Kafka KRaft.
CREATE TABLE audit_outbox_events (
    id          UUID PRIMARY KEY,
    topic_name  TEXT NOT NULL,
    routing_key TEXT NOT NULL,
    event_type  TEXT NOT NULL,
    payload     JSONB NOT NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_audit_outbox_created ON audit_outbox_events (created_at);

-- 3. Versioned Risk Control Policy table managed by Admin dispatch API
--    (POST /api/v1/admin/risk-policies/dispatch) and distributed via Kafka compacted topic.
CREATE TABLE risk_policies (
    version    BIGINT PRIMARY KEY,
    active     BOOLEAN NOT NULL DEFAULT FALSE,
    spec       JSONB NOT NULL,
    note       TEXT NOT NULL DEFAULT '',
    created_by UUID REFERENCES users(id) ON DELETE SET NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX idx_risk_policies_single_active ON risk_policies (active) WHERE active = TRUE;

-- Seed initial baseline risk policy (version 1).
INSERT INTO risk_policies (version, active, spec, note)
VALUES (
    1,
    TRUE,
    '{
        "tool_avc": {
            "denied_tools": [],
            "review_required_tools": [],
            "max_calls_per_run": 0,
            "blocked_arg_patterns": []
        },
        "sandbox_egress": {
            "blocked_domains": [],
            "blocked_ips": [],
            "blocked_ports": ["25", "465", "587", "6881-6889", "6969"],
            "block_bittorrent": true,
            "allowed_rustfs_hosts": ["yuki-rustfs:9000", "rustfs.internal:9000"]
        },
        "selinux_avc": {
            "auto_kill_on_avc": true,
            "alert_threshold": 1
        },
        "llm_audit": {
            "capture_raw_request": true,
            "strip_base64": true
        },
        "user_overrides": {}
    }'::jsonb,
    'Initial Phase 2 default baseline risk policy'
)
ON CONFLICT (version) DO NOTHING;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS risk_policies;
DROP TABLE IF EXISTS audit_outbox_events;
DROP TABLE IF EXISTS audit_events;
-- +goose StatementEnd
