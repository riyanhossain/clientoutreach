package auth

import (
	"context"
	"database/sql"
	"embed"
	"fmt"
	"io/fs"

	"github.com/riyanhossain/clientoutreach/internal/store"
)

//go:embed migrations/*.sql
var migrations embed.FS

// migrate applies, each in its own transaction, the embedded migrations newer
// than the database's user_version. The files are numbered from 0001 without
// gaps, so the Nth in name order is version N. It refuses a database newer
// than this binary before changing anything.
func migrate(ctx context.Context, db *sql.DB) error { return migrateFrom(ctx, db, migrations) }

// migrateFrom is migrate with the migration files given, so a test can have
// one waiting.
func migrateFrom(ctx context.Context, db *sql.DB, files fs.FS) error {
	names, err := fs.Glob(files, "migrations/*.sql")
	if err != nil {
		return fmt.Errorf("listing auth migrations: %w", err)
	}
	var version int
	if err := db.QueryRowContext(ctx, `PRAGMA user_version`).Scan(&version); err != nil {
		return fmt.Errorf("reading the auth schema version: %w", err)
	}
	if version > len(names) {
		return fmt.Errorf("auth database schema version %d is newer than this binary's %d; run a newer outreach", version, len(names))
	}
	if version > 0 && version < len(names) {
		if err := store.BackupBeforeMigration(ctx, db, version); err != nil {
			return fmt.Errorf("copying the auth database before migrating it: %w", err)
		}
	}
	for i := version; i < len(names); i++ {
		body, err := fs.ReadFile(files, names[i])
		if err != nil {
			return fmt.Errorf("reading auth migration %s: %w", names[i], err)
		}
		err = store.InTx(ctx, db, func(tx *sql.Tx) error {
			if _, err := tx.ExecContext(ctx, string(body)); err != nil {
				return err
			}
			// PRAGMA takes no placeholders; the version is this loop's own number.
			_, err := tx.ExecContext(ctx, fmt.Sprintf(`PRAGMA user_version = %d`, i+1))
			return err
		})
		if err != nil {
			return fmt.Errorf("applying auth migration %s: %w", names[i], err)
		}
	}
	return nil
}
