package working_test

import (
	"context"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/AspirinMX/yuki/internal/core/domain"
	"github.com/AspirinMX/yuki/internal/core/memory/working"
	"github.com/AspirinMX/yuki/pkg/id"
)

type memWorkingRepo struct {
	mu        sync.Mutex
	rev       int64
	sections  map[uuid.UUID]working.Section
	entries   map[uuid.UUID]working.Entry
	changelog []working.ChangelogEntry
}

func newMemWorkingRepo() *memWorkingRepo {
	return &memWorkingRepo{
		sections: make(map[uuid.UUID]working.Section),
		entries:  make(map[uuid.UUID]working.Entry),
	}
}

func (m *memWorkingRepo) GetTree(ctx context.Context, userID, assistantID uuid.UUID) (working.Tree, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var secs []working.Section
	for _, s := range m.sections {
		if s.UserID == userID && s.AssistantID == assistantID {
			cp := s
			for _, e := range m.entries {
				if e.SectionID == s.ID && !e.IsDeleted {
					cp.Entries = append(cp.Entries, e)
				}
			}
			secs = append(secs, cp)
		}
	}
	return working.Tree{AssistantID: assistantID, LatestRev: m.rev, Sections: secs}, nil
}

func (m *memWorkingRepo) CreateSection(ctx context.Context, sec working.Section, originRunID *uuid.UUID, originStep *int, updatedBy string) (working.Section, int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, existing := range m.sections {
		if existing.AssistantID == sec.AssistantID && existing.Slug == sec.Slug {
			return working.Section{}, m.rev, domain.ErrConflict
		}
	}
	m.rev++
	m.sections[sec.ID] = sec
	m.changelog = append(m.changelog, working.ChangelogEntry{
		AssistantID:  sec.AssistantID,
		Rev:          m.rev,
		UserID:       sec.UserID,
		SectionSlug:  sec.Slug,
		SectionTitle: sec.Title,
		Op:           working.OpSectionCreated,
		OriginRunID:  originRunID,
		OriginStep:   originStep,
		UpdatedBy:    updatedBy,
	})
	return sec, m.rev, nil
}

func (m *memWorkingRepo) UpdateSection(ctx context.Context, userID, assistantID, sectionID uuid.UUID, title, description *string, sortOrder *int, updatedBy string) (working.Section, int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	sec, ok := m.sections[sectionID]
	if !ok || sec.UserID != userID {
		return working.Section{}, m.rev, domain.ErrNotFound
	}
	if title != nil {
		sec.Title = *title
	}
	if description != nil {
		sec.Description = *description
	}
	m.rev++
	m.sections[sectionID] = sec
	return sec, m.rev, nil
}

func (m *memWorkingRepo) DeleteSection(ctx context.Context, userID, assistantID, sectionID uuid.UUID, updatedBy string) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	sec, ok := m.sections[sectionID]
	if !ok || sec.UserID != userID {
		return m.rev, domain.ErrNotFound
	}
	m.rev++
	delete(m.sections, sectionID)
	m.changelog = append(m.changelog, working.ChangelogEntry{
		AssistantID:  assistantID,
		Rev:          m.rev,
		UserID:       userID,
		SectionSlug:  sec.Slug,
		SectionTitle: sec.Title,
		Op:           working.OpSectionDeleted,
		UpdatedBy:    updatedBy,
	})
	return m.rev, nil
}

func (m *memWorkingRepo) AddEntry(ctx context.Context, userID, assistantID uuid.UUID, sectionSlug string, entry working.Entry, originRunID *uuid.UUID, originStep *int) (working.Entry, int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var sec *working.Section
	for _, s := range m.sections {
		if s.UserID == userID && s.AssistantID == assistantID && s.Slug == sectionSlug {
			cp := s
			sec = &cp
			break
		}
	}
	if sec == nil {
		return working.Entry{}, m.rev, domain.ErrNotFound
	}
	m.rev++
	entry.SectionID = sec.ID
	entry.SectionSlug = sec.Slug
	entry.CurrentRev = m.rev
	m.entries[entry.ID] = entry
	eid := entry.ID
	m.changelog = append(m.changelog, working.ChangelogEntry{
		AssistantID:  assistantID,
		Rev:          m.rev,
		UserID:       userID,
		SectionSlug:  sec.Slug,
		SectionTitle: sec.Title,
		EntryID:      &eid,
		EntryKey:     entry.EntryKey,
		Op:           working.OpEntryAdded,
		NewContent:   entry.Content,
		OriginRunID:  originRunID,
		OriginStep:   originStep,
		UpdatedBy:    entry.UpdatedBy,
	})
	return entry, m.rev, nil
}

