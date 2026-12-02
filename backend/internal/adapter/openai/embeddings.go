package openai

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	sdk "github.com/openai/openai-go/v3"

	"github.com/AspirinMX/yuki/pkg/crypto"
)

const (
	DefaultEmbeddingModel      = "text-embedding-3-small"
	DefaultEmbeddingDimensions = 512
	maxEmbeddingBatchSize      = 64
	defaultEmbedCacheTTL       = 24 * time.Hour
)

// EmbedCache abstracts Redis query-vector caching (satisfied by adapter/redis.Client).
type EmbedCache interface {
	GetCachedBytes(ctx context.Context, key string) ([]byte, bool, error)
	SetCachedBytes(ctx context.Context, key string, data []byte, ttl time.Duration) error
}

// EmbeddingClient generates Matryoshka-truncated dense embeddings (default 512d) using
// the official github.com/openai/openai-go/v3 SDK with batching and optional Redis query caching.
type EmbeddingClient struct {
	client     *Client
	model      string
	dimensions int
	cache      EmbedCache
	cacheTTL   time.Duration
}

// EmbeddingConfig configures the OpenAI Embeddings adapter.
type EmbeddingConfig struct {
	Model      string
	Dimensions int
	CacheTTL   time.Duration
}

// NewEmbeddingClient constructs an Embeddings adapter sharing an OpenAI SDK Client.
func NewEmbeddingClient(client *Client, cfg EmbeddingConfig, cache EmbedCache) *EmbeddingClient {
	model := strings.TrimSpace(cfg.Model)
	if model == "" {
		model = DefaultEmbeddingModel
	}
	dims := cfg.Dimensions
	if dims <= 0 {
		dims = DefaultEmbeddingDimensions
	}
	ttl := cfg.CacheTTL
	if ttl <= 0 {
		ttl = defaultEmbedCacheTTL
	}
	return &EmbeddingClient{
		client:     client,
		model:      model,
		dimensions: dims,
		cache:      cache,
		cacheTTL:   ttl,
	}
}

func (e *EmbeddingClient) Model() string   { return e.model }
func (e *EmbeddingClient) Dimensions() int { return e.dimensions }

// EmbedQuery embeds a single search query with 24h Redis caching for sub-millisecond repeat lookups.
func (e *EmbeddingClient) EmbedQuery(ctx context.Context, query string) ([]float32, error) {
	normalized := strings.TrimSpace(query)
	if normalized == "" {
		return nil, fmt.Errorf("empty embedding query")
	}

	cacheKey := fmt.Sprintf("cache:embed:v1:%s:%d:%s", e.model, e.dimensions, crypto.SHA256Hex([]byte(normalized)))
	if e.cache != nil {
		if raw, hit, err := e.cache.GetCachedBytes(ctx, cacheKey); err == nil && hit {
			var vec []float32
			if json.Unmarshal(raw, &vec) == nil && len(vec) == e.dimensions {
				return vec, nil
			}
		}
	}

	vecs, err := e.EmbedBatch(ctx, []string{normalized})
	if err != nil {
		return nil, err
	}
	if len(vecs) != 1 {
		return nil, fmt.Errorf("expected 1 embedding vector, got %d", len(vecs))
	}

	if e.cache != nil {
		if b, err := json.Marshal(vecs[0]); err == nil {
			_ = e.cache.SetCachedBytes(ctx, cacheKey, b, e.cacheTTL)
		}
	}
	return vecs[0], nil
}

// EmbedBatch embeds up to any number of texts by slicing into batches of <= 64 inputs.
func (e *EmbeddingClient) EmbedBatch(ctx context.Context, texts []string) ([][]float32, error) {
	if len(texts) == 0 {
		return nil, nil
	}

	out := make([][]float32, len(texts))
	for start := 0; start < len(texts); start += maxEmbeddingBatchSize {
		end := min(start+maxEmbeddingBatchSize, len(texts))
		batch := make([]string, 0, end-start)
		for _, t := range texts[start:end] {
			s := strings.TrimSpace(t)
			if s == "" {
				s = " "
			}
			batch = append(batch, s)
		}

		params := sdk.EmbeddingNewParams{
			Model: sdk.EmbeddingModel(e.model),
			Input: sdk.EmbeddingNewParamsInputUnion{
				OfArrayOfStrings: batch,
			},
			Dimensions: sdk.Int(int64(e.dimensions)),
		}

		resp, err := e.client.sdk.Embeddings.New(ctx, params)
		if err != nil {
			return nil, fmt.Errorf("openai embeddings batch [%d:%d]: %w", start, end, err)
		}
		if len(resp.Data) != len(batch) {
			return nil, fmt.Errorf("openai embeddings count mismatch: sent %d, got %d", len(batch), len(resp.Data))
		}
		for _, item := range resp.Data {
			idx := int(item.Index)
			if idx < 0 || idx >= len(batch) {
				return nil, fmt.Errorf("openai embeddings out-of-range index %d", idx)
			}
			vec := make([]float32, len(item.Embedding))
			for i, v := range item.Embedding {
				vec[i] = float32(v)
			}
			out[start+idx] = vec
		}
	}
	return out, nil
}
