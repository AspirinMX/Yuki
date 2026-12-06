package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/AspirinMX/yuki/internal/core/agent"
	"github.com/AspirinMX/yuki/internal/core/media"
	"github.com/AspirinMX/yuki/internal/core/memory/archive"
	"github.com/AspirinMX/yuki/internal/core/memory/episodic"
	"github.com/AspirinMX/yuki/pkg/id"
)

// NewEpisodicCuratorTools returns the write-side L2 tools granted to the asynchronous Memory Curator.
func NewEpisodicCuratorTools(ep agent.EpisodicMemoryService) []agent.Tool {
	if ep == nil {
		return nil
	}
	return []agent.Tool{
		&episodicRecordTool{svc: ep},
		&episodicInvalidateTool{svc: ep},
	}
}

// NewMemoryAndMediaTools builds the episodic memory, archive, and media inspection tools for the main agent.
// Note: L2 and L3 are strictly tool-invoked on demand (NEVER auto-stuffed into context).
func NewMemoryAndMediaTools(ep agent.EpisodicMemoryService, ar agent.ArchiveMemoryService, mediaReader agent.MediaAssetReader) []agent.Tool {
	var out []agent.Tool
	if ep != nil {
		out = append(out,
			&episodicSearchTool{svc: ep},
			&episodicRecordTool{svc: ep},
			&episodicInvalidateTool{svc: ep},
		)
	}
	if ar != nil {
		out = append(out, &archiveSearchTool{svc: ar})
	}
	if mediaReader != nil {
		out = append(out, &mediaInspectTool{media: mediaReader})
	}
	return out
}

type episodicSearchTool struct {
	svc agent.EpisodicMemoryService
}

func (t *episodicSearchTool) Spec() agent.ToolSpec {
	return agent.ToolSpec{
		Name:          "episodic_memory_search",
		ProgramAccess: agent.ProgramRead,
		Risk:          agent.RiskSafe,
		Source:        "builtin",
		Description: "Search long-term episodic memories (distilled facts, preferences, decisions, experiences) " +
			"using hybrid BM25 + semantic vector retrieval. Use whenever prior user context or decisions may help.",
		Parameters: json.RawMessage(`{
			"type": "object",
			"properties": {
				"query": {"type": "string", "description": "Natural language query and/or key terms"},
				"scope": {"type": "string", "enum": ["assistant", "global_personal"], "description": "Optional scope; omit to search both current assistant and own global_personal memories"},
				"include_historical": {"type": "boolean", "description": "Include superseded/invalidated older memories"},
				"time_from": {"type": "string", "description": "Optional RFC3339 lower bound on memory valid_from"},
				"time_to": {"type": "string", "description": "Optional RFC3339 upper bound on memory valid_from"},
				"top_k": {"type": "integer", "minimum": 1, "maximum": 30}
			},
			"required": ["query"],
			"additionalProperties": false
		}`),
	}
}

func (t *episodicSearchTool) Execute(ctx context.Context, execCtx agent.ToolExecContext, rawArgs json.RawMessage) (agent.ToolResult, error) {
	var args struct {
		Query             string `json:"query"`
		Scope             string `json:"scope"`
		IncludeHistorical bool   `json:"include_historical"`
		TimeFrom          string `json:"time_from"`
		TimeTo            string `json:"time_to"`
		TopK              int    `json:"top_k"`
	}
	if err := json.Unmarshal(rawArgs, &args); err != nil {
		return agent.ToolResult{IsError: true, Output: fmt.Sprintf(`{"error":"invalid args: %v"}`, err)}, nil
	}
	in := episodic.SearchInput{
		UserID:            execCtx.UserID,
		AssistantID:       execCtx.AssistantID,
		Query:             args.Query,
		Scope:             args.Scope,
		IncludeHistorical: args.IncludeHistorical,
		TopK:              args.TopK,
	}
	if strings.TrimSpace(args.TimeFrom) != "" {
		if ts, err := time.Parse(time.RFC3339, strings.TrimSpace(args.TimeFrom)); err == nil {
			in.TimeFrom = &ts
		}
	}
	if strings.TrimSpace(args.TimeTo) != "" {
		if ts, err := time.Parse(time.RFC3339, strings.TrimSpace(args.TimeTo)); err == nil {
			in.TimeTo = &ts
		}
	}

	hits, err := t.svc.Search(ctx, in)
	if err != nil {
		return agent.ToolResult{IsError: true, Output: fmt.Sprintf(`{"error":%q}`, err.Error())}, nil
	}
	b, _ := json.Marshal(map[string]any{"hits": hits, "count": len(hits)})
	return agent.ToolResult{Output: string(b)}, nil
}

type episodicRecordTool struct {
	svc agent.EpisodicMemoryService
}

