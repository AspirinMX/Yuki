package summary

import (
	"context"
	"errors"
	"sort"
	"strings"

	"github.com/google/uuid"

	"github.com/AspirinMX/yuki/internal/core/domain"
	"github.com/AspirinMX/yuki/internal/core/memory/itemtext"
	"github.com/AspirinMX/yuki/internal/core/memory/search"
)

const (
	defaultSummaryLimit = 5
	maxSummaryLimit     = 10
	defaultDetailLimit  = 8
	maxDetailLimit      = 20
)

// Service exposes the two L3 retrieval stages. It never assembles L3 data into
// the prompt automatically; the agent calls the tools explicitly.
type Service struct {
	repo     Repository
	index    SearchIndex
	embedder search.Embedder
}

func NewService(repo Repository, index SearchIndex, embedder search.Embedder) *Service {
	return &Service{repo: repo, index: index, embedder: embedder}
}

func (s *Service) Coverage(ctx context.Context, userID, assistantID uuid.UUID) (Coverage, error) {
	if s == nil || s.repo == nil {
		return Coverage{}, domain.ValidationError("summary repository is not configured")
	}
	return s.repo.Coverage(ctx, userID, assistantID)
}

// SearchSummaries is stage one: locate closed epochs by their work-log chunks.
func (s *Service) SearchSummaries(ctx context.Context, in SearchInput) (SearchResult, error) {
	query := strings.TrimSpace(in.Query)
	if query == "" {
		return SearchResult{}, domain.ValidationError("query is required")
	}
	if in.TimeFrom != nil && in.TimeTo != nil && in.TimeFrom.After(*in.TimeTo) {
		return SearchResult{}, domain.ValidationError("time_from must not be after time_to")
	}
	limit := clampLimit(in.Limit, defaultSummaryLimit, maxSummaryLimit)
	coverage, err := s.repo.Coverage(ctx, in.UserID, in.AssistantID)
	if err != nil {
		return SearchResult{}, err
	}
	if s.index == nil {
		hits, err := s.repo.SearchSummariesFallback(ctx, SearchInput{
			UserID: in.UserID, AssistantID: in.AssistantID, Query: query,
			TimeFrom: in.TimeFrom, TimeTo: in.TimeTo, Limit: limit,
		})
		if err != nil {
			return SearchResult{}, err
		}
		if hits == nil {
			hits = []SummaryHit{}
		}
		if len(hits) > limit {
			hits = hits[:limit]
		}
		return SearchResult{Hits: hits, Coverage: coverage}, nil
	}

	var qVec []float32
	if s.embedder != nil {
		if vec, err := s.embedder.EmbedQuery(ctx, query); err == nil {
			qVec = vec
		}
	}
	bm25, vec, err := s.index.SearchSummaryChunks(ctx, SummarySearchQuery{
		UserID: in.UserID, AssistantID: in.AssistantID, QueryText: query, QueryVector: qVec,
		TimeFrom: in.TimeFrom, TimeTo: in.TimeTo, CandidateLimit: max(40, limit*6),
	})
	if err != nil {
		return SearchResult{}, err
	}
	fused := search.FuseNormalized(bm25, vec, search.DefaultBM25Weight, search.DefaultVectorWeight)
	if len(fused) == 0 {
		return SearchResult{Hits: []SummaryHit{}, Coverage: coverage}, nil
	}
	ids := make([]uuid.UUID, 0, len(fused))
	for _, f := range fused {
		ids = append(ids, f.ID)
	}
	chunks, summaries, err := s.repo.GetSummaryChunksByIDs(ctx, in.UserID, ids)
	if err != nil {
		return SearchResult{}, err
	}
	byChunk := make(map[uuid.UUID]Chunk, len(chunks))
	for _, c := range chunks {
		byChunk[c.ID] = c
	}
	type grouped struct {
		summary Summary
		chunks  []Chunk
		score   float64
	}
	groups := make(map[uuid.UUID]*grouped)
	for _, f := range fused {
		c, ok := byChunk[f.ID]
		if !ok {
			continue
		}
		sum, ok := summaries[c.SummaryID]
		if !ok || sum.Status != StatusReady {
			continue
		}
		g := groups[c.SummaryID]
		if g == nil {
			g = &grouped{summary: sum}
			groups[c.SummaryID] = g
		}
		g.chunks = append(g.chunks, c)
		if f.Score > g.score {
			g.score = f.Score
		}
	}
	hits := make([]SummaryHit, 0, len(groups))
	for _, g := range groups {
		hits = append(hits, SummaryHit{Summary: g.summary, Chunks: g.chunks, Score: g.score})
	}
	sort.Slice(hits, func(i, j int) bool {
		if hits[i].Score != hits[j].Score {
			return hits[i].Score > hits[j].Score
		}
		return hits[i].Summary.Epoch > hits[j].Summary.Epoch
	})
	if hits == nil {
		hits = []SummaryHit{}
	}
	if len(hits) > limit {
		hits = hits[:limit]
	}
	return SearchResult{Hits: hits, Coverage: coverage}, nil
}

