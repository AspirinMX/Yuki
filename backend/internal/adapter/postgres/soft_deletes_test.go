package postgres_test

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/AspirinMX/yuki/internal/adapter/postgres"
	"github.com/AspirinMX/yuki/internal/core/account"
	"github.com/AspirinMX/yuki/internal/core/agent"
	"github.com/AspirinMX/yuki/internal/core/chat"
	"github.com/AspirinMX/yuki/internal/core/domain"
	"github.com/AspirinMX/yuki/internal/core/memory/archive"
	"github.com/AspirinMX/yuki/internal/core/memory/episodic"
	"github.com/AspirinMX/yuki/internal/core/memory/search"
	"github.com/AspirinMX/yuki/internal/core/memory/working"
	"github.com/AspirinMX/yuki/internal/core/provider"
	"github.com/AspirinMX/yuki/internal/core/sandbox"
	"github.com/AspirinMX/yuki/pkg/id"
)

func TestBusinessSoftDeletes(t *testing.T) {
	dsn := os.Getenv("YUKI_TEST_DELETION_DB")
	if dsn == "" {
		t.Skip("set YUKI_TEST_DELETION_DB to a disposable PostgreSQL database")
	}
	ctx := t.Context()
	db, err := postgres.Open(ctx, dsn)
	require.NoError(t, err)
	defer db.Close()
	require.NoError(t, db.Migrate(ctx, "up"))
	uid, otherID := id.New(), id.New()
	for _, userID := range []uuid.UUID{uid, otherID} {
		_, err := db.Pool.Exec(ctx, "INSERT INTO users (id, email, username, password_hash) VALUES ($1,$2,$2,'test')", userID, userID.String())
		require.NoError(t, err)
	}
	now := time.Now().UTC()
	chatRepo := postgres.NewChatRepository(db)
	assistant, err := chatRepo.CreateAssistant(ctx, chat.Assistant{
		ID: id.New(), UserID: uid, Name: "assistant", ModelConfig: chat.DefaultModelConfig(), CurrentEpoch: 1, CreatedAt: now, UpdatedAt: now,
	})
	require.NoError(t, err)
	aid := assistant.ID
	wm := working.NewService(postgres.NewWorkingMemoryRepository(db), nil)
	sectionInput := working.CreateSectionInput{UserID: uid, AssistantID: aid, Slug: "hobbies", Title: "Hobbies"}
	section, err := wm.CreateSection(ctx, sectionInput)
	require.NoError(t, err)
	entryInput := working.AddEntryInput{UserID: uid, AssistantID: aid, SectionSlug: section.Slug, EntryKey: "one", Content: "retained text"}
	entry, err := wm.AddEntry(ctx, entryInput)
	require.NoError(t, err)
	req := working.DeleteEntryInput{UserID: uid, AssistantID: aid, EntryID: entry.ID}
	require.NoError(t, wm.DeleteEntry(ctx, req))
	require.NoError(t, wm.DeleteEntry(ctx, req))
	recreated, err := wm.AddEntry(ctx, entryInput)
	require.NoError(t, err)
	require.NotEqual(t, entry.ID, recreated.ID)
	require.NoError(t, wm.DeleteSection(ctx, uid, aid, section.ID, working.UpdatedByUser))
	require.NoError(t, wm.DeleteSection(ctx, uid, aid, section.ID, working.UpdatedByUser))
	newSection, err := wm.CreateSection(ctx, sectionInput)
	require.NoError(t, err)
	require.NotEqual(t, section.ID, newSection.ID)
	tree, err := wm.GetTree(ctx, uid, aid)
	require.NoError(t, err)
	require.Len(t, tree.Sections, 1)

	epRepo := postgres.NewEpisodicRepository(db)
	ep := episodic.NewService(epRepo, nil, nil)
	epInput := episodic.RecordInput{UserID: uid, AssistantID: aid, Content: "Walk twice every day", Tags: []string{"health"}}
	mem, err := ep.Record(ctx, epInput)
	require.NoError(t, err)
	require.NoError(t, ep.Delete(ctx, uid, aid, mem.ID))
	require.NoError(t, ep.Delete(ctx, uid, aid, mem.ID))
	hidden, err := epRepo.GetByIDs(ctx, uid, []uuid.UUID{mem.ID})
	require.NoError(t, err)
	require.Empty(t, hidden)
	_, err = ep.Record(ctx, epInput)
	require.NoError(t, err)

	arRepo := postgres.NewArchiveRepository(db)
	archivist := archive.NewService(arRepo, nil, nil, nil, nil)
	docInput := archive.IngestTextInput{UserID: uid, AssistantID: aid, SourceType: archive.SourceNote, Title: "Notes", Content: "Preserve the physical archival data."}
	doc, err := archivist.IngestTextDocument(ctx, docInput)
	require.NoError(t, err)
	pair := []archive.DocChunkIndex{{DocID: doc.ID, ChunkIndex: 0}}
	visible, err := arRepo.GetNeighborChunks(ctx, uid, pair)
	require.NoError(t, err)
	require.Len(t, visible, 1)
	require.NoError(t, archivist.DeleteDocument(ctx, uid, aid, doc.ID))
	require.NoError(t, archivist.DeleteDocument(ctx, uid, aid, doc.ID))
	invisible, err := arRepo.GetNeighborChunks(ctx, uid, pair)
	require.NoError(t, err)
	require.Empty(t, invisible)
	freshDoc, err := archivist.IngestTextDocument(ctx, docInput)
	require.NoError(t, err)
	require.NotEqual(t, doc.ID, freshDoc.ID)

	schedule, err := chatRepo.CreateSchedule(ctx, chat.AssistantSchedule{
		ID: id.New(), UserID: uid, AssistantID: aid, TemporalScheduleID: "schedule-" + aid.String(),
		Name: "daily", ScheduleType: chat.ScheduleTypeCron, CronExpr: "0 10 * * *", Timezone: "UTC", Enabled: true, CreatedAt: now, UpdatedAt: now,
	})
	require.NoError(t, err)
	msg := chat.Message{ID: id.New(), UserID: uid, AssistantID: aid, Role: chat.RoleUser, SenderType: chat.SenderUser, ContentText: "retained message", CreatedAt: now, UpdatedAt: now}
	_, _, err = chatRepo.AppendMessage(ctx, msg)
	require.NoError(t, err)
	previews, err := chatRepo.GetLatestMessagesByAssistants(ctx, uid, []uuid.UUID{aid})
	require.NoError(t, err)
	require.Equal(t, msg.ID, previews[aid].ID)
	previews, err = chatRepo.GetLatestMessagesByAssistants(ctx, otherID, []uuid.UUID{aid})
	require.NoError(t, err)
	require.Empty(t, previews)
	agentRepo := postgres.NewAgentRepository(db)
	run := agent.Run{ID: id.New(), UserID: uid, AssistantID: aid, WorkflowID: "fixture", TriggerType: "user_message", Status: "running", StartedAt: now}
	_, err = agentRepo.CreateRun(ctx, run)
	require.NoError(t, err)
	require.ErrorIs(t, chatRepo.DeleteAssistant(ctx, otherID, aid), domain.ErrNotFound)
	require.NoError(t, chatRepo.DeleteAssistant(ctx, uid, aid))
	require.NoError(t, chatRepo.DeleteAssistant(ctx, uid, aid))
	_, err = chatRepo.GetAssistant(ctx, uid, aid)
	require.ErrorIs(t, err, domain.ErrNotFound)
	_, err = chatRepo.IncrementEpoch(ctx, uid, aid)
	require.ErrorIs(t, err, domain.ErrNotFound)
	_, _, err = chatRepo.AppendMessage(ctx, msg)
	require.ErrorIs(t, err, domain.ErrNotFound)
	messages, err := chatRepo.ListMessages(ctx, uid, aid, nil, nil, 40)
	require.NoError(t, err)
	require.Empty(t, messages)
	previews, err = chatRepo.GetLatestMessagesByAssistants(ctx, uid, []uuid.UUID{aid})
	require.NoError(t, err)
	require.Empty(t, previews)
	_, err = agentRepo.GetRun(ctx, uid, run.ID)
	require.ErrorIs(t, err, domain.ErrNotFound)
	require.ErrorIs(t, chatRepo.MarkScheduleTriggered(ctx, schedule.ID), domain.ErrNotFound)
	require.ErrorIs(t, chatRepo.WithActiveSchedule(ctx, uid, schedule.ID, func(chat.AssistantSchedule) error {
		t.Error("deleted schedule projected")
		return nil
	}), domain.ErrNotFound)
	lists, err := chatRepo.ListUserSchedules(ctx, uid)
	require.NoError(t, err)
	require.Empty(t, lists)
	_, err = ep.Record(ctx, epInput)
	require.ErrorIs(t, err, domain.ErrNotFound)
	_, err = arRepo.GetDocument(ctx, uid, freshDoc.ID)
	require.ErrorIs(t, err, domain.ErrNotFound)
	require.ErrorIs(t, postgres.NewSandboxRepository(db).RequireActiveAssistant(ctx, uid, aid), domain.ErrNotFound)

	var text, status string
	require.NoError(t, db.Pool.QueryRow(ctx, "SELECT content_text FROM messages WHERE id = $1", msg.ID).Scan(&text))
	require.Equal(t, msg.ContentText, text)
	require.NoError(t, db.Pool.QueryRow(ctx, "SELECT status FROM agent_runs WHERE id = $1", run.ID).Scan(&status))
	require.Equal(t, "cancelled", status)
	require.NoError(t, db.Pool.QueryRow(ctx, "SELECT content FROM working_memory_entries WHERE id = $1 AND is_deleted", entry.ID).Scan(&text))
	require.Equal(t, entry.Content, text)
	require.NoError(t, db.Pool.QueryRow(ctx, "SELECT content FROM archive_chunks WHERE id = $1", visible[0].ID).Scan(&text))
	require.Equal(t, visible[0].Content, text)

	var count int
	require.NoError(t, db.Pool.QueryRow(ctx, "SELECT count(*) FROM memory_outbox_events WHERE user_id = $1 AND event_type = $2", uid, search.EventArchiveChunkDelete).Scan(&count))
	require.Equal(t, 2, count)
	require.NoError(t, db.Pool.QueryRow(ctx, "SELECT count(*) FROM memory_outbox_events WHERE user_id = $1 AND event_type = $2", uid, search.EventEpisodicDelete).Scan(&count))
	require.Equal(t, 2, count)

	dispatch := &testDeactivationTargets{pauseErr: domain.ErrConflict}
	deactivator := chat.NewDeactivationService(chatRepo, dispatch, dispatch)
	require.ErrorIs(t, deactivator.SweepDeactivations(ctx), domain.ErrConflict)
	require.Equal(t, 1, dispatch.assistantsStopped)
	require.Equal(t, 1, dispatch.sandboxesPaused)
	require.Equal(t, 1, dispatch.schedulesPaused)
	dispatch.pauseErr = nil
	_, err = db.Pool.Exec(ctx, "UPDATE resource_deactivations SET next_attempt_at = now() WHERE user_id = $1 AND completed_at IS NULL", uid)
	require.NoError(t, err)
	require.NoError(t, deactivator.SweepDeactivations(ctx))
	require.Equal(t, 2, dispatch.schedulesPaused)
	require.NoError(t, db.Pool.QueryRow(ctx, "SELECT count(*) FROM resource_deactivations WHERE user_id = $1 AND completed_at IS NOT NULL", uid).Scan(&count))
	require.Equal(t, 2, count)

	testCatalogSoftDeletes(t, db, uid, now)
}

