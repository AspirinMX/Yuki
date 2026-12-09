package creditllm

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/AspirinMX/yuki/internal/core/agent"
	"github.com/AspirinMX/yuki/internal/core/credit"
)

// Client decorates agent.LLMClient with credit metering. The main agent loop is
// billable; compact/reviewer/curator calls are platform-funded.
type Client struct {
	inner   agent.LLMClient
	credits *credit.Service
}

func New(inner agent.LLMClient, credits *credit.Service) *Client {
	return &Client{inner: inner, credits: credits}
}

func (c *Client) StreamResponse(
	ctx context.Context,
	req agent.LLMRequest,
	onItemDone func(item agent.LLMInputItem),
	onHeartbeat func(),
) (agent.LLMResponse, error) {
	userID, userErr := uuid.Parse(req.AuditUserID)
	if req.Billable {
		if userErr != nil || userID == uuid.Nil {
			return agent.LLMResponse{}, fmt.Errorf("billable llm request is missing audit user")
		}
		if err := c.credits.AuthorizeLLM(ctx, userID, req.Model); err != nil {
			return agent.LLMResponse{}, err
		}
	}

	resp, err := c.inner.StreamResponse(ctx, req, onItemDone, onHeartbeat)
	if err != nil {
		return resp, err
	}
	if userErr != nil || userID == uuid.Nil {
		return resp, nil
	}

	source := req.BillingSource
	if source == "" {
		source = "unknown"
	}
	var assistantID, runID *uuid.UUID
	if id, err := uuid.Parse(req.AuditAssistantID); err == nil && id != uuid.Nil {
		assistantID = &id
	}
	if id, err := uuid.Parse(req.AuditRunID); err == nil && id != uuid.Nil {
		runID = &id
	}
	if _, err := c.credits.ChargeLLM(ctx, credit.LLMChargeInput{
		UserID:       userID,
		AssistantID:  assistantID,
		RunID:        runID,
		Source:       source,
		Billable:     req.Billable,
		Model:        req.Model,
		InputTokens:  resp.Usage.InputTokens,
		CachedTokens: resp.Usage.CachedTokens,
		OutputTokens: resp.Usage.OutputTokens,
		ResponseID:   resp.ID,
		OccurredAt:   time.Now().UTC(),
	}); err != nil {
		return resp, fmt.Errorf("credit charge llm: %w", err)
	}
	return resp, nil
}
