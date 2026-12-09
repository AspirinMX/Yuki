package chat

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/AspirinMX/yuki/internal/core/domain"
	"github.com/AspirinMX/yuki/internal/core/memory/summary"
	"github.com/AspirinMX/yuki/pkg/id"
	"github.com/AspirinMX/yuki/pkg/pagination"
)

// Service implements assistant lifecycle, Telegram-style continuous timeline,
// multi-device sync, context reset boundaries, and schedule management.
type Service struct {
	repo                 Repository
	events               EventPublisher
	status               StatusReader
	schedules            ScheduleManager
	memInit              CoreMemoryInitializer
	summaryStarter       summary.Starter
	mediaReader          MediaReader
	defaultModelResolver func(ctx context.Context) (string, domain.ReasoningEffort)
}

// WithDefaultModelResolver dynamically resolves the default chat model & reasoning effort
// from Admin-configured system_settings / provider_models when users create new assistants.
func (s *Service) WithDefaultModelResolver(fn func(ctx context.Context) (string, domain.ReasoningEffort)) *Service {
	s.defaultModelResolver = fn
	return s
}

// WithMediaReader validates attachment ownership and stores authoritative metadata.
func (s *Service) WithMediaReader(reader MediaReader) *Service {
	s.mediaReader = reader
	return s
}

// WithSummaryStarter starts the independent L3 epoch summary workflow after a reset.
func (s *Service) WithSummaryStarter(starter summary.Starter) *Service {
	s.summaryStarter = starter
	return s
}

// NewService constructs a chat Service.
func NewService(
	repo Repository,
	events EventPublisher,
	status StatusReader,
	schedules ScheduleManager,
	memInit CoreMemoryInitializer,
) *Service {
	return &Service{
		repo:      repo,
		events:    events,
		status:    status,
		schedules: schedules,
		memInit:   memInit,
	}
}

// CreateAssistantInput defines parameters to create a new assistant (optionally from a template).
type CreateAssistantInput struct {
	TemplateID    *uuid.UUID   `json:"template_id"`
	Name          string       `json:"name"`
	AvatarAssetID *uuid.UUID   `json:"avatar_asset_id"`
	Bio           string       `json:"bio"`
	SystemPrompt  string       `json:"system_prompt"`
	ModelName     string       `json:"model_name"`
	ModelConfig   *ModelConfig `json:"model_config"`
	ToolConfig    *ToolConfig  `json:"tool_config"`
	Pinned        bool         `json:"pinned"`
}

func (s *Service) CreateAssistant(ctx context.Context, userID uuid.UUID, in CreateAssistantInput) (Assistant, error) {
	modelName := strings.TrimSpace(in.ModelName)
	modelCfg := DefaultModelConfig()
	toolCfg := ToolConfig{TavilyEnabled: true, ReviewPolicy: "default"}
	name := strings.TrimSpace(in.Name)
	bio := strings.TrimSpace(in.Bio)
	sysPrompt := strings.TrimSpace(in.SystemPrompt)

	if in.TemplateID != nil {
		tpl, err := s.repo.GetTemplate(ctx, *in.TemplateID)
		if err != nil {
			return Assistant{}, err
		}
		if name == "" {
			name = tpl.Name
		}
		if bio == "" {
			bio = tpl.Bio
		}
		if sysPrompt == "" {
			sysPrompt = tpl.SystemPrompt
		}
		if modelName == "" {
			modelName = tpl.DefaultModelName
		}
		modelCfg = tpl.DefaultModelConfig
		toolCfg = tpl.DefaultToolConfig
	}

	if name == "" {
		return Assistant{}, domain.ValidationError("assistant name is required")
	}
	if sysPrompt == "" {
		sysPrompt = "You are a helpful, concise personal assistant."
	}
	if modelName == "" {
		if s.defaultModelResolver != nil {
			if m, eff := s.defaultModelResolver(ctx); m != "" || eff != "" {
				if m != "" {
					modelName = m
				}
				if in.TemplateID == nil && in.ModelConfig == nil && eff != "" {
					modelCfg.ReasoningEffort = eff
				}
			}
		}
		if modelName == "" {
			modelName = domain.DefaultModelName
		}
	}
	if in.ModelConfig != nil {
		modelCfg = *in.ModelConfig
	}
	if in.ToolConfig != nil {
		toolCfg = *in.ToolConfig
	}
	normalizedCfg, err := modelCfg.NormalizeAndValidate()
	if err != nil {
		return Assistant{}, err
	}

	now := time.Now().UTC()
	created, err := s.repo.CreateAssistant(ctx, Assistant{
		ID:            id.New(),
		UserID:        userID,
		Name:          name,
		AvatarAssetID: in.AvatarAssetID,
		Bio:           bio,
		SystemPrompt:  sysPrompt,
		ModelName:     modelName,
		ModelConfig:   normalizedCfg,
		ToolConfig:    toolCfg,
		CurrentEpoch:  1,
		Pinned:        in.Pinned,
		CreatedAt:     now,
		UpdatedAt:     now,
	})
	if err != nil {
		return Assistant{}, err
	}
	if s.memInit != nil {
		_ = s.memInit.InitDefaultSections(ctx, userID, created.ID)
	}
	created.Status = domain.StatusIdle
	return created, nil
}

