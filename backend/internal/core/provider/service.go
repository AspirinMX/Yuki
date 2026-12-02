package provider

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/AspirinMX/yuki/internal/core/domain"
	"github.com/AspirinMX/yuki/pkg/crypto"
	"github.com/AspirinMX/yuki/pkg/id"
)

const (
	defaultCacheTTL           = 5 * time.Second
	defaultOpenAIBaseURL      = "https://api.openai.com/v1"
	defaultTavilyBaseURL      = "https://api.tavily.com"
	defaultEmbeddingModel     = "text-embedding-3-small"
	defaultEmbeddingDims      = 512
	defaultLLMTimeoutSec      = 600
	defaultSearchTimeoutSec   = 30
	defaultSearchCacheTTLSec  = 600
	maxCustomModelInputTokens = 2_000_000
	maxCustomModelOutputToks  = 512_000
)

type cachedSnapshot struct {
	providers []Provider
	models    []Model
	expiresAt time.Time
}

// Service manages Admin-configured LLM & Search providers, encrypted API keys, model catalogs,
// and low-latency cached runtime resolution across api, worker, and indexer processes.
type Service struct {
	repo     Repository
	tester   ConnectionTester
	key32    []byte
	fallback FallbackConfig
	cacheTTL time.Duration

	mu       sync.RWMutex
	snapshot *cachedSnapshot
}

// NewService creates a provider & model registry service.
func NewService(repo Repository, encryptionKey string, fallback FallbackConfig, tester ConnectionTester) *Service {
	return &Service{
		repo:     repo,
		tester:   tester,
		key32:    crypto.DeriveKey32(encryptionKey),
		fallback: fallback,
		cacheTTL: defaultCacheTTL,
	}
}

// WithCacheTTL overrides the in-memory runtime resolution TTL (primarily for unit tests).
func (s *Service) WithCacheTTL(ttl time.Duration) *Service {
	if ttl > 0 {
		s.cacheTTL = ttl
	}
	return s
}

// InvalidateCache clears the local snapshot so the next runtime lookup reloads from PostgreSQL.
func (s *Service) InvalidateCache() {
	s.mu.Lock()
	s.snapshot = nil
	s.mu.Unlock()
}

// ListProviders returns all configured providers (optionally filtered by category) with nested models.
func (s *Service) ListProviders(ctx context.Context, category string) ([]Provider, error) {
	cat := strings.TrimSpace(strings.ToLower(category))
	if cat != "" && cat != CategoryLLM && cat != CategorySearch {
		return nil, domain.ValidationError("category must be llm or search")
	}
	providers, err := s.repo.ListProviders(ctx, cat)
	if err != nil {
		return nil, err
	}
	models, err := s.repo.ListModels(ctx, nil, "")
	if err != nil {
		return nil, err
	}
	byProvider := make(map[uuid.UUID][]Model, len(providers))
	nameByProvider := make(map[uuid.UUID]string, len(providers))
	for _, p := range providers {
		nameByProvider[p.ID] = p.Name
	}
	for _, m := range models {
		m.ProviderName = nameByProvider[m.ProviderID]
		byProvider[m.ProviderID] = append(byProvider[m.ProviderID], m)
	}
	for i := range providers {
		providers[i].HasAPIKey = len(providers[i].APIKeyEnc) > 0
		providers[i].APIKeyEnc = nil
		providers[i].Models = byProvider[providers[i].ID]
		if providers[i].Models == nil {
			providers[i].Models = []Model{}
		}
	}
	return providers, nil
}

// CreateProvider validates, encrypts the API key, and persists a new LLM or Search provider.
func (s *Service) CreateProvider(ctx context.Context, in CreateProviderInput) (Provider, error) {
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return Provider{}, domain.ValidationError("provider name is required")
	}
	cat := strings.TrimSpace(strings.ToLower(in.Category))
	drv := strings.TrimSpace(strings.ToLower(in.Driver))
	if err := validateCategoryDriver(cat, drv); err != nil {
		return Provider{}, err
	}
	baseURL, err := normalizeBaseURL(in.BaseURL, drv)
	if err != nil {
		return Provider{}, err
	}

	var encKey []byte
	var keyHint string
	if rawKey := strings.TrimSpace(in.APIKey); rawKey != "" {
		enc, encErr := crypto.EncryptAESGCM(s.key32, []byte(rawKey))
		if encErr != nil {
			return Provider{}, fmt.Errorf("encrypt provider api key: %w", encErr)
		}
		encKey = enc
		keyHint = maskAPIKey(rawKey)
	}

	enabled := true
	if in.Enabled != nil {
		enabled = *in.Enabled
	}
	extra := defaultExtraConfig(cat)
	if in.ExtraConfig != nil {
		extra = normalizeExtraConfig(cat, *in.ExtraConfig)
	}

	now := time.Now().UTC()
	created, err := s.repo.CreateProvider(ctx, Provider{
		ID:          id.New(),
		Name:        name,
		Category:    cat,
		Driver:      drv,
		BaseURL:     baseURL,
		APIKeyEnc:   encKey,
		HasAPIKey:   len(encKey) > 0,
		APIKeyHint:  keyHint,
		ExtraConfig: extra,
		IsDefault:   in.IsDefault,
		Enabled:     enabled,
		CreatedAt:   now,
		UpdatedAt:   now,
	})
	if err != nil {
		return Provider{}, err
	}
	s.InvalidateCache()
	created.HasAPIKey = len(created.APIKeyEnc) > 0
	created.APIKeyEnc = nil
	created.Models = []Model{}
	return created, nil
}

