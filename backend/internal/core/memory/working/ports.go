package working

import (
	"context"

	"github.com/google/uuid"

	"github.com/AspirinMX/yuki/internal/core/domain"
)

// Repository abstracts PostgreSQL persistence for working memory sections, entries, and revision changelog.
type Repository interface {
	GetTree(ctx context.Context, userID, assistantID uuid.UUID) (Tree, error)
	CreateSection(ctx context.Context, sec Section, originRunID *uuid.UUID, originStep *int, updatedBy string) (Section, int64, error)
	UpdateSection(ctx context.Context, userID, assistantID, sectionID uuid.UUID, title, description *string, sortOrder *int, updatedBy string) (Section, int64, error)
	DeleteSection(ctx context.Context, userID, assistantID, sectionID uuid.UUID, updatedBy string) (int64, error)
	AddEntry(ctx context.Context, userID, assistantID uuid.UUID, sectionSlug string, entry Entry, originRunID *uuid.UUID, originStep *int) (Entry, int64, error)
	UpdateEntry(ctx context.Context, userID, assistantID, entryID uuid.UUID, content string, originRunID *uuid.UUID, originStep *int, updatedBy string) (Entry, int64, error)
	DeleteEntry(ctx context.Context, userID, assistantID, entryID uuid.UUID, originRunID *uuid.UUID, originStep *int, updatedBy string) (int64, error)
	ListChangelog(ctx context.Context, userID, assistantID uuid.UUID, afterRev int64, limit int) ([]ChangelogEntry, int64, error)
}

// EventPublisher broadcasts working_memory.changed events to update client sidebars in real time.
type EventPublisher interface {
	PublishEvent(ctx context.Context, evt domain.Event) error
}
