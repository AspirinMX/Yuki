package audit_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/AspirinMX/yuki/internal/core/audit"
	"github.com/AspirinMX/yuki/pkg/crypto"
	"github.com/AspirinMX/yuki/pkg/id"
)

type memAuditRepo struct {
	controlPlane []audit.Event
	outboxTopics []string
	outboxBodies [][]byte
}

func (r *memAuditRepo) InsertControlPlaneWithOutbox(_ context.Context, ev audit.Event, topic string) (audit.Event, error) {
	prev := ""
	if len(r.controlPlane) > 0 {
		prev = r.controlPlane[len(r.controlPlane)-1].EventHash
	}
	ev.Seq = int64(len(r.controlPlane) + 1)
	ev.PrevHash = prev
	ev.EventHash = audit.ComputeEventHash(prev, ev)
	r.controlPlane = append(r.controlPlane, ev)
	b, _ := json.Marshal(ev)
	r.outboxTopics = append(r.outboxTopics, topic)
	r.outboxBodies = append(r.outboxBodies, b)
	return ev, nil
}

func (r *memAuditRepo) InsertOutboxEvent(_ context.Context, _ uuid.UUID, topic, _, _ string, payload []byte) error {
	r.outboxTopics = append(r.outboxTopics, topic)
	r.outboxBodies = append(r.outboxBodies, payload)
	return nil
}

func (r *memAuditRepo) ListControlPlane(_ context.Context, _ audit.ListFilter) ([]audit.Event, error) {
	return r.controlPlane, nil
}

type memRawStore struct {
	keys map[string][]byte
}

func (s *memRawStore) PutGzipJSON(_ context.Context, key string, rawJSON []byte) (int64, string, error) {
	if s.keys == nil {
		s.keys = make(map[string][]byte)
	}
	s.keys[key] = append([]byte(nil), rawJSON...)
	return int64(len(rawJSON)), crypto.SHA256Hex(rawJSON), nil
}

func TestAuditHashChainClaimCheckBase64StripAndSELinuxAVC(t *testing.T) {
	repo := &memAuditRepo{}
	rawStore := &memRawStore{}
	svc := audit.NewService(repo, rawStore, audit.DefaultAuditTopic)

	// 1. Control-plane hash chain verifies cleanly and redacts secrets in metadata.
	e1, err := svc.RecordControlPlane(context.Background(), audit.Event{
		Action:    "admin.settings.updated",
		ActorType: audit.ActorAdmin,
		ActorID:   id.New().String(),
		Metadata:  json.RawMessage(`{"api_key":"sk-super-secret-value","model":"gpt-6.2-astra"}`),
	})
	require.NoError(t, err)
	require.Empty(t, e1.PrevHash)
	require.NotEmpty(t, e1.EventHash)
	require.NotContains(t, string(e1.Metadata), "sk-super-secret-value")

	e2, err := svc.RecordControlPlane(context.Background(), audit.Event{
		Action:    "admin.run_trace.viewed",
		ActorType: audit.ActorAdmin,
		ActorID:   e1.ActorID,
	})
	require.NoError(t, err)
	require.Equal(t, e1.EventHash, e2.PrevHash)
	require.Equal(t, e2.EventHash, audit.ComputeEventHash(e1.EventHash, e2))

	// 2. Claim-Check LLM Raw Request archiving strips inline Base64 BEFORE writing to RustFS & Outbox!
	rawReq := []byte(`{"model":"gpt-6.2-astra","input":[{"type":"message","role":"user","content":[{"type":"input_image","image_url":"data:image/png;base64,AAAA1111BBBB2222"}]}]}`)
	rawResp := []byte(`{"id":"resp_1","output":[{"type":"function_call","name":"send_message"}]}`)
	evLLM, err := svc.RecordLLMRawExchange(context.Background(), audit.LLMRawAuditMeta{
		UserID:      id.New().String(),
		AssistantID: id.New().String(),
		RunID:       id.New().String(),
		StepNo:      1,
		Model:       "gpt-6.2-astra",
		StatusCode:  200,
		InputTokens: 1200,
	}, rawReq, rawResp)
	require.NoError(t, err)
	require.NotEmpty(t, evLLM.PayloadRef)
	storedBundle := string(rawStore.keys[evLLM.PayloadRef])
	require.NotContains(t, storedBundle, "AAAA1111BBBB2222")
	require.Contains(t, storedBundle, "[base64_stripped mime=image/png")
	// High-volume LLM event must NOT bloat low-frequency PG control-plane table!
	require.Len(t, repo.controlPlane, 2)
	require.Len(t, repo.outboxTopics, 3)

	// 3. SELinux AVC parser extracts all security context fields and emits critical event.
	avcLine := `type=AVC msg=audit(1733112000.123:456): avc:  denied  { read open } for  pid=4242 comm="python3" path="/etc/shadow" dev="vda1" scontext=system_u:system_r:yuki_workspace_t:s0 tcontext=system_u:object_r:shadow_t:s0 tclass=file permissive=0`
	parsed, ok, err := svc.RecordSELinuxAVC(context.Background(), id.New().String(), id.New().String(), "vm_123", avcLine)
	require.NoError(t, err)
	require.True(t, ok)
	require.Equal(t, 4242, parsed.PID)
	require.Equal(t, "python3", parsed.Comm)
	require.Equal(t, []string{"read", "open"}, parsed.Permissions)
	require.Equal(t, "/etc/shadow", parsed.Path)
	require.Equal(t, "system_u:system_r:yuki_workspace_t:s0", parsed.SContext)
	require.Equal(t, "file", parsed.TClass)
}
