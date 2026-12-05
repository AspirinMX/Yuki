package postgres

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/AspirinMX/yuki/internal/core/domain"
	"github.com/AspirinMX/yuki/internal/core/provider"
)

// ProviderRepository implements provider.Repository backed by PostgreSQL.
type ProviderRepository struct {
	db *DB
}

func NewProviderRepository(db *DB) *ProviderRepository {
	return &ProviderRepository{db: db}
}

func (r *ProviderRepository) ListProviders(ctx context.Context, category string) ([]provider.Provider, error) {
	var (
		rows pgx.Rows
		err  error
	)
	if category != "" {
		rows, err = r.db.Pool.Query(ctx, `
			SELECT id, name, category, driver, base_url, api_key_enc, api_key_hint, extra_config, is_default, enabled, created_at, updated_at
			FROM providers
			WHERE deleted_at IS NULL AND category = $1
			ORDER BY is_default DESC, created_at ASC
		`, category)
	} else {
		rows, err = r.db.Pool.Query(ctx, `
			SELECT id, name, category, driver, base_url, api_key_enc, api_key_hint, extra_config, is_default, enabled, created_at, updated_at
			FROM providers
			WHERE deleted_at IS NULL
			ORDER BY category ASC, is_default DESC, created_at ASC
		`)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]provider.Provider, 0)
	for rows.Next() {
		p, scanErr := r.scanProvider(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (r *ProviderRepository) GetProvider(ctx context.Context, id uuid.UUID) (provider.Provider, error) {
	return r.scanProvider(r.db.Pool.QueryRow(ctx, `
		SELECT id, name, category, driver, base_url, api_key_enc, api_key_hint, extra_config, is_default, enabled, created_at, updated_at
		FROM providers
		WHERE id = $1 AND deleted_at IS NULL
	`, id))
}

func (r *ProviderRepository) CreateProvider(ctx context.Context, p provider.Provider) (provider.Provider, error) {
	tx, err := r.db.Pool.Begin(ctx)
	if err != nil {
		return provider.Provider{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if p.IsDefault {
		if _, err := tx.Exec(ctx, `UPDATE providers SET is_default = FALSE, updated_at = $2 WHERE deleted_at IS NULL AND category = $1 AND is_default = TRUE`, p.Category, p.UpdatedAt); err != nil {
			return provider.Provider{}, err
		}
	}

	out, err := r.scanProvider(tx.QueryRow(ctx, `
		INSERT INTO providers (id, name, category, driver, base_url, api_key_enc, api_key_hint, extra_config, is_default, enabled, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8::jsonb, $9, $10, $11, $12)
		RETURNING id, name, category, driver, base_url, api_key_enc, api_key_hint, extra_config, is_default, enabled, created_at, updated_at
	`, p.ID, p.Name, p.Category, p.Driver, p.BaseURL, p.APIKeyEnc, p.APIKeyHint, provider.MarshalExtraConfig(p.ExtraConfig), p.IsDefault, p.Enabled, p.CreatedAt, p.UpdatedAt))
	if err != nil {
		if isPGUniqueViolation(err) {
			return provider.Provider{}, domain.ErrConflict
		}
		return provider.Provider{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return provider.Provider{}, err
	}
	return out, nil
}

func (r *ProviderRepository) UpdateProvider(ctx context.Context, p provider.Provider) (provider.Provider, error) {
	tx, err := r.db.Pool.Begin(ctx)
	if err != nil {
		return provider.Provider{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if p.IsDefault {
		if _, err := tx.Exec(ctx, `UPDATE providers SET is_default = FALSE, updated_at = $3 WHERE deleted_at IS NULL AND category = $1 AND id <> $2 AND is_default = TRUE`, p.Category, p.ID, p.UpdatedAt); err != nil {
			return provider.Provider{}, err
		}
	}

	out, err := r.scanProvider(tx.QueryRow(ctx, `
		UPDATE providers
		SET name = $2, base_url = $3, api_key_enc = $4, api_key_hint = $5, extra_config = $6::jsonb,
		    is_default = $7, enabled = $8, updated_at = $9
		WHERE id = $1 AND deleted_at IS NULL
		RETURNING id, name, category, driver, base_url, api_key_enc, api_key_hint, extra_config, is_default, enabled, created_at, updated_at
	`, p.ID, p.Name, p.BaseURL, p.APIKeyEnc, p.APIKeyHint, provider.MarshalExtraConfig(p.ExtraConfig), p.IsDefault, p.Enabled, p.UpdatedAt))
	if err != nil {
		if isPGUniqueViolation(err) {
			return provider.Provider{}, domain.ErrConflict
		}
		return provider.Provider{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return provider.Provider{}, err
	}
	return out, nil
}

func (r *ProviderRepository) DeleteProvider(ctx context.Context, id uuid.UUID) error {
	return r.db.WithTx(ctx, func(tx pgx.Tx) error {
		// Serialize with catalog writes that attach models to this provider.
		var existing uuid.UUID
		err := tx.QueryRow(ctx, `SELECT id FROM providers WHERE id = $1 FOR UPDATE`, id).Scan(&existing)
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.ErrNotFound
		}
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE providers SET deleted_at = now() WHERE id = $1 AND deleted_at IS NULL`, id); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE provider_models SET deleted_at = now() WHERE provider_id = $1 AND deleted_at IS NULL`, id)
		return err
	})
}

func lockActiveProvider(ctx context.Context, tx pgx.Tx, id uuid.UUID) error {
	var existing uuid.UUID
	err := tx.QueryRow(ctx, `SELECT id FROM providers WHERE id = $1 AND deleted_at IS NULL FOR KEY SHARE`, id).Scan(&existing)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.ErrNotFound
	}
	return err
}

func (r *ProviderRepository) ListModels(ctx context.Context, providerID *uuid.UUID, modelType string) ([]provider.Model, error) {
	rows, err := r.db.Pool.Query(ctx, `
		SELECT id, provider_id, model_id, display_name, model_type,
		       max_input_tokens, max_output_tokens, embedding_dimensions,
		       supports_reasoning, supports_vision, default_reasoning_effort,
		       is_default, enabled, sort_order, created_at, updated_at
		FROM provider_models
		WHERE deleted_at IS NULL AND ($1::uuid IS NULL OR provider_id = $1)
		  AND ($2 = '' OR model_type = $2)
		ORDER BY is_default DESC, sort_order ASC, created_at ASC
	`, providerID, modelType)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]provider.Model, 0)
	for rows.Next() {
		m, scanErr := r.scanModel(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func (r *ProviderRepository) GetModel(ctx context.Context, id uuid.UUID) (provider.Model, error) {
	return r.scanModel(r.db.Pool.QueryRow(ctx, `
		SELECT id, provider_id, model_id, display_name, model_type,
		       max_input_tokens, max_output_tokens, embedding_dimensions,
		       supports_reasoning, supports_vision, default_reasoning_effort,
		       is_default, enabled, sort_order, created_at, updated_at
		FROM provider_models
		WHERE id = $1 AND deleted_at IS NULL
	`, id))
}

func (r *ProviderRepository) CreateModel(ctx context.Context, m provider.Model) (provider.Model, error) {
	tx, err := r.db.Pool.Begin(ctx)
	if err != nil {
		return provider.Model{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if err := lockActiveProvider(ctx, tx, m.ProviderID); err != nil {
		return provider.Model{}, err
	}

	if m.IsDefault {
		if _, err := tx.Exec(ctx, `UPDATE provider_models SET is_default = FALSE, updated_at = $2 WHERE deleted_at IS NULL AND model_type = $1 AND is_default = TRUE`, m.ModelType, m.UpdatedAt); err != nil {
			return provider.Model{}, err
		}
	}

	out, err := r.scanModel(tx.QueryRow(ctx, `
		INSERT INTO provider_models (
			id, provider_id, model_id, display_name, model_type,
			max_input_tokens, max_output_tokens, embedding_dimensions,
			supports_reasoning, supports_vision, default_reasoning_effort,
			is_default, enabled, sort_order, created_at, updated_at
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16)
		RETURNING id, provider_id, model_id, display_name, model_type,
		          max_input_tokens, max_output_tokens, embedding_dimensions,
		          supports_reasoning, supports_vision, default_reasoning_effort,
		          is_default, enabled, sort_order, created_at, updated_at
	`, m.ID, m.ProviderID, m.ModelID, m.DisplayName, m.ModelType,
		m.MaxInputTokens, m.MaxOutputTokens, m.EmbeddingDimensions,
		m.SupportsReasoning, m.SupportsVision, string(m.DefaultReasoningEffort),
		m.IsDefault, m.Enabled, m.SortOrder, m.CreatedAt, m.UpdatedAt))
	if err != nil {
		if isPGUniqueViolation(err) {
			return provider.Model{}, domain.ErrConflict
		}
		return provider.Model{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return provider.Model{}, err
	}
	return out, nil
}

func (r *ProviderRepository) UpdateModel(ctx context.Context, m provider.Model) (provider.Model, error) {
	tx, err := r.db.Pool.Begin(ctx)
	if err != nil {
		return provider.Model{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if err := lockActiveProvider(ctx, tx, m.ProviderID); err != nil {
		return provider.Model{}, err
	}

	if m.IsDefault {
		if _, err := tx.Exec(ctx, `UPDATE provider_models SET is_default = FALSE, updated_at = $3 WHERE deleted_at IS NULL AND model_type = $1 AND id <> $2 AND is_default = TRUE`, m.ModelType, m.ID, m.UpdatedAt); err != nil {
			return provider.Model{}, err
		}
	}

	out, err := r.scanModel(tx.QueryRow(ctx, `
		UPDATE provider_models
		SET provider_id = $2, model_id = $3, display_name = $4, model_type = $5,
		    max_input_tokens = $6, max_output_tokens = $7, embedding_dimensions = $8,
		    supports_reasoning = $9, supports_vision = $10, default_reasoning_effort = $11,
		    is_default = $12, enabled = $13, sort_order = $14, updated_at = $15
		WHERE id = $1 AND deleted_at IS NULL
		RETURNING id, provider_id, model_id, display_name, model_type,
		          max_input_tokens, max_output_tokens, embedding_dimensions,
		          supports_reasoning, supports_vision, default_reasoning_effort,
		          is_default, enabled, sort_order, created_at, updated_at
	`, m.ID, m.ProviderID, m.ModelID, m.DisplayName, m.ModelType,
		m.MaxInputTokens, m.MaxOutputTokens, m.EmbeddingDimensions,
		m.SupportsReasoning, m.SupportsVision, string(m.DefaultReasoningEffort),
		m.IsDefault, m.Enabled, m.SortOrder, m.UpdatedAt))
	if err != nil {
		if isPGUniqueViolation(err) {
			return provider.Model{}, domain.ErrConflict
		}
		return provider.Model{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return provider.Model{}, err
	}
	return out, nil
}

func (r *ProviderRepository) DeleteModel(ctx context.Context, id uuid.UUID) error {
	tag, err := r.db.Pool.Exec(ctx, `UPDATE provider_models SET deleted_at = COALESCE(deleted_at, now()) WHERE id = $1`, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (r *ProviderRepository) scanProvider(row rowScanner) (provider.Provider, error) {
	var (
		p        provider.Provider
		extraRaw []byte
	)
	err := row.Scan(
		&p.ID, &p.Name, &p.Category, &p.Driver, &p.BaseURL,
		&p.APIKeyEnc, &p.APIKeyHint, &extraRaw,
		&p.IsDefault, &p.Enabled, &p.CreatedAt, &p.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return provider.Provider{}, domain.ErrNotFound
	}
	if err != nil {
		return provider.Provider{}, err
	}
	p.HasAPIKey = len(p.APIKeyEnc) > 0
	p.ExtraConfig = provider.UnmarshalExtraConfig(extraRaw)
	return p, nil
}

func (r *ProviderRepository) scanModel(row rowScanner) (provider.Model, error) {
	var (
		m      provider.Model
		effort string
	)
	err := row.Scan(
		&m.ID, &m.ProviderID, &m.ModelID, &m.DisplayName, &m.ModelType,
		&m.MaxInputTokens, &m.MaxOutputTokens, &m.EmbeddingDimensions,
		&m.SupportsReasoning, &m.SupportsVision, &effort,
		&m.IsDefault, &m.Enabled, &m.SortOrder, &m.CreatedAt, &m.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return provider.Model{}, domain.ErrNotFound
	}
	if err != nil {
		return provider.Model{}, err
	}
	m.DefaultReasoningEffort = domain.ReasoningEffort(effort)
	return m, nil
}

func isPGUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}
