package openai

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	sdk "github.com/openai/openai-go/v3"
	"github.com/openai/openai-go/v3/option"
	"github.com/openai/openai-go/v3/responses"
	"github.com/openai/openai-go/v3/shared"

	"github.com/AspirinMX/yuki/internal/core/agent"
	"github.com/AspirinMX/yuki/internal/core/audit"
	"github.com/AspirinMX/yuki/internal/core/domain"
	"github.com/AspirinMX/yuki/pkg/crypto"
)

// maxPromptCacheKeyLen is OpenAI Responses API's maximum length for prompt_cache_key.
const maxPromptCacheKeyLen = 64

// LLMAuditRecord carries a captured raw upstream OpenAI Responses API request/response
// pair alongside latency and token usage metadata. Downstream audit service strips all
// inline Base64 data URIs before gzip-archiving to RustFS (outbound calls to OpenAI are untouched).
type LLMAuditRecord struct {
	Meta        audit.LLMRawAuditMeta
	RawReqJSON  []byte
	RawRespJSON []byte
}

// LLMAuditHook receives raw LLM request/response audit records on a best-effort basis.
type LLMAuditHook func(ctx context.Context, rec LLMAuditRecord)

// Client communicates with OpenAI's Responses API and Embeddings API via the official
// github.com/openai/openai-go/v3 SDK while strictly enforcing Yuki's platform invariants:
//   - HTTP POST /responses with stream=true, store=false (NEVER WebSocket, NEVER previous_response_id, NEVER compact endpoint)
//   - ALWAYS includes ["reasoning.encrypted_content"] and replays reasoning items verbatim across model switches
//   - Validates 6-level reasoning.effort enum (none|low|medium|high|xhigh|max)
//   - Rejects raw HTTP/S3 URLs in input_image and input_file (requires Base64 data:<mime>;base64,... URIs)
type Client struct {
	sdk       sdk.Client
	auditHook LLMAuditHook
}

// Config configures the OpenAI official SDK adapter.
type Config struct {
	APIKey     string
	BaseURL    string
	Timeout    time.Duration
	HTTPClient *http.Client
	AuditHook  LLMAuditHook
}

// NewClient constructs an OpenAI adapter backed by github.com/openai/openai-go/v3.
func NewClient(cfg Config) *Client {
	base := strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
	if base == "" {
		base = "https://api.openai.com/v1"
	}
	// Ensure trailing slash so openai-go joins relative paths cleanly (e.g. /v1/ + responses).
	baseWithSlash := base + "/"

	hc := cfg.HTTPClient
	if hc == nil {
		timeout := cfg.Timeout
		if timeout <= 0 {
			timeout = 10 * time.Minute
		}
		hc = &http.Client{Timeout: timeout}
	}

	opts := []option.RequestOption{
		option.WithBaseURL(baseWithSlash),
		option.WithHTTPClient(hc),
		option.WithMaxRetries(2),
	}
	if key := strings.TrimSpace(cfg.APIKey); key != "" {
		opts = append(opts, option.WithAPIKey(key))
	} else {
		opts = append(opts, option.WithAPIKey("sk-unconfigured"))
	}

	return &Client{
		sdk:       sdk.NewClient(opts...),
		auditHook: cfg.AuditHook,
	}
}

// WithAuditHook attaches or replaces the raw LLM request/response audit hook.
func (c *Client) WithAuditHook(h LLMAuditHook) *Client {
	c.auditHook = h
	return c
}

