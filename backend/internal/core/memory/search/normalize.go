package search

import (
	"math"
	"sort"

	"github.com/google/uuid"
)

type dedupedHit struct {
	id        uuid.UUID
	score     float64
	origRank  int
	origIndex int
}

// NormalizeKeywordHits normalizes unbounded BM25 keyword scores ([0, +inf)) into [0, 1]
// using zero-anchored max normalization (score / maxScore).
//
// Properties:
//   - Preserves BM25's natural zero origin (unmatched = 0) and relative score ratios,
//     avoiding pure min-max collapsing a strong runner-up to 0 in small candidate sets.
//   - Sanitizes NaN, +/-Inf, and negative scores to 0; deduplicates repeated IDs by max score.
//   - Invariant to per-user shard corpus size and safe for empty, single-hit, or tied inputs.
func NormalizeKeywordHits(hits []RankedHit) []RankedHit {
	deduped := dedupeAndSanitize(hits)
	if len(deduped) == 0 {
		return nil
	}

	maxScore := 0.0
	for _, h := range deduped {
		if h.score > maxScore {
			maxScore = h.score
		}
	}

	out := make([]RankedHit, len(deduped))
	for i, h := range deduped {
		norm := 0.0
		if maxScore > 0 {
			norm = clamp01(h.score / maxScore)
		}
		out[i] = RankedHit{
			ID:    h.id,
			Score: norm,
			Rank:  h.origRank,
		}
	}
	sortNormalizedHits(out)
	return out
}

// NormalizeVectorHits normalizes dense kNN vector similarity scores into [0, 1].
//
// For Elasticsearch dense_vector cosine scores (_score = (1 + cos) / 2 in [0, 1]), this uses
// cosine-zero-anchored normalization with noise-floor protection:
//
//	shifted(s) = max(0, s - DefaultVectorFloor)
//	norm(s)    = shifted(s) / max(maxShifted, DefaultVectorMinSpan)
//
// Orthogonal or opposite vectors (score <= 0.5, i.e., cos <= 0) map to 0; genuinely relevant
// queries (max cos >= 0.30) align their top hit to 1.0 to match BM25 scale; pure low-cosine
// noise candidates remain dampened below 1.0 instead of overpowering exact keyword matches.
//
// If any input score exceeds 1.0 (e.g. non-cosine dot-product similarity), this falls back
// smoothly to zero-anchored max normalization (score / maxScore).
func NormalizeVectorHits(hits []RankedHit) []RankedHit {
	deduped := dedupeAndSanitize(hits)
	if len(deduped) == 0 {
		return nil
	}

	maxScore := 0.0
	for _, h := range deduped {
		if h.score > maxScore {
			maxScore = h.score
		}
	}

	out := make([]RankedHit, len(deduped))
	if maxScore <= 0 {
		for i, h := range deduped {
			out[i] = RankedHit{ID: h.id, Score: 0, Rank: h.origRank}
		}
		sortNormalizedHits(out)
		return out
	}

	// Non-cosine unbounded similarity fallback (e.g., dot_product > 1.0).
	if maxScore > 1.0 {
		for i, h := range deduped {
			out[i] = RankedHit{
				ID:    h.id,
				Score: clamp01(h.score / maxScore),
				Rank:  h.origRank,
			}
		}
		sortNormalizedHits(out)
		return out
	}

	// Elasticsearch cosine similarity (_score = (1 + cos) / 2 in [0, 1]).
	maxShifted := maxScore - DefaultVectorFloor
	if maxShifted <= 0 {
		for i, h := range deduped {
			out[i] = RankedHit{ID: h.id, Score: 0, Rank: h.origRank}
		}
		sortNormalizedHits(out)
		return out
	}

	denom := maxShifted
	if denom < DefaultVectorMinSpan {
		denom = DefaultVectorMinSpan
	}

	for i, h := range deduped {
		shifted := h.score - DefaultVectorFloor
		norm := 0.0
		if shifted > 0 {
			norm = clamp01(shifted / denom)
		}
		out[i] = RankedHit{
			ID:    h.id,
			Score: norm,
			Rank:  h.origRank,
		}
	}
	sortNormalizedHits(out)
	return out
}

