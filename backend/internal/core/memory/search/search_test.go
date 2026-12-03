package search_test

import (
	"math"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/AspirinMX/yuki/internal/core/memory/search"
)

func TestFuseRRFCombinesDualSignalsDeterministically(t *testing.T) {
	idA := uuid.MustParse("00000000-0000-0000-0000-000000000001")
	idB := uuid.MustParse("00000000-0000-0000-0000-000000000002")
	idC := uuid.MustParse("00000000-0000-0000-0000-000000000003")

	bm25 := []search.RankedHit{
		{ID: idA, Score: 12.0, Rank: 1},
		{ID: idB, Score: 9.0, Rank: 2},
	}
	vec := []search.RankedHit{
		{ID: idB, Score: 0.91, Rank: 1},
		{ID: idC, Score: 0.85, Rank: 2},
	}

	fused := search.FuseRRF(bm25, vec, 60, 1.0, 1.0)
	require.Len(t, fused, 3)
	// idB appears in BOTH rankings (rank 2 + rank 1) so it wins decisively.
	require.Equal(t, idB, fused[0].ID)
	require.Greater(t, fused[0].RRFScore, fused[1].RRFScore)
	require.Equal(t, 9.0, fused[0].BM25Score)
	require.Equal(t, 0.91, fused[0].VectorScore)
	require.Greater(t, fused[0].Score, 0.0)
	require.LessOrEqual(t, fused[0].Score, 1.0)
}

func TestNormalizeKeywordHits(t *testing.T) {
	idA := uuid.MustParse("00000000-0000-0000-0000-000000000011")
	idB := uuid.MustParse("00000000-0000-0000-0000-000000000012")
	idC := uuid.MustParse("00000000-0000-0000-0000-000000000013")
	idD := uuid.MustParse("00000000-0000-0000-0000-000000000014")

	t.Run("preserves relative ratios without crushing strong runner-up", func(t *testing.T) {
		norm := search.NormalizeKeywordHits([]search.RankedHit{
			{ID: idA, Score: 12.0, Rank: 1},
			{ID: idB, Score: 11.4, Rank: 2},
			{ID: idC, Score: 3.0, Rank: 3},
		})
		require.Len(t, norm, 3)
		require.Equal(t, idA, norm[0].ID)
		require.InDelta(t, 1.0, norm[0].Score, 1e-9)
		require.Equal(t, 1, norm[0].Rank)
		require.Equal(t, idB, norm[1].ID)
		require.InDelta(t, 0.95, norm[1].Score, 1e-9)
		require.Equal(t, 2, norm[1].Rank)
		require.Equal(t, idC, norm[2].ID)
		require.InDelta(t, 0.25, norm[2].Score, 1e-9)
	})

	t.Run("handles single hit, ties, duplicates, and invalid floats", func(t *testing.T) {
		single := search.NormalizeKeywordHits([]search.RankedHit{{ID: idA, Score: 7.5}})
		require.Len(t, single, 1)
		require.InDelta(t, 1.0, single[0].Score, 1e-9)

		ties := search.NormalizeKeywordHits([]search.RankedHit{
			{ID: idA, Score: 8.0},
			{ID: idB, Score: 8.0},
		})
		require.Len(t, ties, 2)
		require.InDelta(t, 1.0, ties[0].Score, 1e-9)
		require.InDelta(t, 1.0, ties[1].Score, 1e-9)

		dirty := search.NormalizeKeywordHits([]search.RankedHit{
			{ID: idA, Score: 4.0, Rank: 2},
			{ID: idA, Score: 10.0, Rank: 1}, // duplicate keeps max
			{ID: idB, Score: math.NaN()},
			{ID: idC, Score: -5.0},
			{ID: idD, Score: math.Inf(1)},
		})
		require.Len(t, dirty, 4)
		require.Equal(t, idA, dirty[0].ID)
		require.InDelta(t, 1.0, dirty[0].Score, 1e-9)
		for _, h := range dirty[1:] {
			require.InDelta(t, 0.0, h.Score, 1e-9)
		}

		allZero := search.NormalizeKeywordHits([]search.RankedHit{{ID: idA, Score: 0}, {ID: idB, Score: -1}})
		require.Len(t, allZero, 2)
		require.Equal(t, 0.0, allZero[0].Score)
		require.Equal(t, 0.0, allZero[1].Score)
		require.Nil(t, search.NormalizeKeywordHits(nil))
	})
}

