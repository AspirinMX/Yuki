package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/AspirinMX/yuki/internal/core/credit"
	"github.com/AspirinMX/yuki/pkg/id"
)

// CreditRepository implements credit.Repository over PostgreSQL.
type CreditRepository struct {
	db *DB
}

func NewCreditRepository(db *DB) *CreditRepository {
	return &CreditRepository{db: db}
}

func (r *CreditRepository) EnsureAccount(ctx context.Context, userID uuid.UUID) error {
	_, err := r.db.Pool.Exec(ctx, `
		INSERT INTO credit_accounts (user_id) VALUES ($1) ON CONFLICT DO NOTHING
	`, userID)
	return err
}

func (r *CreditRepository) GetAccount(ctx context.Context, userID uuid.UUID) (credit.Account, error) {
	if err := r.EnsureAccount(ctx, userID); err != nil {
		return credit.Account{}, err
	}
	return scanCreditAccount(r.db.Pool.QueryRow(ctx, `
		SELECT a.user_id, u.username, u.email, a.status, a.frozen_reason, a.frozen_at, a.updated_at,
		       COALESCE((SELECT balance_after_usd_micros FROM credit_ledger_entries
		           WHERE user_id = a.user_id ORDER BY id DESC LIMIT 1), 0),
		       COALESCE((SELECT SUM(amount_usd_micros) FROM credit_holds
		           WHERE user_id = a.user_id AND status = 'active' AND expires_at > now()), 0)
		FROM credit_accounts a JOIN users u ON u.id = a.user_id
		WHERE a.user_id = $1
	`, userID))
}

