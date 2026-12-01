package search

import "context"

// Embedder abstracts OpenAI Embeddings (default text-embedding-3-small, 512d) so core/memory
// never imports OpenAI or Redis SDKs directly.
type Embedder interface {
	EmbedQuery(ctx context.Context, query string) ([]float32, error)
	EmbedBatch(ctx context.Context, texts []string) ([][]float32, error)
	Model() string
	Dimensions() int
}