func (s *Service) GetAssistant(ctx context.Context, userID, assistantID uuid.UUID) (Assistant, error) {
	a, err := s.repo.GetAssistant(ctx, userID, assistantID)
	if err != nil {
		return Assistant{}, err
	}
	if s.status != nil {
		a.Status = s.status.GetAssistantStatus(ctx, a.ID)
	} else {
		a.Status = domain.StatusIdle
	}
	return a, nil
}

func (s *Service) ListAssistants(ctx context.Context, userID uuid.UUID, includeArchived bool) ([]Assistant, error) {
	list, err := s.repo.ListAssistants(ctx, userID, includeArchived)
	if err != nil {
		return nil, err
	}
	ids := make([]uuid.UUID, 0, len(list))
	for _, a := range list {
		ids = append(ids, a.ID)
	}
	latest, _ := s.repo.GetLatestMessagesByAssistants(ctx, userID, ids)
	var statuses map[uuid.UUID]domain.AssistantStatus
	if s.status != nil && len(ids) > 0 {
		statuses = s.status.GetAssistantStatuses(ctx, ids)
	}
	for i := range list {
		list[i].Status = statuses[list[i].ID]
		if list[i].Status == "" {
			list[i].Status = domain.StatusIdle
		}
		if msg, ok := latest[list[i].ID]; ok {
			m := msg
			list[i].LastMessage = &m
		}
	}
	return list, nil
}

// UpdateAssistantInput supports partial updates of assistant persona, model, tools, and pin/archive flags.
type UpdateAssistantInput struct {
	Name          *string      `json:"name"`
	AvatarAssetID *uuid.UUID   `json:"avatar_asset_id"`
	Bio           *string      `json:"bio"`
	SystemPrompt  *string      `json:"system_prompt"`
	ModelName     *string      `json:"model_name"`
	ModelConfig   *ModelConfig `json:"model_config"`
	ToolConfig    *ToolConfig  `json:"tool_config"`
	Pinned        *bool        `json:"pinned"`
	Archived      *bool        `json:"archived"`
}

