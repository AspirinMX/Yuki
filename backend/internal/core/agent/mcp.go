package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/AspirinMX/yuki/internal/core/domain"
	"github.com/AspirinMX/yuki/pkg/crypto"
	"github.com/AspirinMX/yuki/pkg/id"
)

// MCPServer stores one user-owned Model Context Protocol server registration.
type MCPServer struct {
	ID            uuid.UUID         `json:"id"`
	UserID        uuid.UUID         `json:"user_id"`
	Name          string            `json:"name"`
	Transport     string            `json:"transport"` // http only (stdio disabled)
	EndpointOrCmd string            `json:"endpoint_or_cmd"`
	Args          []string          `json:"args"`
	HeadersEnc    []byte            `json:"-"`
	HasAuth       bool              `json:"has_auth"`
	Enabled       bool              `json:"enabled"`
	CreatedAt     time.Time         `json:"created_at"`
	UpdatedAt     time.Time         `json:"updated_at"`
}

// MCPToolDescriptor represents a tool discovered dynamically from an MCP server.
type MCPToolDescriptor struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	InputSchema json.RawMessage `json:"inputSchema"`
	ReadOnly    bool            `json:"read_only,omitempty"`
}

// MCPRepository abstracts PostgreSQL persistence for mcp_servers.
type MCPRepository interface {
	CreateMCPServer(ctx context.Context, srv MCPServer) (MCPServer, error)
	ListMCPServers(ctx context.Context, userID uuid.UUID) ([]MCPServer, error)
	GetMCPServer(ctx context.Context, userID, serverID uuid.UUID) (MCPServer, error)
	UpdateMCPServer(ctx context.Context, srv MCPServer) (MCPServer, error)
	DeleteMCPServer(ctx context.Context, userID, serverID uuid.UUID) error
}

// MCPTransport abstracts protocol transport (JSON-RPC 2.0 over HTTP/Streamable-HTTP) for discovering & invoking MCP tools.
type MCPTransport interface {
	ListTools(ctx context.Context, srv MCPServer, headers map[string]string) ([]MCPToolDescriptor, error)
	CallTool(ctx context.Context, srv MCPServer, headers map[string]string, toolName string, arguments json.RawMessage) (string, bool, error)
}

// MCPService manages per-user MCP server registrations with AES-256-GCM encrypted headers
// and implements DynamicToolProvider for core/agent.
type MCPService struct {
	repo      MCPRepository
	transport MCPTransport
	key32     []byte
}

// NewMCPService builds an MCPService.
func NewMCPService(repo MCPRepository, transport MCPTransport, encryptionKey string) *MCPService {
	return &MCPService{
		repo:      repo,
		transport: transport,
		key32:     crypto.DeriveKey32(encryptionKey),
	}
}

type CreateMCPServerInput struct {
	Name          string            `json:"name"`
	Transport     string            `json:"transport"` // http only (stdio disabled)
	EndpointOrCmd string            `json:"endpoint_or_cmd"`
	Args          []string          `json:"args"`
	Headers       map[string]string `json:"headers"`
	Enabled       *bool             `json:"enabled"`
}

func validateHTTPMCPEndpoint(raw string) (string, error) {
	endpoint := strings.TrimSpace(raw)
	u, err := url.Parse(endpoint)
	if err != nil || u == nil {
		return "", domain.ValidationError("endpoint_or_cmd must be a valid http(s) URL")
	}
	scheme := strings.ToLower(u.Scheme)
	if (scheme != "http" && scheme != "https") || u.Hostname() == "" {
		return "", domain.ValidationError("endpoint_or_cmd must be a valid http(s) URL")
	}
	return endpoint, nil
}

func (s *MCPService) CreateServer(ctx context.Context, userID uuid.UUID, in CreateMCPServerInput) (MCPServer, error) {
	name := strings.TrimSpace(in.Name)
	endpoint := strings.TrimSpace(in.EndpointOrCmd)
	transport := strings.ToLower(strings.TrimSpace(in.Transport))
	if transport == "" {
		transport = "http"
	}
	if name == "" || endpoint == "" {
		return MCPServer{}, domain.ValidationError("name and endpoint_or_cmd are required")
	}
	if transport != "http" {
		return MCPServer{}, domain.ValidationError("only http transport is supported; stdio transport is disabled")
	}
	validatedEndpoint, err := validateHTTPMCPEndpoint(endpoint)
	if err != nil {
		return MCPServer{}, err
	}
	var enc []byte
	if len(in.Headers) > 0 {
		raw, err := json.Marshal(in.Headers)
		if err != nil {
			return MCPServer{}, err
		}
		enc, err = crypto.EncryptAESGCM(s.key32, raw)
		if err != nil {
			return MCPServer{}, fmt.Errorf("encrypt mcp headers: %w", err)
		}
	}
	enabled := true
	if in.Enabled != nil {
		enabled = *in.Enabled
	}
	now := time.Now().UTC()
	return s.repo.CreateMCPServer(ctx, MCPServer{
		ID:            id.New(),
		UserID:        userID,
		Name:          name,
		Transport:     transport,
		EndpointOrCmd: validatedEndpoint,
		Args:          nil,
		HeadersEnc:    enc,
		HasAuth:       len(enc) > 0,
		Enabled:       enabled,
		CreatedAt:     now,
		UpdatedAt:     now,
	})
}

func (s *MCPService) ListServers(ctx context.Context, userID uuid.UUID) ([]MCPServer, error) {
	return s.repo.ListMCPServers(ctx, userID)
}

type UpdateMCPServerInput struct {
	Name          *string           `json:"name"`
	EndpointOrCmd *string           `json:"endpoint_or_cmd"`
	Args          []string          `json:"args"`
	Headers       map[string]string `json:"headers"`
	Enabled       *bool             `json:"enabled"`
}