// UpdateProvider modifies a provider while preserving the stored encrypted key if api_key is omitted.
func (s *Service) UpdateProvider(ctx context.Context, providerID uuid.UUID, in UpdateProviderInput) (Provider, error) {
	existing, err := s.repo.GetProvider(ctx, providerID)
	if err != nil {
		return Provider{}, err
	}
	if in.Name != nil {
		name := strings.TrimSpace(*in.Name)
		if name == "" {
			return Provider{}, domain.ValidationError("provider name cannot be empty")
		}
		existing.Name = name
	}
	if in.BaseURL != nil {
		baseURL, urlErr := normalizeBaseURL(*in.BaseURL, existing.Driver)
		if urlErr != nil {
			return Provider{}, urlErr
		}
		existing.BaseURL = baseURL
	}
	if in.ClearAPIKey {
		existing.APIKeyEnc = nil
		existing.APIKeyHint = ""
	} else if in.APIKey != nil {
		if rawKey := strings.TrimSpace(*in.APIKey); rawKey != "" {
			enc, encErr := crypto.EncryptAESGCM(s.key32, []byte(rawKey))
			if encErr != nil {
				return Provider{}, fmt.Errorf("encrypt provider api key: %w", encErr)
			}
			existing.APIKeyEnc = enc
			existing.APIKeyHint = maskAPIKey(rawKey)
		}
	}
	if in.ExtraConfig != nil {
		existing.ExtraConfig = normalizeExtraConfig(existing.Category, *in.ExtraConfig)
	}
	if in.IsDefault != nil {
		existing.IsDefault = *in.IsDefault
	}
	if in.Enabled != nil {
		existing.Enabled = *in.Enabled
	}
	existing.UpdatedAt = time.Now().UTC()

	updated, err := s.repo.UpdateProvider(ctx, existing)
	if err != nil {
		return Provider{}, err
	}
	s.InvalidateCache()
	updated.HasAPIKey = len(updated.APIKeyEnc) > 0
	updated.APIKeyEnc = nil
	return updated, nil
}

// DeleteProvider removes a provider (cascading its models) and invalidates caches.
func (s *Service) DeleteProvider(ctx context.Context, providerID uuid.UUID) error {
	if err := s.repo.DeleteProvider(ctx, providerID); err != nil {
		return err
	}
	s.InvalidateCache()
	return nil
}

// TestProviderConnection verifies live upstream reachability and API key validity for a provider.
func (s *Service) TestProviderConnection(ctx context.Context, providerID uuid.UUID) (TestConnectionResult, error) {
	p, err := s.repo.GetProvider(ctx, providerID)
	if err != nil {
		return TestConnectionResult{}, err
	}
	apiKey, err := s.decryptProviderKey(p)
	if err != nil {
		return TestConnectionResult{}, fmt.Errorf("decrypt provider api key: %w", err)
	}
	if apiKey == "" {
		apiKey = s.fallbackKeyForProvider(p)
	}
	if apiKey == "" {
		return TestConnectionResult{
			OK:      false,
			Message: "api key is not configured",
		}, nil
	}
	if s.tester == nil {
		return TestConnectionResult{
			OK:      false,
			Message: "connection tester is not wired",
		}, nil
	}
	timeout := time.Duration(p.ExtraConfig.TimeoutSeconds) * time.Second
	if timeout <= 0 || timeout > 20*time.Second {
		timeout = 15 * time.Second
	}
	return s.tester.TestProvider(ctx, TestConnectionInput{
		Category: p.Category,
		Driver:   p.Driver,
		BaseURL:  p.BaseURL,
		APIKey:   apiKey,
		Timeout:  timeout,
	})
}

