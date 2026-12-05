package working

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/AspirinMX/yuki/internal/core/domain"
	"github.com/AspirinMX/yuki/pkg/id"
	"github.com/AspirinMX/yuki/pkg/pagination"
)

// DefaultSections are seeded automatically for every newly created assistant.
var DefaultSections = []struct {
	Slug        string
	Title       string
	Description string
	SortOrder   int
}{
	{Slug: "user_profile", Title: "用户画像", Description: "用户身份、职业、时区与长期背景信息", SortOrder: 10},
	{Slug: "preferences", Title: "偏好与习惯", Description: "沟通风格、输出格式、技术与生活偏好", SortOrder: 20},
	{Slug: "active_goals", Title: "当前目标与事项", Description: "正在推进的项目、待办计划与近期状态", SortOrder: 30},
	{Slug: "constraints", Title: "规则与边界", Description: "用户明确要求助手遵守或禁止的行为约束", SortOrder: 40},
}

// Service implements sectioned, entry-based Working Memory with delta-only changelog broadcasting.
type Service struct {
	repo   Repository
	events EventPublisher
}

// NewService constructs a Working Memory Service.
func NewService(repo Repository, events EventPublisher) *Service {
	return &Service{repo: repo, events: events}
}

// InitDefaultSections seeds the default sections idempotently when an assistant is created.
func (s *Service) InitDefaultSections(ctx context.Context, userID, assistantID uuid.UUID) error {
	now := time.Now().UTC()
	for _, def := range DefaultSections {
		_, _, err := s.repo.CreateSection(ctx, Section{
			ID:          id.New(),
			UserID:      userID,
			AssistantID: assistantID,
			Slug:        def.Slug,
			Title:       def.Title,
			Description: def.Description,
			SortOrder:   def.SortOrder,
			CreatedAt:   now,
			UpdatedAt:   now,
		}, nil, nil, UpdatedByUser)
		if err != nil && err != domain.ErrConflict {
			return err
		}
	}
	return nil
}

func (s *Service) GetTree(ctx context.Context, userID, assistantID uuid.UUID) (Tree, error) {
	return s.repo.GetTree(ctx, userID, assistantID)
}

func (s *Service) CreateSection(ctx context.Context, in CreateSectionInput) (Section, error) {
	slug := normalizeSlug(in.Slug)
	title := strings.TrimSpace(in.Title)
	if slug == "" || title == "" {
		return Section{}, domain.ValidationError("slug and title are required")
	}
	updatedBy := normalizeUpdatedBy(in.UpdatedBy)
	now := time.Now().UTC()
	sec, rev, err := s.repo.CreateSection(ctx, Section{
		ID:          id.New(),
		UserID:      in.UserID,
		AssistantID: in.AssistantID,
		Slug:        slug,
		Title:       title,
		Description: strings.TrimSpace(in.Description),
		SortOrder:   in.SortOrder,
		CreatedAt:   now,
		UpdatedAt:   now,
	}, in.OriginRunID, in.OriginStep, updatedBy)
	if err != nil {
		return Section{}, err
	}
	s.broadcastChanged(ctx, in.UserID, in.AssistantID, rev, OpSectionCreated)
	return sec, nil
}

func (s *Service) UpdateSection(ctx context.Context, userID, assistantID, sectionID uuid.UUID, title, description *string, sortOrder *int, updatedBy string) (Section, error) {
	sec, rev, err := s.repo.UpdateSection(ctx, userID, assistantID, sectionID, title, description, sortOrder, normalizeUpdatedBy(updatedBy))
	if err != nil {
		return Section{}, err
	}
	s.broadcastChanged(ctx, userID, assistantID, rev, OpSectionUpdated)
	return sec, nil
}

func (s *Service) DeleteSection(ctx context.Context, userID, assistantID, sectionID uuid.UUID, updatedBy string) error {
	rev, err := s.repo.DeleteSection(ctx, userID, assistantID, sectionID, normalizeUpdatedBy(updatedBy))
	if err != nil {
		return err
	}
	if rev > 0 {
		s.broadcastChanged(ctx, userID, assistantID, rev, OpSectionDeleted)
	}
	return nil
}

