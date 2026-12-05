package postgres

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/AspirinMX/yuki/internal/core/domain"
	"github.com/AspirinMX/yuki/internal/core/memory/archive"
	"github.com/AspirinMX/yuki/internal/core/memory/search"
)

// ArchiveRepository implements archive.Repository backed by PostgreSQL with atomic Outbox emission.
type ArchiveRepository struct {
	db *DB
}

func NewArchiveRepository(db *DB) *ArchiveRepository {
	return &ArchiveRepository{db: db}
}

func (r *ArchiveRepository) FindByChecksum(ctx context.Context, userID, assistantID uuid.UUID, sourceType, checksum string) (archive.Document, bool, error) {
	var d archive.Document
	err := r.db.Pool.QueryRow(ctx, `
		SELECT id, user_id, assistant_id, scope, source_type, asset_id, title, source_url,
		       seq_start, seq_end, checksum, chunk_count, ingest_status, error_message, metadata, created_at, updated_at
		FROM archive_documents
		WHERE user_id = $1 AND assistant_id = $2 AND deleted_at IS NULL AND source_type = $3 AND checksum = $4
	`, userID, assistantID, sourceType, checksum).Scan(
		&d.ID, &d.UserID, &d.AssistantID, &d.Scope, &d.SourceType, &d.AssetID, &d.Title, &d.SourceURL,
		&d.SeqStart, &d.SeqEnd, &d.Checksum, &d.ChunkCount, &d.IngestStatus, &d.ErrorMessage, &d.Metadata, &d.CreatedAt, &d.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return archive.Document{}, false, nil
	}
	if err != nil {
		return archive.Document{}, false, err
	}
	return d, true, nil
}

func (r *ArchiveRepository) CreateDocumentWithChunksAndOutbox(ctx context.Context, doc archive.Document, chunks []archive.Chunk, events []search.OutboxEvent) (archive.Document, error) {
	var out archive.Document
	err := r.db.WithTx(ctx, func(tx pgx.Tx) error {
		if err := lockActiveAssistant(ctx, tx, doc.UserID, doc.AssistantID); err != nil {
			return err
		}
		err := tx.QueryRow(ctx, `
			INSERT INTO archive_documents (
				id, user_id, assistant_id, scope, source_type, asset_id, title, source_url,
				seq_start, seq_end, checksum, chunk_count, ingest_status, error_message, metadata, created_at, updated_at
			)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17)
			RETURNING id, user_id, assistant_id, scope, source_type, asset_id, title, source_url,
			          seq_start, seq_end, checksum, chunk_count, ingest_status, error_message, metadata, created_at, updated_at
		`, doc.ID, doc.UserID, doc.AssistantID, doc.Scope, doc.SourceType, doc.AssetID, doc.Title, doc.SourceURL,
			doc.SeqStart, doc.SeqEnd, doc.Checksum, doc.ChunkCount, doc.IngestStatus, doc.ErrorMessage, doc.Metadata, doc.CreatedAt, doc.UpdatedAt).
			Scan(&out.ID, &out.UserID, &out.AssistantID, &out.Scope, &out.SourceType, &out.AssetID, &out.Title, &out.SourceURL,
				&out.SeqStart, &out.SeqEnd, &out.Checksum, &out.ChunkCount, &out.IngestStatus, &out.ErrorMessage, &out.Metadata, &out.CreatedAt, &out.UpdatedAt)
		if err != nil {
			return err
		}

		for _, ch := range chunks {
			if _, err := tx.Exec(ctx, `
				INSERT INTO archive_chunks (id, user_id, doc_id, assistant_id, scope, chunk_index, content, token_count, metadata, created_at)
				VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)
			`, ch.ID, ch.UserID, ch.DocID, ch.AssistantID, ch.Scope, ch.ChunkIndex, ch.Content, ch.TokenCount, ch.Metadata, ch.CreatedAt); err != nil {
				return err
			}
		}

		for _, ev := range events {
			if err := insertOutboxTx(ctx, tx, "archive_chunk", ev); err != nil {
				return err
			}
		}
		return nil
	})
	return out, err
}