func (r *CreditRepository) ListAccounts(ctx context.Context, query string, limit, offset int) ([]credit.Account, int, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	if offset < 0 {
		offset = 0
	}
	q := strings.TrimSpace(query)
	where := `WHERE ($1 = '' OR u.username ILIKE '%' || $1 || '%' OR u.email ILIKE '%' || $1 || '%')`
	var total int
	if err := r.db.Pool.QueryRow(ctx, `SELECT count(*) FROM users u LEFT JOIN credit_accounts a ON a.user_id = u.id `+where, q).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := r.db.Pool.Query(ctx, `
		SELECT u.id, u.username, u.email,
		       COALESCE(a.status, 'active'), COALESCE(a.frozen_reason, ''), a.frozen_at, COALESCE(a.updated_at, u.updated_at),
		       COALESCE((SELECT balance_after_usd_micros FROM credit_ledger_entries
		           WHERE user_id = u.id ORDER BY id DESC LIMIT 1), 0),
		       COALESCE((SELECT SUM(amount_usd_micros) FROM credit_holds
		           WHERE user_id = u.id AND status = 'active' AND expires_at > now()), 0)
		FROM users u LEFT JOIN credit_accounts a ON a.user_id = u.id
		`+where+`
		ORDER BY COALESCE(a.updated_at, u.updated_at) DESC LIMIT $2 OFFSET $3
	`, q, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := make([]credit.Account, 0)
	for rows.Next() {
		acct, err := scanCreditAccount(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, acct)
	}
	return out, total, rows.Err()
}

func (r *CreditRepository) ListLedger(ctx context.Context, userID uuid.UUID, limit, offset int) ([]credit.LedgerEntry, error) {
	return r.ListLedgerFiltered(ctx, userID, credit.LedgerFilter{}, limit, offset)
}

func (r *CreditRepository) ListLedgerFiltered(ctx context.Context, userID uuid.UUID, filter credit.LedgerFilter, limit, offset int) ([]credit.LedgerEntry, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	if offset < 0 {
		offset = 0
	}
	rows, err := r.db.Pool.Query(ctx, `
		SELECT e.id, e.user_id, e.delta_usd_micros, e.balance_after_usd_micros, e.kind, e.reason, e.actor_id,
		       e.reference_type, e.reference_id, e.reverses_entry_id, e.idempotency_key, e.created_at,
		       u.assistant_id, COALESCE(a.name, ''), COALESCE(u.source_type, ''), COALESCE(u.product_key, ''), COALESCE(u.lines, '[]'::jsonb)
		FROM credit_ledger_entries e
		LEFT JOIN LATERAL (
			SELECT assistant_id, source_type, product_key, lines
			FROM credit_usage_events
			WHERE ledger_entry_id = e.id
			ORDER BY created_at DESC
			LIMIT 1
		) u ON true
		LEFT JOIN assistants a ON a.id = u.assistant_id
		WHERE e.user_id = $1
		  AND ($2::timestamptz IS NULL OR e.created_at >= $2)
		  AND ($3::timestamptz IS NULL OR e.created_at < $3)
		  AND (
			$4 = ''
			OR ($4 = 'llm' AND u.source_type = 'llm')
			OR ($4 = 'sandbox' AND u.source_type = 'sandbox')
			OR ($4 = 'search' AND u.source_type = 'search')
			OR ($4 = 'adjustment' AND e.kind IN ('grant', 'adjustment', 'reversal'))
		  )
		ORDER BY e.id DESC
		LIMIT $5 OFFSET $6
	`, userID, filter.From, filter.To, filter.Category, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]credit.LedgerEntry, 0)
	for rows.Next() {
		var e credit.LedgerEntry
		var rawLines []byte
		if err := rows.Scan(
			&e.ID, &e.UserID, &e.DeltaUSDMicros, &e.BalanceAfterUSDMicros, &e.Kind, &e.Reason, &e.ActorID,
			&e.ReferenceType, &e.ReferenceID, &e.ReversesEntryID, &e.IdempotencyKey, &e.CreatedAt,
			&e.AssistantID, &e.AssistantName, &e.SourceType, &e.ProductKey, &rawLines,
		); err != nil {
			return nil, err
		}
		if len(rawLines) > 2 {
			var lines []credit.UsageLine
			if err := json.Unmarshal(rawLines, &lines); err == nil && len(lines) > 0 {
				e.UsageLines = lines
			}
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

func (r *CreditRepository) ListDailyUsage(ctx context.Context, userID uuid.UUID, fromUTC, toUTC time.Time, tzOffsetMinutes int) ([]credit.DailyUsageBucket, error) {
	rows, err := r.db.Pool.Query(ctx, `
		WITH filtered AS (
			SELECT occurred_at, actual_usd_micros, lines
			FROM credit_usage_events
			WHERE user_id = $1
			  AND status <> 'void'
			  AND occurred_at >= $2
			  AND occurred_at < $3
		),
		daily_spend AS (
			SELECT
				to_char((occurred_at + ($4::int * interval '1 minute')) AT TIME ZONE 'UTC', 'YYYY-MM-DD') AS day,
				COALESCE(SUM(actual_usd_micros), 0)::bigint AS spend_usd_micros
			FROM filtered
			GROUP BY 1
		),
		daily_meters AS (
			SELECT
				to_char((f.occurred_at + ($4::int * interval '1 minute')) AT TIME ZONE 'UTC', 'YYYY-MM-DD') AS day,
				COALESCE(SUM(CASE WHEN l->>'meter' = 'input_tokens' THEN (l->>'quantity')::bigint ELSE 0 END), 0)::bigint AS input_tokens,
				COALESCE(SUM(CASE WHEN l->>'meter' = 'cached_input_tokens' THEN (l->>'quantity')::bigint ELSE 0 END), 0)::bigint AS cached_input_tokens,
				COALESCE(SUM(CASE WHEN l->>'meter' = 'output_tokens' THEN (l->>'quantity')::bigint ELSE 0 END), 0)::bigint AS output_tokens,
				COALESCE(SUM(CASE WHEN l->>'meter' = 'seconds' THEN (l->>'quantity')::bigint ELSE 0 END), 0)::bigint AS sandbox_seconds,
				COALESCE(SUM(CASE WHEN l->>'meter' = 'calls' THEN (l->>'quantity')::bigint ELSE 0 END), 0)::bigint AS search_calls
			FROM filtered f
			CROSS JOIN LATERAL jsonb_array_elements(f.lines) AS l
			GROUP BY 1
		)
		SELECT
			COALESCE(s.day, m.day) AS day,
			COALESCE(s.spend_usd_micros, 0)::bigint,
			COALESCE(m.input_tokens, 0)::bigint,
			COALESCE(m.cached_input_tokens, 0)::bigint,
			COALESCE(m.output_tokens, 0)::bigint,
			COALESCE(m.sandbox_seconds, 0)::bigint,
			COALESCE(m.search_calls, 0)::bigint
		FROM daily_spend s
		FULL OUTER JOIN daily_meters m ON s.day = m.day
		ORDER BY day ASC
	`, userID, fromUTC, toUTC, tzOffsetMinutes)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]credit.DailyUsageBucket, 0, 31)
	for rows.Next() {
		var d credit.DailyUsageBucket
		if err := rows.Scan(
			&d.Date,
			&d.SpendUSDMicros,
			&d.InputTokens,
			&d.CachedInputTokens,
			&d.OutputTokens,
			&d.SandboxSeconds,
			&d.SearchCalls,
		); err != nil {
			return nil, err
		}
		d.TotalTokens = d.InputTokens + d.CachedInputTokens + d.OutputTokens
		out = append(out, d)
	}
	return out, rows.Err()
}

func (r *CreditRepository) ListUsage(ctx context.Context, userID uuid.UUID, limit, offset int) ([]credit.UsageEvent, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	if offset < 0 {
		offset = 0
	}
	rows, err := r.db.Pool.Query(ctx, `
		SELECT id, user_id, assistant_id, run_id, tool_call_id, source_type, source_id,
		       product_key, price_book_id, lines, held_usd_micros, actual_usd_micros, overage_usd_micros,
		       unbilled_usd_micros, status, occurred_at, ledger_entry_id, idempotency_key, created_at
		FROM credit_usage_events WHERE user_id = $1 ORDER BY occurred_at DESC LIMIT $2 OFFSET $3
	`, userID, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]credit.UsageEvent, 0)
	for rows.Next() {
		ev, err := scanCreditUsage(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, ev)
	}
	return out, rows.Err()
}

