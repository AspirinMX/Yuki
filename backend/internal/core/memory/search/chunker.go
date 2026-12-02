package search

import (
	"fmt"
	"strings"
	"time"

	"github.com/AspirinMX/yuki/pkg/tokens"
)

const (
	DefaultChunkTargetTokens  = 600
	DefaultChunkOverlapTokens = 80
)

// TextChunk is one ordered chunk extracted from a document, note, or web snapshot.
type TextChunk struct {
	Index      int
	Content    string
	TokenCount int
}

// TimelineTurn is one chronological message turn fed into the timeline archiver.
type TimelineTurn struct {
	Seq       int64
	Role      string
	Content   string
	CreatedAt time.Time
}

// TimelineChunk groups contiguous dialogue turns into an archivable segment carrying seq bounds.
type TimelineChunk struct {
	Index      int
	SeqStart   int64
	SeqEnd     int64
	Content    string
	TokenCount int
}

// ChunkText splits plain text, Markdown, or source code into structure-aware overlapping chunks.
// It prefers splitting at headings, fenced code block boundaries, and blank lines before falling
// back to rune-safe slicing for overly long single paragraphs.
func ChunkText(text string, targetTokens, overlapTokens int) []TextChunk {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return nil
	}
	if targetTokens <= 0 {
		targetTokens = DefaultChunkTargetTokens
	}
	if overlapTokens < 0 || overlapTokens >= targetTokens {
		overlapTokens = min(DefaultChunkOverlapTokens, targetTokens/4)
	}

	blocks := splitStructuralBlocks(trimmed)
	var (
		chunks   []TextChunk
		curParts []string
		curToks  int
	)

	flush := func() {
		if len(curParts) == 0 {
			return
		}
		body := strings.TrimSpace(strings.Join(curParts, "\n\n"))
		if body == "" {
			curParts = nil
			curToks = 0
			return
		}
		chunks = append(chunks, TextChunk{
			Index:      len(chunks),
			Content:    body,
			TokenCount: tokens.EstimateText(body),
		})
		// Carry tail blocks forward up to overlapTokens for semantic continuity.
		if overlapTokens > 0 {
			var tail []string
			tailToks := 0
			for i := len(curParts) - 1; i >= 0; i-- {
				pt := tokens.EstimateText(curParts[i])
				if tailToks+pt > overlapTokens && len(tail) > 0 {
					break
				}
				tail = append([]string{curParts[i]}, tail...)
				tailToks += pt
				if tailToks >= overlapTokens {
					break
				}
			}
			curParts = tail
			curToks = tailToks
		} else {
			curParts = nil
			curToks = 0
		}
	}

	for _, blk := range blocks {
		blkToks := tokens.EstimateText(blk)
		if blkToks > targetTokens {
			// Flush current buffer first, then slice the oversized block safely by runes.
			if len(curParts) > 0 {
				flush()
				curParts = nil
				curToks = 0
			}
			for _, sub := range sliceLargeBlock(blk, targetTokens, overlapTokens) {
				chunks = append(chunks, TextChunk{
					Index:      len(chunks),
					Content:    sub,
					TokenCount: tokens.EstimateText(sub),
				})
			}
			continue
		}
		if curToks+blkToks > targetTokens && len(curParts) > 0 {
			flush()
		}
		curParts = append(curParts, blk)
		curToks += blkToks
	}

	if len(curParts) > 0 {
		body := strings.TrimSpace(strings.Join(curParts, "\n\n"))
		if body != "" && (len(chunks) == 0 || chunks[len(chunks)-1].Content != body) {
			chunks = append(chunks, TextChunk{
				Index:      len(chunks),
				Content:    body,
				TokenCount: tokens.EstimateText(body),
			})
		}
	}
	return chunks
}

// ChunkTimelineMessages groups consecutive messages into ~targetTokens chunks preserving seq bounds.
func ChunkTimelineMessages(turns []TimelineTurn, targetTokens int) []TimelineChunk {
	if len(turns) == 0 {
		return nil
	}
	if targetTokens <= 0 {
		targetTokens = DefaultChunkTargetTokens
	}

	var (
		out      []TimelineChunk
		curLines []string
		curToks  int
		seqStart int64
		seqEnd   int64
	)

	flush := func() {
		if len(curLines) == 0 {
			return
		}
		body := strings.Join(curLines, "\n")
		out = append(out, TimelineChunk{
			Index:      len(out),
			SeqStart:   seqStart,
			SeqEnd:     seqEnd,
			Content:    body,
			TokenCount: tokens.EstimateText(body),
		})
		curLines = nil
		curToks = 0
		seqStart = 0
		seqEnd = 0
	}

	for _, t := range turns {
		text := strings.TrimSpace(t.Content)
		if text == "" {
			continue
		}
		line := fmt.Sprintf("[seq=%d %s %s]: %s", t.Seq, t.CreatedAt.UTC().Format("2006-01-02 15:04"), t.Role, text)
		lt := tokens.EstimateText(line)
		if curToks+lt > targetTokens && len(curLines) > 0 {
			flush()
		}
		if len(curLines) == 0 {
			seqStart = t.Seq
		}
		seqEnd = t.Seq
		curLines = append(curLines, line)
		curToks += lt
	}
	flush()
	return out
}

func splitStructuralBlocks(text string) []string {
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	var (
		blocks   []string
		cur      []string
		inFence  bool
	)
	flush := func() {
		if len(cur) == 0 {
			return
		}
		if joined := strings.TrimSpace(strings.Join(cur, "\n")); joined != "" {
			blocks = append(blocks, joined)
		}
		cur = nil
	}

	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") {
			if !inFence {
				flush()
				inFence = true
				cur = append(cur, line)
			} else {
				cur = append(cur, line)
				inFence = false
				flush()
			}
			continue
		}
		if inFence {
			cur = append(cur, line)
			continue
		}
		if trimmed == "" {
			flush()
			continue
		}
		// Start a new block at Markdown headings so headings stay attached to their following section.
		if strings.HasPrefix(trimmed, "#") && len(cur) > 0 {
			flush()
		}
		cur = append(cur, line)
	}
	flush()
	return blocks
}

func sliceLargeBlock(blk string, targetTokens, overlapTokens int) []string {
	runes := []rune(blk)
	if len(runes) == 0 {
		return nil
	}
	// Approximate 3 runes per token conservatively to handle mixed CJK + ASCII safely.
	maxRunes := max(120, targetTokens*3)
	stepRunes := max(60, maxRunes-(overlapTokens*3))

	var out []string
	for start := 0; start < len(runes); start += stepRunes {
		end := min(start+maxRunes, len(runes))
		if part := strings.TrimSpace(string(runes[start:end])); part != "" {
			out = append(out, part)
		}
		if end == len(runes) {
			break
		}
	}
	return out
}
