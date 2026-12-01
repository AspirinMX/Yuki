package tokens

import (
	"unicode"
	"unicode/utf8"
)

// EstimateText provides a fast, deterministic token approximation for UTF-8
// mixed English/CJK/code payloads, used alongside provider-reported usage to
// evaluate the 80% compaction threshold.
func EstimateText(text string) int {
	if text == "" {
		return 0
	}
	var asciiChars, cjkChars, otherRunes int
	for _, r := range text {
		switch {
		case r <= unicode.MaxASCII:
			asciiChars++
		case unicode.Is(unicode.Han, r) || unicode.Is(unicode.Hiragana, r) || unicode.Is(unicode.Katakana, r) || unicode.Is(unicode.Hangul, r):
			cjkChars++
		default:
			otherRunes++
		}
	}
	// Heuristic: ~3.5 ASCII chars per token, ~1.5 tokens per CJK ideograph, ~1 token per other rune.
	est := (asciiChars*10+34)/35 + (cjkChars*3+1)/2 + otherRunes
	if est < 1 && utf8.RuneCountInString(text) > 0 {
		return 1
	}
	return est
}

// EstimateBytes approximates token cost for binary multimodal inputs (images/files).
func EstimateBytes(sizeBytes int64, isImage bool) int {
	if sizeBytes <= 0 {
		return 0
	}
	if isImage {
		// Conservative visual tile estimate for high-detail images.
		return 1500
	}
	// PDFs/documents roughly scale with payload size; clamp conservatively.
	est := int(sizeBytes / 6)
	if est < 500 {
		return 500
	}
	return est
}
