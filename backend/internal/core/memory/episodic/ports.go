package episodic

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/AspirinMX/yuki/internal/core/memory/search"
)

// Repository abstracts authoritative PostgreSQL persistence + Transactional Outbox emission.
type Repository interface {
	CreateWithOutbox(ctx context.Context, mem Memory, outbox search.OutboxEvent) (Memory, error)
	SupersedeWithOutbox(ctx context.Context, oldID uuid.UUID, newMem Memory, oldPatchEvent, newUpsertEvent search.OutboxEvent) (Memory, error)
	UpdateWithOutbox(ctx context.Context, userID, assistantID, memoryID uuid.UUID, content *string, tags []string, hasTags bool, updatedAt time.Time, event search.OutboxEvent) (Memory, error)
	InvalidateWithOutbox(ctx context.Context, userID, assistantID, memoryID uuid.UUID, validTo time.Time, event search.OutboxEvent) (Memory, error)
	DeleteWithOutbox(ctx context.Context, userID, assistantID, memoryID uuid.UUID, event search.OutboxEvent) error
	GetByIDs(ctx context.Context, userID uuid.UUID, ids []uuid.UUID) ([]Memory, error)
	List(ctx context.Context, filter ListFilter) ([]Memory, error)
	ListTopTags(ctx context.Context, userID, assistantID uuid.UUID, limit int) ([]TagCount, error)
	FallbackSearch(ctx context.Context, in SearchInput) ([]Memory, error)
}

// SearchQuery carries normalized ES retrieval parameters routed strictly by UserID.
type SearchQuery struct {
	UserID            uuid.UUID
	AssistantID       uuid.UUID
	QueryText         string
	QueryVector       []float32
	Scope             string
	IncludeHistorical bool
	TimeFrom          *time.Time
	TimeTo            *time.Time
	CandidateLimit    int
}

// SearchIndex abstracts Elasticsearch v8 hybrid retrieval (BM25 + 512d kNN routed by user_id).
type SearchIndex interface {
	SearchEpisodic(ctx context.Context, q SearchQuery) (bm25Hits []search.RankedHit, vecHits []search.RankedHit, err error)
}