func (m *memWorkingRepo) UpdateEntry(ctx context.Context, userID, assistantID, entryID uuid.UUID, content string, originRunID *uuid.UUID, originStep *int, updatedBy string) (working.Entry, int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	e, ok := m.entries[entryID]
	if !ok || e.UserID != userID {
		return working.Entry{}, m.rev, domain.ErrNotFound
	}
	sec := m.sections[e.SectionID]
	m.rev++
	e.Content = content
	e.CurrentRev = m.rev
	e.UpdatedBy = updatedBy
	m.entries[entryID] = e
	eid := e.ID
	m.changelog = append(m.changelog, working.ChangelogEntry{
		AssistantID:  assistantID,
		Rev:          m.rev,
		UserID:       userID,
		SectionSlug:  sec.Slug,
		SectionTitle: sec.Title,
		EntryID:      &eid,
		EntryKey:     e.EntryKey,
		Op:           working.OpEntryUpdated,
		NewContent:   content,
		OriginRunID:  originRunID,
		OriginStep:   originStep,
		UpdatedBy:    updatedBy,
	})
	return e, m.rev, nil
}

func (m *memWorkingRepo) DeleteEntry(ctx context.Context, userID, assistantID, entryID uuid.UUID, originRunID *uuid.UUID, originStep *int, updatedBy string) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	e, ok := m.entries[entryID]
	if !ok || e.UserID != userID {
		return m.rev, domain.ErrNotFound
	}
	sec := m.sections[e.SectionID]
	m.rev++
	e.IsDeleted = true
	e.CurrentRev = m.rev
	m.entries[entryID] = e
	eid := e.ID
	m.changelog = append(m.changelog, working.ChangelogEntry{
		AssistantID:  assistantID,
		Rev:          m.rev,
		UserID:       userID,
		SectionSlug:  sec.Slug,
		SectionTitle: sec.Title,
		EntryID:      &eid,
		EntryKey:     e.EntryKey,
		Op:           working.OpEntryDeleted,
		OriginRunID:  originRunID,
		OriginStep:   originStep,
		UpdatedBy:    updatedBy,
	})
	return m.rev, nil
}

func (m *memWorkingRepo) ListChangelog(ctx context.Context, userID, assistantID uuid.UUID, afterRev int64, limit int) ([]working.ChangelogEntry, int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []working.ChangelogEntry
	for _, c := range m.changelog {
		if c.UserID == userID && c.AssistantID == assistantID && c.Rev > afterRev {
			out = append(out, c)
		}
	}
	return out, m.rev, nil
}

func TestWorkingMemoryDeltaOnlyBroadcastAndAntiEcho(t *testing.T) {
	ctx := context.Background()
	repo := newMemWorkingRepo()
	svc := working.NewService(repo, nil)

	uid := id.New()
	aid := id.New()
	require.NoError(t, svc.InitDefaultSections(ctx, uid, aid))

	// No user/curator entry mutations yet -> unseen deltas must be empty (zero bloat).
	deltas, rev0, err := svc.ListUnseenDeltas(ctx, uid, aid, 0, nil, 0)
	require.NoError(t, err)
	require.Empty(t, deltas)

	// Main agent adds an entry in Run1 Step1 -> must be suppressed as self-echo when Step2 asks with excludeRunID=Run1, excludeStep=1!
	run1 := id.New()
	step1 := 1
	e1, err := svc.AddEntry(ctx, working.AddEntryInput{
		UserID:      uid,
		AssistantID: aid,
		SectionSlug: "preferences",
		EntryKey:    "lang",
		Content:     "Prefers Go with Gin",
		OriginRunID: &run1,
		OriginStep:  &step1,
		UpdatedBy:   working.UpdatedByMainAgent,
	})
	require.NoError(t, err)

	deltasSelf, rev1, err := svc.ListUnseenDeltas(ctx, uid, aid, rev0, &run1, step1)
	require.NoError(t, err)
	require.Empty(t, deltasSelf, "main agent's own write on previous step must not echo back")

	// Memory Curator updates that entry + User adds a new goal -> ONLY those two deltas appear!
	_, err = svc.UpdateEntry(ctx, working.UpdateEntryInput{
		UserID:      uid,
		AssistantID: aid,
		EntryID:     e1.ID,
		Content:     "Prefers Go 1.27 + Gin + PostgreSQL",
		UpdatedBy:   working.UpdatedByMemoryCurator,
	})
	require.NoError(t, err)
	_, err = svc.AddEntry(ctx, working.AddEntryInput{
		UserID:      uid,
		AssistantID: aid,
		SectionSlug: "active_goals",
		EntryKey:    "ship_yuki",
		Content:     "Finish M0-M4 backend",
		UpdatedBy:   working.UpdatedByUser,
	})
	require.NoError(t, err)

	deltasExternal, rev2, err := svc.ListUnseenDeltas(ctx, uid, aid, rev1, nil, 0)
	require.NoError(t, err)
	require.Len(t, deltasExternal, 2)

	rendered := svc.RenderDeltaReminder(deltasExternal, rev1+1, rev2)
	require.Contains(t, rendered, "Prefers Go 1.27 + Gin + PostgreSQL")
	require.Contains(t, rendered, "Finish M0-M4 backend")
	require.NotContains(t, rendered, "用户画像") // untouched section never dumped!

	// Subsequent call at rev2 with no new edits produces empty delta -> zero reminder injection!
	deltasEmpty, _, err := svc.ListUnseenDeltas(ctx, uid, aid, rev2, nil, 0)
	require.NoError(t, err)
	require.Empty(t, deltasEmpty)
}