// SearchDetails is stage two: keyword/structured retrieval inside exactly one
// closed epoch. Global and cross-epoch detail searches are rejected.
func (s *Service) SearchDetails(ctx context.Context, in DetailInput) (DetailResult, error) {
	if in.Epoch <= 0 {
		return DetailResult{}, domain.ValidationError("epoch is required")
	}
	query := strings.TrimSpace(in.Query)
	if query == "" {
		return DetailResult{}, domain.ValidationError("query is required")
	}
	limit := clampLimit(in.Limit, defaultDetailLimit, maxDetailLimit)
	coverage, err := s.repo.Coverage(ctx, in.UserID, in.AssistantID)
	if err != nil {
		return DetailResult{}, err
	}
	if in.Epoch >= coverage.CurrentEpoch {
		return DetailResult{}, domain.ValidationError("epoch %d is still open; use timeline_read for the current epoch", in.Epoch)
	}
	sum, err := s.repo.Get(ctx, in.UserID, in.AssistantID, in.Epoch)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return DetailResult{}, domain.ValidationError("epoch %d has no summary yet", in.Epoch)
		}
		return DetailResult{}, err
	}
	if sum.Status != StatusReady {
		return DetailResult{}, domain.ValidationError("epoch %d summary is %s, not searchable yet", in.Epoch, sum.Status)
	}
	var items []SourceItem
	scores := make(map[int64]float64)
	if s.index == nil {
		items, err = s.repo.SearchDetailsFallback(ctx, DetailInput{
			UserID: in.UserID, AssistantID: in.AssistantID, Epoch: in.Epoch, Query: query, Limit: limit,
		})
	} else {
		var hits []ContextHit
		hits, err = s.index.SearchContextItems(ctx, DetailSearchQuery{
			UserID: in.UserID, AssistantID: in.AssistantID, Epoch: in.Epoch,
			QueryText: query, CandidateLimit: max(40, limit*4),
		})
		if err == nil {
			for _, h := range hits {
				if h.Score > scores[h.ItemID] {
					scores[h.ItemID] = h.Score
				}
			}
			items, err = s.hydrateDetailItems(ctx, in, hits)
		}
	}
	if err != nil {
		return DetailResult{}, err
	}
	sort.SliceStable(items, func(i, j int) bool {
		return scores[items[i].ID] > scores[items[j].ID]
	})
	result := DetailResult{Epoch: in.Epoch, SummaryID: sum.ID, Items: []DetailItem{}, Coverage: coverage}
	for _, item := range items {
		if item.ItemType == "reasoning" {
			continue
		}
		content := strings.TrimSpace(item.SearchText)
		if content == "" {
			content = strings.TrimSpace(itemtext.SearchText(item.ItemType, item.Payload))
		}
		if content == "" {
			continue
		}
		result.Items = append(result.Items, DetailItem{
			ItemID: item.ID, ItemType: item.ItemType, StepNo: item.StepNo, Score: scores[item.ID],
			Content: content, TokenCount: item.TokenCount, CreatedAt: item.CreatedAt,
		})
		if len(result.Items) >= limit {
			break
		}
	}
	return result, nil
}

func (s *Service) hydrateDetailItems(ctx context.Context, in DetailInput, hits []ContextHit) ([]SourceItem, error) {
	if len(hits) == 0 {
		return nil, nil
	}
	ids := make([]int64, 0, len(hits))
	seen := make(map[int64]struct{}, len(hits))
	for _, h := range hits {
		if _, ok := seen[h.ItemID]; ok {
			continue
		}
		seen[h.ItemID] = struct{}{}
		ids = append(ids, h.ItemID)
	}
	return s.repo.GetItemsByIDs(ctx, in.UserID, in.AssistantID, in.Epoch, ids)
}

func clampLimit(value, fallback, maxValue int) int {
	if value <= 0 {
		return fallback
	}
	if value > maxValue {
		return maxValue
	}
	return value
}