func (r *CreditRepository) ApplyDelta(ctx context.Context, in credit.ApplyDeltaInput) (credit.LedgerEntry, error) {
	var balance int64
	var entryID int64
	err := r.db.Pool.QueryRow(ctx, `
		SELECT balance_after, entry_id FROM credit_apply_delta($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)
	`, in.UserID, in.DeltaUSDMicros, in.Kind, in.Reason, in.ActorID, in.ReferenceType, in.ReferenceID,
		in.ReversesEntryID, in.AllowNegative, in.IdempotencyKey).Scan(&balance, &entryID)
	if err != nil {
		return credit.LedgerEntry{}, mapCreditError(err)
	}
	return r.getLedgerEntry(ctx, entryID)
}

func (r *CreditRepository) ApplyUsage(ctx context.Context, in credit.ApplyUsageInput) (credit.UsageResult, error) {
	var res credit.UsageResult
	err := r.db.Pool.QueryRow(ctx, `
		SELECT charged, unbilled, balance_after, entry_id
		FROM credit_apply_usage($1,$2,$3,$4,$5,$6,$7)
	`, in.UserID, in.ActualUSDMicros, in.AllowNegative, in.Reason, in.ReferenceType, in.ReferenceID,
		in.IdempotencyKey).Scan(&res.ChargedUSDMicros, &res.UnbilledUSDMicros, &res.BalanceAfterUSDMicros, &res.EntryID)
	if err != nil {
		return credit.UsageResult{}, mapCreditError(err)
	}
	return res, nil
}

