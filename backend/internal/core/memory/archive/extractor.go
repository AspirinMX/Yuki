package archive

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"

	"github.com/AspirinMX/yuki/internal/core/domain"
)

// IsSupportedVisualMIME checks whether an asset MIME type belongs to the unified Image + PDF
// Responses API extraction pipeline. Audio/video media are explicitly deferred out of Phase 2.
func IsSupportedVisualMIME(mimeType string) bool {
	m := strings.ToLower(strings.TrimSpace(mimeType))
	return strings.HasPrefix(m, "image/") || m == "application/pdf"
}

// Base64Hydrator reads raw bytes from RustFS (with cache) and produces a strict Base64 Data URI.
type Base64Hydrator interface {
	HydrateBase64DataURI(ctx context.Context, userID, assetID uuid.UUID) (mimeType, filename, dataURI string, err error)
}

// VisualLLMCaller calls gpt-6.2-astra via OpenAI Responses API with an image or PDF Base64 Data URI
// and returns the extracted structured text / OCR transcription.
type VisualLLMCaller interface {
	ExtractFromDataURI(ctx context.Context, userID uuid.UUID, model string, effort domain.ReasoningEffort, mimeType, filename, dataURI, prompt string) (string, error)
}

const visualExtractionPrompt = `Extract all searchable factual content from this image or PDF document for a long-term knowledge archive.
Include:
1. A brief 1-2 sentence overview of what the image or document depicts.
2. Accurate verbatim OCR of key text, tables, error logs, code, dates, amounts, filenames, and identifiers.
Output clean structured Markdown without speculation.`

// UnifiedVisualExtractor handles both images (input_image) and PDFs (input_file) through one
// Responses API Base64 pipeline while explicitly rejecting unsupported audio/video MIME types.
type UnifiedVisualExtractor struct {
	hydrator      Base64Hydrator
	caller        VisualLLMCaller
	model         string
	effort        domain.ReasoningEffort
	modelResolver func(ctx context.Context) (string, domain.ReasoningEffort)
}

// NewUnifiedVisualExtractor creates the unified Image + PDF extractor for L3 archival.
func NewUnifiedVisualExtractor(hydrator Base64Hydrator, caller VisualLLMCaller, model string, effort domain.ReasoningEffort) *UnifiedVisualExtractor {
	if model == "" {
		model = domain.DefaultModelName
	}
	if effort == "" {
		effort = domain.ReasoningLow
	}
	return &UnifiedVisualExtractor{
		hydrator: hydrator,
		caller:   caller,
		model:    model,
		effort:   effort,
	}
}

// WithModelResolver dynamically resolves vision extraction model & effort from live Admin settings.
func (e *UnifiedVisualExtractor) WithModelResolver(fn func(ctx context.Context) (string, domain.ReasoningEffort)) *UnifiedVisualExtractor {
	e.modelResolver = fn
	return e
}

// ExtractVisualDocument hydrates an image or PDF asset to a Base64 Data URI (Platform Invariant #3)
// and extracts structured searchable text via the configured vision-capable Responses model.
func (e *UnifiedVisualExtractor) ExtractVisualDocument(ctx context.Context, userID, assetID uuid.UUID) (string, string, string, error) {
	if e == nil || e.hydrator == nil || e.caller == nil {
		return "", "", "", domain.ValidationError("visual document extractor is not configured")
	}
	mimeType, filename, dataURI, err := e.hydrator.HydrateBase64DataURI(ctx, userID, assetID)
	if err != nil {
		return "", "", "", err
	}
	if !IsSupportedVisualMIME(mimeType) {
		return "", "", "", domain.ValidationError("unsupported media type %q for archive visual extraction (only images and PDFs are supported)", mimeType)
	}
	if !strings.HasPrefix(dataURI, "data:") || !strings.Contains(dataURI, ";base64,") {
		return "", "", "", domain.ValidationError("multimodal invariant violation: expected Base64 data URI")
	}
	model, effort := e.model, e.effort
	if e.modelResolver != nil {
		if m, eff := e.modelResolver(ctx); m != "" || eff != "" {
			if m != "" {
				model = m
			}
			if eff != "" {
				effort = eff
			}
		}
	}
	text, err := e.caller.ExtractFromDataURI(ctx, userID, model, effort, mimeType, filename, dataURI, visualExtractionPrompt)
	if err != nil {
		return "", "", "", fmt.Errorf("extract visual document %s: %w", assetID.String(), err)
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return "", "", "", fmt.Errorf("visual extractor returned empty content for %s", assetID.String())
	}
	return text, filename, mimeType, nil
}
