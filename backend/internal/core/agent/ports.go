package agent

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"

	"github.com/AspirinMX/yuki/internal/core/audit"
	"github.com/AspirinMX/yuki/internal/core/chat"
	"github.com/AspirinMX/yuki/internal/core/codeexec"
	"github.com/AspirinMX/yuki/internal/core/domain"
	"github.com/AspirinMX/yuki/internal/core/media"
	"github.com/AspirinMX/yuki/internal/core/memory/core"
	"github.com/AspirinMX/yuki/internal/core/memory/episodic"
	"github.com/AspirinMX/yuki/internal/core/memory/summary"
	"github.com/AspirinMX/yuki/internal/core/risk"
	"github.com/AspirinMX/yuki/internal/core/sandbox"
)

// Store persists runs, first-class system_reminders, first-class tool_calls,
// chronological context_items (with encrypted reasoning), and self-sent compact checkpoints.
type Store interface {
	CreateRun(ctx context.Context, run Run) (Run, error)
	GetRun(ctx context.Context, userID, runID uuid.UUID) (Run, error)
	AdminGetRun(ctx context.Context, runID uuid.UUID) (Run, error)
	ListRuns(ctx context.Context, userID, assistantID uuid.UUID, limit, offset int) ([]Run, error)
	AdminListRuns(ctx context.Context, status string, minSteps int, limit, offset int) ([]Run, error)
	FinishRun(ctx context.Context, runID uuid.UUID, status string, errInfo json.RawMessage) error

	GetRunTrace(ctx context.Context, userID, runID uuid.UUID) (RunTrace, error)
	AdminGetRunTrace(ctx context.Context, runID uuid.UUID) (RunTrace, error)
	AdminListToolCalls(ctx context.Context, reviewDecision string, limit, offset int) ([]ToolCallRecord, error)
	GetAdminOverview(ctx context.Context) (AdminOverview, error)

	GetLatestCheckpoint(ctx context.Context, userID, assistantID uuid.UUID, epoch int) (*ContextCheckpoint, error)
	ListContextItems(ctx context.Context, userID, assistantID uuid.UUID, epoch int) ([]ContextItem, error)
	GetLastInjectedCoreRev(ctx context.Context, userID, assistantID uuid.UUID, epoch int) (int64, error)
	GetLatestRunUsage(ctx context.Context, userID, assistantID uuid.UUID) (inputTokens, cachedTokens, outputTokens int, err error)

	// PersistStep atomically stores system_reminders, tool_calls, context_items, and updates agent_runs counters.
	PersistStep(ctx context.Context, batch PersistStepBatch) error

	// SaveCompactCheckpoint atomically stores context_checkpoints(newEpoch), copies retained items,
	// and updates assistants.current_epoch.
	SaveCompactCheckpoint(ctx context.Context, cp ContextCheckpoint, retainedItems []ContextItem) error
}

// PersistStepBatch bundles all step artifacts written atomically in Step 6.
type PersistStepBatch struct {
	RunID         uuid.UUID
	StepNo        int
	SoftWarnedAt  *int
	Usage         LLMUsage
	Reminder      *SystemReminderRecord
	ToolCalls     []ToolCallRecord
	ContextItems  []ContextItem
	ProgramResult *StepResult
}

// ProgramPlan stores the provider response before any tools in the step are dispatched.
type ProgramPlan struct {
	Mode       PTCMode
	Epoch      int
	Compacted  bool
	RecentGoal string
	Response   LLMResponse
	Reminder   ReminderBuildResult
	Completed  *StepResult
}

type ProgramJournal interface {
	LoadProgramPlan(ctx context.Context, in StepInput) (*ProgramPlan, error)
	SaveProgramPlan(ctx context.Context, in StepInput, plan ProgramPlan) (ProgramPlan, error)
	// ReserveToolCall returns the prior record if the call was already reserved. Otherwise
	// it inserts the running record and returns its zero-based index in the run.
	ReserveToolCall(ctx context.Context, call ToolCallRecord) (previous *ToolCallRecord, index int, err error)
	CompleteToolCall(ctx context.Context, call ToolCallRecord) error
	CountPriorToolCalls(ctx context.Context, assistantID, runID uuid.UUID, stepNo int) (int, error)
}

// LLMClient communicates exclusively with OpenAI Responses API over HTTP POST + SSE.
type LLMClient interface {
	StreamResponse(
		ctx context.Context,
		req LLMRequest,
		onItemDone func(item LLMInputItem),
		onHeartbeat func(),
	) (LLMResponse, error)
}