// ListModels returns registered models (optionally filtered by provider_id and model_type).
func (s *Service) ListModels(ctx context.Context, providerID *uuid.UUID, modelType string) ([]Model, error) {
	mt := strings.TrimSpace(strings.ToLower(modelType))
	if mt != "" && mt != ModelTypeChat && mt != ModelTypeEmbedding {
		return nil, domain.ValidationError("model_type must be chat or embedding")
	}
	models, err := s.repo.ListModels(ctx, providerID, mt)
	if err != nil {
		return nil, err
	}
	providers, err := s.repo.ListProviders(ctx, CategoryLLM)
	if err == nil {
		nameByID := make(map[uuid.UUID]string, len(providers))
		for _, p := range providers {
			nameByID[p.ID] = p.Name
		}
		for i := range models {
			models[i].ProviderName = nameByID[models[i].ProviderID]
		}
	}
	return models, nil
}

// ListPublicChatModels returns enabled chat models whose parent LLM provider is also enabled.
func (s *Service) ListPublicChatModels(ctx context.Context) ([]PublicModel, error) {
	snap, err := s.loadSnapshot(ctx)
	if err != nil {
		return nil, err
	}
	enabledLLM := make(map[uuid.UUID]Provider, len(snap.providers))
	for _, p := range snap.providers {
		if p.Category == CategoryLLM && p.Enabled {
			enabledLLM[p.ID] = p
		}
	}
	out := make([]PublicModel, 0, len(snap.models))
	for _, m := range snap.models {
		if !m.Enabled || m.ModelType != ModelTypeChat {
			continue
		}
		p, ok := enabledLLM[m.ProviderID]
		if !ok {
			continue
		}
		out = append(out, PublicModel{
			ID:                     m.ID,
			ModelID:                m.ModelID,
			DisplayName:            m.DisplayName,
			ProviderName:           p.Name,
			MaxInputTokens:         m.MaxInputTokens,
			MaxOutputTokens:        m.MaxOutputTokens,
			SupportsReasoning:      m.SupportsReasoning,
			SupportsVision:         m.SupportsVision,
			DefaultReasoningEffort: m.DefaultReasoningEffort,
			IsDefault:              m.IsDefault,
		})
	}
	return out, nil
}

// CreateModel registers a chat or embedding model under an existing LLM provider.
func (s *Service) CreateModel(ctx context.Context, in CreateModelInput) (Model, error) {
	if in.ProviderID == uuid.Nil {
		return Model{}, domain.ValidationError("provider_id is required")
	}
	parent, err := s.repo.GetProvider(ctx, in.ProviderID)
	if err != nil {
		return Model{}, err
	}
	if parent.Category != CategoryLLM {
		return Model{}, domain.ValidationError("models can only be attached to llm providers")
	}

	modelID := strings.TrimSpace(in.ModelID)
	if modelID == "" {
		return Model{}, domain.ValidationError("model_id is required")
	}
	displayName := strings.TrimSpace(in.DisplayName)
	if displayName == "" {
		displayName = modelID
	}
	modelType := strings.TrimSpace(strings.ToLower(in.ModelType))
	if modelType == "" {
		modelType = ModelTypeChat
	}
	if modelType != ModelTypeChat && modelType != ModelTypeEmbedding {
		return Model{}, domain.ValidationError("model_type must be chat or embedding")
	}

	maxIn := domain.AstraMaxInputTokens
	maxOut := domain.AstraMaxOutputTokens
	embedDims := 0
	supportsReasoning := true
	supportsVision := true
	effort := in.DefaultReasoningEffort

	if modelType == ModelTypeEmbedding {
		maxIn = 8191
		maxOut = 0
		embedDims = defaultEmbeddingDims
		supportsReasoning = false
		supportsVision = false
		if effort == "" {
			effort = domain.ReasoningNone
		}
	} else if effort == "" {
		effort = domain.ReasoningMedium
	}

	if in.MaxInputTokens != nil {
		maxIn = *in.MaxInputTokens
	}
	if in.MaxOutputTokens != nil {
		maxOut = *in.MaxOutputTokens
	}
	if in.EmbeddingDimensions != nil {
		embedDims = *in.EmbeddingDimensions
	}
	if in.SupportsReasoning != nil {
		supportsReasoning = *in.SupportsReasoning
	}
	if in.SupportsVision != nil {
		supportsVision = *in.SupportsVision
	}
	enabled := true
	if in.Enabled != nil {
		enabled = *in.Enabled
	}

	if err := validateModelFields(modelID, modelType, maxIn, maxOut, embedDims, effort); err != nil {
		return Model{}, err
	}

	now := time.Now().UTC()
	created, err := s.repo.CreateModel(ctx, Model{
		ID:                     id.New(),
		ProviderID:             in.ProviderID,
		ProviderName:           parent.Name,
		ModelID:                modelID,
		DisplayName:            displayName,
		ModelType:              modelType,
		MaxInputTokens:         maxIn,
		MaxOutputTokens:        maxOut,
		EmbeddingDimensions:    embedDims,
		SupportsReasoning:      supportsReasoning,
		SupportsVision:         supportsVision,
		DefaultReasoningEffort: effort,
		IsDefault:              in.IsDefault,
		Enabled:                enabled,
		SortOrder:              in.SortOrder,
		CreatedAt:              now,
		UpdatedAt:              now,
	})
	if err != nil {
		return Model{}, err
	}
	s.InvalidateCache()
	created.ProviderName = parent.Name
	return created, nil
}

