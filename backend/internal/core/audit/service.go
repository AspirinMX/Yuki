package audit

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/AspirinMX/yuki/pkg/crypto"
	"github.com/AspirinMX/yuki/pkg/id"
	"github.com/AspirinMX/yuki/pkg/pagination"
	"github.com/AspirinMX/yuki/pkg/redact"
)

// Service coordinates tamper-evident low-frequency PG control-plane audit logging,
// high-volume Outbox -> Kafka telemetry, Claim-Check raw LLM JSON archiving (Base64 stripped),
// and SELinux AVC ingestion.
type Service struct {
	repo       Repository
	rawStore   RawPayloadStore
	auditTopic string
	nowFunc    func() time.Time
}

// NewService constructs the Audit Service.
func NewService(repo Repository, rawStore RawPayloadStore, auditTopic string) *Service {
	if strings.TrimSpace(auditTopic) == "" {
		auditTopic = DefaultAuditTopic
	}
	return &Service{
		repo:       repo,
		rawStore:   rawStore,
		auditTopic: auditTopic,
		nowFunc:    time.Now,
	}
}

// ComputeEventHash computes the deterministic SHA-256 tamper-evident chain digest for a PG audit_events row.
func ComputeEventHash(prevHash string, ev Event) string {
	canonical := fmt.Sprintf("%s|%s|%s|%s|%s|%s|%s|%s|%s|%s",
		prevHash,
		ev.ID.String(),
		ev.Timestamp.UTC().Format(time.RFC3339Nano),
		ev.Category,
		ev.Action,
		ev.Outcome,
		ev.ActorType,
		ev.ActorID,
		ev.ResourceID,
		string(ev.Metadata),
	)
	return crypto.SHA256Hex([]byte(canonical))
}

// RecordControlPlane writes a low-frequency, hash-chained security event to PG audit_events
// AND atomically emits it into audit_outbox_events for Kafka -> ClickHouse/RustFS mirroring.
func (s *Service) RecordControlPlane(ctx context.Context, ev Event) (Event, error) {
	if s == nil || s.repo == nil {
		return ev, nil
	}
	ev = s.normalizeEvent(ev, CategoryControlPlane)
	return s.repo.InsertControlPlaneWithOutbox(ctx, ev, s.auditTopic)
}

// RecordHighVolume emits high-frequency telemetry (tool_call_avc, sandbox_call, xray_egress, selinux_avc)
// strictly via audit_outbox_events -> Debezium -> Kafka -> ClickHouse/RustFS without bloating PG audit_events.
func (s *Service) RecordHighVolume(ctx context.Context, ev Event) error {
	if s == nil || s.repo == nil {
		return nil
	}
	ev = s.normalizeEvent(ev, ev.Category)
	payload, err := json.Marshal(ev)
	if err != nil {
		return err
	}
	routingKey := ev.TargetUserID
	if routingKey == "" {
		routingKey = ev.ActorID
	}
	if routingKey == "" {
		routingKey = ev.ID.String()
	}
	return s.repo.InsertOutboxEvent(ctx, ev.ID, s.auditTopic, routingKey, ev.Category, payload)
}

