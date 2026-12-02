package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"

	"github.com/AspirinMX/yuki/migrations"
	"github.com/AspirinMX/yuki/pkg/crypto"
	"github.com/AspirinMX/yuki/pkg/id"
)

// DB wraps a pgxpool.Pool with migration, health, and transaction helpers.
type DB struct {
	Pool *pgxpool.Pool
}

// Open connects to PostgreSQL using pgxpool and verifies connectivity.
func Open(ctx context.Context, databaseURL string) (*DB, error) {
	cfg, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		return nil, fmt.Errorf("parse database url: %w", err)
	}
	cfg.MaxConns = 25
	cfg.MinConns = 2
	cfg.MaxConnLifetime = 30 * time.Minute
	cfg.MaxConnIdleTime = 5 * time.Minute

	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("create pgx pool: %w", err)
	}
	pingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := pool.Ping(pingCtx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("ping postgres: %w", err)
	}
	return &DB{Pool: pool}, nil
}

// Ping checks PostgreSQL readiness.
func (db *DB) Ping(ctx context.Context) error {
	return db.Pool.Ping(ctx)
}

// Close closes the underlying connection pool.
func (db *DB) Close() {
	if db != nil && db.Pool != nil {
		db.Pool.Close()
	}
}

// WithTx executes fn inside a PostgreSQL transaction, committing on nil error and rolling back otherwise.
func (db *DB) WithTx(ctx context.Context, fn func(tx pgx.Tx) error) error {
	tx, err := db.Pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()
	if err := fn(tx); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit tx: %w", err)
	}
	return nil
}

// Migrate runs goose SQL migrations embedded from backend/migrations.
// Supported actions: "up", "down", "status".
func (db *DB) Migrate(ctx context.Context, action string) error {
	sqlDB := stdlib.OpenDBFromPool(db.Pool)
	defer sqlDB.Close()

	goose.SetBaseFS(migrations.FS)
	if err := goose.SetDialect("postgres"); err != nil {
		return fmt.Errorf("set goose dialect: %w", err)
	}
	switch action {
	case "", "up":
		return goose.UpContext(ctx, sqlDB, ".")
	case "down":
		return goose.DownContext(ctx, sqlDB, ".")
	case "status":
		return goose.StatusContext(ctx, sqlDB, ".")
	default:
		return fmt.Errorf("unsupported migrate action %q (expected up|down|status)", action)
	}
}

// BootstrapConfig controls idempotent creation of the initial admin account and seed invite code.
type BootstrapConfig struct {
	AdminEmail    string
	AdminUsername string
	AdminPassword string
	InviteCode    string
}

// BootstrapAdminAndInvite idempotently seeds an initial administrator and invite code.
func (db *DB) BootstrapAdminAndInvite(ctx context.Context, cfg BootstrapConfig) error {
	if cfg.AdminEmail == "" || cfg.AdminUsername == "" || cfg.AdminPassword == "" {
		return nil
	}
	return db.WithTx(ctx, func(tx pgx.Tx) error {
		var adminID uuid.UUID
		err := tx.QueryRow(ctx, `SELECT id FROM users WHERE email = $1 OR username = $2 LIMIT 1`, cfg.AdminEmail, cfg.AdminUsername).Scan(&adminID)
		if errors.Is(err, pgx.ErrNoRows) {
			hash, hashErr := crypto.HashPassword(cfg.AdminPassword)
			if hashErr != nil {
				return fmt.Errorf("hash bootstrap admin password: %w", hashErr)
			}
			adminID = id.New()
			_, err = tx.Exec(ctx, `
				INSERT INTO users (id, email, username, password_hash, display_name, role, status)
				VALUES ($1, $2, $3, $4, $5, 'admin', 'active')
			`, adminID, cfg.AdminEmail, cfg.AdminUsername, hash, "Administrator")
			if err != nil {
				return fmt.Errorf("insert bootstrap admin: %w", err)
			}
		} else if err != nil {
			return fmt.Errorf("lookup bootstrap admin: %w", err)
		}

		if cfg.InviteCode != "" {
			_, err = tx.Exec(ctx, `
				INSERT INTO invite_codes (id, code, created_by, note, max_uses)
				VALUES ($1, $2, $3, 'Bootstrap initial invite code', 100)
				ON CONFLICT (code) DO NOTHING
			`, id.New(), cfg.InviteCode, adminID)
			if err != nil {
				return fmt.Errorf("seed bootstrap invite code: %w", err)
			}
		}
		return nil
	})
}