// UpdateModel updates a registered model's metadata, capabilities, or default status.
func (s *Service) UpdateModel(ctx context.Context, id uuid.UUID, in UpdateModelInput) (Model, error) {
	existing, err := s.repo.GetModel(ctx, id)
	if err != nil {
		return Model{}, err
	}
	if in.ProviderID != nil && *in.ProviderID != existing.ProviderID {
		parent, pErr := s.repo.GetProvider(ctx, *in.ProviderID)
		if pErr != nil {
			return Model{}, pErr
		}
		if parent.Category != CategoryLLM {
			return Model{}, domain.ValidationError("models can only be attached to llm providers")
		}
		existing.ProviderID = *in.ProviderID
	}
	if in.ModelID != nil {
		mid := strings.TrimSpace(*in.ModelID)
		if mid == "" {
			return Model{}, domain.ValidationError("model_id cannot be empty")
		}
		existing.ModelID = mid
	}
	if in.DisplayName != nil {
		dn := strings.TrimSpace(*in.DisplayName)
		if dn == "" {
			return Model{}, domain.ValidationError("display_name cannot be empty")
		}
		existing.DisplayName = dn
	}
	if in.ModelType != nil {
		mt := strings.TrimSpace(strings.ToLower(*in.ModelType))
		if mt != ModelTypeChat && mt != ModelTypeEmbedding {
			return Model{}, domain.ValidationError("model_type must be chat or embedding")
		}
		existing.ModelType = mt
	}
	if in.MaxInputTokens != nil {
		existing.MaxInputTokens = *in.MaxInputTokens
	}
	if in.MaxOutputTokens != nil {
		existing.MaxOutputTokens = *in.MaxOutputTokens
	}
	if in.EmbeddingDimensions != nil {
		existing.EmbeddingDimensions = *in.EmbeddingDimensions
	}
	if in.SupportsReasoning != nil {
		existing.SupportsReasoning = *in.SupportsReasoning
	}
	if in.SupportsVision != nil {
		existing.SupportsVision = *in.SupportsVision
	}
	if in.DefaultReasoningEffort != nil {
		existing.DefaultReasoningEffort = *in.DefaultReasoningEffort
	}
	if in.IsDefault != nil {
		existing.IsDefault = *in.IsDefault
	}
	if in.Enabled != nil {
		existing.Enabled = *in.Enabled
	}
	if in.SortOrder != nil {
		existing.SortOrder = *in.SortOrder
	}

	if err := validateModelFields(
		existing.ModelID,
		existing.ModelType,
		existing.MaxInputTokens,
		existing.MaxOutputTokens,
		existing.EmbeddingDimensions,
		existing.DefaultReasoningEffort,
	); err != nil {
		return Model{}, err
	}

	existing.UpdatedAt = time.Now().UTC()
	updated, err := s.repo.UpdateModel(ctx, existing)
	if err != nil {
		return Model{}, err
	}
	s.InvalidateCache()
	if parent, pErr := s.repo.GetProvider(ctx, updated.ProviderID); pErr == nil {
		updated.ProviderName = parent.Name
	}
	return updated, nil
}

// DeleteModel removes a registered model and invalidates caches.
func (s *Service) DeleteModel(ctx context.Context, modelID uuid.UUID) error {
	if err := s.repo.DeleteModel(ctx, modelID); err != nil {
		return err
	}
	s.InvalidateCache()
	return nil
}

