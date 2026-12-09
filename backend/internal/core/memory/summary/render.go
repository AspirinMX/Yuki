package summary

import (
	"fmt"
	"strings"
	"unicode"

	"github.com/AspirinMX/yuki/internal/core/memory/itemtext"
	"github.com/AspirinMX/yuki/pkg/tokens"
)

// RenderTranscript renders a closed epoch for the summary model. Readable
// reasoning summaries are included; encrypted_content is never decoded.
func RenderTranscript(items []SourceItem) string {
	var sb strings.Builder
	for _, item := range items {
		text := strings.TrimSpace(itemtext.ForSummary(item.ItemType, item.Payload))
		if text == "" {
			continue
		}
		sb.WriteString(fmt.Sprintf("### item=%d type=%s step=%d time=%s\n", item.ID, item.ItemType, item.StepNo, item.CreatedAt.UTC().Format("2006-01-02 15:04:05")))
		sb.WriteString(text)
		sb.WriteString("\n\n")
	}
	return strings.TrimSpace(sb.String())
}

// SplitTranscript cuts a long transcript into map-phase segments without
// dropping lines. A single oversized line is sliced by runes.
func SplitTranscript(transcript string, maxTokens int) []string {
	if maxTokens <= 0 {
		maxTokens = 60000
	}
	trimmed := strings.TrimSpace(transcript)
	if trimmed == "" {
		return nil
	}
	lines := strings.Split(trimmed, "\n")
	var (
		out  []string
		cur  []string
		curT int
	)
	flush := func() {
		body := strings.TrimSpace(strings.Join(cur, "\n"))
		if body != "" {
			out = append(out, body)
		}
		cur = nil
		curT = 0
	}
	for _, line := range lines {
		lt := tokens.EstimateText(line)
		if lt > maxTokens {
			flush()
			for _, part := range sliceByRunes(line, maxTokens*3) {
				out = append(out, part)
			}
			continue
		}
		if curT+lt > maxTokens && len(cur) > 0 {
			flush()
		}
		cur = append(cur, line)
		curT += lt
	}
	flush()
	return out
}

func sliceByRunes(text string, maxRunes int) []string {
	if maxRunes <= 0 {
		maxRunes = 180000
	}
	runes := []rune(text)
	if len(runes) <= maxRunes {
		return []string{text}
	}
	out := make([]string, 0, len(runes)/maxRunes+1)
	for start := 0; start < len(runes); start += maxRunes {
		end := start + maxRunes
		if end > len(runes) {
			end = len(runes)
		}
		out = append(out, strings.TrimSpace(string(runes[start:end])))
	}
	return out
}

// DetectLanguage returns a coarse primary language for prompt and ES metadata.
func DetectLanguage(items []SourceItem) string {
	var han, kana, hangul, latin int
	for _, item := range items {
		text := itemtext.ForSummary(item.ItemType, item.Payload)
		for _, r := range text {
			switch {
			case unicode.Is(unicode.Han, r):
				han++
			case unicode.Is(unicode.Hiragana, r) || unicode.Is(unicode.Katakana, r):
				kana++
			case unicode.Is(unicode.Hangul, r):
				hangul++
			case unicode.IsLetter(r) && r <= unicode.MaxASCII:
				latin++
			}
		}
	}
	total := han + kana + hangul + latin
	if total == 0 {
		return "mixed"
	}
	switch {
	case kana > 0 && kana*5 >= total:
		return "ja"
	case hangul > 0 && hangul*5 >= total:
		return "ko"
	case han > 0 && han*5 >= total:
		return "zh"
	case latin*5 >= total:
		return "en"
	default:
		return "mixed"
	}
}

func languageName(lang string) string {
	switch lang {
	case "zh":
		return "Chinese"
	case "ja":
		return "Japanese"
	case "ko":
		return "Korean"
	case "en":
		return "English"
	default:
		return "the primary language used in the conversation"
	}
}
