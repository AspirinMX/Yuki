package provider_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/AspirinMX/yuki/internal/core/domain"
	"github.com/AspirinMX/yuki/internal/core/provider"
)

type memRepo struct {
	providers map[uuid.UUID]provider.Provider
	models    map[uuid.UUID]provider.Model
}

func newMemRepo() *memRepo {
	return &memRepo{
		providers: make(map[uuid.UUID]provider.Provider),
		models:    make(map[uuid.UUID]provider.Model),
	}
}

func (r *memRepo) ListProviders(_ context.Context, category string) ([]provider.Provider, error) {
	var out []provider.Provider
	for _, p := range r.providers {
		if category == "" || p.Category == category {
			out = append(out, p)
		}
	}
	return out, nil
}

func (r *memRepo) GetProvider(_ context.Context, id uuid.UUID) (provider.Provider, error) {
	p, ok := r.providers[id]
	if !ok {
		return provider.Provider{}, domain.ErrNotFound
	}
	return p, nil
}

func (r *memRepo) CreateProvider(_ context.Context, p provider.Provider) (provider.Provider, error) {
	if p.IsDefault {
		for k, existing := range r.providers {
			if existing.Category == p.Category {
				existing.IsDefault = false
				r.providers[k] = existing
			}
		}
	}
	r.providers[p.ID] = p
	return p, nil
}

func (r *memRepo) UpdateProvider(_ context.Context, p provider.Provider) (provider.Provider, error) {
	if _, ok := r.providers[p.ID]; !ok {
		return provider.Provider{}, domain.ErrNotFound
	}
	if p.IsDefault {
		for k, existing := range r.providers {
			if existing.Category == p.Category && existing.ID != p.ID {
				existing.IsDefault = false
				r.providers[k] = existing
			}
		}
	}
	r.providers[p.ID] = p
	return p, nil
}

func (r *memRepo) DeleteProvider(_ context.Context, id uuid.UUID) error {
	if _, ok := r.providers[id]; !ok {
		return domain.ErrNotFound
	}
	delete(r.providers, id)
	for mid, m := range r.models {
		if m.ProviderID == id {
			delete(r.models, mid)
		}
	}
	return nil
}

func (r *memRepo) ListModels(_ context.Context, providerID *uuid.UUID, modelType string) ([]provider.Model, error) {
	var out []provider.Model
	for _, m := range r.models {
		if providerID != nil && m.ProviderID != *providerID {
			continue
		}
		if modelType != "" && m.ModelType != modelType {
			continue
		}
		out = append(out, m)
	}
	return out, nil
}

func (r *memRepo) GetModel(_ context.Context, id uuid.UUID) (provider.Model, error) {
	m, ok := r.models[id]
	if !ok {
		return provider.Model{}, domain.ErrNotFound
	}
	return m, nil
}

func (r *memRepo) CreateModel(_ context.Context, m provider.Model) (provider.Model, error) {
	if m.IsDefault {
		for k, existing := range r.models {
			if existing.ModelType == m.ModelType {
				existing.IsDefault = false
				r.models[k] = existing
			}
		}
	}
	r.models[m.ID] = m
	return m, nil
}

func (r *memRepo) UpdateModel(_ context.Context, m provider.Model) (provider.Model, error) {
	if _, ok := r.models[m.ID]; !ok {
		return provider.Model{}, domain.ErrNotFound
	}
	if m.IsDefault {
		for k, existing := range r.models {
			if existing.ModelType == m.ModelType && existing.ID != m.ID {
				existing.IsDefault = false
				r.models[k] = existing
			}
		}
	}
	r.models[m.ID] = m
	return m, nil
}

func (r *memRepo) DeleteModel(_ context.Context, id uuid.UUID) error {
	if _, ok := r.models[id]; !ok {
		return domain.ErrNotFound
	}
	delete(r.models, id)
	return nil
}

type stubTester struct {
	lastInput provider.TestConnectionInput
}

func (t *stubTester) TestProvider(_ context.Context, in provider.TestConnectionInput) (provider.TestConnectionResult, error) {
	t.lastInput = in
	return provider.TestConnectionResult{OK: true, LatencyMS: 12, Message: "ok", ModelsFound: 3}, nil
}