func (s *Service) UpdateAssistant(ctx context.Context, userID, assistantID uuid.UUID, in UpdateAssistantInput) (Assistant, error) {
	existing, err := s.repo.GetAssistant(ctx, userID, assistantID)
	if err != nil {
		return Assistant{}, err
	}
	if in.Name != nil {
		if strings.TrimSpace(*in.Name) == "" {
			return Assistant{}, domain.ValidationError("name cannot be empty")
		}
		existing.Name = strings.TrimSpace(*in.Name)
	}
	if in.AvatarAssetID != nil {
		existing.AvatarAssetID = in.AvatarAssetID
	}
	if in.Bio != nil {
		existing.Bio = strings.TrimSpace(*in.Bio)
	}
	if in.SystemPrompt != nil {
		existing.SystemPrompt = strings.TrimSpace(*in.SystemPrompt)
	}
	if in.ModelName != nil && strings.TrimSpace(*in.ModelName) != "" {
		existing.ModelName = strings.TrimSpace(*in.ModelName)
	}
	if in.ModelConfig != nil {
		norm, err := in.ModelConfig.NormalizeAndValidate()
		if err != nil {
			return Assistant{}, err
		}
		existing.ModelConfig = norm
	}
	if in.ToolConfig != nil {
		existing.ToolConfig = *in.ToolConfig
	}
	if in.Pinned != nil {
		existing.Pinned = *in.Pinned
	}
	if in.Archived != nil {
		existing.Archived = *in.Archived
	}
	existing.UpdatedAt = time.Now().UTC()
	return s.repo.UpdateAssistant(ctx, existing)
}

func (s *Service) DeleteAssistant(ctx context.Context, userID, assistantID uuid.UUID) error {
	if err := s.repo.DeleteAssistant(ctx, userID, assistantID); err != nil {
		return err
	}
	if s.events != nil {
		_ = s.events.PublishEvent(ctx, domain.Event{
			Type: domain.EventAssistantDeleted, UserID: userID, AssistantID: assistantID, Data: struct{}{},
		})
	}
	return nil
}

// ResetContext starts a new L0 epoch without deleting historical messages, inserting a visible boundary event.
func (s *Service) ResetContext(ctx context.Context, userID, assistantID uuid.UUID) (int, Message, error) {
	newEpoch, err := s.repo.IncrementEpoch(ctx, userID, assistantID)
	if err != nil {
		return 0, Message{}, err
	}
	msg, err := s.CreateSystemMessage(ctx, userID, assistantID, fmt.Sprintf("已开启新的上下文窗口 (Epoch %d)", newEpoch), []MessagePart{
		{Type: "context_boundary", Text: fmt.Sprintf("Epoch %d", newEpoch)},
	})
	if s.summaryStarter != nil && newEpoch > 1 {
		_ = s.summaryStarter.StartEpochSummary(ctx, userID, assistantID, newEpoch-1)
	}
	return newEpoch, msg, err
}

// SendUserMessageInput represents a user message posted from frontend/app.
type SendUserMessageInput struct {
	ClientMsgID *string       `json:"client_msg_id"`
	ContentText string        `json:"content_text"`
	Parts       []MessagePart `json:"parts"`
	ReplyToSeq  *int64        `json:"reply_to_seq"`
}

// SendUserMessage atomically appends a user message, broadcasts it to all user devices,
// and signals the Temporal AssistantLoopWorkflow.
func (s *Service) SendUserMessage(ctx context.Context, userID, assistantID uuid.UUID, in SendUserMessageInput) (Message, error) {
	if _, err := s.repo.GetAssistant(ctx, userID, assistantID); err != nil {
		return Message{}, err
	}
	text := strings.TrimSpace(in.ContentText)
	if text == "" && len(in.Parts) == 0 {
		return Message{}, domain.ValidationError("content_text or parts is required")
	}
	parts := append([]MessagePart(nil), in.Parts...)
	for i := range parts {
		p := &parts[i]
		switch p.Type {
		case "image", "file", "audio":
			if p.AssetID == nil || s.mediaReader == nil {
				return Message{}, domain.ValidationError("uploaded asset_id is required for attachments")
			}
			asset, err := s.mediaReader.GetUploadedAsset(ctx, userID, *p.AssetID)
			if err != nil {
				return Message{}, err
			}
			p.MimeType = asset.MimeType
			p.Filename = asset.Filename
			if strings.HasPrefix(strings.ToLower(asset.MimeType), "image/") {
				p.Type = "image"
			} else if p.Type == "image" {
				p.Type = "file"
			}
		default:
			if p.AssetID != nil {
				return Message{}, domain.ValidationError("asset_id requires an attachment part")
			}
		}
	}
	if len(parts) == 0 {
		parts = []MessagePart{{Type: "text", Text: text}}
	}
	now := time.Now().UTC()
	msg, existed, err := s.repo.AppendMessage(ctx, Message{
		ID:          id.New(),
		UserID:      userID,
		AssistantID: assistantID,
		ClientMsgID: in.ClientMsgID,
		Role:        RoleUser,
		SenderType:  SenderUser,
		ContentText: text,
		Parts:       parts,
		ReplyToSeq:  in.ReplyToSeq,
		CreatedAt:   now,
		UpdatedAt:   now,
	})
	if err != nil {
		return Message{}, err
	}
	if existed {
		return msg, nil
	}

	// User has seen up to their own sent message.
	_, _, _ = s.repo.MarkRead(ctx, userID, assistantID, msg.Seq)

	if s.events != nil {
		_ = s.events.PublishEvent(ctx, domain.Event{
			Type:        domain.EventMessageCreated,
			UserID:      userID,
			AssistantID: assistantID,
			Data:        msg,
		})
	}
	return msg, nil
}

