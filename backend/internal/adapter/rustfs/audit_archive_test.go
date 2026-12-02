package rustfs_test

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"io"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/AspirinMX/yuki/internal/adapter/rustfs"
	"github.com/AspirinMX/yuki/internal/core/audit"
)

type memPutter struct {
	objects map[string][]byte
	types   map[string]string
}

func (m *memPutter) PutObject(_ context.Context, key, contentType string, data []byte) error {
	if m.objects == nil {
		m.objects = map[string][]byte{}
		m.types = map[string]string{}
	}
	cp := make([]byte, len(data))
	copy(cp, data)
	m.objects[key] = cp
	m.types[key] = contentType
	return nil
}

func TestAuditArchiveSinkPutGzipJSONAndJSONLBatch(t *testing.T) {
	putter := &memPutter{}
	sink := rustfs.NewAuditArchiveSink(putter, "audit/archive")

	raw := []byte(`{"model":"gpt-6.2-astra","input":"hello"}`)
	sz, sha, err := sink.PutGzipJSON(context.Background(), "audit/llm-raw/test.json.gz", raw)
	if err != nil {
		t.Fatalf("PutGzipJSON failed: %v", err)
	}
	if sz <= 0 || len(sha) != 64 {
		t.Fatalf("unexpected size=%d sha=%q", sz, sha)
	}
	gzReader, err := gzip.NewReader(bytes.NewReader(putter.objects["audit/llm-raw/test.json.gz"]))
	if err != nil {
		t.Fatalf("open gzip payload: %v", err)
	}
	plain, _ := io.ReadAll(gzReader)
	_ = gzReader.Close()
	if string(plain) != string(raw) {
		t.Fatalf("round-trip mismatch: got %s", plain)
	}

	ev1 := audit.Event{ID: uuid.New(), Category: audit.CategorySandboxCall, Action: "sandbox.shell.exec"}
	ev2 := audit.Event{ID: uuid.New(), Category: audit.CategoryXrayEgress, Action: "xray.traffic.delta"}
	if err := sink.WriteBatch(context.Background(), []audit.Event{ev1, ev2}); err != nil {
		t.Fatalf("WriteBatch failed: %v", err)
	}

	var batchKey string
	for k := range putter.objects {
		if strings.HasPrefix(k, "audit/archive/") && strings.HasSuffix(k, ".jsonl.gz") {
			batchKey = k
		}
	}
	if batchKey == "" {
		t.Fatalf("expected date-partitioned .jsonl.gz key, got keys=%v", putter.objects)
	}

	gzBatch, err := gzip.NewReader(bytes.NewReader(putter.objects[batchKey]))
	if err != nil {
		t.Fatalf("open gzip batch: %v", err)
	}
	defer gzBatch.Close()

	var decoded []audit.Event
	scanner := bufio.NewScanner(gzBatch)
	for scanner.Scan() {
		var ev audit.Event
		if err := json.Unmarshal(scanner.Bytes(), &ev); err != nil {
			t.Fatalf("unmarshal jsonl line: %v", err)
		}
		decoded = append(decoded, ev)
	}
	if len(decoded) != 2 || decoded[0].Action != "sandbox.shell.exec" || decoded[1].Action != "xray.traffic.delta" {
		t.Fatalf("unexpected jsonl archive contents: %+v", decoded)
	}
}
