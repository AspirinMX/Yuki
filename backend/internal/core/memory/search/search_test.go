package search_test

import (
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
