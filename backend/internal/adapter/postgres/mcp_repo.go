package postgres

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/AspirinMX/yuki/internal/core/agent"
	"github.com/AspirinMX/yuki/internal/core/domain"
)

// MCPRepository implements agent.MCPRepository backed by PostgreSQL.
type MCPRepository struct {
	db *DB
}

func NewMCPRepository(db *DB) *MCPRepository {
	return &MCPRepository{db: db}
}

func (r *MCPRepository) CreateMCPServer(ctx context.Context, s agent.MCPServer) (agent.MCPServer, error) {
	argsJSON, _ := json.Marshal(s.Args)
	if len(s.Args) == 0 {
		argsJSON = []byte("[]")
	}
	out, err := r.scanMCPServer(r.db.Pool.QueryRow(ctx, `
		INSERT INTO mcp_servers (id, user_id, name, transport, endpoint_or_cmd, args, headers_enc, enabled, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6::jsonb, $7, $8, $9, $10)
		RETURNING id, user_id, name, transport, endpoint_or_cmd, args, headers_enc, enabled, created_at, updated_at
	`, s.ID, s.UserID, s.Name, s.Transport, s.EndpointOrCmd, argsJSON, s.HeadersEnc, s.Enabled, s.CreatedAt, s.UpdatedAt))
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return agent.MCPServer{}, domain.ErrConflict
		}
		return agent.MCPServer{}, err
	}
	return out, nil
}

func (r *MCPRepository) ListMCPServers(ctx context.Context, userID uuid.UUID) ([]agent.MCPServer, error) {
	rows, err := r.db.Pool.Query(ctx, `
		SELECT id, user_id, name, transport, endpoint_or_cmd, args, headers_enc, enabled, created_at, updated_at
		FROM mcp_servers WHERE user_id = $1 AND deleted_at IS NULL ORDER BY created_at DESC
	`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []agent.MCPServer
	for rows.Next() {
		srv, err := r.scanMCPServer(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, srv)
	}
	return out, rows.Err()
}

func (r *MCPRepository) GetMCPServer(ctx context.Context, userID, serverID uuid.UUID) (agent.MCPServer, error) {
	return r.scanMCPServer(r.db.Pool.QueryRow(ctx, `
		SELECT id, user_id, name, transport, endpoint_or_cmd, args, headers_enc, enabled, created_at, updated_at
		FROM mcp_servers WHERE id = $1 AND user_id = $2 AND deleted_at IS NULL
	`, serverID, userID))
}

func (r *MCPRepository) UpdateMCPServer(ctx context.Context, s agent.MCPServer) (agent.MCPServer, error) {
	argsJSON, _ := json.Marshal(s.Args)
	if len(s.Args) == 0 {
		argsJSON = []byte("[]")
	}
	return r.scanMCPServer(r.db.Pool.QueryRow(ctx, `
		UPDATE mcp_servers
		SET name = $3, endpoint_or_cmd = $4, args = $5::jsonb, headers_enc = $6, enabled = $7, updated_at = $8
		WHERE id = $1 AND user_id = $2 AND deleted_at IS NULL
		RETURNING id, user_id, name, transport, endpoint_or_cmd, args, headers_enc, enabled, created_at, updated_at
	`, s.ID, s.UserID, s.Name, s.EndpointOrCmd, argsJSON, s.HeadersEnc, s.Enabled, s.UpdatedAt))
}

func (r *MCPRepository) DeleteMCPServer(ctx context.Context, userID, serverID uuid.UUID) error {
	tag, err := r.db.Pool.Exec(ctx, `UPDATE mcp_servers SET deleted_at = COALESCE(deleted_at, now()) WHERE id = $1 AND user_id = $2`, serverID, userID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (r *MCPRepository) scanMCPServer(row rowScanner) (agent.MCPServer, error) {
	var s agent.MCPServer
	var argsRaw []byte
	err := row.Scan(&s.ID, &s.UserID, &s.Name, &s.Transport, &s.EndpointOrCmd, &argsRaw, &s.HeadersEnc, &s.Enabled, &s.CreatedAt, &s.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return agent.MCPServer{}, domain.ErrNotFound
	}
	if err != nil {
		return agent.MCPServer{}, err
	}
	_ = json.Unmarshal(argsRaw, &s.Args)
	s.HasAuth = len(s.HeadersEnc) > 0
	return s, nil
}