func (s *Service) AddEntry(ctx context.Context, in AddEntryInput) (Entry, error) {
	slug := normalizeSlug(in.SectionSlug)
	content := strings.TrimSpace(in.Content)
	if slug == "" || content == "" {
		return Entry{}, domain.ValidationError("section_slug and content are required")
	}
	entryID := id.New()
	key := normalizeSlug(in.EntryKey)
	if key == "" {
		key = "e_" + entryID.String()[:8]
	}
	now := time.Now().UTC()
	entry, rev, err := s.repo.AddEntry(ctx, in.UserID, in.AssistantID, slug, Entry{
		ID:          entryID,
		UserID:      in.UserID,
		AssistantID: in.AssistantID,
		EntryKey:    key,
		Content:     content,
		UpdatedBy:   normalizeUpdatedBy(in.UpdatedBy),
		CreatedAt:   now,
		UpdatedAt:   now,
	}, in.OriginRunID, in.OriginStep)
	if err != nil {
		return Entry{}, err
	}
	s.broadcastChanged(ctx, in.UserID, in.AssistantID, rev, OpEntryAdded)
	return entry, nil
}

func (s *Service) UpdateEntry(ctx context.Context, in UpdateEntryInput) (Entry, error) {
	content := strings.TrimSpace(in.Content)
	if content == "" {
		return Entry{}, domain.ValidationError("content is required")
	}
	entry, rev, err := s.repo.UpdateEntry(ctx, in.UserID, in.AssistantID, in.EntryID, content, in.OriginRunID, in.OriginStep, normalizeUpdatedBy(in.UpdatedBy))
	if err != nil {
		return Entry{}, err
	}
	s.broadcastChanged(ctx, in.UserID, in.AssistantID, rev, OpEntryUpdated)
	return entry, nil
}

func (s *Service) DeleteEntry(ctx context.Context, in DeleteEntryInput) error {
	rev, err := s.repo.DeleteEntry(ctx, in.UserID, in.AssistantID, in.EntryID, in.OriginRunID, in.OriginStep, normalizeUpdatedBy(in.UpdatedBy))
	if err != nil {
		return err
	}
	if rev > 0 {
		s.broadcastChanged(ctx, in.UserID, in.AssistantID, rev, OpEntryDeleted)
	}
	return nil
}

func (s *Service) ListChangelog(ctx context.Context, userID, assistantID uuid.UUID, afterRev int64, limit int) ([]ChangelogEntry, int64, error) {
	limit = pagination.ClampLimit(limit, 50, 200)
	return s.repo.ListChangelog(ctx, userID, assistantID, afterRev, limit)
}

// ListUnseenDeltas returns ONLY working memory mutations after afterRev, skipping mutations
// originated by the main agent itself on the immediately preceding step (anti-echo).
func (s *Service) ListUnseenDeltas(
	ctx context.Context,
	userID, assistantID uuid.UUID,
	afterRev int64,
	excludeRunID *uuid.UUID,
	excludeStep int,
) ([]ChangelogEntry, int64, error) {
	entries, latestRev, err := s.repo.ListChangelog(ctx, userID, assistantID, afterRev, 200)
	if err != nil {
		return nil, afterRev, err
	}
	if len(entries) == 0 {
		return nil, latestRev, nil
	}
	filtered := make([]ChangelogEntry, 0, len(entries))
	for _, e := range entries {
		if excludeRunID != nil && e.UpdatedBy == UpdatedByMainAgent &&
			e.OriginRunID != nil && *e.OriginRunID == *excludeRunID &&
			e.OriginStep != nil && *e.OriginStep == excludeStep {
			continue
		}
		// Skip empty default section creation noise on rev bootstrap if no entries changed.
		if e.Op == OpSectionCreated && e.EntryID == nil && afterRev == 0 && e.UpdatedBy == UpdatedByUser {
			continue
		}
		filtered = append(filtered, e)
	}
	return filtered, latestRev, nil
}