// StreamResponse executes POST /v1/responses via NewStreaming (HTTP POST + SSE) and invokes
// onItemDone immediately upon each response.output_item.done event.
func (c *Client) StreamResponse(
	ctx context.Context,
	req agent.LLMRequest,
	onItemDone func(item agent.LLMInputItem),
	onHeartbeat func(),
) (agent.LLMResponse, error) {
	if req.Model == "" {
		req.Model = domain.DefaultModelName
	}
	if req.MaxOutputTokens > domain.AstraMaxOutputTokens {
		return agent.LLMResponse{}, domain.ValidationError("max_output_tokens %d exceeds gpt-6.2-astra max %d", req.MaxOutputTokens, domain.AstraMaxOutputTokens)
	}
	if req.ReasoningEffort != "" {
		if err := req.ReasoningEffort.Validate(); err != nil {
			return agent.LLMResponse{}, err
		}
	}

	encodedInput, err := encodeInputItems(req.Input)
	if err != nil {
		return agent.LLMResponse{}, err
	}

	params := responses.ResponseNewParams{
		Model: shared.ResponsesModel(req.Model),
		Input: responses.ResponseNewParamsInputUnion{
			OfInputItemList: encodedInput,
		},
		Include: []responses.ResponseIncludable{
			responses.ResponseIncludableReasoningEncryptedContent, // Platform Invariant #5
		},
		ParallelToolCalls: sdk.Bool(req.ParallelToolCalls),
		Store:             sdk.Bool(false), // Platform Invariant #4: stateless, no previous_response_id
	}
	if strings.TrimSpace(req.Instructions) != "" {
		params.Instructions = sdk.String(req.Instructions)
	}
	if req.MaxOutputTokens > 0 {
		params.MaxOutputTokens = sdk.Int(int64(req.MaxOutputTokens))
	}
	cacheKey := normalizePromptCacheKey(req.PromptCacheKey, req.Model, req.Instructions)
	params.PromptCacheKey = sdk.String(cacheKey)
	if req.ReasoningEffort != "" {
		rp := shared.ReasoningParam{
			Effort: shared.ReasoningEffort(req.ReasoningEffort),
		}
		if req.ReasoningEffort != domain.ReasoningNone {
			rp.Summary = shared.ReasoningSummaryAuto
		}
		params.Reasoning = rp
	}

	if len(req.Tools) > 0 {
		params.Tools = make([]responses.ToolUnionParam, 0, len(req.Tools))
		for _, t := range req.Tools {
			var schemaMap map[string]any
			if len(t.Parameters) > 0 {
				if err := json.Unmarshal(t.Parameters, &schemaMap); err != nil {
					return agent.LLMResponse{}, fmt.Errorf("decode tool %q parameters schema: %w", t.Name, err)
				}
			}
			if schemaMap == nil {
				schemaMap = map[string]any{"type": "object", "properties": map[string]any{}}
			}
			fn := responses.ToolParamOfFunction(t.Name, schemaMap, false)
			if fn.OfFunction != nil && strings.TrimSpace(t.Description) != "" {
				fn.OfFunction.Description = sdk.String(t.Description)
			}
			params.Tools = append(params.Tools, fn)
		}
	}

	startedAt := time.Now()
	var rawReqJSON []byte
	if c.auditHook != nil {
		rawReqJSON, _ = json.Marshal(params)
	}

	var (
		res           agent.LLMResponse
		streamErr     error
		lastHeartbeat = time.Now()
		seenItemKeys  = make(map[string]struct{})
	)
	if c.auditHook != nil {
		defer func() {
			statusCode := http.StatusOK
			errMsg := ""
			if streamErr != nil {
				statusCode = http.StatusBadGateway
				errMsg = streamErr.Error()
			}
			rawRespJSON, _ := json.Marshal(res)
			auditCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
			defer cancel()
			c.auditHook(auditCtx, LLMAuditRecord{
				Meta: audit.LLMRawAuditMeta{
					UserID:          req.AuditUserID,
					AssistantID:     req.AuditAssistantID,
					RunID:           req.AuditRunID,
					StepNo:          req.AuditStepNo,
					Model:           req.Model,
					ReasoningEffort: string(req.ReasoningEffort),
					PromptCacheKey:  cacheKey,
					StatusCode:      statusCode,
					LatencyMS:       time.Since(startedAt).Milliseconds(),
					InputTokens:     res.Usage.InputTokens,
					CachedTokens:    res.Usage.CachedTokens,
					OutputTokens:    res.Usage.OutputTokens,
					ReasoningTokens: res.Usage.ReasoningTokens,
					ErrorMessage:    errMsg,
				},
				RawReqJSON:  rawReqJSON,
				RawRespJSON: rawRespJSON,
			})
		}()
	}

	stream := c.sdk.Responses.NewStreaming(ctx, params)
	defer stream.Close()

	for stream.Next() {
		if onHeartbeat != nil && time.Since(lastHeartbeat) >= 2*time.Second {
			onHeartbeat()
			lastHeartbeat = time.Now()
		}

		evt := stream.Current()
		switch evt.Type {
		case "response.created":
			if evt.Response.ID != "" {
				res.ID = evt.Response.ID
			}

		case "response.output_item.done":
			if item, ok := decodeOutputItem(evt.Item); ok {
				key := itemDedupKey(item, len(res.OutputItems))
				if _, dup := seenItemKeys[key]; !dup {
					seenItemKeys[key] = struct{}{}
					res.OutputItems = append(res.OutputItems, item)
					if onItemDone != nil {
						onItemDone(item)
					}
				}
			}

		case "response.completed":
			if evt.Response.ID != "" {
				res.ID = evt.Response.ID
			}
			res.Usage = agent.LLMUsage{
				InputTokens:     int(evt.Response.Usage.InputTokens),
				CachedTokens:    int(evt.Response.Usage.InputTokensDetails.CachedTokens),
				OutputTokens:    int(evt.Response.Usage.OutputTokens),
				ReasoningTokens: int(evt.Response.Usage.OutputTokensDetails.ReasoningTokens),
			}
			if len(res.OutputItems) == 0 && len(evt.Response.Output) > 0 {
				for _, out := range evt.Response.Output {
					if item, ok := decodeOutputItem(out); ok {
						res.OutputItems = append(res.OutputItems, item)
						if onItemDone != nil {
							onItemDone(item)
						}
					}
				}
			}

		case "response.failed":
			if evt.Response.Error.Message != "" {
				streamErr = fmt.Errorf("openai response failed (%s): %s", evt.Response.Error.Code, evt.Response.Error.Message)
				return agent.LLMResponse{}, streamErr
			}
			streamErr = fmt.Errorf("openai response failed")
			return agent.LLMResponse{}, streamErr

		case "error":
			streamErr = fmt.Errorf("openai stream error (%s): %s", evt.Code, evt.Message)
			return agent.LLMResponse{}, streamErr
		}
	}

	if err := stream.Err(); err != nil {
		streamErr = fmt.Errorf("openai responses stream: %w", err)
		return agent.LLMResponse{}, streamErr
	}
	return res, nil
}