// DefaultChatModel returns the active default chat model_id from DB (or fallback).
func (s *Service) DefaultChatModel(ctx context.Context) string {
	snap, err := s.loadSnapshot(ctx)
	if err == nil {
		enabledLLM := enabledProviderMap(snap.providers, CategoryLLM)
		for _, m := range snap.models {
			if m.Enabled && m.ModelType == ModelTypeChat && m.IsDefault {
				if _, ok := enabledLLM[m.ProviderID]; ok {
					return m.ModelID
				}
			}
		}
		for _, m := range snap.models {
			if m.Enabled && m.ModelType == ModelTypeChat {
				if _, ok := enabledLLM[m.ProviderID]; ok {
					return m.ModelID
				}
			}
		}
	}
	if strings.TrimSpace(s.fallback.DefaultModel) != "" {
		return strings.TrimSpace(s.fallback.DefaultModel)
	}
	return domain.DefaultModelName
}

// ResolveLLM resolves the live provider credentials & endpoint for a chat/responses model call.
func (s *Service) ResolveLLM(ctx context.Context, requestedModel string) (ResolvedLLMTarget, error) {
	modelID := strings.TrimSpace(requestedModel)
	snap, err := s.loadSnapshot(ctx)
	if err == nil && len(snap.providers) > 0 {
		enabledLLM := enabledProviderMap(snap.providers, CategoryLLM)

		// 1. If modelID is empty, pick default chat model.
		if modelID == "" {
			for _, m := range snap.models {
				if m.Enabled && m.ModelType == ModelTypeChat && m.IsDefault {
					if p, ok := enabledLLM[m.ProviderID]; ok {
						return s.buildLLMTarget(p, m.ModelID, m.MaxInputTokens, m.MaxOutputTokens)
					}
				}
			}
			modelID = s.fallbackDefaultModel()
		}

		// 2. Match explicitly registered chat model under an enabled LLM provider (prefer one with API key).
		var matchedNoKey *struct {
			p Provider
			m Model
		}
		for _, m := range snap.models {
			if !m.Enabled || m.ModelType != ModelTypeChat || m.ModelID != modelID {
				continue
			}
			p, ok := enabledLLM[m.ProviderID]
			if !ok {
				continue
			}
			if len(p.APIKeyEnc) > 0 {
				return s.buildLLMTarget(p, m.ModelID, m.MaxInputTokens, m.MaxOutputTokens)
			}
			if matchedNoKey == nil {
				matchedNoKey = &struct {
					p Provider
					m Model
				}{p: p, m: m}
			}
		}
		if matchedNoKey != nil {
			return s.buildLLMTarget(matchedNoKey.p, matchedNoKey.m.ModelID, matchedNoKey.m.MaxInputTokens, matchedNoKey.m.MaxOutputTokens)
		}

		// 3. Fall back to the default enabled LLM provider (or first enabled provider with a key).
		if p, ok := pickPreferredProvider(snap.providers, CategoryLLM); ok {
			return s.buildLLMTarget(p, modelID, domain.AstraMaxInputTokens, domain.AstraMaxOutputTokens)
		}
	}

	// 4. Final fallback to bootstrap env vars if configured with a real key.
	if fbKey := usableEnvKey(s.fallback.OpenAIAPIKey); fbKey != "" {
		if modelID == "" {
			modelID = s.fallbackDefaultModel()
		}
		base := strings.TrimRight(strings.TrimSpace(s.fallback.OpenAIBaseURL), "/")
		if base == "" {
			base = defaultOpenAIBaseURL
		}
		return ResolvedLLMTarget{
			ProviderName:    "env-fallback",
			Driver:          DriverOpenAIResponses,
			BaseURL:         base,
			APIKey:          fbKey,
			Timeout:         defaultLLMTimeoutSec * time.Second,
			ModelID:         modelID,
			MaxInputTokens:  domain.AstraMaxInputTokens,
			MaxOutputTokens: domain.AstraMaxOutputTokens,
		}, nil
	}

	return ResolvedLLMTarget{}, domain.ValidationError("no enabled LLM provider with API key is configured; please configure one in Admin Console")
}