func (r *CreditRepository) InsertUsageEvent(ctx context.Context, ev credit.UsageEvent) error {
	lines, err := json.Marshal(ev.Lines)
	if err != nil {
		return err
	}
	_, err = r.db.Pool.Exec(ctx, `
		INSERT INTO credit_usage_events (
			id, user_id, assistant_id, run_id, tool_call_id, source_type, source_id,
			product_key, price_book_id, lines, held_usd_micros, actual_usd_micros, overage_usd_micros,
			unbilled_usd_micros, status, occurred_at, ledger_entry_id, idempotency_key
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10::jsonb,$11,$12,$13,$14,$15,$16,$17,$18)
		ON CONFLICT (idempotency_key) DO NOTHING
	`, ev.ID, ev.UserID, ev.AssistantID, ev.RunID, ev.ToolCallID, ev.SourceType, ev.SourceID,
		ev.ProductKey, ev.PriceBookID, lines, ev.HeldUSDMicros, ev.ActualUSDMicros, ev.OverageUSDMicros,
		ev.UnbilledUSDMicros, ev.Status, ev.OccurredAt, ev.LedgerEntryID, ev.IdempotencyKey)
	return err
}

func (r *CreditRepository) ActivePriceBook(ctx context.Context) (credit.PriceBook, []credit.Price, error) {
	book, err := scanCreditBook(r.db.Pool.QueryRow(ctx, `
		SELECT id, version, status, effective_from, created_by, created_at
		FROM credit_price_books WHERE status = 'active' ORDER BY version DESC LIMIT 1
	`))
	if errors.Is(err, pgx.ErrNoRows) {
		return credit.PriceBook{}, nil, credit.ErrPriceMissing
	}
	if err != nil {
		return credit.PriceBook{}, nil, err
	}
	prices, err := r.listCreditPrices(ctx, book.ID)
	return book, prices, err
}

func (r *CreditRepository) GetPriceBook(ctx context.Context, id uuid.UUID) (credit.PriceBook, []credit.Price, error) {
	book, err := scanCreditBook(r.db.Pool.QueryRow(ctx, `
		SELECT id, version, status, effective_from, created_by, created_at
		FROM credit_price_books WHERE id = $1
	`, id))
	if err != nil {
		return credit.PriceBook{}, nil, err
	}
	prices, err := r.listCreditPrices(ctx, id)
	return book, prices, err
}

