package xray

import (
	"context"
	"encoding/json"
	"fmt"
	"net/netip"
	"strconv"
	"strings"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/encoding/protowire"

	"github.com/AspirinMX/dot/internal/core/audit"
	"github.com/AspirinMX/dot/internal/core/risk"
)

const (
	// Xray gRPC service method paths exposed by xray-core api services.
	methodQueryStats = "/xray.app.stats.command.StatsService/QueryStats"
	methodAddRule    = "/xray.app.router.command.RoutingService/AddRule"
	methodRemoveRule = "/xray.app.router.command.RoutingService/RemoveRule"

	// DynamicRiskRuleTag is the managed ruleTag replaced atomically on every risk policy update.
	DynamicRiskRuleTag = "dot-dynamic-risk-blacklist"

	xrayRouterConfigType = "xray.app.router.Config"
)

// StatCounter represents one traffic counter returned by Xray StatsService/QueryStats.
type StatCounter struct {
	Name  string `json:"name"`
	Value int64  `json:"value"`
}

// Client communicates directly with host Xray-core gRPC API (StatsService & RoutingService)
// using standard google.golang.org/grpc and protobuf wire encoding without importing xray-core.
type Client struct {
	addr string
	conn *grpc.ClientConn
}

// rawBytes wraps pre-encoded protobuf payloads for our minimal raw gRPC codec.
type rawBytes struct {
	data []byte
}

type rawCodec struct{}

func (rawCodec) Marshal(v any) ([]byte, error) {
	rb, ok := v.(*rawBytes)
	if !ok {
		return nil, fmt.Errorf("xray rawCodec expected *rawBytes, got %T", v)
	}
	return rb.data, nil
}

func (rawCodec) Unmarshal(data []byte, v any) error {
	rb, ok := v.(*rawBytes)
	if !ok {
		return fmt.Errorf("xray rawCodec expected *rawBytes, got %T", v)
	}
	rb.data = append(rb.data[:0], data...)
	return nil
}

func (rawCodec) Name() string {
	return "proto"
}

// Dial connects to the host Xray-core gRPC API endpoint (default localhost:10085).
func Dial(addr string) (*Client, error) {
	addr = strings.TrimSpace(addr)
	if addr == "" {
		return nil, fmt.Errorf("xray api address is required")
	}
	conn, err := grpc.NewClient(
		addr,
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithDefaultCallOptions(grpc.ForceCodec(rawCodec{})),
	)
	if err != nil {
		return nil, fmt.Errorf("dial xray grpc api %s: %w", addr, err)
	}
	return &Client{addr: addr, conn: conn}, nil
}

// Close closes the underlying gRPC connection.
func (c *Client) Close() error {
	if c != nil && c.conn != nil {
		return c.conn.Close()
	}
	return nil
}

// QueryStats invokes Xray StatsService/QueryStats to fetch uplink/downlink byte counters
// for sandbox inbounds and direct-public/direct-rustfs/block outbounds.
func (c *Client) QueryStats(ctx context.Context, pattern string, reset bool) ([]StatCounter, error) {
	if c == nil || c.conn == nil {
		return nil, fmt.Errorf("xray client not connected")
	}
	reqBytes := encodeQueryStatsRequest(pattern, reset)
	var resp rawBytes
	if err := c.conn.Invoke(ctx, methodQueryStats, &rawBytes{data: reqBytes}, &resp, grpc.ForceCodec(rawCodec{})); err != nil {
		return nil, fmt.Errorf("xray QueryStats: %w", err)
	}
	return decodeQueryStatsResponse(resp.data)
}

// CollectAuditEvents queries Xray traffic counters (with reset=true for delta collection)
// and converts non-zero counters into canonical audit.Event records (category = xray_egress).
func (c *Client) CollectAuditEvents(ctx context.Context, pattern string, reset bool) ([]audit.Event, error) {
	stats, err := c.QueryStats(ctx, pattern, reset)
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	events := make([]audit.Event, 0, len(stats))
	for _, st := range stats {
		if st.Value <= 0 {
			continue
		}
		severity := audit.SeverityInfo
		outcome := audit.OutcomeSuccess
		if strings.Contains(st.Name, ">>>block>>>") {
			severity = audit.SeverityWarn
			outcome = audit.OutcomeDenied
		}
		metaBytes, _ := json.Marshal(map[string]any{
			"stat_name": st.Name,
			"bytes":     st.Value,
			"xray_addr": c.addr,
			"reset":     reset,
		})
		events = append(events, audit.Event{
			Timestamp:    now,
			Category:     audit.CategoryXrayEgress,
			Action:       "xray.egress.stats_delta",
			Severity:     severity,
			Outcome:      outcome,
			ActorType:    audit.ActorSystem,
			ActorID:      "xray-egress",
			ResourceType: "xray_stat",
			ResourceID:   st.Name,
			Metadata:     metaBytes,
		})
	}
	return events, nil
}