// ResolveEmbedding resolves the live provider credentials, model_id, and dimensions for Embeddings.
func (s *Service) ResolveEmbedding(ctx context.Context, preferredModel string) (ResolvedEmbeddingTarget, error) {
	pref := strings.TrimSpace(preferredModel)
	snap, err := s.loadSnapshot(ctx)
	if err == nil && len(snap.providers) > 0 {
		enabledLLM := enabledProviderMap(snap.providers, CategoryLLM)

		// 1. Exact preferred embedding model if requested.
		if pref != "" {
			for _, m := range snap.models {
				if m.Enabled && m.ModelType == ModelTypeEmbedding && m.ModelID == pref {
					if p, ok := enabledLLM[m.ProviderID]; ok {
						return s.buildEmbeddingTarget(p, m.ModelID, m.EmbeddingDimensions)
					}
				}
			}
		}

		// 2. Default enabled embedding model.
		for _, m := range snap.models {
			if m.Enabled && m.ModelType == ModelTypeEmbedding && m.IsDefault {
				if p, ok := enabledLLM[m.ProviderID]; ok {
					return s.buildEmbeddingTarget(p, m.ModelID, m.EmbeddingDimensions)
				}
			}
		}

		// 3. First enabled embedding model.
		for _, m := range snap.models {
			if m.Enabled && m.ModelType == ModelTypeEmbedding {
				if p, ok := enabledLLM[m.ProviderID]; ok {
					return s.buildEmbeddingTarget(p, m.ModelID, m.EmbeddingDimensions)
				}
			}
		}

		// 4. Default enabled LLM provider with fallback embedding model name.
		if p, ok := pickPreferredProvider(snap.providers, CategoryLLM); ok {
			model := pref
			if model == "" {
				model = s.fallbackEmbeddingModel()
			}
			return s.buildEmbeddingTarget(p, model, s.fallbackEmbeddingDims())
		}
	}

	if fbKey := usableEnvKey(s.fallback.OpenAIAPIKey); fbKey != "" {
		base := strings.TrimRight(strings.TrimSpace(s.fallback.OpenAIBaseURL), "/")
		if base == "" {
			base = defaultOpenAIBaseURL
		}
		model := pref
		if model == "" {
			model = s.fallbackEmbeddingModel()
		}
		return ResolvedEmbeddingTarget{
			ProviderName: "env-fallback",
			BaseURL:      base,
			APIKey:       fbKey,
			Timeout:      defaultLLMTimeoutSec * time.Second,
			ModelID:      model,
			Dimensions:   s.fallbackEmbeddingDims(),
		}, nil
	}

	return ResolvedEmbeddingTarget{}, domain.ValidationError("no enabled embedding provider with API key is configured; please configure one in Admin Console")
}

// ResolveSearch resolves the live Tavily search provider credentials, base URL, and cache TTL.
func (s *Service) ResolveSearch(ctx context.Context) (ResolvedSearchTarget, error) {
	snap, err := s.loadSnapshot(ctx)
	if err == nil && len(snap.providers) > 0 {
		if p, ok := pickPreferredProvider(snap.providers, CategorySearch); ok {
			apiKey, decErr := s.decryptProviderKey(p)
			if decErr != nil {
				return ResolvedSearchTarget{}, fmt.Errorf("decrypt search provider api key: %w", decErr)
			}
			if apiKey == "" {
				apiKey = s.fallbackKeyForProvider(p)
			}
			if apiKey == "" {
				return ResolvedSearchTarget{}, domain.ValidationError("web search provider %q has no API key configured; please configure it in Admin Console", p.Name)
			}
			cacheTTL := time.Duration(p.ExtraConfig.CacheTTLSeconds) * time.Second
			if cacheTTL <= 0 {
				cacheTTL = defaultSearchCacheTTLSec * time.Second
			}
			timeout := time.Duration(p.ExtraConfig.TimeoutSeconds) * time.Second
			if timeout <= 0 {
				timeout = defaultSearchTimeoutSec * time.Second
			}
			return ResolvedSearchTarget{
				ProviderID:   p.ID,
				ProviderName: p.Name,
				Driver:       p.Driver,
				BaseURL:      p.BaseURL,
				APIKey:       apiKey,
				CacheTTL:     cacheTTL,
				Timeout:      timeout,
			}, nil
		}
	}

	if fbKey := usableEnvKey(s.fallback.TavilyAPIKey); fbKey != "" {
		base := strings.TrimRight(strings.TrimSpace(s.fallback.TavilyBaseURL), "/")
		if base == "" {
			base = defaultTavilyBaseURL
		}
		ttl := s.fallback.TavilyCacheTTL
		if ttl <= 0 {
			ttl = defaultSearchCacheTTLSec * time.Second
		}
		return ResolvedSearchTarget{
			ProviderName: "env-fallback",
			Driver:       DriverTavily,
			BaseURL:      base,
			APIKey:       fbKey,
			CacheTTL:     ttl,
			Timeout:      defaultSearchTimeoutSec * time.Second,
		}, nil
	}

	return ResolvedSearchTarget{}, domain.ValidationError("no enabled Tavily search provider with API key is configured; please configure one in Admin Console")
}

// --- Internal helpers ---