func (s *Service) ListPendingUserMessages(ctx context.Context, userID, assistantID uuid.UUID, seqs []int64) ([]Message, error) {
	return s.repo.ListPendingUserMessages(ctx, userID, assistantID, seqs)
}

// CreateAssistantMessage is invoked exclusively by the non-streaming atomic send_message tool.
func (s *Service) CreateAssistantMessage(ctx context.Context, userID, assistantID uuid.UUID, runID, toolCallID *uuid.UUID, content string, parts []MessagePart, replyToSeq *int64) (Message, error) {
	text := strings.TrimSpace(content)
	if text == "" && len(parts) == 0 {
		return Message{}, domain.ValidationError("message content cannot be empty")
	}
	if len(parts) == 0 {
		parts = []MessagePart{{Type: "text", Text: text}}
	}
	now := time.Now().UTC()
	msg, _, err := s.repo.AppendMessage(ctx, Message{
		ID:          id.New(),
		UserID:      userID,
		AssistantID: assistantID,
		Role:        RoleAssistant,
		SenderType:  SenderSendMessage,
		RunID:       runID,
		ToolCallID:  toolCallID,
		ContentText: text,
		Parts:       parts,
		ReplyToSeq:  replyToSeq,
		CreatedAt:   now,
		UpdatedAt:   now,
	})
	if err != nil {
		return Message{}, err
	}
	if s.events != nil {
		_ = s.events.PublishEvent(ctx, domain.Event{
			Type:        domain.EventMessageCreated,
			UserID:      userID,
			AssistantID: assistantID,
			Data:        msg,
		})
		if unread, err := s.repo.CountUnread(ctx, userID, assistantID); err == nil {
			_ = s.events.PublishEvent(ctx, domain.Event{
				Type:        domain.EventAssistantUnread,
				UserID:      userID,
				AssistantID: assistantID,
				Data: map[string]any{
					"last_seq":     msg.Seq,
					"unread_count": unread,
				},
			})
		}
	}
	return msg, nil
}

// CreateSystemMessage records a visible system event bubble (context boundary or hard-stop notice).
func (s *Service) CreateSystemMessage(ctx context.Context, userID, assistantID uuid.UUID, content string, parts []MessagePart) (Message, error) {
	now := time.Now().UTC()
	if len(parts) == 0 {
		parts = []MessagePart{{Type: "text", Text: content}}
	}
	msg, _, err := s.repo.AppendMessage(ctx, Message{
		ID:          id.New(),
		UserID:      userID,
		AssistantID: assistantID,
		Role:        RoleSystemEvent,
		SenderType:  SenderSystem,
		ContentText: content,
		Parts:       parts,
		CreatedAt:   now,
		UpdatedAt:   now,
	})
	if err != nil {
		return Message{}, err
	}
	if s.events != nil {
		_ = s.events.PublishEvent(ctx, domain.Event{
			Type:        domain.EventMessageCreated,
			UserID:      userID,
			AssistantID: assistantID,
			Data:        msg,
		})
	}
	return msg, nil
}