// ApplyEgressPolicy synchronizes a centrally-dispatched SandboxEgressConfig into host Xray
// via RoutingService/RemoveRule (clearing prior dynamic blacklist) followed by RoutingService/AddRule.
func (c *Client) ApplyEgressPolicy(ctx context.Context, spec risk.SandboxEgressConfig) error {
	if c == nil || c.conn == nil {
		return fmt.Errorf("xray client not connected")
	}

	// Step 1: Best-effort remove existing dynamic rule tag (NotFound/Unknown on first sync is expected).
	rmReq := encodeRemoveRuleRequest(DynamicRiskRuleTag)
	var rmResp rawBytes
	if err := c.conn.Invoke(ctx, methodRemoveRule, &rawBytes{data: rmReq}, &rmResp, grpc.ForceCodec(rawCodec{})); err != nil {
		st, _ := status.FromError(err)
		if st.Code() != codes.NotFound && !strings.Contains(strings.ToLower(err.Error()), "not found") {
			return fmt.Errorf("xray RemoveRule(%s): %w", DynamicRiskRuleTag, err)
		}
	}

	// If no dynamic domains/IPs/ports/BT rules are specified, removing the old rule is sufficient.
	if len(spec.BlockedDomains) == 0 && len(spec.BlockedIPs) == 0 && len(spec.BlockedPorts) == 0 && !spec.BlockBitTorrent {
		return nil
	}

	addReq, err := encodeAddRuleRequest(DynamicRiskRuleTag, spec)
	if err != nil {
		return fmt.Errorf("encode xray AddRule: %w", err)
	}
	var addResp rawBytes
	if err := c.conn.Invoke(ctx, methodAddRule, &rawBytes{data: addReq}, &addResp, grpc.ForceCodec(rawCodec{})); err != nil {
		return fmt.Errorf("xray AddRule(%s): %w", DynamicRiskRuleTag, err)
	}
	return nil
}

// --- Protobuf wire encoders/decoders matching Xray-core official .proto definitions ---

func encodeQueryStatsRequest(pattern string, reset bool) []byte {
	var b []byte
	if pattern != "" {
		b = protowire.AppendTag(b, 1, protowire.BytesType)
		b = protowire.AppendString(b, pattern)
	}
	if reset {
		b = protowire.AppendTag(b, 2, protowire.VarintType)
		b = protowire.AppendVarint(b, 1)
	}
	return b
}

func decodeQueryStatsResponse(data []byte) ([]StatCounter, error) {
	var out []StatCounter
	for len(data) > 0 {
		num, typ, n := protowire.ConsumeTag(data)
		if n < 0 {
			return nil, protowire.ParseError(n)
		}
		data = data[n:]
		if num == 1 && typ == protowire.BytesType {
			rawStat, m := protowire.ConsumeBytes(data)
			if m < 0 {
				return nil, protowire.ParseError(m)
			}
			data = data[m:]
			st, err := decodeStat(rawStat)
			if err != nil {
				return nil, err
			}
			out = append(out, st)
		} else {
			m := protowire.ConsumeFieldValue(num, typ, data)
			if m < 0 {
				return nil, protowire.ParseError(m)
			}
			data = data[m:]
		}
	}
	return out, nil
}

func decodeStat(data []byte) (StatCounter, error) {
	var st StatCounter
	for len(data) > 0 {
		num, typ, n := protowire.ConsumeTag(data)
		if n < 0 {
			return st, protowire.ParseError(n)
		}
		data = data[n:]
		switch {
		case num == 1 && typ == protowire.BytesType:
			s, m := protowire.ConsumeString(data)
			if m < 0 {
				return st, protowire.ParseError(m)
			}
			st.Name = s
			data = data[m:]
		case num == 2 && typ == protowire.VarintType:
			v, m := protowire.ConsumeVarint(data)
			if m < 0 {
				return st, protowire.ParseError(m)
			}
			st.Value = int64(v)
			data = data[m:]
		default:
			m := protowire.ConsumeFieldValue(num, typ, data)
			if m < 0 {
				return st, protowire.ParseError(m)
			}
			data = data[m:]
		}
	}
	return st, nil
}

