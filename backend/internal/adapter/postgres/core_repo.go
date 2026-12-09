package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/AspirinMX/yuki/internal/core/domain"
	"github.com/AspirinMX/yuki/internal/core/memory/core"
)

// CoreMemoryRepository implements core.Repository backed by PostgreSQL.
type CoreMemoryRepository struct {
	db *DB
}

func NewCoreMemoryRepository(db *DB) *CoreMemoryRepository {
	return &CoreMemoryRepository{db: db}
}

func (r *CoreMemoryRepository) GetTree(ctx context.Context, userID, assistantID uuid.UUID) (core.Tree, error) {
	var latestRev int64
	err := r.db.Pool.QueryRow(ctx, `
		SELECT core_memory_rev FROM assistants WHERE id = $1 AND user_id = $2 AND deleted_at IS NULL
	`, assistantID, userID).Scan(&latestRev)
	if errors.Is(err, pgx.ErrNoRows) {
		return core.Tree{}, domain.ErrNotFound
	}
	if err != nil {
		return core.Tree{}, err
	}

	secRows, err := r.db.Pool.Query(ctx, `
		SELECT id, user_id, assistant_id, slug, title, description, sort_order, created_at, updated_at
		FROM core_memory_sections
		WHERE user_id = $1 AND assistant_id = $2 AND deleted_at IS NULL
		ORDER BY sort_order ASC, created_at ASC
	`, userID, assistantID)
	if err != nil {
		return core.Tree{}, err
	}
	defer secRows.Close()

	sections := make([]core.Section, 0)
	secIdx := make(map[uuid.UUID]int)
	for secRows.Next() {
		var s core.Section
		if err := secRows.Scan(&s.ID, &s.UserID, &s.AssistantID, &s.Slug, &s.Title, &s.Description, &s.SortOrder, &s.CreatedAt, &s.UpdatedAt); err != nil {
			return core.Tree{}, err
		}
		secIdx[s.ID] = len(sections)
		sections = append(sections, s)
	}
	if err := secRows.Err(); err != nil {
		return core.Tree{}, err
	}

	entRows, err := r.db.Pool.Query(ctx, `
		SELECT id, user_id, assistant_id, section_id, entry_key, content, current_rev, is_deleted, updated_by, created_at, updated_at
		FROM core_memory_entries
		WHERE user_id = $1 AND assistant_id = $2 AND NOT is_deleted
		ORDER BY created_at ASC
	`, userID, assistantID)
	if err != nil {
		return core.Tree{}, err
	}
	defer entRows.Close()
	for entRows.Next() {
		var e core.Entry
		if err := entRows.Scan(&e.ID, &e.UserID, &e.AssistantID, &e.SectionID, &e.EntryKey, &e.Content, &e.CurrentRev, &e.IsDeleted, &e.UpdatedBy, &e.CreatedAt, &e.UpdatedAt); err != nil {
			return core.Tree{}, err
		}
		if idx, ok := secIdx[e.SectionID]; ok {
			e.SectionSlug = sections[idx].Slug
			sections[idx].Entries = append(sections[idx].Entries, e)
		}
	}
	return core.Tree{
		AssistantID: assistantID,
		LatestRev:   latestRev,
		Sections:    sections,
	}, entRows.Err()
}

func (r *CoreMemoryRepository) bumpRevTx(ctx context.Context, tx pgx.Tx, userID, assistantID uuid.UUID) (int64, error) {
	var rev int64
	err := tx.QueryRow(ctx, `
		UPDATE assistants SET core_memory_rev = core_memory_rev + 1, updated_at = now()
		WHERE id = $1 AND user_id = $2 AND deleted_at IS NULL
		RETURNING core_memory_rev
	`, assistantID, userID).Scan(&rev)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, domain.ErrNotFound
	}
	return rev, err
}

