package working

import (
	"time"

	"github.com/google/uuid"
)

const (
	UpdatedByMainAgent     = "main_agent"
	UpdatedByMemoryCurator = "memory_curator"
	UpdatedByUser          = "user"

	OpSectionCreated = "SECTION_CREATED"
	OpSectionUpdated = "SECTION_UPDATED"
	OpSectionDeleted = "SECTION_DELETED"
	OpEntryAdded     = "ENTRY_ADDED"
	OpEntryUpdated   = "ENTRY_UPDATED"
	OpEntryDeleted   = "ENTRY_DELETED"
)

// Section groups related working memory entries (e.g. user_profile, preferences, active_goals, constraints).
type Section struct {
	ID          uuid.UUID `json:"id"`
	UserID      uuid.UUID `json:"user_id"`
	AssistantID uuid.UUID `json:"assistant_id"`
	Slug        string    `json:"slug"`
	Title       string    `json:"title"`
	Description string    `json:"description"`
	SortOrder   int       `json:"sort_order"`
	Entries     []Entry   `json:"entries,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// Entry is one atomic fact/preference/goal within a working memory section.
type Entry struct {
	ID          uuid.UUID `json:"id"`
	UserID      uuid.UUID `json:"user_id"`
	AssistantID uuid.UUID `json:"assistant_id"`
	SectionID   uuid.UUID `json:"section_id"`
	SectionSlug string    `json:"section_slug,omitempty"`
	EntryKey    string    `json:"entry_key"`
	Content     string    `json:"content"`
	CurrentRev  int64     `json:"current_rev"`
	IsDeleted   bool      `json:"is_deleted"`
	UpdatedBy   string    `json:"updated_by"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// ChangelogEntry records a single revisioned working memory mutation for delta-only <system-reminder> broadcast.
type ChangelogEntry struct {
	AssistantID  uuid.UUID  `json:"assistant_id"`
	Rev          int64      `json:"rev"`
	UserID       uuid.UUID  `json:"user_id"`
	SectionSlug  string     `json:"section_slug"`
	SectionTitle string     `json:"section_title"`
	EntryID      *uuid.UUID `json:"entry_id,omitempty"`
	EntryKey     string     `json:"entry_key"`
	Op           string     `json:"op"`
	NewContent   string     `json:"new_content"`
	OriginRunID  *uuid.UUID `json:"origin_run_id,omitempty"`
	OriginStep   *int       `json:"origin_step,omitempty"`
	UpdatedBy    string     `json:"updated_by"`
	CreatedAt    time.Time  `json:"created_at"`
}

// Tree represents all active sections and entries of an assistant at LatestRev.
type Tree struct {
	AssistantID uuid.UUID `json:"assistant_id"`
	LatestRev   int64     `json:"latest_rev"`
	Sections    []Section `json:"sections"`
}

// CreateSectionInput defines fields to create a new working memory section.
type CreateSectionInput struct {
	UserID      uuid.UUID
	AssistantID uuid.UUID
	Slug        string
	Title       string
	Description string
	SortOrder   int
	OriginRunID *uuid.UUID
	OriginStep  *int
	UpdatedBy   string
}

// AddEntryInput defines fields to add an entry into a working memory section.
type AddEntryInput struct {
	UserID      uuid.UUID
	AssistantID uuid.UUID
	SectionSlug string
	EntryKey    string
	Content     string
	OriginRunID *uuid.UUID
	OriginStep  *int
	UpdatedBy   string
}

// UpdateEntryInput defines fields to update an existing working memory entry.
type UpdateEntryInput struct {
	UserID      uuid.UUID
	AssistantID uuid.UUID
	EntryID     uuid.UUID
	Content     string
	OriginRunID *uuid.UUID
	OriginStep  *int
	UpdatedBy   string
}

// DeleteEntryInput defines fields to soft-delete a working memory entry.
type DeleteEntryInput struct {
	UserID      uuid.UUID
	AssistantID uuid.UUID
	EntryID     uuid.UUID
	OriginRunID *uuid.UUID
	OriginStep  *int
	UpdatedBy   string
}
