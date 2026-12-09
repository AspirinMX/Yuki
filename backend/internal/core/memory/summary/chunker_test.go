package summary

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestChunkMarkdownCarriesHeadingPath(t *testing.T) {
	md := "# Overview\n\nThe user fixed the API.\n\n## Decisions\n\nUse Gin.\n\n## Errors\n\nPort conflict.\n"
	chunks := ChunkMarkdown(md, 12, 0)
	require.NotEmpty(t, chunks)
	var joined strings.Builder
	for _, c := range chunks {
		joined.WriteString(c.ContentMD)
		joined.WriteString("\n")
	}
	require.Contains(t, joined.String(), "Use Gin")
	require.Contains(t, chunks[0].HeadingPath, "Overview")
}

func TestStripMarkdownAndReasoningExclusion(t *testing.T) {
	require.Contains(t, StripMarkdown("## Heading\n**bold** [link](https://example.com)"), "bold")
	item := SourceItem{ID: 1, ItemType: "reasoning", Payload: []byte("{\"type\":\"reasoning\",\"summary\":[{\"type\":\"summary_text\",\"text\":\"secret\"}]}")}
	require.Empty(t, BuildItemChunks(item))
	msg := SourceItem{ID: 2, ItemType: "user_message", Payload: []byte("{\"type\":\"message\",\"role\":\"user\",\"content\":[{\"type\":\"input_text\",\"text\":\"hello world\"}]}")}
	chunks := BuildItemChunks(msg)
	require.NotEmpty(t, chunks)
	require.Equal(t, int64(2), chunks[0].ItemID)
}
