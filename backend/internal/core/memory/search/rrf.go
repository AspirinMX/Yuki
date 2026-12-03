package search

import "sort"

// FuseRRF merges BM25 keyword hits and dense kNN vector hits using Reciprocal Rank Fusion:
//
//	RRF(d) = w_bm25 / (k + rank_bm25(d)) + w_vec / (k + rank_vec(d))
//
// Ordering is strictly deterministic (ties break by higher RRF, then higher vector score, then ID).
func FuseRRF(bm25Hits, vecHits []RankedHit, k, bm25Weight, vecWeight float64) []FusedResult {
	if k <= 0 {
		k = DefaultRRFK
	}
	if bm25Weight <= 0 {
		bm25Weight = 1.0
	}
	if vecWeight <= 0 {
		vecWeight = 1.0
	}

	byID := make(map[string]*FusedResult, len(bm25Hits)+len(vecHits))
	for idx, h := range bm25Hits {
		rank := h.Rank
		if rank <= 0 {
			rank = idx + 1
		}
		key := h.ID.String()
		cur, ok := byID[key]
		if !ok {
			cur = &FusedResult{ID: h.ID}
			byID[key] = cur
		}
		cur.BM25Score = h.Score
		cur.RRFScore += bm25Weight / (k + float64(rank))
	}

	for idx, h := range vecHits {
		rank := h.Rank
		if rank <= 0 {
			rank = idx + 1
		}
		key := h.ID.String()
		cur, ok := byID[key]
		if !ok {
			cur = &FusedResult{ID: h.ID}
			byID[key] = cur
		}
		cur.VectorScore = h.Score
		cur.RRFScore += vecWeight / (k + float64(rank))
	}

	maxPossible := 0.0
	if len(bm25Hits) > 0 {
		maxPossible += bm25Weight / (k + 1.0)
	}
	if len(vecHits) > 0 {
		maxPossible += vecWeight / (k + 1.0)
	}

	out := make([]FusedResult, 0, len(byID))
	for _, r := range byID {
		if maxPossible > 0 {
			r.Score = clamp01(r.RRFScore / maxPossible)
		}
		out = append(out, *r)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].RRFScore != out[j].RRFScore {
			return out[i].RRFScore > out[j].RRFScore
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
