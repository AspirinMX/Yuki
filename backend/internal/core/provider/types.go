package provider

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"

	"github.com/AspirinMX/yuki/internal/core/domain"
)

const (
	CategoryLLM    = "llm"
	CategorySearch = "search"

	DriverOpenAIResponses = "openai_responses"
	DriverTavily          = "tavily"

	ModelTypeChat      = "chat"
	ModelTypeEmbedding = "embedding"
)

// ExtraConfig stores driver-specific non-secret runtime parameters in providers.extra_config JSONB.
type ExtraConfig struct {
	TimeoutSeconds  int `json:"timeout_seconds,omitempty"`
	CacheTTLSeconds int `json:"cache_ttl_seconds,omitempty"`
}

// Provider represents an upstream LLM or Web Search provider configured in the Admin Console.
// APIKeyEnc is stored AES-256-GCM encrypted in PostgreSQL and is NEVER serialized in JSON responses.
type Provider struct {
	ID          uuid.UUID   `json:"id"`
	Name        string      `json:"name"`
	Category    string      `json:"category"` // llm | search
	Driver      string      `json:"driver"`   // openai_responses | tavily
	BaseURL     string      `json:"base_url"`
	APIKeyEnc   []byte      `json:"-"`
	HasAPIKey   bool        `json:"has_api_key"`
	APIKeyHint  string      `json:"api_key_hint"`
	ExtraConfig ExtraConfig `json:"extra_config"`
	IsDefault   bool        `json:"is_default"`
	Enabled     bool        `json:"enabled"`
	Models      []Model     `json:"models,omitempty"`
	CreatedAt   time.Time   `json:"created_at"`
	UpdatedAt   time.Time   `json:"updated_at"`
}

// Model represents one chat or embedding model registered under an LLM Provider.
type Model struct {
	ID                     uuid.UUID              `json:"id"`
	ProviderID             uuid.UUID              `json:"provider_id"`
	ProviderName           string                 `json:"provider_name,omitempty"`
	ModelID                string                 `json:"model_id"`
	DisplayName            string                 `json:"display_name"`
	ModelType              string                 `json:"model_type"` // chat | embedding
	MaxInputTokens         int                    `json:"max_input_tokens"`
	MaxOutputTokens        int                    `json:"max_output_tokens"`
	EmbeddingDimensions    int                    `json:"embedding_dimensions"`
	SupportsReasoning      bool                   `json:"supports_reasoning"`
	SupportsVision         bool                   `json:"supports_vision"`
	DefaultReasoningEffort domain.ReasoningEffort `json:"default_reasoning_effort"`
	IsDefault              bool                   `json:"is_default"`
	Enabled                bool                   `json:"enabled"`
	SortOrder              int                    `json:"sort_order"`
	CreatedAt              time.Time              `json:"created_at"`
	UpdatedAt              time.Time              `json:"updated_at"`
}

// PublicModel is the safe user-facing model catalog entry returned by GET /api/v1/models.
type PublicModel struct {
	ID                     uuid.UUID              `json:"id"`
	ModelID                string                 `json:"model_id"`
	DisplayName            string                 `json:"display_name"`
	ProviderName           string                 `json:"provider_name"`
	MaxInputTokens         int                    `json:"max_input_tokens"`
	MaxOutputTokens        int                    `json:"max_output_tokens"`
	SupportsReasoning      bool                   `json:"supports_reasoning"`
	SupportsVision         bool                   `json:"supports_vision"`
	DefaultReasoningEffort domain.ReasoningEffort `json:"default_reasoning_effort"`
	IsDefault              bool                   `json:"is_default"`
}

// CreateProviderInput holds Admin API input for creating a new provider.
type CreateProviderInput struct {
	Name        string       `json:"name"`
	Category    string       `json:"category"`
	Driver      string       `json:"driver"`
	BaseURL     string       `json:"base_url"`
	APIKey      string       `json:"api_key"`
	ExtraConfig *ExtraConfig `json:"extra_config,omitempty"`
	IsDefault   bool         `json:"is_default"`
	Enabled     *bool        `json:"enabled,omitempty"`
}

// UpdateProviderInput holds Admin API input for partially updating an existing provider.
// Leaving APIKey nil/empty preserves the existing encrypted key unless ClearAPIKey is true.
type UpdateProviderInput struct {
	Name        *string      `json:"name,omitempty"`
	BaseURL     *string      `json:"base_url,omitempty"`
	APIKey      *string      `json:"api_key,omitempty"`
	ClearAPIKey bool         `json:"clear_api_key,omitempty"`
	ExtraConfig *ExtraConfig `json:"extra_config,omitempty"`
	IsDefault   *bool        `json:"is_default,omitempty"`
	Enabled     *bool        `json:"enabled,omitempty"`
}

