package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"path/filepath"

	"github.com/riyanhossain/clientoutreach/internal/store"
)

// nightlyCopies is how many daily copies of a database are kept.
const nightlyCopies = 7

// backupHandler is the system.backup job: a copy of the agent's database in
// <data dir>/backups. Secrets live in their own files and are not copied.
func backupHandler(db *sql.DB, dataDir string) func(context.Context, json.RawMessage) error {
	return func(ctx context.Context, _ json.RawMessage) error {
		return store.Backup(ctx, db, filepath.Join(dataDir, "backups"), nightlyCopies)
	}
}
