-- +goose Up
-- +goose StatementBegin

-- Rename billing unit columns to explicit USD micros (1 USD = 1,000,000 usd_micros).
ALTER TABLE credit_ledger_entries RENAME COLUMN delta TO delta_usd_micros;
ALTER TABLE credit_ledger_entries RENAME COLUMN balance_after TO balance_after_usd_micros;

ALTER TABLE credit_holds RENAME COLUMN amount TO amount_usd_micros;

ALTER TABLE credit_prices RENAME COLUMN credits_per_unit TO usd_micros_per_unit;

ALTER TABLE credit_usage_events RENAME COLUMN held_credits TO held_usd_micros;
ALTER TABLE credit_usage_events RENAME COLUMN actual_credits TO actual_usd_micros;
ALTER TABLE credit_usage_events RENAME COLUMN overage_credits TO overage_usd_micros;
ALTER TABLE credit_usage_events RENAME COLUMN unbilled_credits TO unbilled_usd_micros;

-- Recreate stored procedures referencing the renamed *_usd_micros columns.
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

    SELECT e.id, e.balance_after_usd_micros INTO v_entry_id, v_balance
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

    SELECT COALESCE((SELECT e.balance_after_usd_micros FROM credit_ledger_entries e
        WHERE e.user_id = p_user_id ORDER BY e.id DESC LIMIT 1), 0) INTO v_balance;
    SELECT COALESCE(SUM(amount_usd_micros), 0) INTO v_reserved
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
        user_id, delta_usd_micros, balance_after_usd_micros, kind, reason, actor_id,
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
    SELECT e.id, e.balance_after_usd_micros INTO v_entry_id, v_new
    FROM credit_ledger_entries e WHERE e.idempotency_key = p_idempotency_key;
    RETURN QUERY SELECT v_new, v_entry_id;
END;
$$;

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
            COALESCE((SELECT e.balance_after_usd_micros FROM credit_ledger_entries e
                WHERE e.user_id = p_user_id ORDER BY e.id DESC LIMIT 1), 0)::BIGINT,
            NULL::BIGINT;
        RETURN;
    END IF;

    SELECT e.id, -e.delta_usd_micros, e.balance_after_usd_micros INTO v_entry_id, v_charged, v_balance
    FROM credit_ledger_entries e WHERE e.idempotency_key = p_idempotency_key;
    IF FOUND THEN
        RETURN QUERY SELECT v_charged, 0::BIGINT, v_balance, v_entry_id;
        RETURN;
    END IF;

    INSERT INTO credit_accounts (user_id) VALUES (p_user_id) ON CONFLICT DO NOTHING;
    PERFORM 1 FROM credit_accounts WHERE user_id = p_user_id FOR UPDATE;

    SELECT COALESCE((SELECT e.balance_after_usd_micros FROM credit_ledger_entries e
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
        user_id, delta_usd_micros, balance_after_usd_micros, kind, reason,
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
    SELECT e.id, -e.delta_usd_micros, e.balance_after_usd_micros INTO v_entry_id, v_charged, v_balance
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
    SELECT COALESCE((SELECT e.balance_after_usd_micros FROM credit_ledger_entries e
        WHERE e.user_id = p_user_id ORDER BY e.id DESC LIMIT 1), 0) INTO v_balance;
    SELECT COALESCE(SUM(amount_usd_micros), 0) INTO v_reserved
    FROM credit_holds WHERE user_id = p_user_id AND status = 'active' AND expires_at > now();
    IF v_balance - v_reserved < p_amount THEN
        RAISE EXCEPTION 'insufficient available credits';
    END IF;
    INSERT INTO credit_holds (id, user_id, amount_usd_micros, status, reference_type, reference_id, expires_at)
    VALUES (p_hold_id, p_user_id, p_amount, 'active', p_reference_type, p_reference_id, p_expires_at);
    RETURN v_balance - v_reserved;
END;
$$;

-- Upgrade seed v1 placeholder integer rates to realistic USD micros defaults (1 USD = 1,000,000 usd_micros).
UPDATE credit_prices p
SET usd_micros_per_unit = CASE
    WHEN p.product_key = 'llm.chat' AND p.meter = 'input_tokens' AND p.usd_micros_per_unit = 100 THEN 1000000
    WHEN p.product_key = 'llm.chat' AND p.meter = 'cached_input_tokens' AND p.usd_micros_per_unit = 25 THEN 250000
    WHEN p.product_key = 'llm.chat' AND p.meter = 'output_tokens' AND p.usd_micros_per_unit = 400 THEN 4000000
    WHEN p.product_key = 'search.tavily' AND p.meter = 'calls' AND p.usd_micros_per_unit = 1 THEN 5000
    WHEN p.product_key = 'sandbox.runtime' AND p.meter = 'seconds' AND p.usd_micros_per_unit = 2 THEN 2000
    ELSE p.usd_micros_per_unit
END
FROM credit_price_books b
WHERE p.price_book_id = b.id AND b.version = 1 AND p.dimensions = '{}'::jsonb;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

ALTER TABLE credit_usage_events RENAME COLUMN unbilled_usd_micros TO unbilled_credits;
ALTER TABLE credit_usage_events RENAME COLUMN overage_usd_micros TO overage_credits;
ALTER TABLE credit_usage_events RENAME COLUMN actual_usd_micros TO actual_credits;
ALTER TABLE credit_usage_events RENAME COLUMN held_usd_micros TO held_credits;

ALTER TABLE credit_prices RENAME COLUMN usd_micros_per_unit TO credits_per_unit;

ALTER TABLE credit_holds RENAME COLUMN amount_usd_micros TO amount;

ALTER TABLE credit_ledger_entries RENAME COLUMN balance_after_usd_micros TO balance_after;
ALTER TABLE credit_ledger_entries RENAME COLUMN delta_usd_micros TO delta;

-- +goose StatementEnd