func (r *CoreMemoryRepository) CreateSection(ctx context.Context, sec core.Section, originRunID *uuid.UUID, originStep *int, updatedBy string) (core.Section, int64, error) {
	var out core.Section
	var rev int64
	err := r.db.WithTx(ctx, func(tx pgx.Tx) error {
		var err error
		rev, err = r.bumpRevTx(ctx, tx, sec.UserID, sec.AssistantID)
		if err != nil {
			return err
		}
		err = tx.QueryRow(ctx, `
			INSERT INTO core_memory_sections (id, user_id, assistant_id, slug, title, description, sort_order, created_at, updated_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
			RETURNING id, user_id, assistant_id, slug, title, description, sort_order, created_at, updated_at
		`, sec.ID, sec.UserID, sec.AssistantID, sec.Slug, sec.Title, sec.Description, sec.SortOrder, sec.CreatedAt, sec.UpdatedAt).
			Scan(&out.ID, &out.UserID, &out.AssistantID, &out.Slug, &out.Title, &out.Description, &out.SortOrder, &out.CreatedAt, &out.UpdatedAt)
		if err != nil {
			var pgErr *pgconn.PgError
			if errors.As(err, &pgErr) && pgErr.Code == "23505" {
				return domain.ErrConflict
			}
			return err
		}
		_, err = tx.Exec(ctx, `
			INSERT INTO core_memory_changelog (assistant_id, rev, user_id, section_slug, section_title, op, origin_run_id, origin_step, updated_by)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
		`, out.AssistantID, rev, out.UserID, out.Slug, out.Title, core.OpSectionCreated, originRunID, originStep, updatedBy)
		return err
	})
	return out, rev, err
}

func (r *CoreMemoryRepository) UpdateSection(ctx context.Context, userID, assistantID, sectionID uuid.UUID, title, description *string, sortOrder *int, updatedBy string) (core.Section, int64, error) {
	var out core.Section
	var rev int64
	err := r.db.WithTx(ctx, func(tx pgx.Tx) error {
		var err error
		rev, err = r.bumpRevTx(ctx, tx, userID, assistantID)
		if err != nil {
			return err
		}
		err = tx.QueryRow(ctx, `
			UPDATE core_memory_sections
			SET title = COALESCE($4, title),
			    description = COALESCE($5, description),
			    sort_order = COALESCE($6, sort_order),
			    updated_at = now()
			WHERE id = $1 AND user_id = $2 AND assistant_id = $3 AND deleted_at IS NULL
			RETURNING id, user_id, assistant_id, slug, title, description, sort_order, created_at, updated_at
		`, sectionID, userID, assistantID, title, description, sortOrder).
			Scan(&out.ID, &out.UserID, &out.AssistantID, &out.Slug, &out.Title, &out.Description, &out.SortOrder, &out.CreatedAt, &out.UpdatedAt)
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.ErrNotFound
		}
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `
			INSERT INTO core_memory_changelog (assistant_id, rev, user_id, section_slug, section_title, op, updated_by)
			VALUES ($1, $2, $3, $4, $5, $6, $7)
		`, assistantID, rev, userID, out.Slug, out.Title, core.OpSectionUpdated, updatedBy)
		return err
	})
	return out, rev, err
}

func (r *CoreMemoryRepository) DeleteSection(ctx context.Context, userID, assistantID, sectionID uuid.UUID, updatedBy string) (int64, error) {
	var rev int64
	err := r.db.WithTx(ctx, func(tx pgx.Tx) error {
		if err := lockActiveAssistant(ctx, tx, userID, assistantID); err != nil {
			return err
		}
		var slug, title string
		var deleted bool
		err := tx.QueryRow(ctx, `
   SELECT slug, title, deleted_at IS NOT NULL FROM core_memory_sections
   WHERE id = $1 AND user_id = $2 AND assistant_id = $3
  `, sectionID, userID, assistantID).Scan(&slug, &title, &deleted)
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.ErrNotFound
		}
		if err != nil || deleted {
			return err
		}
		rev, err = r.bumpRevTx(ctx, tx, userID, assistantID)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
   UPDATE core_memory_sections SET deleted_at = now(), updated_at = now() WHERE id = $1
  `, sectionID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
   UPDATE core_memory_entries SET is_deleted = TRUE, current_rev = $2, updated_at = now(), updated_by = $3
   WHERE section_id = $1 AND NOT is_deleted
  `, sectionID, rev, updatedBy); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `
			INSERT INTO core_memory_changelog (assistant_id, rev, user_id, section_slug, section_title, op, updated_by)
			VALUES ($1, $2, $3, $4, $5, $6, $7)
		`, assistantID, rev, userID, slug, title, core.OpSectionDeleted, updatedBy)
		return err
	})
	return rev, err
}

