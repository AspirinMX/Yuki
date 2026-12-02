package provider

import (
	"context"

	"github.com/google/uuid"
)

// Repository defines PostgreSQL persistence for upstream providers and their model catalogs.
type Repository interface {
	ListProviders(ctx context.Context, category string) ([]Provider, error)
	GetProvider(ctx context.Context, id uuid.UUID) (Provider, error)
	CreateProvider(ctx context.Context, p Provider) (Provider, error)
	UpdateProvider(ctx context.Context, p Provider) (Provider, error)
	DeleteProvider(ctx context.Context, id uuid.UUID) error

	ListModels(ctx context.Context, providerID *uuid.UUID, modelType string) ([]Model, error)
	GetModel(ctx context.Context, id uuid.UUID) (Model, error)
	CreateModel(ctx context.Context, m Model) (Model, error)
	UpdateModel(ctx context.Context, m Model) (Model, error)
	DeleteModel(ctx context.Context, id uuid.UUID) error
}

// ConnectionTester probes a configured LLM or Search provider without coupling core to HTTP/SDKs.
type ConnectionTester interface {
	TestProvider(ctx context.Context, input TestConnectionInput) (TestConnectionResult, error)
}
