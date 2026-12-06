package postgres_test

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/AspirinMX/yuki/internal/adapter/postgres"
	"github.com/AspirinMX/yuki/internal/core/chat"
	"github.com/AspirinMX/yuki/pkg/id"
)

type messageSignalerFunc func(context.Context, uuid.UUID, uuid.UUID, int64, int) error

func (f messageSignalerFunc) SignalUserMessage(ctx context.Context, userID, assistantID uuid.UUID, seq int64, coalesceMS int) error {
	return f(ctx, userID, assistantID, seq, coalesceMS)
}

func TestUserMessageDispatchRetriesAndFiltersConsumedMessages(t *testing.T) {
	dsn := os.Getenv("YUKI_TEST_POSTGRES_URL")
	if dsn == "" {
		t.Skip("set YUKI_TEST_POSTGRES_URL to a disposable migrated database")
	}
	ctx := t.Context()
	db, err := postgres.Open(ctx, dsn)
	require.NoError(t, err)
	t.Cleanup(db.Close)
	userID := id.New()
	_, err = db.Pool.Exec(ctx, "INSERT INTO users (id, email, username, password_hash) VALUES ($1, $2, $2, 'test')", userID, userID.String())
	require.NoError(t, err)

	repo := postgres.NewChatRepository(db)
	svc := chat.NewService(repo, nil, nil, nil, nil)
	a, err := svc.CreateAssistant(ctx, userID, chat.CreateAssistantInput{Name: "dispatch"})
	require.NoError(t, err)
	clientID := "retry"
	input := chat.SendUserMessageInput{ContentText: "hello", ClientMsgID: &clientID}
	msg, err := svc.SendUserMessage(ctx, userID, a.ID, input)
	require.NoError(t, err)
	retry, err := svc.SendUserMessage(ctx, userID, a.ID, input)
	require.NoError(t, err)
	require.Equal(t, msg.ID, retry.ID)

	unavailable := errors.New("temporary Temporal failure")
	claimed, err := chat.DispatchNextMessage(ctx, repo, messageSignalerFunc(func(_ context.Context, uid, aid uuid.UUID, seq int64, coalesceMS int) error {
		require.Equal(t, userID, uid)
		require.Equal(t, a.ID, aid)
		require.Equal(t, msg.Seq, seq)
		require.Equal(t, a.ModelConfig.CoalesceMS, coalesceMS)
		return unavailable
	}))
	require.True(t, claimed)
	require.ErrorIs(t, err, unavailable)
	job, err := repo.ClaimMessageDispatch(ctx)
	require.NoError(t, err)
	require.Nil(t, job, "other workers must wait for the current lease to expire")

	_, err = db.Pool.Exec(ctx, "UPDATE user_message_dispatches SET next_attempt_at = $2 WHERE message_id = $1", msg.ID, time.Now().Add(-time.Minute))
	require.NoError(t, err)
	claimed, err = chat.DispatchNextMessage(ctx, postgres.NewChatRepository(db), messageSignalerFunc(func(_ context.Context, _, _ uuid.UUID, seq int64, _ int) error {
		require.Equal(t, msg.Seq, seq)
		return nil
	}))
	require.NoError(t, err)
	require.True(t, claimed)
	job, err = repo.ClaimMessageDispatch(ctx)
	require.NoError(t, err)
	require.Nil(t, job)

	messages, err := repo.ListPendingUserMessages(ctx, userID, a.ID, []int64{msg.Seq, msg.Seq})
	require.NoError(t, err)
	require.Len(t, messages, 1)
	require.Equal(t, msg.ID, messages[0].ID)
	_, err = db.Pool.Exec(ctx, `
		INSERT INTO context_items (user_id, assistant_id, epoch, item_type, ref_message_id, payload)
		VALUES ($1, $2, 1, 'user_message', $3, '{}')
	`, userID, a.ID, msg.ID)
	require.NoError(t, err)
	_, err = repo.IncrementEpoch(ctx, userID, a.ID)
	require.NoError(t, err)
	messages, err = repo.ListPendingUserMessages(ctx, userID, a.ID, []int64{msg.Seq})
	require.NoError(t, err)
	require.Empty(t, messages, "a duplicate signal must stay consumed after an epoch change")
}