// MediaHydrator loads bytes from RustFS (with cache) and produces Base64 Data URIs.
// It must NEVER return remote URLs.
type MediaHydrator interface {
	HydrateBase64DataURI(ctx context.Context, userID, assetID uuid.UUID) (mimeType, filename, dataURI string, err error)
}

// MediaAssetReader resolves user-owned RustFS asset metadata for media_inspect validation.
type MediaAssetReader interface {
	GetAsset(ctx context.Context, userID, assetID uuid.UUID) (media.Asset, error)
}

// EpisodicMemoryService is the narrow L2 episodic memory interface used by tools and unified Curator.
type EpisodicMemoryService interface {
	Record(ctx context.Context, in episodic.RecordInput) (episodic.Memory, error)
	Update(ctx context.Context, in episodic.UpdateInput) (episodic.Memory, error)
	Search(ctx context.Context, in episodic.SearchInput) ([]episodic.SearchHit, error)
	ListTopTags(ctx context.Context, userID, assistantID uuid.UUID, limit int) ([]episodic.TagCount, error)
}

// SummaryMemoryService is the narrow L3 two-stage recall interface used by tools.
type SummaryMemoryService interface {
	SearchSummaries(ctx context.Context, in summary.SearchInput) (summary.SearchResult, error)
	SearchDetails(ctx context.Context, in summary.DetailInput) (summary.DetailResult, error)
}

// BrowserService executes CDP-backed browser actions inside the assistant's microVM.
type BrowserService interface {
	RunBrowser(ctx context.Context, userID, assistantID uuid.UUID, in sandbox.BrowserRequest) (sandbox.BrowserResult, error)
}

// SandboxService is the narrow cloud sandbox interface exposed to built-in sandbox_* agent tools.
type SandboxService interface {
	OpenShell(ctx context.Context, userID, assistantID uuid.UUID, cwd string, env map[string]string) (sandbox.ShellOpenResult, error)
	ExecShell(ctx context.Context, userID, assistantID uuid.UUID, in sandbox.ShellExecInput) (sandbox.ShellExecResult, error)
	PollShell(ctx context.Context, userID, assistantID uuid.UUID, sessionID string, offset int64, waitMS int) (sandbox.ShellPollResult, error)
	InteractShell(ctx context.Context, userID, assistantID uuid.UUID, sessionID, input, signal string, closeSession bool) error
	ReadFile(ctx context.Context, userID, assistantID uuid.UUID, path string, startLine, endLine int) (sandbox.FileReadResult, error)
	ListFiles(ctx context.Context, userID, assistantID uuid.UUID, path, glob string) (sandbox.FileListResult, error)
	WriteFile(ctx context.Context, userID, assistantID uuid.UUID, path, content string) (sandbox.FileWriteResult, error)
	EditFile(ctx context.Context, userID, assistantID uuid.UUID, path string, edits []sandbox.TextEdit, expectedSHA256 string) (sandbox.FileEditResult, error)
	ImportAssetToSandbox(ctx context.Context, userID, assistantID, assetID uuid.UUID, targetPath string) (sandbox.FileImportResult, error)
	ExportFileFromSandbox(ctx context.Context, userID, assistantID uuid.UUID, sourcePath, filename string) (sandbox.FileExportResult, error)
}

// ChatService is the narrow subset of core/chat consumed by the Agent Loop and built-in tools.
type ChatService interface {
	GetAssistant(ctx context.Context, userID, assistantID uuid.UUID) (chat.Assistant, error)
	CreateAssistantMessage(ctx context.Context, userID, assistantID uuid.UUID, runID, toolCallID *uuid.UUID, content string, parts []chat.MessagePart, replyToSeq *int64) (chat.Message, error)
	CreateSystemMessage(ctx context.Context, userID, assistantID uuid.UUID, content string, parts []chat.MessagePart) (chat.Message, error)
	ListMessagesRange(ctx context.Context, userID, assistantID uuid.UUID, fromSeq, toSeq int64, limit int) ([]chat.Message, error)
	ListPendingUserMessages(ctx context.Context, userID, assistantID uuid.UUID, seqs []int64) ([]chat.Message, error)
	CreateSchedule(ctx context.Context, userID, assistantID uuid.UUID, in chat.CreateScheduleInput) (chat.AssistantSchedule, error)
	ListSchedules(ctx context.Context, userID, assistantID uuid.UUID) ([]chat.AssistantSchedule, error)
	DeleteSchedule(ctx context.Context, userID, scheduleID uuid.UUID) error
	MarkScheduleTriggered(ctx context.Context, scheduleID uuid.UUID) error
}

