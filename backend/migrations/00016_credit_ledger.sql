-- +goose Up
-- +goose StatementBegin
-- Credit ledger is append-only. There is intentionally no mutable balance column:
-- the current balance is the balance_after of the newest ledger entry.

CREATE TABLE credit_accounts (
    user_id       UUID PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    status        TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'frozen')),
    frozen_reason TEXT NOT NULL DEFAULT '',
    frozen_at     TIMESTAMPTZ,
    version       BIGINT NOT NULL DEFAULT 0,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE credit_ledger_entries (
    id                 BIGSERIAL PRIMARY KEY,
    user_id            UUID NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    delta              BIGINT NOT NULL CHECK (delta <> 0),
    balance_after      BIGINT NOT NULL,
    kind               TEXT NOT NULL CHECK (kind IN ('grant', 'usage', 'adjustment', 'reversal')),
    reason             TEXT NOT NULL DEFAULT '',
    actor_id           UUID REFERENCES users(id) ON DELETE SET NULL,
    reference_type     TEXT NOT NULL DEFAULT '',
    reference_id       TEXT NOT NULL DEFAULT '',
    reverses_entry_id  BIGINT REFERENCES credit_ledger_entries(id),
    idempotency_key    TEXT NOT NULL UNIQUE,
    created_at         TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_credit_ledger_user ON credit_ledger_entries (user_id, id DESC);

INSERT INTO credit_accounts (user_id)
SELECT id FROM users
ON CONFLICT DO NOTHING;

-- Ledger rows are immutable. Corrections are new reversal entries.
CREATE OR REPLACE FUNCTION credit_ledger_immutable() RETURNS trigger AS $$
BEGIN
    RAISE EXCEPTION 'credit ledger is append-only';
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER trg_credit_ledger_immutable
    BEFORE UPDATE OR DELETE ON credit_ledger_entries
    FOR EACH ROW EXECUTE FUNCTION credit_ledger_immutable();

CREATE TABLE credit_holds (
    id             UUID PRIMARY KEY,
    user_id        UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    amount         BIGINT NOT NULL CHECK (amount > 0),
    status         TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'captured', 'released', 'expired')),
    reference_type TEXT NOT NULL DEFAULT '',
    reference_id   TEXT NOT NULL DEFAULT '',
    expires_at     TIMESTAMPTZ NOT NULL,
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_credit_holds_active ON credit_holds (user_id, status, expires_at);

CREATE TABLE credit_products (
    product_key     TEXT PRIMARY KEY,
    time_based      BOOLEAN NOT NULL DEFAULT FALSE,
    allow_overdraft BOOLEAN NOT NULL DEFAULT FALSE
);