func TestNormalizeVectorHits(t *testing.T) {
	idA := uuid.MustParse("00000000-0000-0000-0000-000000000021")
	idB := uuid.MustParse("00000000-0000-0000-0000-000000000022")
	idC := uuid.MustParse("00000000-0000-0000-0000-000000000023")
	idD := uuid.MustParse("00000000-0000-0000-0000-000000000024")

	t.Run("anchors ES cosine scores at 0.5 without crushing strong second hit", func(t *testing.T) {
		norm := search.NormalizeVectorHits([]search.RankedHit{
			{ID: idA, Score: 0.92, Rank: 1},
			{ID: idB, Score: 0.78, Rank: 2},
			{ID: idC, Score: 0.50, Rank: 3}, // orthogonal -> 0
			{ID: idD, Score: 0.35, Rank: 4}, // opposite -> 0
		})
		require.Len(t, norm, 4)
		require.Equal(t, idA, norm[0].ID)
		require.InDelta(t, 1.0, norm[0].Score, 1e-9)
		require.Equal(t, idB, norm[1].ID)
		require.InDelta(t, (0.78-0.5)/(0.92-0.5), norm[1].Score, 1e-9)
		require.InDelta(t, 0.0, norm[2].Score, 1e-9)
		require.InDelta(t, 0.0, norm[3].Score, 1e-9)
	})

	t.Run("dampens pure low-cosine noise instead of amplifying to 1.0", func(t *testing.T) {
		norm := search.NormalizeVectorHits([]search.RankedHit{
			{ID: idA, Score: 0.54, Rank: 1}, // cos = 0.08
			{ID: idB, Score: 0.52, Rank: 2}, // cos = 0.04
		})
		require.Len(t, norm, 2)
		require.InDelta(t, 0.04/search.DefaultVectorMinSpan, norm[0].Score, 1e-9)
		require.Less(t, norm[0].Score, 0.35)
		require.InDelta(t, 0.02/search.DefaultVectorMinSpan, norm[1].Score, 1e-9)
	})

	t.Run("supports non-cosine scores above 1.0 via max normalization", func(t *testing.T) {
		norm := search.NormalizeVectorHits([]search.RankedHit{
			{ID: idA, Score: 4.0},
			{ID: idB, Score: 2.0},
		})
		require.Len(t, norm, 2)
		require.InDelta(t, 1.0, norm[0].Score, 1e-9)
		require.InDelta(t, 0.5, norm[1].Score, 1e-9)
	})

	t.Run("handles all-orthogonal and empty inputs cleanly", func(t *testing.T) {
		zeroed := search.NormalizeVectorHits([]search.RankedHit{
			{ID: idA, Score: 0.50},
			{ID: idB, Score: 0.42},
		})
		require.Len(t, zeroed, 2)
		require.Equal(t, 0.0, zeroed[0].Score)
		require.Equal(t, 0.0, zeroed[1].Score)
		require.Nil(t, search.NormalizeVectorHits(nil))
	})
}