func (s *Service) ListMessages(ctx context.Context, userID, assistantID uuid.UUID, beforeSeq, afterSeq *int64, limit int) ([]Message, error) {
	limit = pagination.ClampLimit(limit, 50, 200)
	return s.repo.ListMessages(ctx, userID, assistantID, beforeSeq, afterSeq, limit)
}

func (s *Service) ListMessagesRange(ctx context.Context, userID, assistantID uuid.UUID, fromSeq, toSeq int64, limit int) ([]Message, error) {
	limit = pagination.ClampLimit(limit, 50, 200)
	return s.repo.ListMessagesRange(ctx, userID, assistantID, fromSeq, toSeq, limit)
}

func (s *Service) MarkRead(ctx context.Context, userID, assistantID uuid.UUID, lastReadSeq int64) (int64, int64, error) {
	newRead, unread, err := s.repo.MarkRead(ctx, userID, assistantID, lastReadSeq)
	if err != nil {
		return 0, 0, err
	}
	if s.events != nil {
		_ = s.events.PublishEvent(ctx, domain.Event{
			Type:        domain.EventAssistantUnread,
			UserID:      userID,
			AssistantID: assistantID,
			Data: map[string]any{
				"last_read_seq": newRead,
				"unread_count":  unread,
			},
		})
	}
	return newRead, unread, nil
}

func (s *Service) SyncBootstrap(ctx context.Context, userID uuid.UUID) (BootstrapPayload, error) {
	list, err := s.ListAssistants(ctx, userID, false)
	if err != nil {
		return BootstrapPayload{}, err
	}
	return BootstrapPayload{
		ServerTime: time.Now().UTC(),
		Assistants: list,
	}, nil
}

func (s *Service) SyncDelta(ctx context.Context, userID uuid.UUID, cursors map[uuid.UUID]int64, limitPerAssistant int) ([]AssistantDelta, error) {
	limitPerAssistant = pagination.ClampLimit(limitPerAssistant, 100, 200)
	list, err := s.repo.ListAssistants(ctx, userID, false)
	if err != nil {
		return nil, err
	}
	deltas := make([]AssistantDelta, 0, len(list))
	for _, a := range list {
		after := cursors[a.ID]
		if a.LastSeq <= after {
			continue
		}
		msgs, err := s.repo.ListMessages(ctx, userID, a.ID, nil, &after, limitPerAssistant)
		if err != nil {
			return nil, err
		}
		deltas = append(deltas, AssistantDelta{
			AssistantID: a.ID,
			LastSeq:     a.LastSeq,
			LastReadSeq: a.LastReadSeq,
			UnreadCount: a.UnreadCount,
			Messages:    msgs,
		})
	}
	return deltas, nil
}

// ===== Assistant Templates (Admin + User read) =====

func (s *Service) ListTemplates(ctx context.Context) ([]AssistantTemplate, error) {
	return s.repo.ListTemplates(ctx)
}

func (s *Service) CreateTemplate(ctx context.Context, tpl AssistantTemplate) (AssistantTemplate, error) {
	if strings.TrimSpace(tpl.Name) == "" {
		return AssistantTemplate{}, domain.ValidationError("template name is required")
	}
	if tpl.DefaultModelName == "" {
		tpl.DefaultModelName = domain.DefaultModelName
	}
	norm, err := tpl.DefaultModelConfig.NormalizeAndValidate()
	if err != nil {
		return AssistantTemplate{}, err
	}
	tpl.ID = id.New()
	tpl.DefaultModelConfig = norm
	now := time.Now().UTC()
	tpl.CreatedAt = now
	tpl.UpdatedAt = now
	return s.repo.CreateTemplate(ctx, tpl)
}

func (s *Service) UpdateTemplate(ctx context.Context, tpl AssistantTemplate) (AssistantTemplate, error) {
	norm, err := tpl.DefaultModelConfig.NormalizeAndValidate()
	if err != nil {
		return AssistantTemplate{}, err
	}
	tpl.DefaultModelConfig = norm
	tpl.UpdatedAt = time.Now().UTC()
	return s.repo.UpdateTemplate(ctx, tpl)
}

func (s *Service) DeleteTemplate(ctx context.Context, tplID uuid.UUID) error {
	return s.repo.DeleteTemplate(ctx, tplID)
}