func (r *ArchiveRepository) GetDocument(ctx context.Context, userID, docID uuid.UUID) (archive.Document, error) {
	var d archive.Document
	err := r.db.Pool.QueryRow(ctx, `
		SELECT id, user_id, assistant_id, scope, source_type, asset_id, title, source_url,
		       seq_start, seq_end, checksum, chunk_count, ingest_status, error_message, metadata, created_at, updated_at
		FROM archive_documents
		WHERE id = $1 AND user_id = $2 AND deleted_at IS NULL
	`, docID, userID).Scan(
		&d.ID, &d.UserID, &d.AssistantID, &d.Scope, &d.SourceType, &d.AssetID, &d.Title, &d.SourceURL,
		&d.SeqStart, &d.SeqEnd, &d.Checksum, &d.ChunkCount, &d.IngestStatus, &d.ErrorMessage, &d.Metadata, &d.CreatedAt, &d.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return archive.Document{}, domain.ErrNotFound
	}
	return d, err
}

func (r *ArchiveRepository) ListDocuments(ctx context.Context, f archive.ListDocumentsFilter) ([]archive.Document, error) {
	rows, err := r.db.Pool.Query(ctx, `
		SELECT id, user_id, assistant_id, scope, source_type, asset_id, title, source_url,
		       seq_start, seq_end, checksum, chunk_count, ingest_status, error_message, metadata, created_at, updated_at
		FROM archive_documents
		WHERE user_id = $1 AND deleted_at IS NULL AND (assistant_id = $2 OR scope = 'user_vault')
		  AND ($3 = '' OR source_type = $3)
		ORDER BY created_at DESC
		LIMIT $4 OFFSET $5
	`, f.UserID, f.AssistantID, f.SourceType, f.Limit, f.Offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]archive.Document, 0)
	for rows.Next() {
		var d archive.Document
		if err := rows.Scan(&d.ID, &d.UserID, &d.AssistantID, &d.Scope, &d.SourceType, &d.AssetID, &d.Title, &d.SourceURL,
			&d.SeqStart, &d.SeqEnd, &d.Checksum, &d.ChunkCount, &d.IngestStatus, &d.ErrorMessage, &d.Metadata, &d.CreatedAt, &d.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

func (r *ArchiveRepository) DeleteDocumentWithOutbox(ctx context.Context, userID, assistantID, docID uuid.UUID, ev search.OutboxEvent) error {
	return r.db.WithTx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `
			UPDATE archive_documents SET deleted_at = $4
			WHERE id = $1 AND user_id = $2 AND assistant_id = $3 AND deleted_at IS NULL
		`, docID, userID, assistantID, ev.UpdatedAt)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			var exists bool
			err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM archive_documents WHERE id = $1 AND user_id = $2 AND assistant_id = $3)`, docID, userID, assistantID).Scan(&exists)
			if err != nil {
				return err
			}
			if !exists {
				return domain.ErrNotFound
			}
			return nil
		}
		if err := insertMemoryTombstones(ctx, tx, userID, assistantID, &docID, ev.UpdatedAt); err != nil {
			return err
		}
		return insertOutboxTx(ctx, tx, "archive_doc", ev)
	})
}

func (r *ArchiveRepository) GetChunksByIDs(ctx context.Context, userID uuid.UUID, chunkIDs []uuid.UUID) ([]archive.Chunk, map[uuid.UUID]archive.Document, error) {
	if len(chunkIDs) == 0 {
		return nil, nil, nil
	}
	rows, err := r.db.Pool.Query(ctx, `
		SELECT c.id, c.user_id, c.doc_id, c.assistant_id, c.scope, c.chunk_index, c.content, c.token_count, c.metadata, c.created_at,
		       d.id, d.user_id, d.assistant_id, d.scope, d.source_type, d.asset_id, d.title, d.source_url,
		       d.seq_start, d.seq_end, d.checksum, d.chunk_count, d.ingest_status, d.error_message, d.metadata, d.created_at, d.updated_at
		FROM archive_chunks c
		JOIN archive_documents d ON d.id = c.doc_id AND d.deleted_at IS NULL
		WHERE c.user_id = $1 AND c.id = ANY($2)
	`, userID, chunkIDs)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()

	chunks := make([]archive.Chunk, 0)
	docs := make(map[uuid.UUID]archive.Document)
	for rows.Next() {
		var c archive.Chunk
		var d archive.Document
		if err := rows.Scan(
			&c.ID, &c.UserID, &c.DocID, &c.AssistantID, &c.Scope, &c.ChunkIndex, &c.Content, &c.TokenCount, &c.Metadata, &c.CreatedAt,
			&d.ID, &d.UserID, &d.AssistantID, &d.Scope, &d.SourceType, &d.AssetID, &d.Title, &d.SourceURL,
			&d.SeqStart, &d.SeqEnd, &d.Checksum, &d.ChunkCount, &d.IngestStatus, &d.ErrorMessage, &d.Metadata, &d.CreatedAt, &d.UpdatedAt,
		); err != nil {
			return nil, nil, err
		}
		chunks = append(chunks, c)
		docs[d.ID] = d
	}
	return chunks, docs, rows.Err()
}

func (r *ArchiveRepository) GetNeighborChunks(ctx context.Context, userID uuid.UUID, pairs []archive.DocChunkIndex) ([]archive.Chunk, error) {
	if len(pairs) == 0 {
		return nil, nil
	}
	docIDs := make([]uuid.UUID, 0, len(pairs))
	indices := make([]int, 0, len(pairs))
	for _, p := range pairs {
		docIDs = append(docIDs, p.DocID)
		indices = append(indices, p.ChunkIndex)
	}
	rows, err := r.db.Pool.Query(ctx, `
		SELECT c.id, c.user_id, c.doc_id, c.assistant_id, c.scope, c.chunk_index, c.content, c.token_count, c.metadata, c.created_at
		FROM archive_chunks c
		JOIN archive_documents d ON d.id = c.doc_id AND d.deleted_at IS NULL
		JOIN unnest($2::uuid[], $3::int[]) AS req(doc_id, chunk_index)
		  ON c.doc_id = req.doc_id AND c.chunk_index = req.chunk_index
		WHERE c.user_id = $1
		ORDER BY c.doc_id, c.chunk_index ASC
	`, userID, docIDs, indices)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]archive.Chunk, 0)
	for rows.Next() {
		var c archive.Chunk
		if err := rows.Scan(&c.ID, &c.UserID, &c.DocID, &c.AssistantID, &c.Scope, &c.ChunkIndex, &c.Content, &c.TokenCount, &c.Metadata, &c.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (r *ArchiveRepository) GetArchivedUntilSeq(ctx context.Context, userID, assistantID uuid.UUID) (int64, error) {
	var seq int64
	err := r.db.Pool.QueryRow(ctx, `
		SELECT archived_until_seq FROM assistants WHERE id = $1 AND user_id = $2 AND deleted_at IS NULL
	`, assistantID, userID).Scan(&seq)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, domain.ErrNotFound
	}
	return seq, err
}

func (r *ArchiveRepository) AdvanceArchivedUntilSeq(ctx context.Context, userID, assistantID uuid.UUID, newSeq int64) error {
	_, err := r.db.Pool.Exec(ctx, `
		UPDATE assistants
		SET archived_until_seq = GREATEST(archived_until_seq, $3), updated_at = now()
		WHERE id = $1 AND user_id = $2 AND deleted_at IS NULL
	`, assistantID, userID, newSeq)
	return err
}

func (r *ArchiveRepository) FallbackSearch(ctx context.Context, in archive.SearchInput) ([]archive.Chunk, map[uuid.UUID]archive.Document, error) {
	pattern := "%" + in.Query + "%"
	rows, err := r.db.Pool.Query(ctx, `
		SELECT c.id, c.user_id, c.doc_id, c.assistant_id, c.scope, c.chunk_index, c.content, c.token_count, c.metadata, c.created_at,
		       d.id, d.user_id, d.assistant_id, d.scope, d.source_type, d.asset_id, d.title, d.source_url,
		       d.seq_start, d.seq_end, d.checksum, d.chunk_count, d.ingest_status, d.error_message, d.metadata, d.created_at, d.updated_at
		FROM archive_chunks c
		JOIN archive_documents d ON d.id = c.doc_id AND d.deleted_at IS NULL
		WHERE c.user_id = $1
		  AND (c.assistant_id = $2 OR c.scope = 'user_vault')
		  AND ($3 = '' OR d.source_type = $3)
		  AND (c.content ILIKE $4 OR d.title ILIKE $4)
		ORDER BY c.created_at DESC
		LIMIT $5
	`, in.UserID, in.AssistantID, in.SourceType, pattern, in.TopK)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	chunks := make([]archive.Chunk, 0)
	docs := make(map[uuid.UUID]archive.Document)
	for rows.Next() {
		var c archive.Chunk
		var d archive.Document
		if err := rows.Scan(
			&c.ID, &c.UserID, &c.DocID, &c.AssistantID, &c.Scope, &c.ChunkIndex, &c.Content, &c.TokenCount, &c.Metadata, &c.CreatedAt,
			&d.ID, &d.UserID, &d.AssistantID, &d.Scope, &d.SourceType, &d.AssetID, &d.Title, &d.SourceURL,
			&d.SeqStart, &d.SeqEnd, &d.Checksum, &d.ChunkCount, &d.IngestStatus, &d.ErrorMessage, &d.Metadata, &d.CreatedAt, &d.UpdatedAt,
		); err != nil {
			return nil, nil, err
		}
		chunks = append(chunks, c)
		docs[d.ID] = d
	}
	return chunks, docs, rows.Err()
}

// ScanChunksForReindex streams archive chunks as OutboxEvents for `cmd/indexer --reindex`.
func (r *ArchiveRepository) ScanChunksForReindex(ctx context.Context, userID *uuid.UUID, batchSize int, emit func([]search.OutboxEvent) error) error {
	if batchSize <= 0 {
		batchSize = 64
	}
	var (
		rows pgx.Rows
		err  error
	)
	baseSQL := `
		SELECT c.id, c.user_id, c.doc_id, c.assistant_id, c.scope, c.chunk_index, c.content, c.token_count, c.created_at,
		       d.source_type, d.asset_id, d.title, d.source_url, d.seq_start, d.seq_end
		FROM archive_chunks c
		JOIN archive_documents d ON d.id = c.doc_id AND d.deleted_at IS NULL
	`
	if userID != nil {
		rows, err = r.db.Pool.Query(ctx, baseSQL+` WHERE c.user_id = $1 ORDER BY c.created_at ASC`, *userID)
	} else {
		rows, err = r.db.Pool.Query(ctx, baseSQL+` ORDER BY c.user_id, c.created_at ASC`)
	}
	if err != nil {
		return err
	}
	defer rows.Close()

	batch := make([]search.OutboxEvent, 0, batchSize)
	for rows.Next() {
		var (
			ev    search.OutboxEvent
			docID uuid.UUID
		)
		if err := rows.Scan(
			&ev.ID, &ev.UserID, &docID, &ev.AssistantID, &ev.Scope, &ev.ChunkIndex, &ev.Content, &ev.TokenCount, &ev.CreatedAt,
			&ev.SourceType, &ev.AssetID, &ev.Title, &ev.SourceURL, &ev.SeqStart, &ev.SeqEnd,
		); err != nil {
			return err
		}
		ev.EventID = uuid.New()
		ev.EventType = search.EventArchiveChunkUpsert
		ev.DocID = &docID
		ev.IsActive = true
		ev.UpdatedAt = ev.CreatedAt
		batch = append(batch, ev)
		if len(batch) >= batchSize {
			if err := emit(batch); err != nil {
				return err
			}
			batch = batch[:0]
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if len(batch) > 0 {
		return emit(batch)
	}
	return nil
}