CREATE TABLE credit_price_books (
    id             UUID PRIMARY KEY,
    version        INT NOT NULL UNIQUE,
    status         TEXT NOT NULL CHECK (status IN ('draft', 'active', 'retired')),
    effective_from TIMESTAMPTZ NOT NULL DEFAULT now(),
    created_by     UUID REFERENCES users(id) ON DELETE SET NULL,
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE credit_prices (
    id                UUID PRIMARY KEY,
    price_book_id     UUID NOT NULL REFERENCES credit_price_books(id) ON DELETE CASCADE,
    product_key       TEXT NOT NULL REFERENCES credit_products(product_key),
    meter             TEXT NOT NULL,
    dimensions        JSONB NOT NULL DEFAULT '{}'::jsonb,
    unit_size         BIGINT NOT NULL CHECK (unit_size > 0),
    credits_per_unit  BIGINT NOT NULL CHECK (credits_per_unit >= 0),
    UNIQUE (price_book_id, product_key, meter, dimensions)
);

CREATE TABLE credit_usage_events (
    id                 UUID PRIMARY KEY,
    user_id            UUID NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    assistant_id       UUID REFERENCES assistants(id) ON DELETE SET NULL,
    run_id             UUID REFERENCES agent_runs(id) ON DELETE SET NULL,
    tool_call_id       UUID REFERENCES tool_calls(id) ON DELETE SET NULL,
    source_type        TEXT NOT NULL,
    source_id          TEXT NOT NULL,
    product_key        TEXT NOT NULL,
    price_book_id      UUID REFERENCES credit_price_books(id) ON DELETE SET NULL,
    lines              JSONB NOT NULL DEFAULT '[]'::jsonb,
    held_credits       BIGINT NOT NULL DEFAULT 0,
    actual_credits     BIGINT NOT NULL DEFAULT 0,
    overage_credits    BIGINT NOT NULL DEFAULT 0,
    unbilled_credits   BIGINT NOT NULL DEFAULT 0,
    status             TEXT NOT NULL CHECK (status IN ('platform', 'charged', 'void')),
    occurred_at        TIMESTAMPTZ NOT NULL,
    ledger_entry_id    BIGINT REFERENCES credit_ledger_entries(id),
    idempotency_key    TEXT NOT NULL UNIQUE,
    created_at         TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_credit_usage_user ON credit_usage_events (user_id, occurred_at DESC);

CREATE TABLE sandbox_usage_segments (
    id              UUID PRIMARY KEY,
    user_id         UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    assistant_id    UUID NOT NULL REFERENCES assistants(id) ON DELETE CASCADE,
    sandbox_id      UUID NOT NULL,
    template_id     TEXT NOT NULL DEFAULT '',
    started_at      TIMESTAMPTZ NOT NULL,
    last_billed_at  TIMESTAMPTZ NOT NULL,
    ended_at        TIMESTAMPTZ,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX idx_sandbox_usage_open ON sandbox_usage_segments (sandbox_id) WHERE ended_at IS NULL;
CREATE INDEX idx_sandbox_usage_billing ON sandbox_usage_segments (last_billed_at) WHERE ended_at IS NULL;

-- Apply an admin/system delta. This is the only write path for grant/adjustment/reversal.
CREATE OR REPLACE FUNCTION credit_apply_delta(
    p_user_id UUID,
    p_delta BIGINT,
    p_kind TEXT,
    p_reason TEXT,
    p_actor_id UUID,
    p_reference_type TEXT,
    p_reference_id TEXT,
    p_reverses_entry_id BIGINT,
    p_allow_negative BOOLEAN,
    p_idempotency_key TEXT
) RETURNS TABLE(balance_after BIGINT, entry_id BIGINT)
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = public, pg_temp
AS $$
DECLARE
    v_balance BIGINT;
    v_reserved BIGINT;
    v_new BIGINT;
    v_status TEXT;
    v_frozen_reason TEXT;
    v_entry_id BIGINT;
BEGIN
    IF p_delta = 0 THEN
        RAISE EXCEPTION 'credit delta must be non-zero';
    END IF;
    IF p_kind NOT IN ('grant', 'adjustment', 'reversal') THEN
        RAISE EXCEPTION 'invalid credit delta kind %', p_kind;
    END IF;

    SELECT e.id, e.balance_after INTO v_entry_id, v_balance
    FROM credit_ledger_entries e WHERE e.idempotency_key = p_idempotency_key;
    IF FOUND THEN
        RETURN QUERY SELECT v_balance, v_entry_id;
        RETURN;
    END IF;

    INSERT INTO credit_accounts (user_id) VALUES (p_user_id) ON CONFLICT DO NOTHING;
    SELECT status, frozen_reason INTO v_status, v_frozen_reason
    FROM credit_accounts WHERE user_id = p_user_id FOR UPDATE;

    IF v_status = 'frozen' AND p_kind <> 'grant' THEN
        RAISE EXCEPTION 'credit account is frozen';
    END IF;

    SELECT COALESCE((SELECT e.balance_after FROM credit_ledger_entries e
        WHERE e.user_id = p_user_id ORDER BY e.id DESC LIMIT 1), 0) INTO v_balance;
    SELECT COALESCE(SUM(amount), 0) INTO v_reserved
    FROM credit_holds WHERE user_id = p_user_id AND status = 'active' AND expires_at > now();

    v_new := v_balance + p_delta;
    IF p_delta < 0 AND NOT p_allow_negative THEN
        IF v_new < 0 THEN
            RAISE EXCEPTION 'credit deduction would make balance negative';
        END IF;
        IF v_new < v_reserved THEN
            RAISE EXCEPTION 'credit deduction would consume reserved credits';
        END IF;
    END IF;

    INSERT INTO credit_ledger_entries (
        user_id, delta, balance_after, kind, reason, actor_id,
        reference_type, reference_id, reverses_entry_id, idempotency_key
    ) VALUES (
        p_user_id, p_delta, v_new, p_kind, p_reason, p_actor_id,
        p_reference_type, p_reference_id, p_reverses_entry_id, p_idempotency_key
    ) RETURNING id INTO v_entry_id;

    IF v_new < 0 THEN
        UPDATE credit_accounts
        SET status = 'frozen', frozen_reason = 'overdraft', frozen_at = now(),
            version = version + 1, updated_at = now()
        WHERE user_id = p_user_id;
    ELSIF v_status = 'frozen' AND v_frozen_reason = 'overdraft' AND v_new >= 0 THEN
        UPDATE credit_accounts
        SET status = 'active', frozen_reason = '', frozen_at = NULL,
            version = version + 1, updated_at = now()
        WHERE user_id = p_user_id;
    END IF;

    RETURN QUERY SELECT v_new, v_entry_id;
EXCEPTION WHEN unique_violation THEN
    SELECT e.id, e.balance_after INTO v_entry_id, v_new
    FROM credit_ledger_entries e WHERE e.idempotency_key = p_idempotency_key;
    RETURN QUERY SELECT v_new, v_entry_id;
END;
$$;

-- Apply actual usage. allow_negative=true is used by model/search (the upstream
-- request cannot be stopped after it is sent). allow_negative=false is used by
-- sandbox ticks; it charges at most the current balance and reports unbilled.
CREATE OR REPLACE FUNCTION credit_apply_usage(
    p_user_id UUID,
    p_actual BIGINT,
    p_allow_negative BOOLEAN,
    p_reason TEXT,
    p_reference_type TEXT,
    p_reference_id TEXT,
    p_idempotency_key TEXT
) RETURNS TABLE(charged BIGINT, unbilled BIGINT, balance_after BIGINT, entry_id BIGINT)
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = public, pg_temp
AS $$
DECLARE
    v_balance BIGINT;
    v_new BIGINT;
    v_charged BIGINT;
    v_unbilled BIGINT;
    v_entry_id BIGINT;
BEGIN
    IF p_actual <= 0 THEN
        RETURN QUERY SELECT 0::BIGINT, 0::BIGINT,
            COALESCE((SELECT e.balance_after FROM credit_ledger_entries e
                WHERE e.user_id = p_user_id ORDER BY e.id DESC LIMIT 1), 0)::BIGINT,
            NULL::BIGINT;
        RETURN;
    END IF;

    SELECT e.id, -e.delta, e.balance_after INTO v_entry_id, v_charged, v_balance
    FROM credit_ledger_entries e WHERE e.idempotency_key = p_idempotency_key;
    IF FOUND THEN
        RETURN QUERY SELECT v_charged, 0::BIGINT, v_balance, v_entry_id;
        RETURN;
    END IF;

    INSERT INTO credit_accounts (user_id) VALUES (p_user_id) ON CONFLICT DO NOTHING;
    PERFORM 1 FROM credit_accounts WHERE user_id = p_user_id FOR UPDATE;

    SELECT COALESCE((SELECT e.balance_after FROM credit_ledger_entries e
        WHERE e.user_id = p_user_id ORDER BY e.id DESC LIMIT 1), 0) INTO v_balance;

    IF p_allow_negative THEN
        v_charged := p_actual;
        v_unbilled := 0;
    ELSE
        v_charged := LEAST(p_actual, GREATEST(v_balance, 0));
        v_unbilled := p_actual - v_charged;
    END IF;
    v_new := v_balance - v_charged;
    IF v_charged = 0 THEN
        RETURN QUERY SELECT 0::BIGINT, v_unbilled, v_balance, NULL::BIGINT;
        RETURN;
    END IF;

    INSERT INTO credit_ledger_entries (
        user_id, delta, balance_after, kind, reason,
        reference_type, reference_id, idempotency_key
    ) VALUES (
        p_user_id, -v_charged, v_new, 'usage', p_reason,
        p_reference_type, p_reference_id, p_idempotency_key
    ) RETURNING id INTO v_entry_id;

    IF v_new < 0 THEN
        UPDATE credit_accounts
        SET status = 'frozen', frozen_reason = 'overdraft', frozen_at = now(),
            version = version + 1, updated_at = now()
        WHERE user_id = p_user_id;
    END IF;

    RETURN QUERY SELECT v_charged, v_unbilled, v_new, v_entry_id;
EXCEPTION WHEN unique_violation THEN
    SELECT e.id, -e.delta, e.balance_after INTO v_entry_id, v_charged, v_balance
    FROM credit_ledger_entries e WHERE e.idempotency_key = p_idempotency_key;
    RETURN QUERY SELECT v_charged, 0::BIGINT, v_balance, v_entry_id;
END;
$$;

CREATE OR REPLACE FUNCTION credit_hold(
    p_hold_id UUID,
    p_user_id UUID,
    p_amount BIGINT,
    p_reference_type TEXT,
    p_reference_id TEXT,
    p_expires_at TIMESTAMPTZ
) RETURNS BIGINT
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = public, pg_temp
AS $$
DECLARE
    v_balance BIGINT;
    v_reserved BIGINT;
    v_status TEXT;
BEGIN
    IF p_amount <= 0 THEN
        RAISE EXCEPTION 'credit hold amount must be positive';
    END IF;
    INSERT INTO credit_accounts (user_id) VALUES (p_user_id) ON CONFLICT DO NOTHING;
    SELECT status INTO v_status FROM credit_accounts WHERE user_id = p_user_id FOR UPDATE;
    IF v_status = 'frozen' THEN
        RAISE EXCEPTION 'credit account is frozen';
    END IF;
    SELECT COALESCE((SELECT e.balance_after FROM credit_ledger_entries e
        WHERE e.user_id = p_user_id ORDER BY e.id DESC LIMIT 1), 0) INTO v_balance;
    SELECT COALESCE(SUM(amount), 0) INTO v_reserved
    FROM credit_holds WHERE user_id = p_user_id AND status = 'active' AND expires_at > now();
    IF v_balance - v_reserved < p_amount THEN
        RAISE EXCEPTION 'insufficient available credits';
    END IF;
    INSERT INTO credit_holds (id, user_id, amount, status, reference_type, reference_id, expires_at)
    VALUES (p_hold_id, p_user_id, p_amount, 'active', p_reference_type, p_reference_id, p_expires_at);
    RETURN v_balance - v_reserved;
END;
$$;

CREATE OR REPLACE FUNCTION credit_release_hold(p_hold_id UUID, p_status TEXT)
RETURNS VOID
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = public, pg_temp
AS $$
BEGIN
    IF p_status NOT IN ('captured', 'released', 'expired') THEN
        RAISE EXCEPTION 'invalid hold status %', p_status;
    END IF;
    UPDATE credit_holds SET status = p_status WHERE id = p_hold_id AND status = 'active';
END;
$$;

CREATE OR REPLACE FUNCTION credit_expire_holds() RETURNS INT
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = public, pg_temp
AS $$
DECLARE
    v_count INT;
BEGIN
    UPDATE credit_holds SET status = 'expired'
    WHERE status = 'active' AND expires_at <= now();
    GET DIAGNOSTICS v_count = ROW_COUNT;
    RETURN v_count;
END;
$$;

ALTER TABLE agent_runs DROP CONSTRAINT IF EXISTS agent_runs_status_check;
ALTER TABLE agent_runs ADD CONSTRAINT agent_runs_status_check
    CHECK (status IN ('running', 'completed', 'force_stopped', 'failed', 'cancelled', 'insufficient_credits'));

INSERT INTO credit_products (product_key, time_based, allow_overdraft) VALUES
    ('llm.chat', FALSE, TRUE),
    ('search.tavily', FALSE, TRUE),
    ('sandbox.runtime', TRUE, FALSE)
ON CONFLICT DO NOTHING;

WITH book AS (
    INSERT INTO credit_price_books (id, version, status, effective_from)
    VALUES (gen_random_uuid(), 1, 'active', now())
    ON CONFLICT (version) DO NOTHING
    RETURNING id
)
INSERT INTO credit_prices (id, price_book_id, product_key, meter, dimensions, unit_size, credits_per_unit)
SELECT gen_random_uuid(), book.id, v.product_key, v.meter, v.dimensions::jsonb, v.unit_size, v.credits_per_unit
FROM book,
(VALUES
    ('llm.chat', 'input_tokens', '{}', 1000000, 100),
    ('llm.chat', 'cached_input_tokens', '{}', 1000000, 25),
    ('llm.chat', 'output_tokens', '{}', 1000000, 400),
    ('search.tavily', 'calls', '{}', 1, 1),
    ('sandbox.runtime', 'seconds', '{}', 60, 2)
) AS v(product_key, meter, dimensions, unit_size, credits_per_unit)
ON CONFLICT DO NOTHING;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

ALTER TABLE agent_runs DROP CONSTRAINT IF EXISTS agent_runs_status_check;
ALTER TABLE agent_runs ADD CONSTRAINT agent_runs_status_check
    CHECK (status IN ('running', 'completed', 'force_stopped', 'failed', 'cancelled'));

DROP FUNCTION IF EXISTS credit_expire_holds();
DROP FUNCTION IF EXISTS credit_release_hold(UUID, TEXT);
DROP FUNCTION IF EXISTS credit_hold(UUID, UUID, BIGINT, TEXT, TEXT, TIMESTAMPTZ);
DROP FUNCTION IF EXISTS credit_apply_usage(UUID, BIGINT, BOOLEAN, TEXT, TEXT, TEXT, TEXT);
DROP FUNCTION IF EXISTS credit_apply_delta(UUID, BIGINT, TEXT, TEXT, UUID, TEXT, TEXT, BIGINT, BOOLEAN, TEXT);
DROP TRIGGER IF EXISTS trg_credit_ledger_immutable ON credit_ledger_entries;
DROP FUNCTION IF EXISTS credit_ledger_immutable();

DROP TABLE IF EXISTS sandbox_usage_segments;
DROP TABLE IF EXISTS credit_usage_events;
DROP TABLE IF EXISTS credit_prices;
DROP TABLE IF EXISTS credit_price_books;
DROP TABLE IF EXISTS credit_products;
DROP TABLE IF EXISTS credit_holds;
DROP TABLE IF EXISTS credit_ledger_entries;
DROP TABLE IF EXISTS credit_accounts;

-- +goose StatementEnd
