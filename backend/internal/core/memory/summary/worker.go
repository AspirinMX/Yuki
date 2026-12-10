package summary

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/AspirinMX/yuki/internal/core/domain"
	"github.com/AspirinMX/yuki/internal/core/memory/itemtext"
	"github.com/AspirinMX/yuki/internal/core/memory/search"
	"github.com/AspirinMX/yuki/pkg/id"
	"github.com/AspirinMX/yuki/pkg/tokens"
)

// Worker turns one closed epoch into a summary, Markdown chunks, detail chunks,
// and outbox events. It is driven by the background PostgreSQL summary worker pool.
type Worker struct {
	repo Repository
	llm  LLMClient
	cfg  WorkerConfig
	now  func() time.Time
}

func NewWorker(repo Repository, llm LLMClient, cfg WorkerConfig) *Worker {
	if cfg.MaxSourceTokens <= 0 {
		cfg.MaxSourceTokens = 60000
	}
	if cfg.MaxSegmentOutputTokens <= 0 {
		cfg.MaxSegmentOutputTokens = 2048
	}
	if cfg.MaxSummaryOutputTokens <= 0 {
		cfg.MaxSummaryOutputTokens = 8192
	}
	return &Worker{repo: repo, llm: llm, cfg: cfg, now: time.Now}
}

// ClaimAndRunNext atomically claims the oldest pending/retryable closed epoch
// summary from PostgreSQL and processes it. Returns claimed=false when idle.
func (w *Worker) ClaimAndRunNext(ctx context.Context, maxAttempts int) (bool, error) {
	if w == nil || w.repo == nil || w.llm == nil {
		return false, domain.ValidationError("summary worker is not configured")
	}
	job, ok, err := w.repo.ClaimNextPending(ctx, maxAttempts)
	if err != nil {
		return false, err
	}
	if !ok {
		return false, nil
	}
	return true, w.runJob(ctx, job)
}

func (w *Worker) RunEpoch(ctx context.Context, userID, assistantID uuid.UUID, epoch int) error {
	if w == nil || w.repo == nil || w.llm == nil {
		return domain.ValidationError("summary worker is not configured")
	}
	job, ok, err := w.repo.BeginAttempt(ctx, userID, assistantID, epoch)
	if err != nil {
		return err
	}
	if !ok {
		return nil
	}
	return w.runJob(ctx, job)
}

func (w *Worker) runJob(ctx context.Context, job Summary) error {
	userID, assistantID, epoch := job.UserID, job.AssistantID, job.Epoch
	items, err := w.repo.LoadItems(ctx, userID, assistantID, epoch)
	if err != nil {
		_ = w.repo.Fail(ctx, userID, assistantID, epoch, err.Error())
		return err
	}
	if len(items) == 0 {
		return w.repo.Cancel(ctx, userID, assistantID, epoch, "no context items in epoch")
	}
	lang := DetectLanguage(items)
	summaryMD, model, err := w.generate(ctx, items, lang, userID, assistantID)
	if err != nil {
		_ = w.repo.Fail(ctx, userID, assistantID, epoch, err.Error())
		return err
	}
	summaryMD = cleanSummary(summaryMD)
	if summaryMD == "" {
		err := domain.ValidationError("summary model returned empty content")
		_ = w.repo.Fail(ctx, userID, assistantID, epoch, err.Error())
		return err
	}
	chunks := ChunkMarkdown(summaryMD, 600, 80)
	if len(chunks) == 0 {
		err := domain.ValidationError("summary yielded no indexable chunks")
		_ = w.repo.Fail(ctx, userID, assistantID, epoch, err.Error())
		return err
	}
	now := w.now().UTC()
	sourceTokens := 0
	for _, item := range items {
		sourceTokens += max(item.TokenCount, 0)
	}
	if sourceTokens == 0 {
		sourceTokens = tokens.EstimateText(RenderTranscript(items))
	}
	sum := job
	sum.Status = StatusReady
	sum.SummaryMD = summaryMD
	sum.SummaryText = StripMarkdown(summaryMD)
	sum.Lang = lang
	sum.SourceTokens = sourceTokens
	sum.SummaryTokens = tokens.EstimateText(summaryMD)
	sum.Model = model
	sum.ErrorMessage = ""
	sum.UpdatedAt = now
	sum.FinishedAt = &now
	sum.IndexedAt = &now

	storedChunks := make([]Chunk, 0, len(chunks))
	for _, c := range chunks {
		storedChunks = append(storedChunks, Chunk{
			ID: id.New(), SummaryID: sum.ID, UserID: userID, AssistantID: assistantID,
			Epoch: epoch, ChunkIndex: c.Index, HeadingPath: c.HeadingPath,
			ContentMD: c.ContentMD, ContentText: c.ContentText, TokenCount: c.TokenCount,
			TimeFrom: sum.TimeFrom, TimeTo: sum.TimeTo, Lang: lang, CreatedAt: now,
		})
	}

	itemChunks := make([]ItemChunk, 0)
	itemTexts := make(map[int64]string, len(items))
	for _, item := range items {
		text := strings.TrimSpace(item.SearchText)
		if text == "" {
			text = strings.TrimSpace(itemtext.SearchText(item.ItemType, item.Payload))
		}
		if text == "" {
			continue
		}
		itemTexts[item.ID] = text
		copyItem := item
		copyItem.SearchText = text
		itemChunks = append(itemChunks, BuildItemChunks(copyItem)...)
	}
	events := buildEvents(sum, storedChunks, itemChunks)
	return w.repo.Complete(ctx, CompleteInput{
		Summary: sum, Chunks: storedChunks, ItemChunks: itemChunks, ItemTexts: itemTexts, Events: events,
	})
}