type testDeactivationTargets struct {
	pauseErr                                            error
	schedulesPaused, assistantsStopped, sandboxesPaused int
}

func (f *testDeactivationTargets) PauseTemporalSchedule(context.Context, string) error {
	f.schedulesPaused++
	return f.pauseErr
}
func (f *testDeactivationTargets) StopAssistantLoop(context.Context, uuid.UUID, uuid.UUID) error {
	f.assistantsStopped++
	return nil
}
func (f *testDeactivationTargets) PauseDeletedAssistantSandbox(context.Context, uuid.UUID, uuid.UUID) error {
	f.sandboxesPaused++
	return nil
}

func testCatalogSoftDeletes(t *testing.T, db *postgres.DB, uid uuid.UUID, now time.Time) {
	t.Helper()
	ctx := t.Context()
	mcpRepo := postgres.NewMCPRepository(db)
	m := agent.MCPServer{ID: id.New(), UserID: uid, Name: "test", Transport: "http", EndpointOrCmd: "https://example.invalid", Enabled: true, CreatedAt: now, UpdatedAt: now}
	_, err := mcpRepo.CreateMCPServer(ctx, m)
	require.NoError(t, err)
	require.NoError(t, mcpRepo.DeleteMCPServer(ctx, uid, m.ID))
	require.NoError(t, mcpRepo.DeleteMCPServer(ctx, uid, m.ID))
	_, err = mcpRepo.GetMCPServer(ctx, uid, m.ID)
	require.ErrorIs(t, err, domain.ErrNotFound)
	m.ID = id.New()
	_, err = mcpRepo.CreateMCPServer(ctx, m)
	require.NoError(t, err)

	pr := postgres.NewProviderRepository(db)
	p := provider.Provider{ID: id.New(), Name: uid.String(), Category: provider.CategoryLLM, Driver: provider.DriverOpenAIResponses, BaseURL: "https://example.invalid", Enabled: true, CreatedAt: now, UpdatedAt: now}
	_, err = pr.CreateProvider(ctx, p)
	require.NoError(t, err)
	m1 := provider.Model{ID: id.New(), ProviderID: p.ID, ModelID: "test-model", DisplayName: "test", ModelType: "chat", DefaultReasoningEffort: domain.ReasoningLow, Enabled: true, CreatedAt: now, UpdatedAt: now}
	_, err = pr.CreateModel(ctx, m1)
	require.NoError(t, err)
	require.NoError(t, pr.DeleteModel(ctx, m1.ID))
	m1.ID = id.New()
	_, err = pr.CreateModel(ctx, m1)
	require.NoError(t, err)
	require.NoError(t, pr.DeleteProvider(ctx, p.ID))
	require.NoError(t, pr.DeleteProvider(ctx, p.ID))
	_, err = pr.GetProvider(ctx, p.ID)
	require.ErrorIs(t, err, domain.ErrNotFound)
	_, err = pr.GetModel(ctx, m1.ID)
	require.ErrorIs(t, err, domain.ErrNotFound)
	require.NoError(t, db.Pool.QueryRow(ctx, "SELECT model_id FROM provider_models WHERE id = $1 AND deleted_at IS NOT NULL", m1.ID).Scan(&m1.ModelID))
	m1.ID = id.New()
	_, err = pr.CreateModel(ctx, m1)
	require.ErrorIs(t, err, domain.ErrNotFound)
	p.ID = id.New()
	_, err = pr.CreateProvider(ctx, p)
	require.NoError(t, err)

	acct := postgres.NewAccountRepository(db)
	invite := account.InviteCode{ID: id.New(), Code: uid.String(), CreatedAt: now}
	_, err = acct.CreateInviteCodes(ctx, []account.InviteCode{invite})
	require.NoError(t, err)
	h := id.New().String()
	_, err = acct.RegisterWithInvite(ctx, account.User{ID: id.New(), Email: h, Username: h, PasswordHash: "test", Role: account.RoleUser, Status: account.StatusActive, CreatedAt: now, UpdatedAt: now}, invite.Code)
	require.NoError(t, err)
	require.NoError(t, acct.DeleteInviteCode(ctx, invite.ID))
	_, _, err = acct.GetInviteCode(ctx, invite.ID)
	require.ErrorIs(t, err, domain.ErrNotFound)
	_, err = acct.RegisterWithInvite(ctx, account.User{}, invite.Code)
	require.ErrorIs(t, err, domain.ErrInviteInvalid)
	var uses int
	require.NoError(t, db.Pool.QueryRow(ctx, "SELECT count(*) FROM invite_redemptions WHERE invite_code_id = $1", invite.ID).Scan(&uses))
	require.Equal(t, 1, uses)

	sr := postgres.NewSandboxRepository(db)
	live, err := postgres.NewChatRepository(db).CreateAssistant(ctx, chat.Assistant{ID: id.New(), UserID: uid, Name: "sandbox", ModelConfig: chat.DefaultModelConfig(), CreatedAt: now, UpdatedAt: now})
	require.NoError(t, err)
	chatRepo := postgres.NewChatRepository(db)
	template := chat.AssistantTemplate{ID: id.New(), Name: "template", DefaultModelConfig: chat.DefaultModelConfig(), CreatedAt: now, UpdatedAt: now}
	_, err = chatRepo.CreateTemplate(ctx, template)
	require.NoError(t, err)
	require.NoError(t, chatRepo.DeleteTemplate(ctx, template.ID))
	require.NoError(t, chatRepo.DeleteTemplate(ctx, template.ID))
	_, err = chatRepo.GetTemplate(ctx, template.ID)
	require.ErrorIs(t, err, domain.ErrNotFound)
	var name string
	require.NoError(t, db.Pool.QueryRow(ctx, "SELECT name FROM assistant_templates WHERE id = $1 AND deleted_at IS NOT NULL", template.ID).Scan(&name))
	require.Equal(t, template.Name, name)

	standalone := chat.AssistantSchedule{
		ID: id.New(), UserID: uid, AssistantID: live.ID, TemporalScheduleID: "standalone-" + uid.String(),
		Name: "standalone", ScheduleType: chat.ScheduleTypeCron, CronExpr: "0 10 * * *", Timezone: "UTC", Enabled: true, CreatedAt: now, UpdatedAt: now,
	}
	_, err = chatRepo.CreateSchedule(ctx, standalone)
	require.NoError(t, err)
	require.NoError(t, chatRepo.DeleteSchedule(ctx, uid, standalone.ID))
	require.NoError(t, chatRepo.DeleteSchedule(ctx, uid, standalone.ID))
	_, err = chatRepo.GetSchedule(ctx, uid, standalone.ID)
	require.ErrorIs(t, err, domain.ErrNotFound)
	require.NoError(t, chatRepo.FinishDeactivationAttempt(ctx, chat.Deactivation{Kind: "schedule", ResourceID: standalone.ID}, true))

	old := sandbox.Instance{ID: id.New(), UserID: uid, AssistantID: live.ID, Provider: sandbox.ProviderCubeSandbox, ExternalSandboxID: "old", Status: sandbox.StatusPaused, SnapshotID: "old-snapshot", IdleTimeoutSec: 600, CreatedAt: now, UpdatedAt: now}
	require.NoError(t, sr.WithAssistantLock(ctx, live.ID, func(store sandbox.LifecycleStore) error {
		_, err := store.Upsert(ctx, old)
		if err != nil {
			return err
		}
		if err := store.Retire(ctx, old, now); err != nil {
			return err
		}
		current := old
		current.ID = id.New()
		current.ExternalSandboxID = "fresh"
		current.SnapshotID = ""
		_, err = store.Upsert(ctx, current)
		return err
	}))
	current, err := sr.GetByAssistant(ctx, uid, live.ID)
	require.NoError(t, err)
	require.Equal(t, "fresh", current.ExternalSandboxID)
	var savedSnapshot string
	require.NoError(t, db.Pool.QueryRow(ctx, "SELECT snapshot_id FROM assistant_sandboxes WHERE id=$1 AND retired_at IS NOT NULL", old.ID).Scan(&savedSnapshot))
	require.Equal(t, "old-snapshot", savedSnapshot)
}
