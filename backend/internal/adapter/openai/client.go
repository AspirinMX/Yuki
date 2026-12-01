package openai

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/AspirinMX/dot/internal/core/agent"
	"github.com/AspirinMX/dot/internal/core/domain"
)

// Client communicates with OpenAI's Responses API strictly over HTTP POST + SSE.
// Hard platform invariants enforced by this client:
//   - HTTP POST /responses with stream=true, store=false (NEVER WebSocket, NEVER previous_response_id, NEVER compact endpoint)
//   - ALWAYS includes ["reasoning.encrypted_content"] and preserves reasoning items verbatim
//   - Validates 6-level reasoning.effort enum (none|low|medium|high|xhigh|max)
//   - Rejects raw HTTP/S3 URLs in input_image and input_file (requires Base64 data:<mime>;base64,... URIs)
type Client struct {
	apiKey     string
	baseURL    string
	httpClient *http.Client
}

// Config configures the OpenAI Responses API HTTP SSE adapter.
type Config struct {
	APIKey  string
	BaseURL string
	Timeout time.Duration
}

// NewClient constructs an OpenAI Responses API HTTP SSE client.
func NewClient(cfg Config) *Client {
	base := strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
	if base == "" {
		base = "https://api.openai.com/v1"
	}
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = 10 * time.Minute
	}
	return &Client{
		apiKey:  strings.TrimSpace(cfg.APIKey),
		baseURL: base,
		httpClient: &http.Client{
			Timeout: timeout,
		},
	}
}

type responsesAPIRequest struct {
	Model             string           `json:"model"`
	Instructions      string           `json:"instructions,omitempty"`
	Input             []map[string]any `json:"input"`
	Tools             []map[string]any `json:"tools,omitempty"`
	MaxOutputTokens   int              `json:"max_output_tokens,omitempty"`
	Reasoning         *reasoningConfig `json:"reasoning,omitempty"`
	Include           []string         `json:"include"`
	PromptCacheKey    string           `json:"prompt_cache_key,omitempty"`
	ParallelToolCalls bool             `json:"parallel_tool_calls"`
	Stream            bool             `json:"stream"`
	Store             bool             `json:"store"`
}

type reasoningConfig struct {
	Effort  string `json:"effort"`
	Summary string `json:"summary,omitempty"`
}