func TestProviderEncryptionMaskingAndResolution(t *testing.T) {
	ctx := context.Background()
	repo := newMemRepo()
	tester := &stubTester{}
	svc := provider.NewService(repo, "test-encryption-passphrase-32bytes!", provider.FallbackConfig{
		OpenAIAPIKey: "sk-replace-me",
		TavilyAPIKey: "tvly-replace-me",
	}, tester)

	// 1. Create LLM provider with secret API key -> returned object must mask key and hide ciphertext.
	p1, err := svc.CreateProvider(ctx, provider.CreateProviderInput{
		Name:      "OpenAI Official",
		Category:  provider.CategoryLLM,
		Driver:    provider.DriverOpenAIResponses,
		BaseURL:   "https://api.openai.com/v1/",
		APIKey:    "sk-live-secret-9876",
		IsDefault: true,
	})
	require.NoError(t, err)
	require.True(t, p1.HasAPIKey)
	require.Equal(t, "sk-••••9876", p1.APIKeyHint)
	require.Nil(t, p1.APIKeyEnc)
	require.Equal(t, "https://api.openai.com/v1", p1.BaseURL)

	// 2. Partial update without api_key MUST preserve encrypted key!
	newName := "OpenAI Primary"
	p1Updated, err := svc.UpdateProvider(ctx, p1.ID, provider.UpdateProviderInput{
		Name: &newName,
	})
	require.NoError(t, err)
	require.Equal(t, "OpenAI Primary", p1Updated.Name)
	require.True(t, p1Updated.HasAPIKey)
	require.Equal(t, "sk-••••9876", p1Updated.APIKeyHint)

	// 3. Register Astra chat model & embedding model under p1; enforce Astra limits & 6-level effort.
	tooBig := 1_100_000
	_, err = svc.CreateModel(ctx, provider.CreateModelInput{
		ProviderID:     p1.ID,
		ModelID:        domain.DefaultModelName,
		DisplayName:    "Astra",
		ModelType:      provider.ModelTypeChat,
		MaxInputTokens: &tooBig,
	})
	require.Error(t, err, "gpt-6.2-astra must reject > 1M input tokens")

	_, err = svc.CreateModel(ctx, provider.CreateModelInput{
		ProviderID:             p1.ID,
		ModelID:                "custom-model",
		ModelType:              provider.ModelTypeChat,
		DefaultReasoningEffort: domain.ReasoningEffort("ultra"),
	})
	require.Error(t, err, "invalid reasoning_effort must be rejected")

	mChat, err := svc.CreateModel(ctx, provider.CreateModelInput{
		ProviderID:             p1.ID,
		ModelID:                domain.DefaultModelName,
		DisplayName:            "GPT-6.2 Astra",
		ModelType:              provider.ModelTypeChat,
		DefaultReasoningEffort: domain.ReasoningXHigh,
		IsDefault:              true,
	})
	require.NoError(t, err)
	require.Equal(t, domain.AstraMaxInputTokens, mChat.MaxInputTokens)

	mEmbed, err := svc.CreateModel(ctx, provider.CreateModelInput{
		ProviderID: p1.ID,
		ModelID:    "text-embedding-3-small",
		ModelType:  provider.ModelTypeEmbedding,
		IsDefault:  true,
	})
	require.NoError(t, err)
	require.Equal(t, 512, mEmbed.EmbeddingDimensions)

	// 4. Create second LLM provider with relay model and verify model-specific routing!
	p2, err := svc.CreateProvider(ctx, provider.CreateProviderInput{
		Name:     "Relay Gateway",
		Category: provider.CategoryLLM,
		Driver:   provider.DriverOpenAIResponses,
		BaseURL:  "https://relay.example.com/v1",
		APIKey:   "sk-relay-abcd4321",
	})
	require.NoError(t, err)
	_, err = svc.CreateModel(ctx, provider.CreateModelInput{
		ProviderID:  p2.ID,
		ModelID:     "gpt-5.2-relay",
		DisplayName: "GPT 5.2 Relay",
		ModelType:   provider.ModelTypeChat,
	})
	require.NoError(t, err)

	target1, err := svc.ResolveLLM(ctx, domain.DefaultModelName)
	require.NoError(t, err)
	require.Equal(t, "https://api.openai.com/v1", target1.BaseURL)
	require.Equal(t, "sk-live-secret-9876", target1.APIKey)

	target2, err := svc.ResolveLLM(ctx, "gpt-5.2-relay")
	require.NoError(t, err)
	require.Equal(t, "https://relay.example.com/v1", target2.BaseURL)
	require.Equal(t, "sk-relay-abcd4321", target2.APIKey)

	embTarget, err := svc.ResolveEmbedding(ctx, "")
	require.NoError(t, err)
	require.Equal(t, "text-embedding-3-small", embTarget.ModelID)
	require.Equal(t, 512, embTarget.Dimensions)
	require.Equal(t, "sk-live-secret-9876", embTarget.APIKey)

	// 5. Public catalog only returns enabled chat models (not embeddings).
	pubModels, err := svc.ListPublicChatModels(ctx)
	require.NoError(t, err)
	require.Len(t, pubModels, 2)

	// 6. Create Tavily search provider and verify resolution + connection tester!
	pSearch, err := svc.CreateProvider(ctx, provider.CreateProviderInput{
		Name:     "Tavily Search",
		Category: provider.CategorySearch,
		Driver:   provider.DriverTavily,
		BaseURL:  "https://api.tavily.com",
		APIKey:   "tvly-prod-key-7788",
		ExtraConfig: &provider.ExtraConfig{
			CacheTTLSeconds: 900,
			TimeoutSeconds:  25,
		},
		IsDefault: true,
	})
	require.NoError(t, err)
	searchTarget, err := svc.ResolveSearch(ctx)
	require.NoError(t, err)
	require.Equal(t, "tvly-prod-key-7788", searchTarget.APIKey)
	require.Equal(t, 900*time.Second, searchTarget.CacheTTL)

	testRes, err := svc.TestProviderConnection(ctx, pSearch.ID)
	require.NoError(t, err)
	require.True(t, testRes.OK)
	require.Equal(t, "tvly-prod-key-7788", tester.lastInput.APIKey)
	require.Equal(t, provider.DriverTavily, tester.lastInput.Driver)
}