func encodeInputItems(items []agent.LLMInputItem) (responses.ResponseInputParam, error) {
	out := make(responses.ResponseInputParam, 0, len(items))
	for _, it := range items {
		switch it.Type {
		case "message":
			if it.Role == "assistant" {
				outParts := make([]responses.ResponseOutputMessageContentUnionParam, 0, len(it.Content))
				for _, p := range it.Content {
					if p.Type == "output_text" || p.Type == "input_text" {
						outParts = append(outParts, responses.ResponseOutputMessageContentUnionParam{
							OfOutputText: &responses.ResponseOutputTextParam{
								Text: p.Text,
							},
						})
					}
				}
				msgID := it.ID
				if msgID == "" {
					msgID = "msg_replayed"
				}
				out = append(out, responses.ResponseInputItemUnionParam{
					OfOutputMessage: &responses.ResponseOutputMessageParam{
						ID:      msgID,
						Content: outParts,
						Status:  responses.ResponseOutputMessageStatusCompleted,
					},
				})
				continue
			}

			parts := make(responses.ResponseInputMessageContentListParam, 0, len(it.Content))
			for _, p := range it.Content {
				switch p.Type {
				case "input_text", "output_text":
					parts = append(parts, responses.ResponseInputContentParamOfInputText(p.Text))

				case "input_image":
					if !isBase64DataURI(p.ImageURL) {
						return nil, domain.ValidationError("input_image must be a Base64 data URI (data:<mime>;base64,...), never a raw URL")
					}
					detail := responses.ResponseInputImageDetailAuto
					if p.Detail != "" {
						detail = responses.ResponseInputImageDetail(p.Detail)
					}
					imgPart := responses.ResponseInputContentParamOfInputImage(detail)
					imgPart.OfInputImage.ImageURL = sdk.String(p.ImageURL)
					parts = append(parts, imgPart)

				case "input_file":
					if !isBase64DataURI(p.FileData) {
						return nil, domain.ValidationError("input_file must be a Base64 data URI (data:<mime>;base64,...), never a raw URL")
					}
					fp := &responses.ResponseInputFileParam{
						FileData: sdk.String(p.FileData),
					}
					if p.Filename != "" {
						fp.Filename = sdk.String(p.Filename)
					}
					parts = append(parts, responses.ResponseInputContentUnionParam{OfInputFile: fp})

				default:
					return nil, domain.ValidationError("unsupported content part type %q", p.Type)
				}
			}

			role := responses.EasyInputMessageRoleUser
			if it.Role != "" {
				role = responses.EasyInputMessageRole(it.Role)
			}
			out = append(out, responses.ResponseInputItemParamOfMessage(parts, role))

		case "reasoning":
			// Platform Invariant #5: ALWAYS replay full reasoning item including encrypted_content verbatim.
			summaries := make([]responses.ResponseReasoningItemSummaryParam, 0, len(it.Summary))
			for _, s := range it.Summary {
				summaries = append(summaries, responses.ResponseReasoningItemSummaryParam{
					Text: s.Text,
				})
			}
			rp := &responses.ResponseReasoningItemParam{
				ID:      it.ID,
				Summary: summaries,
			}
			if it.EncryptedContent != "" {
				rp.EncryptedContent = sdk.String(it.EncryptedContent)
			}
			out = append(out, responses.ResponseInputItemUnionParam{OfReasoning: rp})

		case "function_call":
			fc := &responses.ResponseFunctionToolCallParam{
				CallID:    it.CallID,
				Name:      it.Name,
				Arguments: it.Arguments,
			}
			if it.ID != "" {
				fc.ID = sdk.String(it.ID)
			}
			out = append(out, responses.ResponseInputItemUnionParam{OfFunctionCall: fc})

		case "function_call_output":
			fco := responses.ResponseInputItemParamOfFunctionCallOutput(it.Output)
			if fco.OfFunctionCallOutput != nil {
				fco.OfFunctionCallOutput.CallID = sdk.String(it.CallID)
			}
			out = append(out, fco)

		default:
			return nil, domain.ValidationError("unsupported input item type %q", it.Type)
		}
	}
	return out, nil
}

