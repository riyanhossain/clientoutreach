package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/riyanhossain/clientoutreach/internal/clock"
)

// copyTime names a copy: UTC, fixed width, so name order is time order.
const copyTime = "20060102T150405.000000000Z"

// Backup writes a copy of db to dir as <name>-<time>.db, where <name> is the
// database file's name without .db, then removes all but the newest keep of
// them. The copy is made with VACUUM INTO, a consistent snapshot taken while
// the database is in use, and the file is readable by its owner only.
func Backup(ctx context.Context, db *sql.DB, dir string, keep int) error {
	path, err := filePath(ctx, db)
	if err != nil {
		return err
	}
	base := strings.TrimSuffix(filepath.Base(path), ".db")
	// The digit keeps a copy made before a migration, <name>-v..., out of the
	// pattern, should the two ever share a directory.
	return backup(ctx, db, dir, base+"-", base+"-[0-9]*.db", keep)
}

// BackupBeforeMigration writes a copy of db, which holds schema version
// version, beside its file as <name>-v<version>-<time>.db, and keeps the
// newest two such copies. Migrations are forward-only, so this copy is the
// way back from a bad one.
func BackupBeforeMigration(ctx context.Context, db *sql.DB, version int) error {
	path, err := filePath(ctx, db)
	if err != nil {
		return err
	}
	base := strings.TrimSuffix(filepath.Base(path), ".db")
	return backup(ctx, db, filepath.Dir(path), fmt.Sprintf("%s-v%04d-", base, version), base+"-v*.db", 2)
}

// backup writes dir/<prefix><time>.db and keeps the newest keep files in dir
// matching pattern.
func backup(ctx context.Context, db *sql.DB, dir, prefix, pattern string, keep int) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("creating the backup directory: %w", err)
	}
	// Backup takes no clock (architecture-r9 §10), and the time only names the
	// file for a person choosing one to restore.
	path := filepath.Join(dir, prefix+clock.Real{}.Now().UTC().Format(copyTime)+".db")
	// VACUUM INTO accepts an empty file, so creating it first sets its mode.
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return fmt.Errorf("creating the copy: %w", err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("creating the copy: %w", err)
	}
	if _, err := db.ExecContext(ctx, `VACUUM INTO ?`, path); err != nil {
		return errors.Join(fmt.Errorf("writing the copy: %w", err), os.Remove(path))
	}

	names, err := filepath.Glob(filepath.Join(dir, pattern))
	if err != nil {
		return fmt.Errorf("listing copies: %w", err)
	}
	slices.Sort(names)
	for _, old := range names[:max(len(names)-keep, 0)] {
		if err := os.Remove(old); err != nil {
			return fmt.Errorf("removing an old copy: %w", err)
		}
	}
	return nil
}

// filePath is the file db's main database is in.
func filePath(ctx context.Context, db *sql.DB) (string, error) {
	var path string
	if err := db.QueryRowContext(ctx, `SELECT file FROM pragma_database_list WHERE name = 'main'`).Scan(&path); err != nil {
		return "", fmt.Errorf("finding the database's file: %w", err)
	}
	if path == "" {
		return "", errors.New("the database has no file to copy")
	}
	return path, nil
}
