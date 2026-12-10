-- +goose Up

-- 1. Convert memory_outbox_events and audit_outbox_events from Debezium CDC tables
--    into PostgreSQL-native leased work queues consumed directly by yuki-worker
--    via FOR UPDATE SKIP LOCKED.
ALTER TABLE memory_outbox_events
    ADD COLUMN IF NOT EXISTS next_attempt_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    ADD COLUMN IF NOT EXISTS attempts         INT NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS last_error       TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS dead_lettered_at TIMESTAMPTZ;

CREATE INDEX IF NOT EXISTS idx_memory_outbox_pending
    ON memory_outbox_events (next_attempt_at ASC, created_at ASC)
    WHERE dead_lettered_at IS NULL;

ALTER TABLE audit_outbox_events
    ADD COLUMN IF NOT EXISTS next_attempt_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    ADD COLUMN IF NOT EXISTS attempts         INT NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS last_error       TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS dead_lettered_at TIMESTAMPTZ;

CREATE INDEX IF NOT EXISTS idx_audit_outbox_pending
    ON audit_outbox_events (next_attempt_at ASC, created_at ASC)
    WHERE dead_lettered_at IS NULL;

-- Remove obsolete Kafka risk-policy outbox records (risk policy sync now uses Redis Pub/Sub + PG polling).
DELETE FROM audit_outbox_events WHERE event_type = 'risk.policy.updated';

-- Drop unused pgvector extension so vanilla postgres:17 can mount existing data cleanly.
DROP EXTENSION IF EXISTS vector;

-- +goose Down
DROP INDEX IF EXISTS idx_audit_outbox_pending;
ALTER TABLE audit_outbox_events
    DROP COLUMN IF EXISTS dead_lettered_at,
    DROP COLUMN IF EXISTS last_error,
    DROP COLUMN IF EXISTS attempts,
    DROP COLUMN IF EXISTS next_attempt_at;

DROP INDEX IF EXISTS idx_memory_outbox_pending;
ALTER TABLE memory_outbox_events
    DROP COLUMN IF EXISTS dead_lettered_at,
    DROP COLUMN IF EXISTS last_error,
    DROP COLUMN IF EXISTS attempts,
    DROP COLUMN IF EXISTS next_attempt_at;