// FuseNormalized normalizes keyword (BM25) hits and vector (kNN) hits onto [0, 1] and merges
// them via convex weighted linear combination into a normalized fused Score in [0, 1]:
//
//	Score(d) = (w_bm25 * normBM25(d) + w_vec * normVec(d)) / (w_bm25 + w_vec)
//
// When only one channel returns candidates (e.g., embedder unavailable or zero lexical overlap),
// the active channel's weight is re-normalized to 1.0 so single-signal scores still span [0, 1].
// Ordering is strictly deterministic: higher Score, higher VectorScore, higher BM25Score, then ID.
func FuseNormalized(bm25Hits, vecHits []RankedHit, bm25Weight, vecWeight float64) []FusedResult {
	normBM25 := NormalizeKeywordHits(bm25Hits)
	normVec := NormalizeVectorHits(vecHits)
	if len(normBM25) == 0 && len(normVec) == 0 {
		return nil
	}

	wBM25, wVec := sanitizeFusionWeights(bm25Weight, vecWeight)

	byID := make(map[uuid.UUID]*FusedResult, len(normBM25)+len(normVec))
	for _, h := range normBM25 {
		cur, ok := byID[h.ID]
		if !ok {
			cur = &FusedResult{ID: h.ID}
			byID[h.ID] = cur
		}
		cur.BM25Score = h.Score
	}
	for _, h := range normVec {
		cur, ok := byID[h.ID]
		if !ok {
			cur = &FusedResult{ID: h.ID}
			byID[h.ID] = cur
		}
		cur.VectorScore = h.Score
	}

	activeBM25 := len(normBM25) > 0 && wBM25 > 0
	activeVec := len(normVec) > 0 && wVec > 0
	effBM25 := 0.0
	effVec := 0.0
	if activeBM25 {
		effBM25 = wBM25
	}
	if activeVec {
		effVec = wVec
	}
	denom := effBM25 + effVec

	out := make([]FusedResult, 0, len(byID))
	for _, r := range byID {
		if denom > 0 {
			r.Score = clamp01((effBM25*r.BM25Score + effVec*r.VectorScore) / denom)
		}
		out = append(out, *r)
	}

	sort.Slice(out, func(i, j int) bool {
		if out[i].Score != out[j].Score {
			return out[i].Score > out[j].Score
		}
		if out[i].VectorScore != out[j].VectorScore {
			return out[i].VectorScore > out[j].VectorScore
		}
		if out[i].BM25Score != out[j].BM25Score {
			return out[i].BM25Score > out[j].BM25Score
		}
		return out[i].ID.String() < out[j].ID.String()
	})
	return out
}

func dedupeAndSanitize(hits []RankedHit) []dedupedHit {
	if len(hits) == 0 {
		return nil
	}
	indexByID := make(map[uuid.UUID]int, len(hits))
	out := make([]dedupedHit, 0, len(hits))
	for i, h := range hits {
		score := sanitizeNonNegative(h.Score)
		rank := h.Rank
		if rank <= 0 {
			rank = i + 1
		}
		if pos, exists := indexByID[h.ID]; exists {
			if score > out[pos].score || (score == out[pos].score && rank < out[pos].origRank) {
				out[pos].score = score
				out[pos].origRank = rank
			}
			continue
		}
		indexByID[h.ID] = len(out)
		out = append(out, dedupedHit{
			id:        h.ID,
			score:     score,
			origRank:  rank,
			origIndex: i,
		})
	}
	return out
}

func sortNormalizedHits(hits []RankedHit) {
	sort.Slice(hits, func(i, j int) bool {
		if hits[i].Score != hits[j].Score {
			return hits[i].Score > hits[j].Score
		}
		if hits[i].Rank != hits[j].Rank {
			return hits[i].Rank < hits[j].Rank
		}
		return hits[i].ID.String() < hits[j].ID.String()
	})
	for i := range hits {
		hits[i].Rank = i + 1
	}
}

func sanitizeNonNegative(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) || v <= 0 {
		return 0
	}
	return v
}

func sanitizeFusionWeights(bm25Weight, vecWeight float64) (float64, float64) {
	bm25Valid := !math.IsNaN(bm25Weight) && !math.IsInf(bm25Weight, 0) && bm25Weight >= 0
	vecValid := !math.IsNaN(vecWeight) && !math.IsInf(vecWeight, 0) && vecWeight >= 0
	if !bm25Valid || !vecValid || (bm25Weight+vecWeight) <= 0 {
		return DefaultBM25Weight, DefaultVectorWeight
	}
	return bm25Weight, vecWeight
}

func clamp01(v float64) float64 {
	if math.IsNaN(v) || v <= 0 {
		return 0
	}
	if math.IsInf(v, 1) || v >= 1 {
		return 1
	}
	return v
}