func decodeOutputItem(out responses.ResponseOutputItemUnion) (agent.LLMInputItem, bool) {
	switch out.Type {
	case "reasoning":
		r := out.AsReasoning()
		summaries := make([]agent.SummaryText, 0, len(r.Summary))
		for _, s := range r.Summary {
			summaries = append(summaries, agent.SummaryText{
				Type: string(s.Type),
				Text: s.Text,
			})
		}
		return agent.LLMInputItem{
			Type:             "reasoning",
			ID:               r.ID,
			Summary:          summaries,
			EncryptedContent: r.EncryptedContent,
		}, true

	case "message":
		m := out.AsMessage()
		parts := make([]agent.ContentPart, 0, len(m.Content))
		for _, c := range m.Content {
			if c.Type == "output_text" {
				parts = append(parts, agent.ContentPart{
					Type: "output_text",
					Text: c.Text,
				})
			}
		}
		return agent.LLMInputItem{
			Type:    "message",
			ID:      m.ID,
			Role:    "assistant",
			Content: parts,
		}, true

	case "function_call":
		fc := out.AsFunctionCall()
		return agent.LLMInputItem{
			Type:      "function_call",
			ID:        fc.ID,
			CallID:    fc.CallID,
			Name:      fc.Name,
			Arguments: fc.Arguments,
		}, true

	default:
		return agent.LLMInputItem{}, false
	}
}

func isBase64DataURI(s string) bool {
	return strings.HasPrefix(s, "data:") && strings.Contains(s, ";base64,")
}

// normalizePromptCacheKey guarantees every outbound POST /v1/responses request carries a
// deterministic, non-empty prompt_cache_key within OpenAI's 64-character specification limit.
func normalizePromptCacheKey(raw, model, instructions string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		sum := crypto.SHA256Hex([]byte(model + "\n" + instructions))
		return "yuki:auto:" + sum[:32]
	}
	if len(trimmed) > maxPromptCacheKeyLen {
		sum := crypto.SHA256Hex([]byte(trimmed))
		return "yuki:" + sum[:48]
	}
	return trimmed
}

func itemDedupKey(item agent.LLMInputItem, idx int) string {
	if item.Type == "function_call" && item.CallID != "" {
		return "fc:" + item.CallID
	}
	if item.ID != "" {
		return item.Type + ":" + item.ID
	}
	return fmt.Sprintf("%s:#%d", item.Type, idx)
}