// RecordLLMRawExchange archives an upstream OpenAI Responses API raw request + response JSON
// into RustFS AFTER stripping ALL inline Base64 data URIs and secrets (Claim-Check pattern),
// then emits a lightweight llm_raw_request event to Outbox -> Kafka -> ClickHouse.
func (s *Service) RecordLLMRawExchange(ctx context.Context, meta LLMRawAuditMeta, rawReqJSON, rawRespJSON []byte) (Event, error) {
	if s == nil {
		return Event{}, nil
	}
	now := s.nowFunc().UTC()
	evID := id.New()

	cleanReq, strippedReq := redact.SanitizeAuditJSON(rawReqJSON)
	cleanResp, strippedResp := redact.SanitizeAuditJSON(rawRespJSON)
	meta.RedactedBase64N = strippedReq + strippedResp

	bundle, err := json.Marshal(map[string]any{
		"event_id": evID.String(),
		"ts":       now.Format(time.RFC3339Nano),
		"meta":     meta,
		"request":  json.RawMessage(fallbackJSON(cleanReq)),
		"response": json.RawMessage(fallbackJSON(cleanResp)),
	})
	if err != nil {
		return Event{}, fmt.Errorf("marshal llm audit bundle: %w", err)
	}

	var (
		payloadRef   string
		payloadSHA   string
		payloadBytes int64
	)
	if s.rawStore != nil {
		uidPart := meta.UserID
		if uidPart == "" {
			uidPart = "anonymous"
		}
		runPart := meta.RunID
		if runPart == "" {
			runPart = "standalone"
		}
		key := fmt.Sprintf("audit/llm-raw/%04d/%02d/%02d/%s/%s/%s.json.gz",
			now.Year(), int(now.Month()), now.Day(), uidPart, runPart, evID.String())
		sz, sha, err := s.rawStore.PutGzipJSON(ctx, key, bundle)
		if err != nil {
			return Event{}, fmt.Errorf("archive llm raw json to rustfs: %w", err)
		}
		payloadRef = key
		payloadSHA = sha
		payloadBytes = sz
	} else {
		payloadSHA = crypto.SHA256Hex(bundle)
		payloadBytes = int64(len(bundle))
	}

	metaBytes, _ := json.Marshal(meta)
	outcome := OutcomeSuccess
	severity := SeverityInfo
	if meta.ErrorMessage != "" || meta.StatusCode >= 400 {
		outcome = OutcomeFailure
		severity = SeverityWarn
	}

	ev := Event{
		ID:           evID,
		Timestamp:    now,
		Category:     CategoryLLMRawRequest,
		Action:       "llm.responses.request",
		Severity:     severity,
		Outcome:      outcome,
		ActorType:    ActorAgent,
		ActorID:      meta.UserID,
		TargetUserID: meta.UserID,
		AssistantID:  meta.AssistantID,
		RunID:        meta.RunID,
		ResourceType: "openai_responses",
		ResourceID:   meta.Model,
		PayloadRef:   payloadRef,
		PayloadSHA:   payloadSHA,
		PayloadBytes: payloadBytes,
		Metadata:     metaBytes,
	}

	if s.repo != nil {
		if err := s.RecordHighVolume(ctx, ev); err != nil {
			return ev, err
		}
	}
	return ev, nil
}

// RecordSELinuxAVC parses a raw Linux SELinux AVC denial line and emits a critical selinux_avc audit event.
func (s *Service) RecordSELinuxAVC(ctx context.Context, userID, assistantID, sandboxID, rawLine string) (SELinuxAVC, bool, error) {
	parsed, ok := ParseSELinuxAVC(rawLine)
	if !ok {
		return SELinuxAVC{}, false, nil
	}
	metaBytes, _ := json.Marshal(parsed)
	eventKey := strings.Join([]string{"yuki:selinux-avc", userID, assistantID, sandboxID, strings.TrimSpace(rawLine)}, "\x00")
	ev := Event{
		ID:           uuid.NewSHA1(uuid.NameSpaceOID, []byte(eventKey)),
		Category:     CategorySELinuxAVC,
		Action:       "sandbox.selinux.avc_denied",
		Severity:     SeverityCritical,
		Outcome:      OutcomeDenied,
		ActorType:    ActorSandbox,
		ActorID:      userID,
		TargetUserID: userID,
		AssistantID:  assistantID,
		SandboxID:    sandboxID,
		ResourceType: parsed.TClass,
		ResourceID:   parsed.Path,
		Metadata:     metaBytes,
	}
	if err := s.RecordHighVolume(ctx, ev); err != nil {
		return parsed, true, err
	}
	return parsed, true, nil
}

// ListControlPlane queries ONLY low-frequency control-plane audit events from PostgreSQL for Admin Console.
func (s *Service) ListControlPlane(ctx context.Context, filter ListFilter) ([]Event, error) {
	filter.Limit = pagination.ClampLimit(filter.Limit, 50, 200)
	if filter.Offset < 0 {
		filter.Offset = 0
	}
	return s.repo.ListControlPlane(ctx, filter)
}

func (s *Service) normalizeEvent(ev Event, defaultCategory string) Event {
	if ev.ID == uuid.Nil {
		ev.ID = id.New()
	}
	if ev.Timestamp.IsZero() {
		ev.Timestamp = s.nowFunc().UTC()
	}
	if strings.TrimSpace(ev.Category) == "" {
		ev.Category = defaultCategory
	}
	if strings.TrimSpace(ev.Severity) == "" {
		ev.Severity = SeverityInfo
	}
	if strings.TrimSpace(ev.Outcome) == "" {
		ev.Outcome = OutcomeSuccess
	}
	if strings.TrimSpace(ev.ActorType) == "" {
		ev.ActorType = ActorSystem
	}
	if len(ev.Metadata) == 0 {
		ev.Metadata = json.RawMessage(`{}`)
	} else {
		clean, _ := redact.SanitizeAuditJSON(ev.Metadata)
		ev.Metadata = clean
	}
	return ev
}

func fallbackJSON(b []byte) []byte {
	if len(b) == 0 || !json.Valid(b) {
		return []byte(`null`)
	}
	return b
}
