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

	"github.com/AspirinMX/yuki/internal/core/audit"
	"github.com/AspirinMX/yuki/internal/core/risk"
)

func TestXrayGRPCClientQueryStatsAndApplyEgressPolicy(t *testing.T) {
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer lis.Close()

	var (
		mu              sync.Mutex
		removedRuleTags []string
		addRulePayload  []byte
		queriedReset    bool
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
				removedRuleTags = append(removedRuleTags, tag)
				return status.Error(codes.NotFound, "rule not found")

			case methodAddRule:
				addRulePayload = append([]byte(nil), req.data...)
				return stream.SendMsg(&rawBytes{})

			case methodListRule:
				var item []byte
				item = protowire.AppendTag(item, 1, protowire.BytesType)
				item = protowire.AppendString(item, "block")
				item = protowire.AppendTag(item, 2, protowire.BytesType)
				item = protowire.AppendString(item, DynamicRiskRuleTagDomains)
				var resp []byte
				resp = protowire.AppendTag(resp, 1, protowire.BytesType)
				resp = protowire.AppendBytes(resp, item)
				return stream.SendMsg(&rawBytes{data: resp})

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
		BlockedDomains:  []string{"domain:evil.example", "full:bad.test", "geosite:category-ads-all", "ext:security-geosite.dat:malware"},
		BlockedIPs:      []string{"203.0.113.5", "198.51.100.0/24", "geoip:private", "ext:security-geoip.dat:phishing"},
		BlockedPorts:    []string{"25", "6881-6889"},
		BlockBitTorrent: true,
	})
	if err != nil {
		t.Fatalf("ApplyEgressPolicy failed: %v", err)
	}

	rules, err := cl.ListRules(context.Background())
	if err != nil {
		t.Fatalf("ListRules failed: %v", err)
	}
	if len(rules) != 1 || rules[0].OutboundTag != "block" || rules[0].RuleTag != DynamicRiskRuleTagDomains {
		t.Fatalf("unexpected ListRules response: %+v", rules)
	}

	mu.Lock()
	defer mu.Unlock()
	if len(removedRuleTags) != len(managedDynamicRuleTags) {
		t.Fatalf("expected %d RemoveRule calls, got %d (%v)", len(managedDynamicRuleTags), len(removedRuleTags), removedRuleTags)
	}
	if len(addRulePayload) == 0 {
		t.Fatalf("expected AddRule payload to be sent to Xray RoutingService")
	}

	// Verify AddRuleRequest wire layout: field 1 = TypedMessage, field 2 = shouldAppend (true).
	var typedMsg []byte
	var shouldAppend bool
	rem := addRulePayload
	for len(rem) > 0 {
		num, typ, n := protowire.ConsumeTag(rem)
		if n < 0 {
			t.Fatalf("invalid AddRuleRequest tag: %v", protowire.ParseError(n))
		}
		rem = rem[n:]
		switch {
		case num == 1 && typ == protowire.BytesType:
			v, m := protowire.ConsumeBytes(rem)
			if m < 0 {
				t.Fatalf("invalid TypedMessage bytes")
			}
			typedMsg = v
			rem = rem[m:]
		case num == 2 && typ == protowire.VarintType:
			v, m := protowire.ConsumeVarint(rem)
			if m < 0 {
				t.Fatalf("invalid shouldAppend varint")
			}
			shouldAppend = v == 1
			rem = rem[m:]
		default:
			t.Fatalf("unexpected AddRuleRequest field %d type %d", num, typ)
		}
	}
	if !shouldAppend {
		t.Fatalf("AddRuleRequest.shouldAppend MUST be true so static Xray rules are preserved")
	}

	// Extract xray.app.router.Config from TypedMessage.
	var routerCfg []byte
	rem = typedMsg
	for len(rem) > 0 {
		num, typ, n := protowire.ConsumeTag(rem)
		rem = rem[n:]
		if num == 2 && typ == protowire.BytesType {
			v, _ := protowire.ConsumeBytes(rem)
			routerCfg = v
			rem = rem[protowire.ConsumeFieldValue(num, typ, rem):]
		} else {
			rem = rem[protowire.ConsumeFieldValue(num, typ, rem):]
		}
	}

	// Inspect every RoutingRule in Config.rule (field 2): unique rule_tag on field 19,
	// inbound_tag on field 8, protocol on field 9, domain on field 2, ip on field 10, port_list on field 14.
	seenRuleTags := map[string]bool{}
	rem = routerCfg
	for len(rem) > 0 {
		num, typ, n := protowire.ConsumeTag(rem)
		rem = rem[n:]
		if num != 2 || typ != protowire.BytesType {
			rem = rem[protowire.ConsumeFieldValue(num, typ, rem):]
			continue
		}
		ruleBytes, m := protowire.ConsumeBytes(rem)
		rem = rem[m:]

		var ruleTag string
		var inbounds []string
		var protocols []string
		var domainCount, ipCount, portListCount int
		r := ruleBytes
		for len(r) > 0 {
			fnum, ftyp, fn := protowire.ConsumeTag(r)
			if fn < 0 {
				t.Fatalf("invalid RoutingRule tag")
			}
			r = r[fn:]
			switch fnum {
			case 1: // tag
				s, fm := protowire.ConsumeString(r)
				if s != "block" {
					t.Fatalf("expected outbound tag block, got %q", s)
				}
				r = r[fm:]
			case 2: // domain (DomainRule)
				domainCount++
				r = r[protowire.ConsumeFieldValue(fnum, ftyp, r):]
			case 8: // inbound_tag
				s, fm := protowire.ConsumeString(r)
				inbounds = append(inbounds, s)
				r = r[fm:]
			case 9: // protocol
				s, fm := protowire.ConsumeString(r)
				protocols = append(protocols, s)
				r = r[fm:]
			case 10: // ip (IPRule)
				ipCount++
				r = r[protowire.ConsumeFieldValue(fnum, ftyp, r):]
			case 14: // port_list
				portListCount++
				r = r[protowire.ConsumeFieldValue(fnum, ftyp, r):]
			case 19: // rule_tag
				s, fm := protowire.ConsumeString(r)
				ruleTag = s
				r = r[fm:]
			default:
				t.Fatalf("unexpected RoutingRule field %d (wire type %d)", fnum, ftyp)
			}
		}
		if ruleTag == "" {
			t.Fatalf("missing RoutingRule.rule_tag (field 19)")
		}
		if seenRuleTags[ruleTag] {
			t.Fatalf("duplicate rule_tag %q (forbidden by Xray-core)", ruleTag)
		}
		seenRuleTags[ruleTag] = true
		if len(inbounds) != 2 {
			t.Fatalf("expected 2 sandbox inbound_tags on field 8, got %v", inbounds)
		}
		if ruleTag == DynamicRiskRuleTagDomains && domainCount != 4 {
			t.Fatalf("expected 4 DomainRule entries, got %d", domainCount)
		}
		if ruleTag == DynamicRiskRuleTagIPs && ipCount != 4 {
			t.Fatalf("expected 4 IPRule entries, got %d", ipCount)
		}
		if ruleTag == DynamicRiskRuleTagPorts && portListCount != 1 {
			t.Fatalf("expected 1 PortList entry, got %d", portListCount)
		}
		if ruleTag == DynamicRiskRuleTagBitTorrent && (len(protocols) != 1 || protocols[0] != "bittorrent") {
			t.Fatalf("expected protocol=[bittorrent] on field 9, got %v", protocols)
		}
	}
	if len(seenRuleTags) != 4 {
		t.Fatalf("expected 4 distinct dynamic RoutingRules, got %d (%v)", len(seenRuleTags), seenRuleTags)
	}
}
