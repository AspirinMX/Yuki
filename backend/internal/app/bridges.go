package app

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/AspirinMX/yuki/internal/adapter/kafka"
	"github.com/AspirinMX/yuki/internal/adapter/openai"
	"github.com/AspirinMX/yuki/internal/adapter/postgres"
	"github.com/AspirinMX/yuki/internal/adapter/tavily"
	"github.com/AspirinMX/yuki/internal/adapter/temporal"
	"github.com/AspirinMX/yuki/internal/core/account"
	"github.com/AspirinMX/yuki/internal/core/agent"
	"github.com/AspirinMX/yuki/internal/core/audit"
	"github.com/AspirinMX/yuki/internal/core/chat"
	"github.com/AspirinMX/yuki/internal/core/domain"
	"github.com/AspirinMX/yuki/internal/core/memory/search"
	"github.com/AspirinMX/yuki/internal/core/proactive"
	"github.com/AspirinMX/yuki/internal/core/provider"
	"github.com/AspirinMX/yuki/internal/core/risk"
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

func (b visualLLMBridge) ExtractFromDataURI(ctx context.Context, userID uuid.UUID, model string, effort domain.ReasoningEffort, mimeType, filename, dataURI, prompt string) (string, error) {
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
		PromptCacheKey:    fmt.Sprintf("yuki:visual:%s", userID.String()),
		ParallelToolCalls: false,
		AuditUserID:       userID.String(),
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

// startRiskPolicyWatcher starts a background per-instance Kafka consumer on yuki.risk.policy.v1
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

// providerConnectionTester bridges provider.ConnectionTester to adapter/openai and adapter/tavily probes.
type providerConnectionTester struct{}

func (providerConnectionTester) TestProvider(ctx context.Context, in provider.TestConnectionInput) (provider.TestConnectionResult, error) {
	switch in.Driver {
	case provider.DriverOpenAIResponses:
		ok, latencyMS, found, msg := openai.ProbeOpenAICompatible(ctx, in.BaseURL, in.APIKey, in.Timeout)
		return provider.TestConnectionResult{
			OK:          ok,
			LatencyMS:   latencyMS,
			Message:     msg,
			ModelsFound: found,
		}, nil
	case provider.DriverTavily:
		ok, latencyMS, msg := tavily.ProbeTavily(ctx, in.BaseURL, in.APIKey, in.Timeout)
		return provider.TestConnectionResult{
			OK:        ok,
			LatencyMS: latencyMS,
			Message:   msg,
		}, nil
	default:
		return provider.TestConnectionResult{
			OK:      false,
			Message: "unsupported provider driver",
		}, nil
	}
}

// BuildProviderService constructs the DB-backed provider & model registry shared by api, worker, and indexer.
func BuildProviderService(db *postgres.DB, cfg Config) *provider.Service {
	provRepo := postgres.NewProviderRepository(db)
	return provider.NewService(provRepo, cfg.EncryptionKey, provider.FallbackConfig{
		OpenAIAPIKey:        cfg.OpenAIAPIKey,
		OpenAIBaseURL:       cfg.OpenAIBaseURL,
		DefaultModel:        cfg.OpenAIDefaultModel,
		EmbeddingModel:      cfg.OpenAIEmbeddingModel,
		EmbeddingDimensions: cfg.OpenAIEmbeddingDims,
		TavilyAPIKey:        cfg.TavilyAPIKey,
		TavilyBaseURL:       cfg.TavilyBaseURL,
		TavilyCacheTTL:      cfg.TavilyCacheTTL,
	}, providerConnectionTester{})
}

type settingsGetter interface {
	GetSettings(ctx context.Context) (map[string]json.RawMessage, error)
}

// runtimeSettingsCache reads Admin-configured system_settings with a short 5s TTL so model/effort
// updates made in /settings hot-reload across api, worker, and indexer without restarting.
type runtimeSettingsCache struct {
	getter settingsGetter
	provs  *provider.Service
	cfg    Config
	ttl    time.Duration

	mu        sync.RWMutex
	cached    map[string]json.RawMessage
	expiresAt time.Time
}

func newRuntimeSettingsCache(getter settingsGetter, provs *provider.Service, cfg Config) *runtimeSettingsCache {
	return &runtimeSettingsCache{
		getter: getter,
		provs:  provs,
		cfg:    cfg,
		ttl:    5 * time.Second,
	}
}

func (c *runtimeSettingsCache) snapshot(ctx context.Context) map[string]json.RawMessage {
	if c == nil || c.getter == nil {
		return nil
	}
	now := time.Now()
	c.mu.RLock()
	if c.cached != nil && now.Before(c.expiresAt) {
		out := c.cached
		c.mu.RUnlock()
		return out
	}
	c.mu.RUnlock()

	fresh, err := c.getter.GetSettings(ctx)
	if err != nil {
		c.mu.RLock()
		out := c.cached
		c.mu.RUnlock()
		return out
	}
	c.mu.Lock()
	c.cached = fresh
	c.expiresAt = time.Now().Add(c.ttl)
	c.mu.Unlock()
	return fresh
}

func readJSONString(m map[string]json.RawMessage, key string) string {
	raw, ok := m[key]
	if !ok || len(raw) == 0 {
		return ""
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return strings.TrimSpace(s)
	}
	return ""
}

func (c *runtimeSettingsCache) resolveRoleModel(
	ctx context.Context,
	modelKey, effortKey string,
	fallbackModel string,
	fallbackEffort domain.ReasoningEffort,
) (string, domain.ReasoningEffort) {
	snap := c.snapshot(ctx)
	model := readJSONString(snap, modelKey)
	if model == "" {
		if modelKey == "default_model" && c.provs != nil {
			model = c.provs.DefaultChatModel(ctx)
		}
		if model == "" {
			model = fallbackModel
		}
		if model == "" {
			model = domain.DefaultModelName
		}
	}
	effort := fallbackEffort
	if rawEff := readJSONString(snap, effortKey); rawEff != "" {
		if parsed, err := domain.ParseReasoningEffort(rawEff); err == nil {
			effort = parsed
		}
	}
	if effort == "" {
		effort = domain.ReasoningMedium
	}
	return model, effort
}

func (c *runtimeSettingsCache) DefaultModel(ctx context.Context) (string, domain.ReasoningEffort) {
	return c.resolveRoleModel(ctx, "default_model", "default_reasoning_effort", c.cfg.OpenAIDefaultModel, c.cfg.OpenAIReasoningEffort)
}

func (c *runtimeSettingsCache) ReviewerModel(ctx context.Context) (string, domain.ReasoningEffort) {
	return c.resolveRoleModel(ctx, "reviewer_model", "reviewer_reasoning_effort", c.cfg.ReviewerModel, c.cfg.ReviewerReasoningEffort)
}

func (c *runtimeSettingsCache) CuratorModel(ctx context.Context) (string, domain.ReasoningEffort) {
	return c.resolveRoleModel(ctx, "curator_model", "curator_reasoning_effort", c.cfg.CuratorModel, c.cfg.CuratorReasoningEffort)
}

func (c *runtimeSettingsCache) CompactModel(ctx context.Context) (string, domain.ReasoningEffort) {
	return c.resolveRoleModel(ctx, "compact_model", "compact_reasoning_effort", c.cfg.CompactModel, c.cfg.CompactReasoningEffort)
}

func (c *runtimeSettingsCache) EmbeddingModel(ctx context.Context) string {
	return readJSONString(c.snapshot(ctx), "embedding_model")
}

// buildDynamicLLMClient constructs an OpenAI Responses client routed dynamically via DB providers.
func buildDynamicLLMClient(provSvc *provider.Service, auditHook openai.LLMAuditHook) *openai.DynamicClient {
	return openai.NewDynamicClient(func(ctx context.Context, model string) (openai.ResolvedLLMConfig, error) {
		target, err := provSvc.ResolveLLM(ctx, model)
		if err != nil {
			return openai.ResolvedLLMConfig{}, err
		}
		return openai.ResolvedLLMConfig{
			BaseURL: target.BaseURL,
			APIKey:  target.APIKey,
			Model:   target.ModelID,
			Timeout: target.Timeout,
		}, nil
	}, auditHook)
}

// BuildDynamicEmbeddingClient constructs an OpenAI Embeddings client routed dynamically via DB providers + settings.
func BuildDynamicEmbeddingClient(provSvc *provider.Service, accRepo *postgres.AccountRepository, cfg Config, cache openai.EmbedCache) *openai.DynamicEmbeddingClient {
	var getter settingsGetter
	if accRepo != nil {
		getter = account.NewService(accRepo, nil, account.Config{JWTSecret: cfg.JWTSecret})
	}
	sc := newRuntimeSettingsCache(getter, provSvc, cfg)
	return openai.NewDynamicEmbeddingClient(func(ctx context.Context) (openai.ResolvedEmbeddingConfig, error) {
		prefModel := sc.EmbeddingModel(ctx)
		target, err := provSvc.ResolveEmbedding(ctx, prefModel)
		if err != nil {
			return openai.ResolvedEmbeddingConfig{}, err
		}
		return openai.ResolvedEmbeddingConfig{
			BaseURL:    target.BaseURL,
			APIKey:     target.APIKey,
			Model:      target.ModelID,
			Dimensions: target.Dimensions,
			Timeout:    target.Timeout,
		}, nil
	}, cache, 0)
}

// buildDynamicTavilyClient constructs a Tavily Search/Extract client routed dynamically via DB providers.
func buildDynamicTavilyClient(provSvc *provider.Service, cache tavily.ByteCache) *tavily.DynamicClient {
	return tavily.NewDynamicClient(func(ctx context.Context) (tavily.Config, error) {
		target, err := provSvc.ResolveSearch(ctx)
		if err != nil {
			return tavily.Config{}, err
		}
		return tavily.Config{
			APIKey:   target.APIKey,
			BaseURL:  target.BaseURL,
			CacheTTL: target.CacheTTL,
			Timeout:  target.Timeout,
		}, nil
	}, cache)
}

// proactiveDirectoryBridge adapts account.Service and chat.Service to proactive.UserDirectory
// without introducing cross-core coupling.
type proactiveDirectoryBridge struct {
	accounts *account.Service
	chat     *chat.Service
}

func (b proactiveDirectoryBridge) ListActiveUsers(ctx context.Context, limit, offset int) ([]proactive.UserCandidate, error) {
	users, _, err := b.accounts.ListUsers(ctx, "", limit, offset)
	if err != nil {
		return nil, err
	}
	out := make([]proactive.UserCandidate, 0, len(users))
	for _, u := range users {
		if u.Status != account.StatusActive {
			continue
		}
		out = append(out, proactive.UserCandidate{
			ID:               u.ID,
			Timezone:         u.Settings.Timezone,
			Interests:        u.Settings.Interests,
			ProactiveEnabled: u.Settings.IsProactiveEnabled(),
		})
	}
	return out, nil
}

func (b proactiveDirectoryBridge) ListUserAssistants(ctx context.Context, userID uuid.UUID) ([]proactive.AssistantCandidate, error) {
	assts, err := b.chat.ListAssistants(ctx, userID, false)
	if err != nil {
		return nil, err
	}
	out := make([]proactive.AssistantCandidate, 0, len(assts))
	for _, a := range assts {
		out = append(out, proactive.AssistantCandidate{
			ID:            a.ID,
			Name:          a.Name,
			Busy:          a.Status != "" && a.Status != domain.StatusIdle,
			LastSeq:       a.LastSeq,
			UnreadCount:   a.UnreadCount,
			LastMessageAt: a.LastMessageAt,
		})
	}
	return out, nil
}

func (b proactiveDirectoryBridge) ListRecentMessages(ctx context.Context, userID, assistantID uuid.UUID, limit int) ([]proactive.RecentMessage, error) {
	msgs, err := b.chat.ListMessages(ctx, userID, assistantID, nil, nil, limit)
	if err != nil {
		return nil, err
	}
	out := make([]proactive.RecentMessage, 0, len(msgs))
	for _, m := range msgs {
		out = append(out, proactive.RecentMessage{
			Seq:       m.Seq,
			Role:      m.Role,
			CreatedAt: m.CreatedAt,
		})
	}
	return out, nil
}

// proactiveSignalerBridge forwards proactive events into AssistantLoopWorkflow via Temporal Dispatcher.
type proactiveSignalerBridge struct {
	dispatcher *temporal.Dispatcher
}

func (b proactiveSignalerBridge) SignalProactive(ctx context.Context, userID, assistantID uuid.UUID, evt proactive.ProactiveEvent) error {
	if b.dispatcher == nil {
		return nil
	}
	return b.dispatcher.SignalScheduleDue(ctx, userID, assistantID, agent.DueScheduleEvent{
		ScheduleID:    uuid.Nil,
		Name:          evt.Name,
		PromptPayload: evt.PromptPayload,
		TriggeredAt:   evt.TriggeredAt,
		Kind:          string(evt.Kind),
	})
}
