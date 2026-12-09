package summary

import (
	"regexp"
	"strings"

	"github.com/AspirinMX/yuki/internal/core/memory/itemtext"
	"github.com/AspirinMX/yuki/internal/core/memory/search"
	"github.com/AspirinMX/yuki/pkg/tokens"
)

var markdownLink = regexp.MustCompile(`\[([^\]]+)\]\(([^)]+)\)`)

// BuildItemChunks renders and chunks one context item for L3 detail search.
// Reasoning is intentionally skipped.
func BuildItemChunks(item SourceItem) []ItemChunk {
	if item.ItemType == "reasoning" {
		return nil
	}
	text := strings.TrimSpace(item.SearchText)
	if text == "" {
		text = strings.TrimSpace(itemtext.SearchText(item.ItemType, item.Payload))
	}
	if text == "" {
		return nil
	}
	target, overlap := 600, 80
	switch item.ItemType {
	case "system_reminder":
		target, overlap = 400, 40
	case "function_call_output":
		target, overlap = 800, 80
	}
	chunks := search.ChunkText(text, target, overlap)
	out := make([]ItemChunk, 0, len(chunks))
	for _, c := range chunks {
		out = append(out, ItemChunk{
			ItemID:     item.ID,
			ChunkIndex: c.Index,
			Content:    c.Content,
			TokenCount: c.TokenCount,
			ItemType:   item.ItemType,
			StepNo:     item.StepNo,
			CreatedAt:  item.CreatedAt,
		})
	}
	return out
}

// ChunkMarkdown splits a summary into heading-aware Markdown slices. Each
// chunk carries the heading path active at its position; heading_path is not a
// memory boundary, only retrieval metadata.
func ChunkMarkdown(md string, targetTokens, overlapTokens int) []GeneratedChunk {
	if targetTokens <= 0 {
		targetTokens = 600
	}
	if overlapTokens < 0 || overlapTokens >= targetTokens {
		overlapTokens = 80
	}
	sections := splitMarkdownSections(md)
	var out []GeneratedChunk
	for _, section := range sections {
		body := strings.TrimSpace(section.ContentMD)
		if body == "" {
			continue
		}
		if tokens.EstimateText(body) <= targetTokens {
			out = append(out, newGeneratedChunk(out, section.HeadingPath, body))
			continue
		}
		for _, part := range search.ChunkText(body, targetTokens, overlapTokens) {
			out = append(out, newGeneratedChunk(out, section.HeadingPath, part.Content))
		}
	}
	return out
}

type markdownSection struct {
	HeadingPath []string
	ContentMD   string
}

func splitMarkdownSections(md string) []markdownSection {
	lines := strings.Split(strings.ReplaceAll(md, "\r\n", "\n"), "\n")
	var (
		out    []markdownSection
		stack  []string
		body   []string
		hasAny bool
	)
	flush := func() {
		content := strings.TrimSpace(strings.Join(body, "\n"))
		if content == "" {
			body = nil
			return
		}
		path := append([]string(nil), stack...)
		out = append(out, markdownSection{HeadingPath: path, ContentMD: content})
		body = nil
		hasAny = true
	}
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if level, title, ok := parseHeading(trimmed); ok {
			flush()
			if level <= len(stack) {
				stack = stack[:level-1]
			}
			stack = append(stack, title)
			body = append(body, line)
			continue
		}
		body = append(body, line)
	}
	flush()
	if len(out) == 0 && !hasAny {
		return nil
	}
	return out
}

func parseHeading(line string) (int, string, bool) {
	if !strings.HasPrefix(line, "#") {
		return 0, "", false
	}
	level := 0
	for level < len(line) && line[level] == '#' {
		level++
	}
	if level == 0 || level > 6 {
		return 0, "", false
	}
	if len(line) > level && line[level] != ' ' && line[level] != '\t' {
		return 0, "", false
	}
	title := strings.TrimSpace(line[level:])
	if title == "" {
		return 0, "", false
	}
	return level, title, true
}

func newGeneratedChunk(existing []GeneratedChunk, path []string, body string) GeneratedChunk {
	return GeneratedChunk{
		Index:       len(existing),
		HeadingPath: append([]string(nil), path...),
		ContentMD:   strings.TrimSpace(body),
		ContentText: StripMarkdown(body),
		TokenCount:  tokens.EstimateText(body),
	}
}

// StripMarkdown produces the plain-text projection stored alongside summary MD.
func StripMarkdown(md string) string {
	text := markdownLink.ReplaceAllString(md, "$1 ($2)")
	lines := strings.Split(text, "\n")
	out := make([]string, 0, len(lines))
	inFence := false
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") {
			inFence = !inFence
			continue
		}
		if inFence {
			out = append(out, line)
			continue
		}
		if _, _, ok := parseHeading(trimmed); ok {
			continue
		}
		trimmed = strings.TrimLeft(trimmed, "> ")
		trimmed = strings.TrimPrefix(trimmed, "- ")
		trimmed = strings.TrimPrefix(trimmed, "* ")
		trimmed = strings.ReplaceAll(trimmed, "**", "")
		trimmed = strings.ReplaceAll(trimmed, "`", "")
		if trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return strings.TrimSpace(strings.Join(out, "\n"))
}