// RenderDeltaReminder formats ONLY the changed entries grouped by section for Step 2 <system-reminder>.
// Platform Invariant #9: NEVER dump the full working memory into per-step reminders.
func (s *Service) RenderDeltaReminder(entries []ChangelogEntry, revFrom, revTo int64) string {
	if len(entries) == 0 {
		return ""
	}
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("[Working Memory Delta rev=%d..%d]\n", revFrom, revTo))

	// Preserve section ordering by first appearance while grouping changes cleanly.
	var sectionOrder []string
	grouped := make(map[string][]ChangelogEntry)
	titles := make(map[string]string)
	for _, e := range entries {
		if _, ok := grouped[e.SectionSlug]; !ok {
			sectionOrder = append(sectionOrder, e.SectionSlug)
			titles[e.SectionSlug] = e.SectionTitle
		}
		grouped[e.SectionSlug] = append(grouped[e.SectionSlug], e)
	}

	for _, slug := range sectionOrder {
		sb.WriteString(fmt.Sprintf("Section %s (%s):\n", slug, titles[slug]))
		for _, e := range grouped[slug] {
			idHint := ""
			if e.EntryID != nil {
				idHint = fmt.Sprintf("id=%s ", e.EntryID.String())
			}
			switch e.Op {
			case OpEntryAdded:
				sb.WriteString(fmt.Sprintf("  + (%skey=%s by=%s) %s\n", idHint, e.EntryKey, e.UpdatedBy, e.NewContent))
			case OpEntryUpdated:
				sb.WriteString(fmt.Sprintf("  ~ (%skey=%s by=%s) %s\n", idHint, e.EntryKey, e.UpdatedBy, e.NewContent))
			case OpEntryDeleted:
				sb.WriteString(fmt.Sprintf("  - (%skey=%s by=%s) (deleted)\n", idHint, e.EntryKey, e.UpdatedBy))
			case OpSectionCreated:
				sb.WriteString(fmt.Sprintf("  + [section created by=%s]\n", e.UpdatedBy))
			case OpSectionDeleted:
				sb.WriteString(fmt.Sprintf("  - [section deleted by=%s]\n", e.UpdatedBy))
			}
		}
	}
	return strings.TrimSpace(sb.String())
}

// RenderBaselineSnapshot renders active working memory sections+entries once for a Compact new-Epoch anchor.
func (s *Service) RenderBaselineSnapshot(tree Tree) string {
	var sb strings.Builder
	hasEntries := false
	for _, sec := range tree.Sections {
		if len(sec.Entries) == 0 {
			continue
		}
		hasEntries = true
		sb.WriteString(fmt.Sprintf("## %s (%s)\n", sec.Title, sec.Slug))
		for _, e := range sec.Entries {
			sb.WriteString(fmt.Sprintf("- [%s | %s] %s\n", e.ID.String(), e.EntryKey, e.Content))
		}
	}
	if !hasEntries {
		return ""
	}
	return strings.TrimSpace(sb.String())
}

func (s *Service) broadcastChanged(ctx context.Context, userID, assistantID uuid.UUID, rev int64, op string) {
	if s.events == nil {
		return
	}
	_ = s.events.PublishEvent(ctx, domain.Event{
		Type:        domain.EventWorkingMemoryChanged,
		UserID:      userID,
		AssistantID: assistantID,
		Data: map[string]any{
			"rev": rev,
			"op":  op,
		},
	})
}

func normalizeSlug(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	s = strings.ReplaceAll(s, " ", "_")
	return s
}

func normalizeUpdatedBy(raw string) string {
	switch raw {
	case UpdatedByMainAgent, UpdatedByMemoryCurator, UpdatedByUser:
		return raw
	default:
		return UpdatedByUser
	}
}
