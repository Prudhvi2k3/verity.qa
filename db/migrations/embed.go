package migrations

import "embed"

// FS embeds all SQL migration files so migrations can run without external file paths.
//
//go:embed *.sql
var FS embed.FS