func (r *CoreMemoryRepository) AddEntry(ctx context.Context, userID, assistantID uuid.UUID, sectionSlug string, entry core.Entry, originRunID *uuid.UUID, originStep *int) (core.Entry, int64, error) {
	var out core.Entry
	var rev int64
	err := r.db.WithTx(ctx, func(tx pgx.Tx) error {
		if err := lockActiveAssistant(ctx, tx, userID, assistantID); err != nil {
			return err
		}
		var secID uuid.UUID
		var secTitle string
		err := tx.QueryRow(ctx, `
			SELECT id, title FROM core_memory_sections
			WHERE user_id = $1 AND assistant_id = $2 AND slug = $3 AND deleted_at IS NULL
		`, userID, assistantID, sectionSlug).Scan(&secID, &secTitle)
		if errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("%w: section %q", domain.ErrNotFound, sectionSlug)
		}
		if err != nil {
			return err
		}
		rev, err = r.bumpRevTx(ctx, tx, userID, assistantID)
		if err != nil {
			return err
		}
		err = tx.QueryRow(ctx, `
			INSERT INTO core_memory_entries (id, user_id, assistant_id, section_id, entry_key, content, current_rev, is_deleted, updated_by, created_at, updated_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, FALSE, $8, $9, $10)
			ON CONFLICT (section_id, entry_key) WHERE NOT is_deleted DO UPDATE
			SET content = EXCLUDED.content, current_rev = EXCLUDED.current_rev, updated_by = EXCLUDED.updated_by, updated_at = now()
			RETURNING id, user_id, assistant_id, section_id, entry_key, content, current_rev, is_deleted, updated_by, created_at, updated_at
		`, entry.ID, userID, assistantID, secID, entry.EntryKey, entry.Content, rev, entry.UpdatedBy, entry.CreatedAt, entry.UpdatedAt).
			Scan(&out.ID, &out.UserID, &out.AssistantID, &out.SectionID, &out.EntryKey, &out.Content, &out.CurrentRev, &out.IsDeleted, &out.UpdatedBy, &out.CreatedAt, &out.UpdatedAt)
		if err != nil {
			return err
		}
		out.SectionSlug = sectionSlug
		_, err = tx.Exec(ctx, `
			INSERT INTO core_memory_changelog (assistant_id, rev, user_id, section_slug, section_title, entry_id, entry_key, op, new_content, origin_run_id, origin_step, updated_by)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)
		`, assistantID, rev, userID, sectionSlug, secTitle, out.ID, out.EntryKey, core.OpEntryAdded, out.Content, originRunID, originStep, out.UpdatedBy)
		return err
	})
	return out, rev, err
}

func (r *CoreMemoryRepository) UpdateEntry(ctx context.Context, userID, assistantID, entryID uuid.UUID, content string, originRunID *uuid.UUID, originStep *int, updatedBy string) (core.Entry, int64, error) {
	var out core.Entry
	var rev int64
	err := r.db.WithTx(ctx, func(tx pgx.Tx) error {
		if err := lockActiveAssistant(ctx, tx, userID, assistantID); err != nil {
			return err
		}
		var secSlug, secTitle string
		err := tx.QueryRow(ctx, `
			SELECT s.slug, s.title
			FROM core_memory_entries e
			JOIN core_memory_sections s ON s.id = e.section_id
			WHERE e.id = $1 AND e.user_id = $2 AND e.assistant_id = $3 AND NOT e.is_deleted AND s.deleted_at IS NULL
		`, entryID, userID, assistantID).Scan(&secSlug, &secTitle)
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.ErrNotFound
		}
		if err != nil {
			return err
		}
		rev, err = r.bumpRevTx(ctx, tx, userID, assistantID)
		if err != nil {
			return err
		}
		err = tx.QueryRow(ctx, `
			UPDATE core_memory_entries
			SET content = $4, current_rev = $5, updated_by = $6, updated_at = now()
			WHERE id = $1 AND user_id = $2 AND assistant_id = $3
			RETURNING id, user_id, assistant_id, section_id, entry_key, content, current_rev, is_deleted, updated_by, created_at, updated_at
		`, entryID, userID, assistantID, content, rev, updatedBy).
			Scan(&out.ID, &out.UserID, &out.AssistantID, &out.SectionID, &out.EntryKey, &out.Content, &out.CurrentRev, &out.IsDeleted, &out.UpdatedBy, &out.CreatedAt, &out.UpdatedAt)
		if err != nil {
			return err
		}
		out.SectionSlug = secSlug
		_, err = tx.Exec(ctx, `
			INSERT INTO core_memory_changelog (assistant_id, rev, user_id, section_slug, section_title, entry_id, entry_key, op, new_content, origin_run_id, origin_step, updated_by)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)
		`, assistantID, rev, userID, secSlug, secTitle, out.ID, out.EntryKey, core.OpEntryUpdated, out.Content, originRunID, originStep, updatedBy)
		return err
	})
	return out, rev, err
}