func (w *Worker) generate(ctx context.Context, items []SourceItem, lang string, userID, assistantID uuid.UUID) (string, string, error) {
	transcript := RenderTranscript(items)
	if strings.TrimSpace(transcript) == "" {
		return "", "", domain.ValidationError("epoch transcript is empty")
	}
	segments := SplitTranscript(transcript, w.cfg.MaxSourceTokens)
	model, effort := w.resolveModel(ctx)
	if len(segments) <= 1 {
		text, err := w.llm.Generate(ctx, LLMRequest{
			UserID: userID, AssistantID: assistantID,
			Model: model, Instructions: summaryInstructions(lang), Input: segments[0],
			MaxOutputTokens: w.cfg.MaxSummaryOutputTokens, ReasoningEffort: effort,
			PromptCacheKey: "yuki:summary:" + assistantID.String(),
		})
		return text, model, err
	}
	partials := make([]string, 0, len(segments))
	for i, segment := range segments {
		input := fmt.Sprintf("This is segment %d of %d from one closed epoch.\n\n%s", i+1, len(segments), segment)
		text, err := w.llm.Generate(ctx, LLMRequest{
			UserID: userID, AssistantID: assistantID,
			Model: model, Instructions: summaryInstructions(lang), Input: input,
			MaxOutputTokens: w.cfg.MaxSegmentOutputTokens, ReasoningEffort: effort,
			PromptCacheKey: "yuki:summary:" + assistantID.String(),
		})
		if err != nil {
			return "", model, fmt.Errorf("summary segment %d: %w", i+1, err)
		}
		if strings.TrimSpace(text) == "" {
			return "", model, fmt.Errorf("summary segment %d returned empty content", i+1)
		}
		partials = append(partials, text)
	}
	merged, err := w.reduce(ctx, model, effort, lang, userID, assistantID, partials)
	return merged, model, err
}

func (w *Worker) reduce(ctx context.Context, model string, effort domain.ReasoningEffort, lang string, userID, assistantID uuid.UUID, partials []string) (string, error) {
	for len(partials) > 1 {
		var next []string
		for start := 0; start < len(partials); start += 4 {
			end := min(start+4, len(partials))
			input := strings.Join(partials[start:end], "\n\n---\n\n")
			text, err := w.llm.Generate(ctx, LLMRequest{
				UserID: userID, AssistantID: assistantID,
				Model: model, Instructions: reduceInstructions(lang), Input: input,
				MaxOutputTokens: w.cfg.MaxSummaryOutputTokens, ReasoningEffort: effort,
				PromptCacheKey: "yuki:summary-merger:" + assistantID.String(),
			})
			if err != nil {
				return "", fmt.Errorf("merge partial summaries: %w", err)
			}
			if strings.TrimSpace(text) == "" {
				return "", domain.ValidationError("summary merger returned empty content")
			}
			next = append(next, text)
		}
		if len(next) >= len(partials) {
			break
		}
		partials = next
	}
	if len(partials) == 1 {
		return partials[0], nil
	}
	return "", domain.ValidationError("summary merge produced no content")
}

func (w *Worker) resolveModel(ctx context.Context) (string, domain.ReasoningEffort) {
	model, effort := w.cfg.Model, w.cfg.ReasoningEffort
	if w.cfg.ModelResolver != nil {
		if m, e := w.cfg.ModelResolver(ctx); m != "" || e != "" {
			if m != "" {
				model = m
			}
			if e != "" {
				effort = e
			}
		}
	}
	if model == "" {
		model = domain.DefaultModelName
	}
	if effort == "" {
		effort = domain.ReasoningLow
	}
	return model, effort
}

func cleanSummary(raw string) string {
	text := strings.TrimSpace(raw)
	if strings.HasPrefix(text, "```") {
		if idx := strings.Index(text, "\n"); idx >= 0 {
			text = text[idx+1:]
		}
		text = strings.TrimSuffix(strings.TrimSpace(text), "```")
	}
	return strings.TrimSpace(text)
}

func buildEvents(sum Summary, chunks []Chunk, itemChunks []ItemChunk) []search.OutboxEvent {
	events := make([]search.OutboxEvent, 0, len(chunks)+len(itemChunks))
	for _, c := range chunks {
		summaryID := c.SummaryID
		timeFrom, timeTo := sum.TimeFrom, sum.TimeTo
		events = append(events, search.OutboxEvent{
			EventID: id.New(), EventType: search.EventSummaryChunkUpsert, ID: c.ID,
			UserID: c.UserID, AssistantID: c.AssistantID, SummaryID: &summaryID,
			Epoch: c.Epoch, ChunkIndex: c.ChunkIndex, HeadingPath: c.HeadingPath,
			Content: c.ContentMD, Lang: c.Lang, TimeFrom: &timeFrom, TimeTo: &timeTo,
			IsActive: true, CreatedAt: c.CreatedAt, UpdatedAt: c.CreatedAt,
		})
	}
	for _, c := range itemChunks {
		timeFrom, timeTo := sum.TimeFrom, sum.TimeTo
		events = append(events, search.OutboxEvent{
			EventID: id.New(), EventType: search.EventContextChunkUpsert,
			UserID: sum.UserID, AssistantID: sum.AssistantID, ItemID: c.ItemID,
			ItemType: c.ItemType, Epoch: sum.Epoch, StepNo: c.StepNo, ChunkIndex: c.ChunkIndex,
			Content: c.Content, TokenCount: c.TokenCount, IsActive: true,
			TimeFrom: &timeFrom, TimeTo: &timeTo, CreatedAt: c.CreatedAt, UpdatedAt: c.CreatedAt,
		})
	}
	return events
}