func (t *episodicRecordTool) Spec() agent.ToolSpec {
	return agent.ToolSpec{
		Name:          "episodic_memory_record",
		ProgramAccess: agent.ProgramSerial,
		Risk:          agent.RiskSafe,
		Source:        "builtin",
		Description: "Record a concise, self-contained long-term episodic memory (fact, preference, decision, or lesson). " +
			"Pass supersedes_id when replacing an outdated memory.",
		Parameters: json.RawMessage(`{
			"type": "object",
			"properties": {
				"content": {"type": "string", "description": "Concise 1-3 sentence self-contained memory"},
				"tags": {"type": "array", "items": {"type": "string"}, "description": "Free-form topical tags (prefer reusing existing tags)"},
				"scope": {"type": "string", "enum": ["assistant", "global_personal"]},
				"event_at": {"type": "string", "description": "Optional RFC3339 timestamp of the event"},
				"supersedes_id": {"type": "string", "description": "Optional UUID of an outdated episodic memory replaced by this one"}
			},
			"required": ["content"],
			"additionalProperties": false
		}`),
	}
}

func (t *episodicRecordTool) Execute(ctx context.Context, execCtx agent.ToolExecContext, rawArgs json.RawMessage) (agent.ToolResult, error) {
	var args struct {
		Content      string   `json:"content"`
		Tags         []string `json:"tags"`
		Scope        string   `json:"scope"`
		EventAt      string   `json:"event_at"`
		SupersedesID string   `json:"supersedes_id"`
	}
	if err := json.Unmarshal(rawArgs, &args); err != nil {
		return agent.ToolResult{IsError: true, Output: fmt.Sprintf(`{"error":"invalid args: %v"}`, err)}, nil
	}
	rID := execCtx.RunID
	in := episodic.RecordInput{
		UserID:      execCtx.UserID,
		AssistantID: execCtx.AssistantID,
		Scope:       args.Scope,
		Content:     args.Content,
		Tags:        args.Tags,
		SourceRunID: &rID,
	}
	if strings.TrimSpace(args.EventAt) != "" {
		if ts, err := time.Parse(time.RFC3339, strings.TrimSpace(args.EventAt)); err == nil {
			in.EventAt = &ts
		}
	}
	if strings.TrimSpace(args.SupersedesID) != "" {
		supID, err := id.Parse(args.SupersedesID)
		if err != nil {
			return agent.ToolResult{IsError: true, Output: fmt.Sprintf(`{"error":"invalid supersedes_id: %v"}`, err)}, nil
		}
		in.SupersedesID = &supID
	}

	mem, err := t.svc.Record(ctx, in)
	if err != nil {
		return agent.ToolResult{IsError: true, Output: fmt.Sprintf(`{"error":%q}`, err.Error())}, nil
	}
	b, _ := json.Marshal(mem)
	return agent.ToolResult{Output: string(b)}, nil
}

type episodicInvalidateTool struct {
	svc agent.EpisodicMemoryService
}

func (t *episodicInvalidateTool) Spec() agent.ToolSpec {
	return agent.ToolSpec{
		Name:          "episodic_memory_invalidate",
		ProgramAccess: agent.ProgramSerial,
		Risk:          agent.RiskSafe,
		Source:        "builtin",
		Description:   "Mark an obsolete episodic memory invalid so it no longer appears in active search results.",
		Parameters: json.RawMessage(`{
			"type": "object",
			"properties": {
				"memory_id": {"type": "string", "description": "UUID of the episodic memory to invalidate"}
			},
			"required": ["memory_id"],
			"additionalProperties": false
		}`),
	}
}

func (t *episodicInvalidateTool) Execute(ctx context.Context, execCtx agent.ToolExecContext, rawArgs json.RawMessage) (agent.ToolResult, error) {
	var args struct {
		MemoryID string `json:"memory_id"`
	}
	if err := json.Unmarshal(rawArgs, &args); err != nil {
		return agent.ToolResult{IsError: true, Output: fmt.Sprintf(`{"error":"invalid args: %v"}`, err)}, nil
	}
	mid, err := id.Parse(args.MemoryID)
	if err != nil {
		return agent.ToolResult{IsError: true, Output: fmt.Sprintf(`{"error":%q}`, err.Error())}, nil
	}
	mem, err := t.svc.Update(ctx, episodic.UpdateInput{
		UserID:      execCtx.UserID,
		AssistantID: execCtx.AssistantID,
		MemoryID:    mid,
		Invalidate:  true,
	})
	if err != nil {
		return agent.ToolResult{IsError: true, Output: fmt.Sprintf(`{"error":%q}`, err.Error())}, nil
	}
	b, _ := json.Marshal(mem)
	return agent.ToolResult{Output: string(b)}, nil
}

type archiveSearchTool struct {
	svc agent.ArchiveMemoryService
}