// StreamResponse executes POST /v1/responses with stream=true and invokes onItemDone immediately
// when each response.output_item.done SSE event arrives (enabling concurrent streaming tool execution).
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

	var encodedTools []map[string]any
	for _, t := range req.Tools {
		encodedTools = append(encodedTools, map[string]any{
			"type":        "function",
			"name":        t.Name,
			"description": t.Description,
			"parameters":  t.Parameters,
		})
	}

	var rc *reasoningConfig
	if req.ReasoningEffort != "" {
		rc = &reasoningConfig{Effort: string(req.ReasoningEffort)}
		if req.ReasoningEffort != domain.ReasoningNone {
			rc.Summary = "auto"
		}
	}

	payload := responsesAPIRequest{
		Model:             req.Model,
		Instructions:      req.Instructions,
		Input:             encodedInput,
		Tools:             encodedTools,
		MaxOutputTokens:   req.MaxOutputTokens,
		Reasoning:         rc,
		Include:           []string{"reasoning.encrypted_content"}, // Invariant #5
		PromptCacheKey:    req.PromptCacheKey,
		ParallelToolCalls: req.ParallelToolCalls,
		Stream:            true,  // Invariant #4: standard HTTP POST + SSE
		Store:             false, // Invariant #4: stateless, no previous_response_id
	}

	bodyBytes, err := json.Marshal(payload)
	if err != nil {
		return agent.LLMResponse{}, fmt.Errorf("marshal responses request: %w", err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/responses", bytes.NewReader(bodyBytes))
	if err != nil {
		return agent.LLMResponse{}, fmt.Errorf("build responses request: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "text/event-stream")
	if c.apiKey != "" {
		httpReq.Header.Set("Authorization", "Bearer "+c.apiKey)
	}

	resp, err := c.httpClient.Do(httpReq)
	if err != nil {
		return agent.LLMResponse{}, fmt.Errorf("execute responses request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		errBody, _ := io.ReadAll(io.LimitReader(resp.Body, 8192))
		return agent.LLMResponse{}, fmt.Errorf("openai responses api status %d: %s", resp.StatusCode, strings.TrimSpace(string(errBody)))
	}

	return parseSSEStream(resp.Body, onItemDone, onHeartbeat)
}

func encodeInputItems(items []agent.LLMInputItem) ([]map[string]any, error) {
	out := make([]map[string]any, 0, len(items))
	for _, it := range items {
		switch it.Type {
		case "message":
			parts := make([]map[string]any, 0, len(it.Content))
			for _, p := range it.Content {
				switch p.Type {
				case "input_text", "output_text":
					parts = append(parts, map[string]any{
						"type": p.Type,
						"text": p.Text,
					})
				case "input_image":
					if !isBase64DataURI(p.ImageURL) {
						return nil, domain.ValidationError("input_image must be a Base64 data URI (data:<mime>;base64,...), never a raw URL")
					}
					part := map[string]any{
						"type":      "input_image",
						"image_url": p.ImageURL,
					}
					if p.Detail != "" {
						part["detail"] = p.Detail
					}
					parts = append(parts, part)
				case "input_file":
					if !isBase64DataURI(p.FileData) {
						return nil, domain.ValidationError("input_file must be a Base64 data URI (data:<mime>;base64,...), never a raw URL")
					}
					part := map[string]any{
						"type":      "input_file",
						"file_data": p.FileData,
					}
					if p.Filename != "" {
						part["filename"] = p.Filename
					}
					parts = append(parts, part)
				default:
					return nil, domain.ValidationError("unsupported content part type %q", p.Type)
				}
			}
			out = append(out, map[string]any{
				"type":    "message",
				"role":    it.Role,
				"content": parts,
			})

		case "reasoning":
			// Invariant #5: Always replay full reasoning item including encrypted_content verbatim.
			m := map[string]any{
				"type": "reasoning",
			}
			if it.ID != "" {
				m["id"] = it.ID
			}
			if it.Summary != nil {
				m["summary"] = it.Summary
			} else {
				m["summary"] = []agent.SummaryText{}
			}
			if it.EncryptedContent != "" {
				m["encrypted_content"] = it.EncryptedContent
			}
			out = append(out, m)

		case "function_call":
			m := map[string]any{
				"type":      "function_call",
				"call_id":   it.CallID,
				"name":      it.Name,
				"arguments": it.Arguments,
			}
			if it.ID != "" {
				m["id"] = it.ID
			}
			out = append(out, m)

		case "function_call_output":
			out = append(out, map[string]any{
				"type":    "function_call_output",
				"call_id": it.CallID,
				"output":  it.Output,
			})

		default:
			return nil, domain.ValidationError("unsupported input item type %q", it.Type)
		}
	}
	return out, nil
}

func isBase64DataURI(s string) bool {
	return strings.HasPrefix(s, "data:") && strings.Contains(s, ";base64,")
}

func parseSSEStream(
	r io.Reader,
	onItemDone func(item agent.LLMInputItem),
	onHeartbeat func(),
) (agent.LLMResponse, error) {
	scanner := bufio.NewScanner(r)
	// Support large encrypted_content reasoning blobs or large tool arguments (up to 16 MB per SSE line).
	scanner.Buffer(make([]byte, 64*1024), 16*1024*1024)

	var (
		res           agent.LLMResponse
		eventType     string
		dataLines     []string
		lastHeartbeat = time.Now()
		seenItemKeys  = make(map[string]struct{})
	)

	flushEvent := func() error {
		if len(dataLines) == 0 {
			eventType = ""
			return nil
		}
		rawData := strings.Join(dataLines, "\n")
		dataLines = dataLines[:0]
		evtName := eventType
		eventType = ""

		if rawData == "[DONE]" {
			return nil
		}

		if onHeartbeat != nil && time.Since(lastHeartbeat) >= 2*time.Second {
			onHeartbeat()
			lastHeartbeat = time.Now()
		}

		var envelope struct {
			Type     string          `json:"type"`
			Item     json.RawMessage `json:"item"`
			Response json.RawMessage `json:"response"`
			Error    *struct {
				Message string `json:"message"`
				Code    string `json:"code"`
			} `json:"error"`
		}
		if err := json.Unmarshal([]byte(rawData), &envelope); err != nil {
			return nil // ignore non-JSON keepalive comments
		}
		if evtName == "" {
			evtName = envelope.Type
		}

		switch evtName {
		case "response.created":
			var meta struct {
				ID string `json:"id"`
			}
			if json.Unmarshal(envelope.Response, &meta) == nil && meta.ID != "" {
				res.ID = meta.ID
			}

		case "response.output_item.done":
			if len(envelope.Item) > 0 {
				item, ok := decodeOutputItem(envelope.Item)
				if ok {
					key := itemDedupKey(item, len(res.OutputItems))
					if _, dup := seenItemKeys[key]; !dup {
						seenItemKeys[key] = struct{}{}
						res.OutputItems = append(res.OutputItems, item)
						if onItemDone != nil {
							onItemDone(item)
						}
					}
				}
			}

		case "response.completed":
			var completed struct {
				ID     string            `json:"id"`
				Output []json.RawMessage `json:"output"`
				Usage  struct {
					InputTokens        int `json:"input_tokens"`
					OutputTokens       int `json:"output_tokens"`
					InputTokensDetails struct {
						CachedTokens int `json:"cached_tokens"`
					} `json:"input_tokens_details"`
					OutputTokensDetails struct {
						ReasoningTokens int `json:"reasoning_tokens"`
					} `json:"output_tokens_details"`
				} `json:"usage"`
			}
			if err := json.Unmarshal(envelope.Response, &completed); err == nil {
				if completed.ID != "" {
					res.ID = completed.ID
				}
				res.Usage = agent.LLMUsage{
					InputTokens:     completed.Usage.InputTokens,
					CachedTokens:    completed.Usage.InputTokensDetails.CachedTokens,
					OutputTokens:    completed.Usage.OutputTokens,
					ReasoningTokens: completed.Usage.OutputTokensDetails.ReasoningTokens,
				}
				// Backfill any output item if server sent it only in response.completed.
				if len(res.OutputItems) == 0 && len(completed.Output) > 0 {
					for _, rawIt := range completed.Output {
						if item, ok := decodeOutputItem(rawIt); ok {
							res.OutputItems = append(res.OutputItems, item)
							if onItemDone != nil {
								onItemDone(item)
							}
						}
					}
				}
			}

		case "response.failed":
			var failed struct {
				Error *struct {
					Message string `json:"message"`
					Code    string `json:"code"`
				} `json:"error"`
			}
			_ = json.Unmarshal(envelope.Response, &failed)
			if failed.Error != nil {
				return fmt.Errorf("openai response failed (%s): %s", failed.Error.Code, failed.Error.Message)
			}
			return fmt.Errorf("openai response failed")

		case "error":
			if envelope.Error != nil {
				return fmt.Errorf("openai stream error (%s): %s", envelope.Error.Code, envelope.Error.Message)
			}
			return fmt.Errorf("openai stream error: %s", rawData)
		}
		return nil
	}

	for scanner.Scan() {
		line := scanner.Text()
		if line == "" {
			if err := flushEvent(); err != nil {
				return agent.LLMResponse{}, err
			}
			continue
		}
		if strings.HasPrefix(line, ":") {
			continue
		}
		if strings.HasPrefix(line, "event:") {
			eventType = strings.TrimSpace(strings.TrimPrefix(line, "event:"))
		} else if strings.HasPrefix(line, "data:") {
			dataLines = append(dataLines, strings.TrimSpace(strings.TrimPrefix(line, "data:")))
		}
	}
	if err := scanner.Err(); err != nil {
		return agent.LLMResponse{}, fmt.Errorf("read openai sse stream: %w", err)
	}
	if err := flushEvent(); err != nil {
		return agent.LLMResponse{}, err
	}
	return res, nil
}

func decodeOutputItem(raw json.RawMessage) (agent.LLMInputItem, bool) {
	var item agent.LLMInputItem
	if err := json.Unmarshal(raw, &item); err != nil {
		return agent.LLMInputItem{}, false
	}
	switch item.Type {
	case "reasoning", "message", "function_call":
		return item, true
	default:
		return agent.LLMInputItem{}, false
	}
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
