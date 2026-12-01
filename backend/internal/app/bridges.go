package app

import (
	"context"
	"log/slog"
	"strings"

	"github.com/google/uuid"

	"github.com/AspirinMX/dot/internal/adapter/kafka"
	"github.com/AspirinMX/dot/internal/adapter/openai"
	"github.com/AspirinMX/dot/internal/core/agent"
	"github.com/AspirinMX/dot/internal/core/audit"
	"github.com/AspirinMX/dot/internal/core/chat"
	"github.com/AspirinMX/dot/internal/core/domain"
	"github.com/AspirinMX/dot/internal/core/memory/search"
	"github.com/AspirinMX/dot/internal/core/risk"
)

// chatTimelineBridge adapts core/chat.Service to core/memory/archive.TimelineReader in the app wiring layer.
type chatTimelineBridge struct {
	chat *chat.Service
}

func (b chatTimelineBridge) ListTimelineTurns(ctx context.Context, userID, assistantID uuid.UUID, fromSeq, toSeq int64, limit int) ([]search.TimelineTurn, error) {
	msgs, err := b.chat.ListMessagesRange(ctx, userID, assistantID, fromSeq, toSeq, limit)
	if err != nil {
		return nil, err
	}
	turns := make([]search.TimelineTurn, 0, len(msgs))
	for _, m := range msgs {
		turns = append(turns, search.TimelineTurn{
			Seq:       m.Seq,
			Role:      m.Role,
			Content:   m.ContentText,
			CreatedAt: m.CreatedAt,
		})
	}
	return turns, nil
}

// visualLLMBridge adapts agent.LLMClient (backed by official openai-go/v3) to archive.VisualLLMCaller
// for unified Image + PDF Base64 extraction into L3 archive.
type visualLLMBridge struct {
	llm agent.LLMClient
}

func (b visualLLMBridge) ExtractFromDataURI(ctx context.Context, model string, effort domain.ReasoningEffort, mimeType, filename, dataURI, prompt string) (string, error) {
	var mediaPart agent.ContentPart
	if strings.HasPrefix(strings.ToLower(mimeType), "image/") {
		mediaPart = agent.ContentPart{
			Type:     "input_image",
			ImageURL: dataURI,
			Detail:   "high",
		}
	} else {
		mediaPart = agent.ContentPart{
			Type:     "input_file",
			FileData: dataURI,
			Filename: filename,
		}
	}

	resp, err := b.llm.StreamResponse(ctx, agent.LLMRequest{
		Model: model,
		Input: []agent.LLMInputItem{
			{
				Type: "message",
				Role: "user",
				Content: []agent.ContentPart{
					{Type: "input_text", Text: prompt},
					mediaPart,
				},
			},
		},
		MaxOutputTokens:   4096,
		ReasoningEffort:   effort,
		ParallelToolCalls: false,
	}, nil, nil)
	if err != nil {
		return "", err
	}

	var out []string
	for _, it := range resp.OutputItems {
		if it.Type == "message" && it.Role == "assistant" {
			for _, p := range it.Content {
				if (p.Type == "output_text" || p.Type == "input_text") && strings.TrimSpace(p.Text) != "" {
					out = append(out, p.Text)
				}
			}
		}
	}
	return strings.Join(out, "\n"), nil
}

// buildLLMAuditHook connects openai.Client raw request/response telemetry to audit.Service
// (Base64 stripped + gzipped to RustFS Claim-Check + Outbox -> Kafka -> ClickHouse),
// dynamically gated by the active Kafka-synced risk policy.
func buildLLMAuditHook(auditSvc *audit.Service, riskSvc *risk.Service, logger *slog.Logger) openai.LLMAuditHook {
	if auditSvc == nil {
		return nil
	}
	return func(ctx context.Context, rec openai.LLMAuditRecord) {
		if riskSvc != nil && !riskSvc.ShouldCaptureLLMRaw() {
			return
		}
		if _, err := auditSvc.RecordLLMRawExchange(ctx, rec.Meta, rec.RawReqJSON, rec.RawRespJSON); err != nil && logger != nil {
			logger.Warn("record llm raw audit exchange failed", "model", rec.Meta.Model, "error", err)
		}
	}
}

// startRiskPolicyWatcher starts a background per-instance Kafka consumer on dot.risk.policy.v1
// so every api and worker node hot-reloads centrally dispatched risk policies monotonically.
func startRiskPolicyWatcher(cfg Config, riskSvc *risk.Service, logger *slog.Logger) func() {
	if riskSvc == nil || len(cfg.KafkaBrokers) == 0 || strings.TrimSpace(cfg.KafkaRiskPolicyTopic) == "" {
		return func() {}
	}
	watcher, err := kafka.NewPolicyWatcher(kafka.PolicyWatcherConfig{
		Brokers:   cfg.KafkaBrokers,
		Topic:     cfg.KafkaRiskPolicyTopic,
		FromStart: true,
	}, logger)
	if err != nil {
		if logger != nil {
			logger.Warn("init kafka risk policy watcher failed; using PG boot snapshot only", "error", err)
		}
		return func() {}
	}

	watchCtx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		err := watcher.Run(watchCtx, func(_ context.Context, pol risk.Policy) error {
			applied, applyErr := riskSvc.ApplyStreamedPolicy(pol)
			if applyErr != nil {
				return applyErr
			}
			if applied && logger != nil {
				logger.Info("hot-reloaded risk policy from kafka", "version", pol.Version, "note", pol.Note)
			}
			return nil
		})
		if err != nil && err != context.Canceled && logger != nil {
			logger.Warn("risk policy watcher exited", "error", err)
		}
	}()

	return func() {
		cancel()
		watcher.Close()
		<-done
	}
}