func (s *Service) loadSnapshot(ctx context.Context) (*cachedSnapshot, error) {
	if s == nil || s.repo == nil {
		return nil, fmt.Errorf("provider repository not configured")
	}
	now := time.Now()
	s.mu.RLock()
	if s.snapshot != nil && now.Before(s.snapshot.expiresAt) {
		snap := s.snapshot
		s.mu.RUnlock()
		return snap, nil
	}
	s.mu.RUnlock()

	providers, err := s.repo.ListProviders(ctx, "")
	if err != nil {
		return nil, err
	}
	models, err := s.repo.ListModels(ctx, nil, "")
	if err != nil {
		return nil, err
	}
	snap := &cachedSnapshot{
		providers: providers,
		models:    models,
		expiresAt: time.Now().Add(s.cacheTTL),
	}
	s.mu.Lock()
	s.snapshot = snap
	s.mu.Unlock()
	return snap, nil
}

func (s *Service) buildLLMTarget(p Provider, modelID string, maxIn, maxOut int) (ResolvedLLMTarget, error) {
	apiKey, err := s.decryptProviderKey(p)
	if err != nil {
		return ResolvedLLMTarget{}, fmt.Errorf("decrypt llm provider api key: %w", err)
	}
	if apiKey == "" {
		apiKey = s.fallbackKeyForProvider(p)
	}
	if apiKey == "" {
		return ResolvedLLMTarget{}, domain.ValidationError("LLM provider %q has no API key configured; please configure it in Admin Console", p.Name)
	}
	timeout := time.Duration(p.ExtraConfig.TimeoutSeconds) * time.Second
	if timeout <= 0 {
		timeout = defaultLLMTimeoutSec * time.Second
	}
	return ResolvedLLMTarget{
		ProviderID:      p.ID,
		ProviderName:    p.Name,
		Driver:          p.Driver,
		BaseURL:         p.BaseURL,
		APIKey:          apiKey,
		Timeout:         timeout,
		ModelID:         modelID,
		MaxInputTokens:  maxIn,
		MaxOutputTokens: maxOut,
	}, nil
}

func (s *Service) buildEmbeddingTarget(p Provider, modelID string, dims int) (ResolvedEmbeddingTarget, error) {
	apiKey, err := s.decryptProviderKey(p)
	if err != nil {
		return ResolvedEmbeddingTarget{}, fmt.Errorf("decrypt embedding provider api key: %w", err)
	}
	if apiKey == "" {
		apiKey = s.fallbackKeyForProvider(p)
	}
	if apiKey == "" {
		return ResolvedEmbeddingTarget{}, domain.ValidationError("embedding provider %q has no API key configured; please configure it in Admin Console", p.Name)
	}
	if dims <= 0 {
		dims = s.fallbackEmbeddingDims()
	}
	timeout := time.Duration(p.ExtraConfig.TimeoutSeconds) * time.Second
	if timeout <= 0 {
		timeout = defaultLLMTimeoutSec * time.Second
	}
	return ResolvedEmbeddingTarget{
		ProviderID:   p.ID,
		ProviderName: p.Name,
		BaseURL:      p.BaseURL,
		APIKey:       apiKey,
		Timeout:      timeout,
		ModelID:      modelID,
		Dimensions:   dims,
	}, nil
}

func (s *Service) decryptProviderKey(p Provider) (string, error) {
	if len(p.APIKeyEnc) == 0 {
		return "", nil
	}
	plain, err := crypto.DecryptAESGCM(s.key32, p.APIKeyEnc)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(plain)), nil
}

func (s *Service) fallbackKeyForProvider(p Provider) string {
	if !p.IsDefault {
		return ""
	}
	switch p.Category {
	case CategoryLLM:
		return usableEnvKey(s.fallback.OpenAIAPIKey)
	case CategorySearch:
		return usableEnvKey(s.fallback.TavilyAPIKey)
	default:
		return ""
	}
}

func (s *Service) fallbackDefaultModel() string {
	if m := strings.TrimSpace(s.fallback.DefaultModel); m != "" {
		return m
	}
	return domain.DefaultModelName
}

func (s *Service) fallbackEmbeddingModel() string {
	if m := strings.TrimSpace(s.fallback.EmbeddingModel); m != "" {
		return m
	}
	return defaultEmbeddingModel
}

func (s *Service) fallbackEmbeddingDims() int {
	if s.fallback.EmbeddingDimensions > 0 {
		return s.fallback.EmbeddingDimensions
	}
	return defaultEmbeddingDims
}

func enabledProviderMap(providers []Provider, category string) map[uuid.UUID]Provider {
	out := make(map[uuid.UUID]Provider)
	for _, p := range providers {
		if p.Category == category && p.Enabled {
			out[p.ID] = p
		}
	}
	return out
}