func encodeRemoveRuleRequest(ruleTag string) []byte {
	var b []byte
	b = protowire.AppendTag(b, 1, protowire.BytesType)
	b = protowire.AppendString(b, ruleTag)
	return b
}

// encodeAddRuleRequest encodes xray.app.router.command.AddRuleRequest wrapping
// TypedMessage{type: "xray.app.router.Config", value: Config{rule: [...]}}.
// Rules are scoped strictly to sandbox inbounds ("sandbox-socks-in", "sandbox-http-in")
// and prepended (shouldAppend=false) so they take precedence over direct-public without
// ever interfering with xray-api-in.
func encodeAddRuleRequest(ruleTag string, spec risk.SandboxEgressConfig) ([]byte, error) {
	var routerCfg []byte
	// DomainStrategy = IPIfNonMatch (2)
	routerCfg = protowire.AppendTag(routerCfg, 1, protowire.VarintType)
	routerCfg = protowire.AppendVarint(routerCfg, 2)

	// Build separate Xray rules for domains, IPs, ports, and BitTorrent (in Xray, conditions
	// within a single RoutingRule are ANDed, so distinct block criteria MUST be distinct rules
	// sharing the same ruleTag so RemoveRule cleans them all cleanly!).
	if len(spec.BlockedDomains) > 0 {
		ruleBytes := encodeBaseBlockRule(ruleTag)
		for _, dom := range spec.BlockedDomains {
			domBytes := encodeDomain(dom)
			if len(domBytes) == 0 {
				continue
			}
			ruleBytes = protowire.AppendTag(ruleBytes, 2, protowire.BytesType)
			ruleBytes = protowire.AppendBytes(ruleBytes, domBytes)
		}
		routerCfg = protowire.AppendTag(routerCfg, 2, protowire.BytesType)
		routerCfg = protowire.AppendBytes(routerCfg, ruleBytes)
	}

	if len(spec.BlockedIPs) > 0 {
		geoIPBytes, err := encodeGeoIP(spec.BlockedIPs)
		if err != nil {
			return nil, err
		}
		if len(geoIPBytes) > 0 {
			ruleBytes := encodeBaseBlockRule(ruleTag)
			ruleBytes = protowire.AppendTag(ruleBytes, 10, protowire.BytesType)
			ruleBytes = protowire.AppendBytes(ruleBytes, geoIPBytes)
			routerCfg = protowire.AppendTag(routerCfg, 2, protowire.BytesType)
			routerCfg = protowire.AppendBytes(routerCfg, ruleBytes)
		}
	}

	if len(spec.BlockedPorts) > 0 {
		portListBytes, err := encodePortList(spec.BlockedPorts)
		if err != nil {
			return nil, err
		}
		if len(portListBytes) > 0 {
			ruleBytes := encodeBaseBlockRule(ruleTag)
			ruleBytes = protowire.AppendTag(ruleBytes, 14, protowire.BytesType)
			ruleBytes = protowire.AppendBytes(ruleBytes, portListBytes)
			routerCfg = protowire.AppendTag(routerCfg, 2, protowire.BytesType)
			routerCfg = protowire.AppendBytes(routerCfg, ruleBytes)
		}
	}

	if spec.BlockBitTorrent {
		ruleBytes := encodeBaseBlockRule(ruleTag)
		ruleBytes = protowire.AppendTag(ruleBytes, 16, protowire.BytesType)
		ruleBytes = protowire.AppendString(ruleBytes, "bittorrent")
		routerCfg = protowire.AppendTag(routerCfg, 2, protowire.BytesType)
		routerCfg = protowire.AppendBytes(routerCfg, ruleBytes)
	}

	// Wrap in TypedMessage{type: "xray.app.router.Config", value: routerCfg}
	var typedMsg []byte
	typedMsg = protowire.AppendTag(typedMsg, 1, protowire.BytesType)
	typedMsg = protowire.AppendString(typedMsg, xrayRouterConfigType)
	typedMsg = protowire.AppendTag(typedMsg, 2, protowire.BytesType)
	typedMsg = protowire.AppendBytes(typedMsg, routerCfg)

	// AddRuleRequest{config: typedMsg, shouldAppend: false}
	var req []byte
	req = protowire.AppendTag(req, 1, protowire.BytesType)
	req = protowire.AppendBytes(req, typedMsg)
	return req, nil
}

