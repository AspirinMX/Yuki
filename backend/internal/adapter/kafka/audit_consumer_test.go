package kafka_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/AspirinMX/yuki/internal/adapter/kafka"
	"github.com/AspirinMX/yuki/internal/core/audit"
	"github.com/AspirinMX/yuki/internal/core/risk"
)

func TestDecodeAuditEventFormats(t *testing.T) {
	ev := audit.Event{
		ID:        uuid.New(),
		Timestamp: time.Now().UTC(),
		Category:  audit.CategoryToolCallAVC,
		Action:    "tool.avc.denied",
		Severity:  audit.SeverityHigh,
		Outcome:   audit.OutcomeDenied,
		ActorType: audit.ActorAgent,
		ActorID:   "u-1",
	}
	plain, _ := json.Marshal(ev)
	doubleEncoded, _ := json.Marshal(string(plain))
	envelope, _ := json.Marshal(map[string]any{
		"schema":  map[string]any{"type": "string"},
		"payload": string(plain),
	})

	for name, raw := range map[string][]byte{
		"plain":          plain,
		"double_encoded": doubleEncoded,
		"envelope":       envelope,
	} {
		decoded, err := kafka.DecodeAuditEvent(raw)
		if err != nil {
			t.Fatalf("%s decode failed: %v", name, err)
		}
		if decoded.ID != ev.ID || decoded.Action != ev.Action || decoded.Category != audit.CategoryToolCallAVC {
			t.Fatalf("%s mismatch: got %+v", name, decoded)
		}
	}
}

func TestDecodeRiskPolicyFormats(t *testing.T) {
	pol := risk.Policy{
		Version:   5,
		Active:    true,
		Spec:      risk.DefaultPolicySpec(),
		Note:      "block torrent & dangerous tools",
		CreatedAt: time.Now().UTC(),
	}
	plain, _ := json.Marshal(pol)
	doubleEncoded, _ := json.Marshal(string(plain))

	for name, raw := range map[string][]byte{
		"plain":          plain,
		"double_encoded": doubleEncoded,
	} {
		decoded, err := kafka.DecodeRiskPolicy(raw)
		if err != nil {
			t.Fatalf("%s decode failed: %v", name, err)
		}
		if decoded.Version != 5 || decoded.Note != pol.Note || !decoded.Spec.SandboxEgress.BlockBitTorrent {
			t.Fatalf("%s mismatch: got %+v", name, decoded)
		}
	}
}