// ===== Schedules =====

type CreateScheduleInput struct {
	Name            string     `json:"name"`
	ScheduleType    string     `json:"schedule_type"` // cron | once | interval
	CronExpr        string     `json:"cron_expr"`
	IntervalMinutes *int       `json:"interval_minutes"`
	RunAt           *time.Time `json:"run_at"`
	Timezone        string     `json:"timezone"`
	PromptPayload   string     `json:"prompt_payload"`
	Enabled         *bool      `json:"enabled"`
}

const (
	minIntervalMinutes = 10
	maxIntervalMinutes = 30 * 24 * 60
)

func (s *Service) CreateSchedule(ctx context.Context, userID, assistantID uuid.UUID, in CreateScheduleInput) (AssistantSchedule, error) {
	if _, err := s.repo.GetAssistant(ctx, userID, assistantID); err != nil {
		return AssistantSchedule{}, err
	}
	if strings.TrimSpace(in.Name) == "" || strings.TrimSpace(in.PromptPayload) == "" {
		return AssistantSchedule{}, domain.ValidationError("name and prompt_payload are required")
	}
	switch in.ScheduleType {
	case ScheduleTypeCron:
		if strings.TrimSpace(in.CronExpr) == "" {
			return AssistantSchedule{}, domain.ValidationError("cron_expr is required for cron schedules")
		}
		in.IntervalMinutes = nil
	case ScheduleTypeOnce:
		if in.RunAt == nil || in.RunAt.Before(time.Now().UTC().Add(-1*time.Minute)) {
			return AssistantSchedule{}, domain.ValidationError("future run_at is required for once schedules")
		}
		in.IntervalMinutes = nil
	case ScheduleTypeInterval:
		if in.IntervalMinutes == nil || *in.IntervalMinutes < minIntervalMinutes {
			return AssistantSchedule{}, domain.ValidationError("interval_minutes must be at least 10")
		}
		if *in.IntervalMinutes > maxIntervalMinutes {
			return AssistantSchedule{}, domain.ValidationError("interval_minutes must be at most 43200")
		}
		in.CronExpr = ""
		in.RunAt = nil
	default:
		return AssistantSchedule{}, domain.ValidationError("schedule_type must be cron, once, or interval")
	}
	tz := strings.TrimSpace(in.Timezone)
	if tz == "" {
		tz = "Asia/Shanghai"
	}
	if _, err := time.LoadLocation(tz); err != nil {
		return AssistantSchedule{}, domain.ValidationError("invalid timezone %q", tz)
	}
	enabled := true
	if in.Enabled != nil {
		enabled = *in.Enabled
	}
	schedID := id.New()
	now := time.Now().UTC()
	sched := AssistantSchedule{
		ID:                 schedID,
		UserID:             userID,
		AssistantID:        assistantID,
		TemporalScheduleID: fmt.Sprintf("sched:%s:%s", assistantID.String(), schedID.String()),
		Name:               strings.TrimSpace(in.Name),
		ScheduleType:       in.ScheduleType,
		CronExpr:           strings.TrimSpace(in.CronExpr),
		IntervalMinutes:    in.IntervalMinutes,
		RunAt:              in.RunAt,
		Timezone:           tz,
		PromptPayload:      strings.TrimSpace(in.PromptPayload),
		Enabled:            enabled,
		CreatedAt:          now,
		UpdatedAt:          now,
	}
	created, err := s.repo.CreateSchedule(ctx, sched)
	if err != nil {
		return AssistantSchedule{}, err
	}
	if s.schedules != nil {
		if err := s.syncSchedule(ctx, userID, created.ID); err != nil {
			_ = s.repo.DeleteSchedule(ctx, userID, created.ID)
			return AssistantSchedule{}, fmt.Errorf("register temporal schedule: %w", err)
		}
	}
	return created, nil
}

func (s *Service) ListSchedules(ctx context.Context, userID, assistantID uuid.UUID) ([]AssistantSchedule, error) {
	return s.repo.ListSchedules(ctx, userID, assistantID)
}