func (r *CoreMemoryRepository) DeleteEntry(ctx context.Context, userID, assistantID, entryID uuid.UUID, originRunID *uuid.UUID, originStep *int, updatedBy string) (int64, error) {
	var rev int64
	err := r.db.WithTx(ctx, func(tx pgx.Tx) error {
		if err := lockActiveAssistant(ctx, tx, userID, assistantID); err != nil {
			return err
		}
		var secSlug, secTitle, entryKey string
		var deleted bool
		err := tx.QueryRow(ctx, `
			SELECT s.slug, s.title, e.entry_key, e.is_deleted
			FROM core_memory_entries e
			JOIN core_memory_sections s ON s.id = e.section_id
			WHERE e.id = $1 AND e.user_id = $2 AND e.assistant_id = $3
		`, entryID, userID, assistantID).Scan(&secSlug, &secTitle, &entryKey, &deleted)
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.ErrNotFound
		}
		if err != nil || deleted {
			return err
		}
		rev, err = r.bumpRevTx(ctx, tx, userID, assistantID)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE core_memory_entries
			SET is_deleted = TRUE, current_rev = $4, updated_by = $5, updated_at = now()
			WHERE id = $1 AND user_id = $2 AND assistant_id = $3
		`, entryID, userID, assistantID, rev, updatedBy); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `
			INSERT INTO core_memory_changelog (assistant_id, rev, user_id, section_slug, section_title, entry_id, entry_key, op, origin_run_id, origin_step, updated_by)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
		`, assistantID, rev, userID, secSlug, secTitle, entryID, entryKey, core.OpEntryDeleted, originRunID, originStep, updatedBy)
		return err
	})
	return rev, err
}

func (r *CoreMemoryRepository) ListChangelog(ctx context.Context, userID, assistantID uuid.UUID, afterRev int64, limit int) ([]core.ChangelogEntry, int64, error) {
	var latestRev int64
	err := r.db.Pool.QueryRow(ctx, `
		SELECT core_memory_rev FROM assistants WHERE id = $1 AND user_id = $2 AND deleted_at IS NULL
	`, assistantID, userID).Scan(&latestRev)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, 0, domain.ErrNotFound
	}
	if err != nil {
		return nil, 0, err
	}

	rows, err := r.db.Pool.Query(ctx, `
		SELECT c.assistant_id, c.rev, c.user_id, c.section_slug, c.section_title, c.entry_id, c.entry_key, c.op,
               CASE WHEN NOT e.is_deleted THEN c.new_content ELSE '' END, c.origin_run_id, c.origin_step, c.updated_by, c.created_at
        FROM core_memory_changelog c
        LEFT JOIN core_memory_entries e ON e.id = c.entry_id
        WHERE c.user_id = $1 AND c.assistant_id = $2 AND c.rev > $3
          AND EXISTS (SELECT 1 FROM assistants a WHERE a.id = c.assistant_id AND a.deleted_at IS NULL)
          AND (c.entry_id IS NULL OR NOT e.is_deleted OR c.op = $5)
		ORDER BY c.rev ASC
		LIMIT $4
	`, userID, assistantID, afterRev, limit, core.OpEntryDeleted)
	if err != nil {
		return nil, latestRev, err
	}
	defer rows.Close()
	var out []core.ChangelogEntry
	for rows.Next() {
		var c core.ChangelogEntry
		if err := rows.Scan(&c.AssistantID, &c.Rev, &c.UserID, &c.SectionSlug, &c.SectionTitle, &c.EntryID, &c.EntryKey, &c.Op, &c.NewContent, &c.OriginRunID, &c.OriginStep, &c.UpdatedBy, &c.CreatedAt); err != nil {
			return nil, latestRev, err
		}
		out = append(out, c)
	}
	return out, latestRev, rows.Err()
}
