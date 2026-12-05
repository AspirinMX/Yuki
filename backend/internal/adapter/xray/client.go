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

	"github.com/AspirinMX/yuki/internal/core/audit"
	"github.com/AspirinMX/yuki/internal/core/risk"
)

const (
	// Xray gRPC service method paths exposed by xray-core api services.
	methodQueryStats = "/xray.app.stats.command.StatsService/QueryStats"
	methodAddRule    = "/xray.app.router.command.RoutingService/AddRule"
	methodRemoveRule = "/xray.app.router.command.RoutingService/RemoveRule"
	methodListRule   = "/xray.app.router.command.RoutingService/ListRule"

	// DynamicRiskRuleTag is the prefix for managed ruleTags replaced atomically on every risk policy update.
	// Xray-core forbids duplicate ruleTags within the router, so each condition category uses a distinct suffix.
	DynamicRiskRuleTag           = "yuki-dynamic-risk-blacklist"
	DynamicRiskRuleTagDomains    = DynamicRiskRuleTag + "-domains"
	DynamicRiskRuleTagIPs        = DynamicRiskRuleTag + "-ips"
	DynamicRiskRuleTagPorts      = DynamicRiskRuleTag + "-ports"
	DynamicRiskRuleTagBitTorrent = DynamicRiskRuleTag + "-bittorrent"

	xrayRouterConfigType = "xray.app.router.Config"
	defaultGeoSiteDat    = "geosite.dat"
	defaultGeoIPDat      = "geoip.dat"
)

// RuleSummary represents one active routing rule returned by Xray RoutingService/ListRule.
type RuleSummary struct {
	OutboundTag string `json:"outbound_tag"`
	RuleTag     string `json:"rule_tag"`
}

var managedDynamicRuleTags = []string{
	DynamicRiskRuleTag,
	DynamicRiskRuleTagDomains,
	DynamicRiskRuleTagIPs,
	DynamicRiskRuleTagPorts,
	DynamicRiskRuleTagBitTorrent,
}

// StatCounter represents one traffic counter returned by Xray StatsService/QueryStats.
type StatCounter struct {
	Name  string `json:"name"`
	Value int64  `json:"value"`
}

// Client communicates directly with an external Xray gRPC API (StatsService & RoutingService)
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

// Dial connects to the external Xray gRPC API endpoint configured by XRAY_API_ADDR.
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

// ListRules invokes Xray RoutingService/ListRule to inspect active static and dynamic rules.
func (c *Client) ListRules(ctx context.Context) ([]RuleSummary, error) {
	if c == nil || c.conn == nil {
		return nil, fmt.Errorf("xray client not connected")
	}
	var resp rawBytes
	if err := c.conn.Invoke(ctx, methodListRule, &rawBytes{}, &resp, grpc.ForceCodec(rawCodec{})); err != nil {
		return nil, fmt.Errorf("xray ListRule: %w", err)
	}
	return decodeListRuleResponse(resp.data)
}