// UserMetaReader resolves user timezone/push tokens for reminders and offline notifications.
type UserMetaReader interface {
	GetUserTimezone(ctx context.Context, userID uuid.UUID) string
	ListActivePushTokens(ctx context.Context, userID uuid.UUID) ([]string, error)
}

// CoreMemoryService is the narrow interface to core/memory/core consumed by Agent Loop & Curator.
type CoreMemoryService interface {
	GetTree(ctx context.Context, userID, assistantID uuid.UUID) (core.Tree, error)
	ListUnseenDeltas(ctx context.Context, userID, assistantID uuid.UUID, afterRev int64, excludeRunID *uuid.UUID, excludeStep int) ([]core.ChangelogEntry, int64, error)
	RenderDeltaReminder(entries []core.ChangelogEntry, revFrom, revTo int64) string
	RenderBaselineSnapshot(tree core.Tree) string
	CreateSection(ctx context.Context, in core.CreateSectionInput) (core.Section, error)
	AddEntry(ctx context.Context, in core.AddEntryInput) (core.Entry, error)
	UpdateEntry(ctx context.Context, in core.UpdateEntryInput) (core.Entry, error)
	DeleteEntry(ctx context.Context, in core.DeleteEntryInput) error
}

// RealtimeBus broadcasts agent lifecycle events and updates typing/tool status indicators.
type RealtimeBus interface {
	PublishEvent(ctx context.Context, evt domain.Event) error
	SetAssistantStatus(ctx context.Context, userID, assistantID uuid.UUID, status domain.AssistantStatus, detail string) error
	HasActiveConnections(ctx context.Context, userID uuid.UUID) bool
}

// PushNotifier sends mobile push notifications (Expo Push) when a user is offline.
type PushNotifier interface {
	SendMessagePush(ctx context.Context, tokens []string, title, body string, data map[string]any) error
}

// Reviewer evaluates high-risk tool invocations inline (replacing human-in-the-loop approval).
type Reviewer interface {
	ReviewToolCall(ctx context.Context, req ReviewRequest) (ReviewDecision, error)
}

// ToolAVCEvaluator checks centrally-dispatched risk policies before Review Agent and tool execution.
type ToolAVCEvaluator interface {
	EvaluateTool(userID, toolName, argsJSON string, callsInRun int) risk.ToolAVCDecision
}

// AuditRecorder emits high-volume audit telemetry (e.g., tool_call_avc) into PostgreSQL audit_outbox_events -> RustFS.
type AuditRecorder interface {
	RecordHighVolume(ctx context.Context, ev audit.Event) error
}

// ToolExecContext carries execution scope into every tool handler.
type ToolExecContext struct {
	UserID              uuid.UUID
	AssistantID         uuid.UUID
	RunID               uuid.UUID
	Epoch               int
	StepNo              int
	ToolCallID          uuid.UUID
	Assistant           chat.Assistant
	Program             *codeexec.Program // Set solely when dispatching a top-level run_code call.
	SuggestDesktopEntry bool              // True when sandbox_* tools succeeded since the last send_message in this run.
}

// InspectAssetRef queues an uploaded image asset_id returned by media_inspect
// for lightweight context_items persistence in Step 6 and Base64 hydration on the next Step 1.
type InspectAssetRef struct {
	AssetID  uuid.UUID
	MimeType string
	Filename string
}

// ToolResult is returned by a tool execution.
type ToolResult struct {
	Output        string
	IsError       bool
	SentMessageID *uuid.UUID
	InspectAssets []InspectAssetRef
}

// Tool is a runnable tool callable by the Agent Loop.
type Tool interface {
	Spec() ToolSpec
	Execute(ctx context.Context, execCtx ToolExecContext, rawArgs json.RawMessage) (ToolResult, error)
}

// DynamicToolProvider exposes per-user dynamic tools (e.g. MCP servers) at runtime.
type DynamicToolProvider interface {
	ListUserTools(ctx context.Context, userID uuid.UUID, allowedServerIDs []uuid.UUID) ([]Tool, error)
}