func TestFuseNormalized(t *testing.T) {
	idA := uuid.MustParse("00000000-0000-0000-0000-000000000031")
	idB := uuid.MustParse("00000000-0000-0000-0000-000000000032")
	idC := uuid.MustParse("00000000-0000-0000-0000-000000000033")

	t.Run("dual-signal consensus wins with all scores in [0, 1]", func(t *testing.T) {
		bm25 := []search.RankedHit{
			{ID: idA, Score: 12.0, Rank: 1},
			{ID: idB, Score: 9.0, Rank: 2},
		}
		vec := []search.RankedHit{
			{ID: idB, Score: 0.91, Rank: 1},
			{ID: idC, Score: 0.85, Rank: 2},
		}

		fused := search.FuseNormalized(bm25, vec, search.DefaultBM25Weight, search.DefaultVectorWeight)
		require.Len(t, fused, 3)
		// idB has BM25=0.75, Vector=1.0 -> Score=0.875.
		require.Equal(t, idB, fused[0].ID)
		require.InDelta(t, 0.75, fused[0].BM25Score, 1e-9)
		require.InDelta(t, 1.0, fused[0].VectorScore, 1e-9)
		require.InDelta(t, 0.875, fused[0].Score, 1e-9)
		// idA has BM25=1.0, Vector=0.0 -> Score=0.5.
		require.Equal(t, idA, fused[1].ID)
		require.InDelta(t, 0.5, fused[1].Score, 1e-9)
		// idC has BM25=0.0, Vector=(0.85-0.5)/(0.91-0.5) ~= 0.8537 -> Score ~= 0.4268.
		require.Equal(t, idC, fused[2].ID)
		require.InDelta(t, 0.5*(0.35/0.41), fused[2].Score, 1e-9)
		for _, r := range fused {
			require.GreaterOrEqual(t, r.Score, 0.0)
			require.LessOrEqual(t, r.Score, 1.0)
			require.GreaterOrEqual(t, r.BM25Score, 0.0)
			require.LessOrEqual(t, r.BM25Score, 1.0)
			require.GreaterOrEqual(t, r.VectorScore, 0.0)
			require.LessOrEqual(t, r.VectorScore, 1.0)
		}
	})

	t.Run("exact keyword match outranks weak vector noise", func(t *testing.T) {
		bm25 := []search.RankedHit{{ID: idA, Score: 18.0, Rank: 1}}
		vec := []search.RankedHit{{ID: idB, Score: 0.54, Rank: 1}} // cos=0.08 noise

		fused := search.FuseNormalized(bm25, vec, 0.5, 0.5)
		require.Len(t, fused, 2)
		require.Equal(t, idA, fused[0].ID)
		require.Greater(t, fused[0].Score, fused[1].Score)
	})

	t.Run("single-channel degradation keeps active channel normalized to [0, 1]", func(t *testing.T) {
		bm25Only := search.FuseNormalized(
			[]search.RankedHit{{ID: idA, Score: 10.0}, {ID: idB, Score: 5.0}},
			nil,
			0.5,
			0.5,
		)
		require.Len(t, bm25Only, 2)
		require.InDelta(t, 1.0, bm25Only[0].Score, 1e-9)
		require.InDelta(t, 1.0, bm25Only[0].BM25Score, 1e-9)
		require.InDelta(t, 0.0, bm25Only[0].VectorScore, 1e-9)
		require.InDelta(t, 0.5, bm25Only[1].Score, 1e-9)

		vecOnly := search.FuseNormalized(
			nil,
			[]search.RankedHit{{ID: idA, Score: 0.90}, {ID: idB, Score: 0.70}},
			0.5,
			0.5,
		)
		require.Len(t, vecOnly, 2)
		require.InDelta(t, 1.0, vecOnly[0].Score, 1e-9)
		require.InDelta(t, 0.0, vecOnly[0].BM25Score, 1e-9)
		require.InDelta(t, 1.0, vecOnly[0].VectorScore, 1e-9)
		require.InDelta(t, 0.5, vecOnly[1].Score, 1e-9)
	})

	t.Run("invalid weights fall back to defaults and empty inputs return nil", func(t *testing.T) {
		require.Nil(t, search.FuseNormalized(nil, nil, 0.5, 0.5))
		res := search.FuseNormalized(
			[]search.RankedHit{{ID: idA, Score: 10.0}},
			[]search.RankedHit{{ID: idA, Score: 0.90}},
			-1,
			math.NaN(),
		)
		require.Len(t, res, 1)
		require.InDelta(t, 1.0, res[0].Score, 1e-9)
	})
}

func TestChunkTextPreservesMarkdownAndCodeFences(t *testing.T) {
	doc := "# Architecture\n\n" +
		strings.Repeat("Golang Gin backend with PostgreSQL and Elasticsearch. ", 25) +
		"\n\n```go\nfunc main() {\n\tfmt.Println(\"hello\")\n}\n```\n\n" +
		"## Deployment\n\n" +
		strings.Repeat("Debezium streams transactional outbox events to Kafka KRaft. ", 25)

	chunks := search.ChunkText(doc, 120, 20)
	require.GreaterOrEqual(t, len(chunks), 2)
	for i, c := range chunks {
		require.Equal(t, i, c.Index)
		require.NotEmpty(t, c.Content)
		require.Greater(t, c.TokenCount, 0)
	}
	// Ensure code fence wasn't broken mid-fence.
	foundCode := false
	for _, c := range chunks {
		if strings.Contains(c.Content, "func main()") {
			require.Contains(t, c.Content, "```go")
			require.Contains(t, c.Content, "```")
			foundCode = true
		}
	}
	require.True(t, foundCode)
}

func TestChunkTimelineMessagesPreservesSeqBounds(t *testing.T) {
	now := time.Now().UTC()
	turns := make([]search.TimelineTurn, 0, 12)
	for i := int64(1); i <= 12; i++ {
		turns = append(turns, search.TimelineTurn{
			Seq:       i,
			Role:      "user",
			Content:   strings.Repeat("这是一段较长的技术架构讨论内容，用来验证时间线切片分段与序号边界。", 4),
			CreatedAt: now.Add(time.Duration(i) * time.Minute),
		})
	}
	chunks := search.ChunkTimelineMessages(turns, 180)
	require.GreaterOrEqual(t, len(chunks), 2)
	require.Equal(t, int64(1), chunks[0].SeqStart)
	require.Equal(t, int64(12), chunks[len(chunks)-1].SeqEnd)
	for i := 1; i < len(chunks); i++ {
		require.Equal(t, chunks[i-1].SeqEnd+1, chunks[i].SeqStart)
	}
}