func (r *CreditRepository) ListPriceBooks(ctx context.Context) ([]credit.PriceBook, error) {
	rows, err := r.db.Pool.Query(ctx, `
		SELECT id, version, status, effective_from, created_by, created_at
		FROM credit_price_books ORDER BY version DESC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]credit.PriceBook, 0)
	for rows.Next() {
		book, err := scanCreditBook(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, book)
	}
	return out, rows.Err()
}

func (r *CreditRepository) CreatePriceBook(ctx context.Context, in credit.CreatePriceBookInput) (credit.PriceBook, error) {
	var book credit.PriceBook
	err := r.db.WithTx(ctx, func(tx pgx.Tx) error {
		version := in.Version
		if version <= 0 {
			if err := tx.QueryRow(ctx, `SELECT COALESCE(MAX(version), 0) + 1 FROM credit_price_books`).Scan(&version); err != nil {
				return err
			}
		}
		bookID := id.New()
		if err := tx.QueryRow(ctx, `
			INSERT INTO credit_price_books (id, version, status, effective_from, created_by)
			VALUES ($1,$2,'draft',$3,$4)
			RETURNING id, version, status, effective_from, created_by, created_at
		`, bookID, version, in.EffectiveFrom, in.CreatedBy).Scan(
			&book.ID, &book.Version, &book.Status, &book.EffectiveFrom, &book.CreatedBy, &book.CreatedAt,
		); err != nil {
			return err
		}
		for _, p := range in.Prices {
			dimsMap := p.Dimensions
			if dimsMap == nil {
				dimsMap = map[string]string{}
			}
			dims, err := json.Marshal(dimsMap)
			if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `
				INSERT INTO credit_prices (id, price_book_id, product_key, meter, dimensions, unit_size, usd_micros_per_unit)
				VALUES ($1,$2,$3,$4,$5::jsonb,$6,$7)
			`, id.New(), book.ID, p.ProductKey, p.Meter, dims, p.UnitSize, p.USDMicrosPerUnit); err != nil {
				return err
			}
		}
		return nil
	})
	return book, err
}

func (r *CreditRepository) PublishPriceBook(ctx context.Context, id, actorID uuid.UUID) (credit.PriceBook, error) {
	var book credit.PriceBook
	err := r.db.WithTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `UPDATE credit_price_books SET status = 'retired' WHERE status = 'active' AND id <> $1`, id); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `
			UPDATE credit_price_books SET status = 'active', effective_from = now()
			WHERE id = $1 AND status IN ('draft', 'active')
			RETURNING id, version, status, effective_from, created_by, created_at
		`, id).Scan(&book.ID, &book.Version, &book.Status, &book.EffectiveFrom, &book.CreatedBy, &book.CreatedAt); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		return credit.PriceBook{}, err
	}
	return book, nil
}

func (r *CreditRepository) ListProducts(ctx context.Context) ([]credit.ProductPolicy, error) {
	rows, err := r.db.Pool.Query(ctx, `SELECT product_key, time_based, allow_overdraft FROM credit_products ORDER BY product_key`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]credit.ProductPolicy, 0)
	for rows.Next() {
		var p credit.ProductPolicy
		if err := rows.Scan(&p.ProductKey, &p.TimeBased, &p.AllowOverdraft); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (r *CreditRepository) Hold(ctx context.Context, in credit.HoldInput) error {
	_, err := r.db.Pool.Exec(ctx, `SELECT credit_hold($1,$2,$3,$4,$5,$6)`,
		in.ID, in.UserID, in.AmountUSDMicros, in.ReferenceType, in.ReferenceID, in.ExpiresAt)
	return mapCreditError(err)
}

func (r *CreditRepository) ReleaseHold(ctx context.Context, holdID uuid.UUID, status string) error {
	_, err := r.db.Pool.Exec(ctx, `SELECT credit_release_hold($1,$2)`, holdID, status)
	return mapCreditError(err)
}

func (r *CreditRepository) ExpireHolds(ctx context.Context) (int, error) {
	var n int
	err := r.db.Pool.QueryRow(ctx, `SELECT credit_expire_holds()`).Scan(&n)
	return n, err
}

func (r *CreditRepository) OpenSandboxSegment(ctx context.Context, seg credit.SandboxSegment) error {
	_, err := r.db.Pool.Exec(ctx, `
		INSERT INTO sandbox_usage_segments (id, user_id, assistant_id, sandbox_id, template_id, started_at, last_billed_at)
		VALUES ($1,$2,$3,$4,$5,$6,$6)
		ON CONFLICT (sandbox_id) WHERE ended_at IS NULL DO NOTHING
	`, seg.ID, seg.UserID, seg.AssistantID, seg.SandboxID, seg.TemplateID, seg.StartedAt)
	return err
}

func (r *CreditRepository) CloseSandboxSegment(ctx context.Context, sandboxID uuid.UUID, at time.Time) error {
	_, err := r.db.Pool.Exec(ctx, `
		UPDATE sandbox_usage_segments SET ended_at = $2
		WHERE sandbox_id = $1 AND ended_at IS NULL
	`, sandboxID, at)
	return err
}

func (r *CreditRepository) ListOpenSandboxSegments(ctx context.Context, limit int) ([]credit.SandboxSegment, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := r.db.Pool.Query(ctx, `
		SELECT id, user_id, assistant_id, sandbox_id, template_id, started_at, last_billed_at, ended_at, created_at
		FROM sandbox_usage_segments WHERE ended_at IS NULL ORDER BY last_billed_at LIMIT $1
	`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]credit.SandboxSegment, 0)
	for rows.Next() {
		var s credit.SandboxSegment
		if err := rows.Scan(&s.ID, &s.UserID, &s.AssistantID, &s.SandboxID, &s.TemplateID,
			&s.StartedAt, &s.LastBilledAt, &s.EndedAt, &s.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

func (r *CreditRepository) MarkSandboxSegmentBilled(ctx context.Context, id uuid.UUID, lastBilledAt, at time.Time) error {
	_, err := r.db.Pool.Exec(ctx, `
		UPDATE sandbox_usage_segments SET last_billed_at = $2 WHERE id = $1 AND ended_at IS NULL
	`, id, lastBilledAt)
	return err
}

func (r *CreditRepository) getLedgerEntry(ctx context.Context, entryID int64) (credit.LedgerEntry, error) {
	var e credit.LedgerEntry
	err := r.db.Pool.QueryRow(ctx, `
		SELECT id, user_id, delta_usd_micros, balance_after_usd_micros, kind, reason, actor_id,
		       reference_type, reference_id, reverses_entry_id, idempotency_key, created_at
		FROM credit_ledger_entries WHERE id = $1
	`, entryID).Scan(&e.ID, &e.UserID, &e.DeltaUSDMicros, &e.BalanceAfterUSDMicros, &e.Kind, &e.Reason, &e.ActorID,
		&e.ReferenceType, &e.ReferenceID, &e.ReversesEntryID, &e.IdempotencyKey, &e.CreatedAt)
	return e, err
}

func (r *CreditRepository) listCreditPrices(ctx context.Context, bookID uuid.UUID) ([]credit.Price, error) {
	rows, err := r.db.Pool.Query(ctx, `
		SELECT id, price_book_id, product_key, meter, dimensions, unit_size, usd_micros_per_unit
		FROM credit_prices WHERE price_book_id = $1 ORDER BY product_key, dimensions::text, meter
	`, bookID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]credit.Price, 0)
	for rows.Next() {
		var p credit.Price
		var raw []byte
		if err := rows.Scan(&p.ID, &p.PriceBookID, &p.ProductKey, &p.Meter, &raw, &p.UnitSize, &p.USDMicrosPerUnit); err != nil {
			return nil, err
		}
		if len(raw) > 0 {
			_ = json.Unmarshal(raw, &p.Dimensions)
		}
		if p.Dimensions == nil {
			p.Dimensions = map[string]string{}
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func scanCreditAccount(scanner rowScanner) (credit.Account, error) {
	var a credit.Account
	if err := scanner.Scan(&a.UserID, &a.Username, &a.Email, &a.Status, &a.FrozenReason, &a.FrozenAt, &a.UpdatedAt,
		&a.BalanceUSDMicros, &a.ReservedUSDMicros); err != nil {
		return credit.Account{}, err
	}
	a.AvailableUSDMicros = a.BalanceUSDMicros - a.ReservedUSDMicros
	return a, nil
}

func scanCreditBook(scanner rowScanner) (credit.PriceBook, error) {
	var b credit.PriceBook
	err := scanner.Scan(&b.ID, &b.Version, &b.Status, &b.EffectiveFrom, &b.CreatedBy, &b.CreatedAt)
	return b, err
}

func scanCreditUsage(scanner rowScanner) (credit.UsageEvent, error) {
	var ev credit.UsageEvent
	var lines []byte
	if err := scanner.Scan(&ev.ID, &ev.UserID, &ev.AssistantID, &ev.RunID, &ev.ToolCallID,
		&ev.SourceType, &ev.SourceID, &ev.ProductKey, &ev.PriceBookID, &lines,
		&ev.HeldUSDMicros, &ev.ActualUSDMicros, &ev.OverageUSDMicros, &ev.UnbilledUSDMicros,
		&ev.Status, &ev.OccurredAt, &ev.LedgerEntryID, &ev.IdempotencyKey, &ev.CreatedAt); err != nil {
		return credit.UsageEvent{}, err
	}
	if len(lines) > 0 {
		_ = json.Unmarshal(lines, &ev.Lines)
	}
	if ev.Lines == nil {
		ev.Lines = []credit.UsageLine{}
	}
	return ev, nil
}

func mapCreditError(err error) error {
	if err == nil {
		return nil
	}
	var pg *pgconn.PgError
	if errors.As(err, &pg) {
		msg := strings.ToLower(pg.Message)
		switch {
		case strings.Contains(msg, "insufficient available credits"),
			strings.Contains(msg, "would make balance negative"),
			strings.Contains(msg, "would consume reserved credits"):
			return credit.ErrInsufficient
		case strings.Contains(msg, "credit account is frozen"):
			return credit.ErrFrozen
		}
	}
	return fmt.Errorf("credit: %w", err)
}
