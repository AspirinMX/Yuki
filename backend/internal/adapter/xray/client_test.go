package xray

import (
	"context"
	"net"
	"sync"
	"testing"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/encoding/protowire"

	"github.com/AspirinMX/dot/internal/core/audit"
	"github.com/AspirinMX/dot/internal/core/risk"
)

func TestXrayGRPCClientQueryStatsAndApplyEgressPolicy(t *testing.T) {
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer lis.Close()

	var (
		mu             sync.Mutex
		removedRuleTag string
		addRulePayload []byte
		queriedReset   bool
	)

	srv := grpc.NewServer(
		grpc.ForceServerCodec(rawCodec{}),
		grpc.UnknownServiceHandler(func(_ any, stream grpc.ServerStream) error {
			method, _ := grpc.MethodFromServerStream(stream)
			var req rawBytes
			if err := stream.RecvMsg(&req); err != nil {
				return err
			}

			mu.Lock()
			defer mu.Unlock()

			switch method {
			case methodQueryStats:
				// Check reset flag (field 2).
				data := req.data
				for len(data) > 0 {
					num, typ, n := protowire.ConsumeTag(data)
					data = data[n:]
					if num == 2 && typ == protowire.VarintType {
						v, m := protowire.ConsumeVarint(data)
						queriedReset = v == 1
						data = data[m:]
					} else {
						m := protowire.ConsumeFieldValue(num, typ, data)
						data = data[m:]
					}
				}
				// Encode two Stat entries: one direct-public uplink, one block downlink.
				var resp []byte
				for _, st := range []StatCounter{
					{Name: "outbound>>>direct-public>>>traffic>>>uplink", Value: 4096},
					{Name: "outbound>>>block>>>traffic>>>downlink", Value: 512},
					{Name: "outbound>>>direct-rustfs>>>traffic>>>uplink", Value: 0},
				} {
					var sb []byte
					sb = protowire.AppendTag(sb, 1, protowire.BytesType)
					sb = protowire.AppendString(sb, st.Name)
					sb = protowire.AppendTag(sb, 2, protowire.VarintType)
					sb = protowire.AppendVarint(sb, uint64(st.Value))
					resp = protowire.AppendTag(resp, 1, protowire.BytesType)
					resp = protowire.AppendBytes(resp, sb)
				}
				return stream.SendMsg(&rawBytes{data: resp})

			case methodRemoveRule:
				// Field 1 is ruleTag.
				_, _, n := protowire.ConsumeTag(req.data)
				tag, _ := protowire.ConsumeString(req.data[n:])
				removedRuleTag = tag
				return status.Error(codes.NotFound, "rule not found")

			case methodAddRule:
				addRulePayload = append([]byte(nil), req.data...)
				return stream.SendMsg(&rawBytes{})

			default:
				return status.Errorf(codes.Unimplemented, "unknown method %s", method)
			}
		}),
	)

	go func() { _ = srv.Serve(lis) }()
	defer srv.Stop()

	cl, err := Dial(lis.Addr().String())
	if err != nil {
		t.Fatalf("Dial failed: %v", err)
	}
	defer cl.Close()

	events, err := cl.CollectAuditEvents(context.Background(), "", true)
	if err != nil {
		t.Fatalf("CollectAuditEvents failed: %v", err)
	}
	if !queriedReset {
		t.Fatalf("expected QueryStats reset=true")
	}
	if len(events) != 2 {
		t.Fatalf("expected 2 non-zero xray_egress events, got %d", len(events))
	}
	if events[0].Category != audit.CategoryXrayEgress || events[0].Outcome != audit.OutcomeSuccess {
		t.Fatalf("unexpected direct-public event: %+v", events[0])
	}
	if events[1].Outcome != audit.OutcomeDenied || events[1].Severity != audit.SeverityWarn {
		t.Fatalf("expected block stat to be outcome=denied warn, got %+v", events[1])
	}

	err = cl.ApplyEgressPolicy(context.Background(), risk.SandboxEgressConfig{
		BlockedDomains:  []string{"domain:evil.example", "full:bad.test"},
		BlockedIPs:      []string{"203.0.113.5", "198.51.100.0/24"},
		BlockedPorts:    []string{"25", "6881-6889"},
		BlockBitTorrent: true,
	})
	if err != nil {
		t.Fatalf("ApplyEgressPolicy failed: %v", err)
	}

	mu.Lock()
	defer mu.Unlock()
	if removedRuleTag != DynamicRiskRuleTag {
		t.Fatalf("expected RemoveRule for %q, got %q", DynamicRiskRuleTag, removedRuleTag)
	}
	if len(addRulePayload) == 0 {
		t.Fatalf("expected AddRule payload to be sent to Xray RoutingService")
	}
}