func (t *archiveSearchTool) Spec() agent.ToolSpec {
	return agent.ToolSpec{
		Name:          "archive_search",
		ProgramAccess: agent.ProgramRead,
		Risk:          agent.RiskSafe,
		Source:        "builtin",
		Description: "Search the verbatim L3 archive knowledge base (historical chat segments, uploaded docs/code, " +
			"web snapshots, and extracted image/PDF content) with optional neighbor chunk expansion.",
		Parameters: json.RawMessage(`{
			"type": "object",
			"properties": {
				"query": {"type": "string", "description": "Search query, exact error code, symbol, or topic"},
				"source_type": {"type": "string", "enum": ["timeline_segment", "uploaded_file", "visual_document", "web_snapshot", "note"]},
				"doc_id": {"type": "string", "description": "Optional UUID to restrict search to one archive document"},
				"scope": {"type": "string", "enum": ["assistant", "user_vault"]},
				"expand_neighbors": {"type": "boolean", "description": "When true, stitches adjacent chunks (chunk_index -1..+1)"},
				"top_k": {"type": "integer", "minimum": 1, "maximum": 20}
			},
			"required": ["query"],
			"additionalProperties": false
		}`),
	}
}

func (t *archiveSearchTool) Execute(ctx context.Context, execCtx agent.ToolExecContext, rawArgs json.RawMessage) (agent.ToolResult, error) {
	var args struct {
		Query           string `json:"query"`
		SourceType      string `json:"source_type"`
		DocID           string `json:"doc_id"`
		Scope           string `json:"scope"`
		ExpandNeighbors bool   `json:"expand_neighbors"`
		TopK            int    `json:"top_k"`
	}
	if err := json.Unmarshal(rawArgs, &args); err != nil {
		return agent.ToolResult{IsError: true, Output: fmt.Sprintf(`{"error":"invalid args: %v"}`, err)}, nil
	}
	var docPtr *uuid.UUID
	if strings.TrimSpace(args.DocID) != "" {
		parsed, err := id.Parse(args.DocID)
		if err != nil {
			return agent.ToolResult{IsError: true, Output: fmt.Sprintf(`{"error":"invalid doc_id: %v"}`, err)}, nil
		}
		docPtr = &parsed
	}
	hits, err := t.svc.Search(ctx, archive.SearchInput{
		UserID:          execCtx.UserID,
		AssistantID:     execCtx.AssistantID,
		Query:           args.Query,
		SourceType:      args.SourceType,
		DocID:           docPtr,
		Scope:           args.Scope,
		ExpandNeighbors: args.ExpandNeighbors,
		TopK:            args.TopK,
	})
	if err != nil {
		return agent.ToolResult{IsError: true, Output: fmt.Sprintf(`{"error":%q}`, err.Error())}, nil
	}
	b, _ := json.Marshal(map[string]any{"hits": hits, "count": len(hits)})
	return agent.ToolResult{Output: string(b)}, nil
}

type mediaInspectTool struct {
	media agent.MediaAssetReader
}

func (t *mediaInspectTool) Spec() agent.ToolSpec {
	return agent.ToolSpec{
		Name:          "media_inspect",
		ProgramAccess: agent.ProgramSerial,
		Risk:          agent.RiskSafe,
		Source:        "builtin",
		Description: "Load a user image from RustFS by asset_id into the next step as a Base64 " +
			"multimodal input so you can examine a backend-rendered visual preview. Use sandbox_file_import to open the original.",
		Parameters: json.RawMessage(`{
			"type": "object",
			"properties": {
				"asset_id": {"type": "string", "description": "UUID of the image asset to inspect"}
			},
			"required": ["asset_id"],
			"additionalProperties": false
		}`),
	}
}

func (t *mediaInspectTool) Execute(ctx context.Context, execCtx agent.ToolExecContext, rawArgs json.RawMessage) (agent.ToolResult, error) {
	var args struct {
		AssetID string `json:"asset_id"`
	}
	if err := json.Unmarshal(rawArgs, &args); err != nil {
		return agent.ToolResult{IsError: true, Output: fmt.Sprintf(`{"error":"invalid args: %v"}`, err)}, nil
	}
	aid, err := id.Parse(args.AssetID)
	if err != nil {
		return agent.ToolResult{IsError: true, Output: fmt.Sprintf(`{"error":%q}`, err.Error())}, nil
	}
	asset, err := t.media.GetAsset(ctx, execCtx.UserID, aid)
	if err != nil {
		return agent.ToolResult{IsError: true, Output: fmt.Sprintf(`{"error":%q}`, err.Error())}, nil
	}
	if asset.UploadStatus != media.UploadStatusUploaded {
		return agent.ToolResult{IsError: true, Output: `{"error":"asset is not uploaded"}`}, nil
	}
	if !archive.IsSupportedVisualMIME(asset.MimeType) {
		return agent.ToolResult{
			IsError: true,
			Output:  fmt.Sprintf(`{"error":"media_inspect supports only images; asset mime_type %q is not supported"}`, asset.MimeType),
		}, nil
	}
	out, _ := json.Marshal(map[string]any{
		"ok":                   true,
		"asset_id":             asset.ID.String(),
		"filename":             asset.Filename,
		"mime_type":            asset.MimeType,
		"queued_for_next_step": true,
	})
	return agent.ToolResult{
		Output: string(out),
		InspectAssets: []agent.InspectAssetRef{
			{
				AssetID:  asset.ID,
				MimeType: asset.MimeType,
				Filename: asset.Filename,
			},
		},
	}, nil
}