// CreateModelInput holds Admin API input for registering a model under an LLM provider.
type CreateModelInput struct {
	ProviderID             uuid.UUID              `json:"provider_id"`
	ModelID                string                 `json:"model_id"`
	DisplayName            string                 `json:"display_name"`
	ModelType              string                 `json:"model_type"`
	MaxInputTokens         *int                   `json:"max_input_tokens,omitempty"`
	MaxOutputTokens        *int                   `json:"max_output_tokens,omitempty"`
	EmbeddingDimensions    *int                   `json:"embedding_dimensions,omitempty"`
	SupportsReasoning      *bool                  `json:"supports_reasoning,omitempty"`
	SupportsVision         *bool                  `json:"supports_vision,omitempty"`
	DefaultReasoningEffort domain.ReasoningEffort `json:"default_reasoning_effort,omitempty"`
	IsDefault              bool                   `json:"is_default"`
	Enabled                *bool                  `json:"enabled,omitempty"`
	SortOrder              int                    `json:"sort_order"`
}

// UpdateModelInput holds Admin API input for partially updating a registered model.
type UpdateModelInput struct {
	ProviderID             *uuid.UUID              `json:"provider_id,omitempty"`
	ModelID                *string                 `json:"model_id,omitempty"`
	DisplayName            *string                 `json:"display_name,omitempty"`
	ModelType              *string                 `json:"model_type,omitempty"`
	MaxInputTokens         *int                    `json:"max_input_tokens,omitempty"`
	MaxOutputTokens        *int                    `json:"max_output_tokens,omitempty"`
	EmbeddingDimensions    *int                    `json:"embedding_dimensions,omitempty"`
	SupportsReasoning      *bool                   `json:"supports_reasoning,omitempty"`
	SupportsVision         *bool                   `json:"supports_vision,omitempty"`
	DefaultReasoningEffort *domain.ReasoningEffort `json:"default_reasoning_effort,omitempty"`
	IsDefault              *bool                   `json:"is_default,omitempty"`
	Enabled                *bool                   `json:"enabled,omitempty"`
	SortOrder              *int                    `json:"sort_order,omitempty"`
}

// ResolvedLLMTarget contains decrypted credentials and routing info for an OpenAI Responses call.
type ResolvedLLMTarget struct {
	ProviderID      uuid.UUID
	ProviderName    string
	Driver          string
	BaseURL         string
	APIKey          string
	Timeout         time.Duration
	ModelID         string
	MaxInputTokens  int
	MaxOutputTokens int
}

// ResolvedEmbeddingTarget contains decrypted credentials and model info for an Embeddings call.
type ResolvedEmbeddingTarget struct {
	ProviderID   uuid.UUID
	ProviderName string
	BaseURL      string
	APIKey       string
	Timeout      time.Duration
	ModelID      string
	Dimensions   int
}

// ResolvedSearchTarget contains decrypted credentials and cache parameters for a Tavily call.
type ResolvedSearchTarget struct {
	ProviderID   uuid.UUID
	ProviderName string
	Driver       string
	BaseURL      string
	APIKey       string
	CacheTTL     time.Duration
	Timeout      time.Duration
}

// TestConnectionInput passes decrypted target coordinates to an injected ConnectionTester.
type TestConnectionInput struct {
	Category string
	Driver   string
	BaseURL  string
	APIKey   string
	Timeout  time.Duration
}

// TestConnectionResult is returned by POST /api/v1/admin/providers/:id/test.
type TestConnectionResult struct {
	OK          bool   `json:"ok"`
	LatencyMS   int64  `json:"latency_ms"`
	Message     string `json:"message"`
	ModelsFound int    `json:"models_found,omitempty"`
}

// FallbackConfig carries optional environment-variable bootstrap fallbacks when the database
// provider has no API key configured yet. Explicit DB credentials always take precedence.
type FallbackConfig struct {
	OpenAIAPIKey        string
	OpenAIBaseURL       string
	DefaultModel        string
	EmbeddingModel      string
	EmbeddingDimensions int
	TavilyAPIKey        string
	TavilyBaseURL       string
	TavilyCacheTTL      time.Duration
}

// MarshalExtraConfig encodes ExtraConfig into valid JSON bytes for PostgreSQL JSONB persistence.
func MarshalExtraConfig(cfg ExtraConfig) []byte {
	b, err := json.Marshal(cfg)
	if err != nil || len(b) == 0 {
		return []byte("{}")
	}
	return b
}

// UnmarshalExtraConfig decodes JSONB bytes into ExtraConfig safely.
func UnmarshalExtraConfig(raw []byte) ExtraConfig {
	var cfg ExtraConfig
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &cfg)
	}
	return cfg
}