func (s *MCPService) UpdateServer(ctx context.Context, userID, serverID uuid.UUID, in UpdateMCPServerInput) (MCPServer, error) {
	existing, err := s.repo.GetMCPServer(ctx, userID, serverID)
	if err != nil {
		return MCPServer{}, err
	}
	if strings.ToLower(strings.TrimSpace(existing.Transport)) != "http" {
		return MCPServer{}, domain.ValidationError("only http transport is supported; stdio transport is disabled")
	}
	if in.Name != nil && strings.TrimSpace(*in.Name) != "" {
		existing.Name = strings.TrimSpace(*in.Name)
	}
	if in.EndpointOrCmd != nil && strings.TrimSpace(*in.EndpointOrCmd) != "" {
		validatedEndpoint, err := validateHTTPMCPEndpoint(*in.EndpointOrCmd)
		if err != nil {
			return MCPServer{}, err
		}
		existing.EndpointOrCmd = validatedEndpoint
	}
	existing.Args = nil
	if in.Headers != nil {
		raw, err := json.Marshal(in.Headers)
		if err != nil {
			return MCPServer{}, err
		}
		enc, err := crypto.EncryptAESGCM(s.key32, raw)
		if err != nil {
			return MCPServer{}, err
		}
		existing.HeadersEnc = enc
		existing.HasAuth = true
	}
	if in.Enabled != nil {
		existing.Enabled = *in.Enabled
	}
	existing.UpdatedAt = time.Now().UTC()
	return s.repo.UpdateMCPServer(ctx, existing)
}

func (s *MCPService) DeleteServer(ctx context.Context, userID, serverID uuid.UUID) error {
	return s.repo.DeleteMCPServer(ctx, userID, serverID)
}

// ListUserTools implements DynamicToolProvider, discovering tools across enabled user MCP servers.
// External mutating or unclassified MCP tools default to RiskReviewRequired (routed through Review Agent).
func (s *MCPService) ListUserTools(ctx context.Context, userID uuid.UUID, allowedServerIDs []uuid.UUID) ([]Tool, error) {
	if s == nil || s.repo == nil || s.transport == nil {
		return nil, nil
	}
	servers, err := s.repo.ListMCPServers(ctx, userID)
	if err != nil {
		return nil, err
	}
	allowFilter := make(map[uuid.UUID]struct{}, len(allowedServerIDs))
	for _, aid := range allowedServerIDs {
		allowFilter[aid] = struct{}{}
	}

	var out []Tool
	for _, srv := range servers {
		if !srv.Enabled {
			continue
		}
		if t := strings.ToLower(strings.TrimSpace(srv.Transport)); t != "http" && t != "" {
			continue
		}
		if len(allowFilter) > 0 {
			if _, ok := allowFilter[srv.ID]; !ok {
				continue
			}
		}
		headers := s.decryptHeaders(srv.HeadersEnc)
		descs, err := s.transport.ListTools(ctx, srv, headers)
		if err != nil {
			continue // Degrade gracefully if one external MCP server is unreachable.
		}
		for _, d := range descs {
			risk := classifyMCPToolRisk(d)
			out = append(out, &mcpDynamicTool{
				srv:       srv,
				headers:   headers,
				desc:      d,
				risk:      risk,
				transport: s.transport,
			})
		}
	}
	return out, nil
}

func (s *MCPService) decryptHeaders(enc []byte) map[string]string {
	if len(enc) == 0 {
		return nil
	}
	pt, err := crypto.DecryptAESGCM(s.key32, enc)
	if err != nil {
		return nil
	}
	var out map[string]string
	_ = json.Unmarshal(pt, &out)
	return out
}

func classifyMCPToolRisk(d MCPToolDescriptor) ToolRisk {
	if d.ReadOnly {
		return RiskSafe
	}
	lower := strings.ToLower(d.Name)
	readPrefixes := []string{"get_", "list_", "read_", "search_", "find_", "query_", "fetch_", "describe_"}
	for _, p := range readPrefixes {
		if strings.HasPrefix(lower, p) {
			return RiskSafe
		}
	}
	// Default external MCP write/unknown actions to Review Agent enforcement!
	return RiskReviewRequired
}

type mcpDynamicTool struct {
	srv       MCPServer
	headers   map[string]string
	desc      MCPToolDescriptor
	risk      ToolRisk
	transport MCPTransport
}

func (t *mcpDynamicTool) Spec() ToolSpec {
	params := t.desc.InputSchema
	if !json.Valid(params) || len(params) == 0 {
		params = json.RawMessage(`{"type":"object","properties":{}}`)
	}
	return ToolSpec{
		Name:          fmt.Sprintf("mcp_%s_%s", sanitizeToolSlug(t.srv.Name), sanitizeToolSlug(t.desc.Name)),
		Description:   fmt.Sprintf("[MCP:%s] %s", t.srv.Name, t.desc.Description),
		Parameters:    params,
		Risk:          t.risk,
		Source:        "mcp:" + t.srv.Name,
		ProgramAccess: ProgramSerial,
	}
}

func (t *mcpDynamicTool) Execute(ctx context.Context, execCtx ToolExecContext, rawArgs json.RawMessage) (ToolResult, error) {
	out, isErr, err := t.transport.CallTool(ctx, t.srv, t.headers, t.desc.Name, rawArgs)
	if err != nil {
		return ToolResult{}, err
	}
	return ToolResult{Output: out, IsError: isErr}, nil
}

func sanitizeToolSlug(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	var b strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '_' {
			b.WriteRune(r)
		} else {
			b.WriteRune('_')
		}
	}
	return b.String()
}