func pickPreferredProvider(providers []Provider, category string) (Provider, bool) {
	var firstEnabled *Provider
	var firstWithKey *Provider
	for i := range providers {
		p := providers[i]
		if p.Category != category || !p.Enabled {
			continue
		}
		if p.IsDefault {
			return p, true
		}
		if len(p.APIKeyEnc) > 0 && firstWithKey == nil {
			cp := p
			firstWithKey = &cp
		}
		if firstEnabled == nil {
			cp := p
			firstEnabled = &cp
		}
	}
	if firstWithKey != nil {
		return *firstWithKey, true
	}
	if firstEnabled != nil {
		return *firstEnabled, true
	}
	return Provider{}, false
}

func usableEnvKey(raw string) string {
	k := strings.TrimSpace(raw)
	switch strings.ToLower(k) {
	case "", "sk-replace-me", "tvly-replace-me", "sk-unconfigured", "replace-me":
		return ""
	default:
		return k
	}
}

func maskAPIKey(raw string) string {
	k := strings.TrimSpace(raw)
	n := len(k)
	if n >= 12 {
		return k[:3] + "••••" + k[n-4:]
	}
	if n >= 6 {
		return "••••" + k[n-4:]
	}
	if n > 0 {
		return "••••"
	}
	return ""
}

func validateCategoryDriver(category, driver string) error {
	switch category {
	case CategoryLLM:
		if driver != DriverOpenAIResponses {
			return domain.ValidationError("llm provider driver must be %q", DriverOpenAIResponses)
		}
	case CategorySearch:
		if driver != DriverTavily {
			return domain.ValidationError("search provider driver must be %q", DriverTavily)
		}
	default:
		return domain.ValidationError("category must be %q or %q", CategoryLLM, CategorySearch)
	}
	return nil
}

func normalizeBaseURL(raw, driver string) (string, error) {
	s := strings.TrimRight(strings.TrimSpace(raw), "/")
	if s == "" {
		switch driver {
		case DriverOpenAIResponses:
			s = defaultOpenAIBaseURL
		case DriverTavily:
			s = defaultTavilyBaseURL
		}
	}
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", domain.ValidationError("base_url must be a valid http:// or https:// URL")
	}
	return s, nil
}

func defaultExtraConfig(category string) ExtraConfig {
	if category == CategorySearch {
		return ExtraConfig{
			CacheTTLSeconds: defaultSearchCacheTTLSec,
			TimeoutSeconds:  defaultSearchTimeoutSec,
		}
	}
	return ExtraConfig{
		TimeoutSeconds: defaultLLMTimeoutSec,
	}
}

func normalizeExtraConfig(category string, cfg ExtraConfig) ExtraConfig {
	def := defaultExtraConfig(category)
	if cfg.TimeoutSeconds <= 0 {
		cfg.TimeoutSeconds = def.TimeoutSeconds
	}
	if category == CategorySearch && cfg.CacheTTLSeconds < 0 {
		cfg.CacheTTLSeconds = 0
	}
	return cfg
}

func validateModelFields(modelID, modelType string, maxIn, maxOut, embedDims int, effort domain.ReasoningEffort) error {
	if err := effort.Validate(); err != nil {
		return err
	}
	if modelType == ModelTypeEmbedding {
		if embedDims <= 0 || embedDims > 4096 {
			return domain.ValidationError("embedding_dimensions must be in (0, 4096], got %d", embedDims)
		}
		if maxIn < 0 || maxIn > maxCustomModelInputTokens {
			return domain.ValidationError("max_input_tokens out of range")
		}
		return nil
	}
	// Enforce Platform Invariant #1 strictly for gpt-6.2-astra.
	if strings.EqualFold(modelID, domain.DefaultModelName) {
		if maxIn <= 0 || maxIn > domain.AstraMaxInputTokens {
			return domain.ValidationError("max_input_tokens for %s must be in (0, %d]", domain.DefaultModelName, domain.AstraMaxInputTokens)
		}
		if maxOut <= 0 || maxOut > domain.AstraMaxOutputTokens {
			return domain.ValidationError("max_output_tokens for %s must be in (0, %d]", domain.DefaultModelName, domain.AstraMaxOutputTokens)
		}
		return nil
	}
	if maxIn <= 0 || maxIn > maxCustomModelInputTokens {
		return domain.ValidationError("max_input_tokens must be in (0, %d]", maxCustomModelInputTokens)
	}
	if maxOut <= 0 || maxOut > maxCustomModelOutputToks {
		return domain.ValidationError("max_output_tokens must be in (0, %d]", maxCustomModelOutputToks)
	}
	return nil
}