// ApplyEgressPolicy synchronizes a centrally-dispatched SandboxEgressConfig into the external Xray
// via RoutingService/RemoveRule (clearing prior managed dynamic blacklist tags) followed by
// RoutingService/AddRule with shouldAppend=true so static rules (xray-api, direct-rustfs,
// geosite/geoip baselines) are preserved intact.
func (c *Client) ApplyEgressPolicy(ctx context.Context, spec risk.SandboxEgressConfig) error {
	if c == nil || c.conn == nil {
		return fmt.Errorf("xray client not connected")
	}

	// Step 1: Best-effort remove all previously managed dynamic rule tags.
	for _, tag := range managedDynamicRuleTags {
		rmReq := encodeRemoveRuleRequest(tag)
		var rmResp rawBytes
		if err := c.conn.Invoke(ctx, methodRemoveRule, &rawBytes{data: rmReq}, &rmResp, grpc.ForceCodec(rawCodec{})); err != nil {
			st, _ := status.FromError(err)
			if st.Code() != codes.NotFound && !strings.Contains(strings.ToLower(err.Error()), "not found") {
				return fmt.Errorf("xray RemoveRule(%s): %w", tag, err)
			}
		}
	}

	addReq, ruleCount, err := encodeAddRuleRequest(spec)
	if err != nil {
		return fmt.Errorf("encode xray AddRule: %w", err)
	}
	if ruleCount == 0 {
		return nil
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

func decodeListRuleResponse(data []byte) ([]RuleSummary, error) {
	var out []RuleSummary
	for len(data) > 0 {
		num, typ, n := protowire.ConsumeTag(data)
		if n < 0 {
			return nil, protowire.ParseError(n)
		}
		data = data[n:]
		if num == 1 && typ == protowire.BytesType {
			rawItem, m := protowire.ConsumeBytes(data)
			if m < 0 {
				return nil, protowire.ParseError(m)
			}
			data = data[m:]
			item, err := decodeListRuleItem(rawItem)
			if err != nil {
				return nil, err
			}
			out = append(out, item)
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

func decodeListRuleItem(data []byte) (RuleSummary, error) {
	var item RuleSummary
	for len(data) > 0 {
		num, typ, n := protowire.ConsumeTag(data)
		if n < 0 {
			return item, protowire.ParseError(n)
		}
		data = data[n:]
		switch {
		case num == 1 && typ == protowire.BytesType:
			s, m := protowire.ConsumeString(data)
			if m < 0 {
				return item, protowire.ParseError(m)
			}
			item.OutboundTag = s
			data = data[m:]
		case num == 2 && typ == protowire.BytesType:
			s, m := protowire.ConsumeString(data)
			if m < 0 {
				return item, protowire.ParseError(m)
			}
			item.RuleTag = s
			data = data[m:]
		default:
			m := protowire.ConsumeFieldValue(num, typ, data)
			if m < 0 {
				return item, protowire.ParseError(m)
			}
			data = data[m:]
		}
	}
	return item, nil
}

func encodeRemoveRuleRequest(ruleTag string) []byte {
	var b []byte
	b = protowire.AppendTag(b, 1, protowire.BytesType)
	b = protowire.AppendString(b, ruleTag)
	return b
}

// encodeAddRuleRequest encodes xray.app.router.command.AddRuleRequest wrapping
// TypedMessage{type: "xray.app.router.Config", value: Config{rule: [...]}} with shouldAppend=true.
// Rules are scoped strictly to sandbox inbounds ("sandbox-socks-in", "sandbox-http-in") and
// appended after the static rules so static rules (xray-api, direct-rustfs, geosite/geoip
// baselines) remain intact while unmatched traffic still falls through to default direct-public.
func encodeAddRuleRequest(spec risk.SandboxEgressConfig) ([]byte, int, error) {
	var routerCfg []byte
	// Config.domain_strategy (field 1) = IpIfNonMatch (2)
	routerCfg = protowire.AppendTag(routerCfg, 1, protowire.VarintType)
	routerCfg = protowire.AppendVarint(routerCfg, 2)

	ruleCount := 0

	// Build separate Xray RoutingRules for domains, IPs, ports, and BitTorrent:
	// 1. Conditions within a single RoutingRule are ANDed, so distinct criteria need separate rules.
	// 2. Xray-core forbids duplicate rule_tag values, so each category uses a distinct rule_tag.
	if len(spec.BlockedDomains) > 0 {
		var domainFields []byte
		for _, dom := range spec.BlockedDomains {
			domBytes, err := encodeDomainRule(dom)
			if err != nil {
				return nil, 0, err
			}
			if len(domBytes) == 0 {
				continue
			}
			// RoutingRule.domain (field 2): repeated xray.common.geodata.DomainRule
			domainFields = protowire.AppendTag(domainFields, 2, protowire.BytesType)
			domainFields = protowire.AppendBytes(domainFields, domBytes)
		}
		if len(domainFields) > 0 {
			ruleBytes := encodeBaseBlockRule(DynamicRiskRuleTagDomains)
			ruleBytes = append(ruleBytes, domainFields...)
			routerCfg = protowire.AppendTag(routerCfg, 2, protowire.BytesType)
			routerCfg = protowire.AppendBytes(routerCfg, ruleBytes)
			ruleCount++
		}
	}

	if len(spec.BlockedIPs) > 0 {
		var ipFields []byte
		for _, rawIP := range spec.BlockedIPs {
			ipBytes, err := encodeIPRule(rawIP)
			if err != nil {
				return nil, 0, err
			}
			if len(ipBytes) == 0 {
				continue
			}
			// RoutingRule.ip (field 10): repeated xray.common.geodata.IPRule
			ipFields = protowire.AppendTag(ipFields, 10, protowire.BytesType)
			ipFields = protowire.AppendBytes(ipFields, ipBytes)
		}
		if len(ipFields) > 0 {
			ruleBytes := encodeBaseBlockRule(DynamicRiskRuleTagIPs)
			ruleBytes = append(ruleBytes, ipFields...)
			routerCfg = protowire.AppendTag(routerCfg, 2, protowire.BytesType)
			routerCfg = protowire.AppendBytes(routerCfg, ruleBytes)
			ruleCount++
		}
	}

	if len(spec.BlockedPorts) > 0 {
		portListBytes, err := encodePortList(spec.BlockedPorts)
		if err != nil {
			return nil, 0, err
		}
		if len(portListBytes) > 0 {
			ruleBytes := encodeBaseBlockRule(DynamicRiskRuleTagPorts)
			// RoutingRule.port_list (field 14): xray.common.net.PortList
			ruleBytes = protowire.AppendTag(ruleBytes, 14, protowire.BytesType)
			ruleBytes = protowire.AppendBytes(ruleBytes, portListBytes)
			routerCfg = protowire.AppendTag(routerCfg, 2, protowire.BytesType)
			routerCfg = protowire.AppendBytes(routerCfg, ruleBytes)
			ruleCount++
		}
	}

	if spec.BlockBitTorrent {
		ruleBytes := encodeBaseBlockRule(DynamicRiskRuleTagBitTorrent)
		// RoutingRule.protocol (field 9): repeated string
		ruleBytes = protowire.AppendTag(ruleBytes, 9, protowire.BytesType)
		ruleBytes = protowire.AppendString(ruleBytes, "bittorrent")
		routerCfg = protowire.AppendTag(routerCfg, 2, protowire.BytesType)
		routerCfg = protowire.AppendBytes(routerCfg, ruleBytes)
		ruleCount++
	}

	if ruleCount == 0 {
		return nil, 0, nil
	}

	// Wrap in TypedMessage{type: "xray.app.router.Config", value: routerCfg}
	var typedMsg []byte
	typedMsg = protowire.AppendTag(typedMsg, 1, protowire.BytesType)
	typedMsg = protowire.AppendString(typedMsg, xrayRouterConfigType)
	typedMsg = protowire.AppendTag(typedMsg, 2, protowire.BytesType)
	typedMsg = protowire.AppendBytes(typedMsg, routerCfg)

	// AddRuleRequest{config: typedMsg (field 1), shouldAppend: true (field 2)}
	var req []byte
	req = protowire.AppendTag(req, 1, protowire.BytesType)
	req = protowire.AppendBytes(req, typedMsg)
	req = protowire.AppendTag(req, 2, protowire.VarintType)
	req = protowire.AppendVarint(req, 1)
	return req, ruleCount, nil
}

func encodeBaseBlockRule(ruleTag string) []byte {
	var b []byte
	// RoutingRule.tag (field 1): target outbound tag = "block"
	b = protowire.AppendTag(b, 1, protowire.BytesType)
	b = protowire.AppendString(b, "block")
	// RoutingRule.inbound_tag (field 8): scoped strictly to sandbox proxies (never xray-api-in)
	for _, inTag := range []string{"sandbox-socks-in", "sandbox-http-in"} {
		b = protowire.AppendTag(b, 8, protowire.BytesType)
		b = protowire.AppendString(b, inTag)
	}
	// RoutingRule.rule_tag (field 19): unique tag for idempotent RemoveRule replacement
	b = protowire.AppendTag(b, 19, protowire.BytesType)
	b = protowire.AppendString(b, ruleTag)
	return b
}

// encodeDomainRule encodes xray.common.geodata.DomainRule (supporting geosite:, ext:, full:,
// domain:, regexp:, keyword:, dotless:, and bare domains defaulting to Domain subdomain match).
func encodeDomainRule(raw string) ([]byte, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return nil, nil
	}
	if strings.HasPrefix(s, "geosite:") {
		s = "ext:" + defaultGeoSiteDat + ":" + strings.TrimPrefix(s, "geosite:")
	}
	for _, extPrefix := range []string{"ext:", "ext-domain:", "ext-site:"} {
		if strings.HasPrefix(s, extPrefix) {
			spec := strings.TrimPrefix(s, extPrefix)
			file, codeWithAttrs, ok := strings.Cut(spec, ":")
			if !ok || strings.TrimSpace(file) == "" {
				return nil, fmt.Errorf("invalid geosite/ext domain rule %q", raw)
			}
			if strings.HasSuffix(codeWithAttrs, "@") || strings.Contains(codeWithAttrs, "@@") {
				return nil, fmt.Errorf("invalid geosite attribute syntax in %q", raw)
			}
			code, attrs, _ := strings.Cut(codeWithAttrs, "@")
			code = strings.ToUpper(strings.TrimSpace(code))
			if code == "" {
				return nil, fmt.Errorf("empty geosite code in %q", raw)
			}
			var gs []byte
			gs = protowire.AppendTag(gs, 1, protowire.BytesType)
			gs = protowire.AppendString(gs, file)
			gs = protowire.AppendTag(gs, 2, protowire.BytesType)
			gs = protowire.AppendString(gs, code)
			if attrs != "" {
				gs = protowire.AppendTag(gs, 3, protowire.BytesType)
				gs = protowire.AppendString(gs, strings.ToLower(attrs))
			}
			// DomainRule.geosite (field 1)
			var rule []byte
			rule = protowire.AppendTag(rule, 1, protowire.BytesType)
			rule = protowire.AppendBytes(rule, gs)
			return rule, nil
		}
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
	case strings.HasPrefix(s, "dotless:"):
		domType = 1
		substr := strings.TrimPrefix(s, "dotless:")
		if substr == "" {
			val = "^[^.]*$"
		} else if !strings.Contains(substr, ".") {
			val = "^[^.]*" + substr + "[^.]*$"
		} else {
			return nil, fmt.Errorf("dotless rule %q cannot contain a dot", raw)
		}
	}
	var dom []byte
	if domType != 0 {
		dom = protowire.AppendTag(dom, 1, protowire.VarintType)
		dom = protowire.AppendVarint(dom, domType)
	}
	dom = protowire.AppendTag(dom, 2, protowire.BytesType)
	dom = protowire.AppendString(dom, val)

	// DomainRule.custom (field 2)
	var rule []byte
	rule = protowire.AppendTag(rule, 2, protowire.BytesType)
	rule = protowire.AppendBytes(rule, dom)
	return rule, nil
}

// encodeIPRule encodes xray.common.geodata.IPRule (supporting geoip:, ext:, reverse !, and IP/CIDR).
func encodeIPRule(raw string) ([]byte, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return nil, nil
	}
	reverse := false
	for strings.HasPrefix(s, "!") {
		s = s[1:]
		reverse = !reverse
	}
	if strings.HasPrefix(s, "geoip:") {
		s = "ext:" + defaultGeoIPDat + ":" + strings.TrimPrefix(s, "geoip:")
	}
	for _, extPrefix := range []string{"ext:", "ext-ip:"} {
		if strings.HasPrefix(s, extPrefix) {
			spec := strings.TrimPrefix(s, extPrefix)
			file, code, ok := strings.Cut(spec, ":")
			if !ok || strings.TrimSpace(file) == "" {
				return nil, fmt.Errorf("invalid geoip/ext ip rule %q", raw)
			}
			for strings.HasPrefix(code, "!") {
				code = code[1:]
				reverse = !reverse
			}
			code = strings.ToUpper(strings.TrimSpace(code))
			if code == "" {
				return nil, fmt.Errorf("empty geoip code in %q", raw)
			}
			var gi []byte
			gi = protowire.AppendTag(gi, 1, protowire.BytesType)
			gi = protowire.AppendString(gi, file)
			gi = protowire.AppendTag(gi, 2, protowire.BytesType)
			gi = protowire.AppendString(gi, code)
			if reverse {
				gi = protowire.AppendTag(gi, 3, protowire.VarintType)
				gi = protowire.AppendVarint(gi, 1)
			}
			// IPRule.geoip (field 1)
			var rule []byte
			rule = protowire.AppendTag(rule, 1, protowire.BytesType)
			rule = protowire.AppendBytes(rule, gi)
			return rule, nil
		}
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
		return nil, fmt.Errorf("invalid blocked ip/cidr %q: %w", raw, err)
	}

	var cidrBytes []byte
	cidrBytes = protowire.AppendTag(cidrBytes, 1, protowire.BytesType)
	cidrBytes = protowire.AppendBytes(cidrBytes, prefix.Addr().AsSlice())
	cidrBytes = protowire.AppendTag(cidrBytes, 2, protowire.VarintType)
	cidrBytes = protowire.AppendVarint(cidrBytes, uint64(prefix.Bits()))

	// CIDRRule{cidr: field 1, reverse_match: field 2}
	var cidrRule []byte
	cidrRule = protowire.AppendTag(cidrRule, 1, protowire.BytesType)
	cidrRule = protowire.AppendBytes(cidrRule, cidrBytes)
	if reverse {
		cidrRule = protowire.AppendTag(cidrRule, 2, protowire.VarintType)
		cidrRule = protowire.AppendVarint(cidrRule, 1)
	}

	// IPRule.custom (field 2)
	var rule []byte
	rule = protowire.AppendTag(rule, 2, protowire.BytesType)
	rule = protowire.AppendBytes(rule, cidrRule)
	return rule, nil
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
