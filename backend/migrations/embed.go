package migrations

import "embed"

// FS embeds all SQL migration files located in backend/migrations.
//
//go:embed *.sql
var FS embed.FS