func encodeBaseBlockRule(ruleTag string) []byte {
	var b []byte
	// field 1: target outbound tag = "block"
	b = protowire.AppendTag(b, 1, protowire.BytesType)
	b = protowire.AppendString(b, "block")
	// field 7: inbound_tag scoped strictly to sandbox proxies (never xray-api-in)
	for _, inTag := range []string{"sandbox-socks-in", "sandbox-http-in"} {
		b = protowire.AppendTag(b, 7, protowire.BytesType)
		b = protowire.AppendString(b, inTag)
	}
	// field 18: rule_tag for idempotent RemoveRule replacement
	b = protowire.AppendTag(b, 18, protowire.BytesType)
	b = protowire.AppendString(b, ruleTag)
	return b
}

func encodeDomain(raw string) []byte {
	s := strings.TrimSpace(raw)
	if s == "" {
		return nil
	}
	var domType uint64 = 2 // Domain (subdomain match by default)
	val := s
	switch {
	case strings.HasPrefix(s, "full:"):
		domType = 3
		val = strings.TrimPrefix(s, "full:")
	case strings.HasPrefix(s, "domain:"):
		domType = 2
		val = strings.TrimPrefix(s, "domain:")
	case strings.HasPrefix(s, "regexp:"):
		domType = 1
		val = strings.TrimPrefix(s, "regexp:")
	case strings.HasPrefix(s, "keyword:"):
		domType = 0
		val = strings.TrimPrefix(s, "keyword:")
	}
	var b []byte
	if domType != 0 {
		b = protowire.AppendTag(b, 1, protowire.VarintType)
		b = protowire.AppendVarint(b, domType)
	}
	b = protowire.AppendTag(b, 2, protowire.BytesType)
	b = protowire.AppendString(b, val)
	return b
}

func encodeGeoIP(cidrs []string) ([]byte, error) {
	var geo []byte
	for _, raw := range cidrs {
		s := strings.TrimSpace(raw)
		if s == "" {
			continue
		}
		var prefix netip.Prefix
		var err error
		if strings.Contains(s, "/") {
			prefix, err = netip.ParsePrefix(s)
		} else {
			addr, addrErr := netip.ParseAddr(s)
			if addrErr != nil {
				err = addrErr
			} else {
				prefix = netip.PrefixFrom(addr, addr.BitLen())
			}
		}
		if err != nil {
			return nil, fmt.Errorf("invalid blocked ip/cidr %q: %w", s, err)
		}
		var cidrBytes []byte
		cidrBytes = protowire.AppendTag(cidrBytes, 1, protowire.BytesType)
		cidrBytes = protowire.AppendBytes(cidrBytes, prefix.Addr().AsSlice())
		cidrBytes = protowire.AppendTag(cidrBytes, 2, protowire.VarintType)
		cidrBytes = protowire.AppendVarint(cidrBytes, uint64(prefix.Bits()))

		geo = protowire.AppendTag(geo, 2, protowire.BytesType)
		geo = protowire.AppendBytes(geo, cidrBytes)
	}
	return geo, nil
}

func encodePortList(ports []string) ([]byte, error) {
	var list []byte
	for _, raw := range ports {
		s := strings.TrimSpace(raw)
		if s == "" {
			continue
		}
		var fromPort, toPort uint64
		if strings.Contains(s, "-") {
			parts := strings.SplitN(s, "-", 2)
			a, err := strconv.ParseUint(strings.TrimSpace(parts[0]), 10, 16)
			if err != nil {
				return nil, fmt.Errorf("invalid port range start %q: %w", s, err)
			}
			b, err := strconv.ParseUint(strings.TrimSpace(parts[1]), 10, 16)
			if err != nil {
				return nil, fmt.Errorf("invalid port range end %q: %w", s, err)
			}
			fromPort, toPort = a, b
		} else {
			p, err := strconv.ParseUint(s, 10, 16)
			if err != nil {
				return nil, fmt.Errorf("invalid port %q: %w", s, err)
			}
			fromPort, toPort = p, p
		}
		var rng []byte
		rng = protowire.AppendTag(rng, 1, protowire.VarintType)
		rng = protowire.AppendVarint(rng, fromPort)
		rng = protowire.AppendTag(rng, 2, protowire.VarintType)
		rng = protowire.AppendVarint(rng, toPort)

		list = protowire.AppendTag(list, 1, protowire.BytesType)
		list = protowire.AppendBytes(list, rng)
	}
	return list, nil
}