func (s *Service) ListUserSchedules(ctx context.Context, userID uuid.UUID) ([]AssistantSchedule, error) {
	return s.repo.ListUserSchedules(ctx, userID)
}

type UpdateScheduleInput struct {
	Name            *string    `json:"name"`
	CronExpr        *string    `json:"cron_expr"`
	IntervalMinutes *int       `json:"interval_minutes"`
	RunAt           *time.Time `json:"run_at"`
	Timezone        *string    `json:"timezone"`
	PromptPayload   *string    `json:"prompt_payload"`
	Enabled         *bool      `json:"enabled"`
}

func (s *Service) UpdateSchedule(ctx context.Context, userID, scheduleID uuid.UUID, in UpdateScheduleInput) (AssistantSchedule, error) {
	existing, err := s.repo.GetSchedule(ctx, userID, scheduleID)
	if err != nil {
		return AssistantSchedule{}, err
	}
	if existing.ScheduleType == ScheduleTypeInterval {
		if in.CronExpr != nil || in.RunAt != nil {
			return AssistantSchedule{}, domain.ValidationError("cron_expr and run_at are not used for interval schedules")
		}
		if in.IntervalMinutes != nil {
			if *in.IntervalMinutes < minIntervalMinutes {
				return AssistantSchedule{}, domain.ValidationError("interval_minutes must be at least 10")
			}
			if *in.IntervalMinutes > maxIntervalMinutes {
				return AssistantSchedule{}, domain.ValidationError("interval_minutes must be at most 43200")
			}
			existing.IntervalMinutes = in.IntervalMinutes
		}
	} else if in.IntervalMinutes != nil {
		return AssistantSchedule{}, domain.ValidationError("interval_minutes is only valid for interval schedules")
	}
	if in.Name != nil && strings.TrimSpace(*in.Name) != "" {
		existing.Name = strings.TrimSpace(*in.Name)
	}
	if in.CronExpr != nil {
		existing.CronExpr = strings.TrimSpace(*in.CronExpr)
	}
	if in.RunAt != nil {
		existing.RunAt = in.RunAt
	}
	if in.Timezone != nil && strings.TrimSpace(*in.Timezone) != "" {
		if _, err := time.LoadLocation(*in.Timezone); err != nil {
			return AssistantSchedule{}, domain.ValidationError("invalid timezone %q", *in.Timezone)
		}
		existing.Timezone = strings.TrimSpace(*in.Timezone)
	}
	if in.PromptPayload != nil && strings.TrimSpace(*in.PromptPayload) != "" {
		existing.PromptPayload = strings.TrimSpace(*in.PromptPayload)
	}
	if in.Enabled != nil {
		existing.Enabled = *in.Enabled
	}
	existing.UpdatedAt = time.Now().UTC()
	updated, err := s.repo.UpdateSchedule(ctx, existing)
	if err != nil {
		return AssistantSchedule{}, err
	}
	if s.schedules != nil {
		if err := s.syncSchedule(ctx, userID, updated.ID); err != nil {
			return AssistantSchedule{}, err
		}
	}
	return updated, nil
}

func (s *Service) DeleteSchedule(ctx context.Context, userID, scheduleID uuid.UUID) error {
	return s.repo.DeleteSchedule(ctx, userID, scheduleID)
}

func (s *Service) syncSchedule(ctx context.Context, userID, scheduleID uuid.UUID) error {
	return s.repo.WithActiveSchedule(ctx, userID, scheduleID, func(schedule AssistantSchedule) error {
		return s.schedules.UpsertTemporalSchedule(ctx, schedule)
	})
}

func (s *Service) MarkScheduleTriggered(ctx context.Context, scheduleID uuid.UUID) error {
	return s.repo.MarkScheduleTriggered(ctx, scheduleID)
}

// MarshalParts helper for JSON encoding.
func MarshalParts(parts []MessagePart) []byte {
	if parts == nil {
		return []byte("[]")
	}
	b, err := json.Marshal(parts)
	if err != nil {
		return []byte("[]")
	}
	return b
}
