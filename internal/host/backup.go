package host

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/store"
)

// nightlyCopies is how many daily copies of a database are kept.
const nightlyCopies = 7

// backUpDaily makes the host's daily pass when ctx starts and every 24 hours
// until ctx is cancelled.
func (h *Host) backUpDaily(ctx context.Context) {
	tick := time.NewTicker(24 * time.Hour)
	defer tick.Stop()
	for {
		if err := h.backUp(ctx); err != nil {
			slog.ErrorContext(ctx, "the daily backup failed", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// backUp copies the registry and the sign-in database, and writes the shared
// do-not-contact list, into <data dir>/backups.
func (h *Host) backUp(ctx context.Context) error {
	dir := filepath.Join(h.cfg.DataDir, "backups")
	return errors.Join(
		backUpFile(ctx, filepath.Join(h.cfg.DataDir, "outreach.db"), dir),
		backUpFile(ctx, filepath.Join(h.cfg.DataDir, "auth.db"), dir),
		h.writeDoNotContact(ctx, dir))
}

// backUpFile copies the database at path, through a connection of its own,
// since the registry and the sign-in service keep theirs to themselves.
func backUpFile(ctx context.Context, path, dir string) error {
	// Opening a file that is not there would create an empty database.
	if _, err := os.Stat(path); err != nil {
		return fmt.Errorf("backing up %s: %w", filepath.Base(path), err)
	}
	db, err := sql.Open("sqlite", path+"?_busy_timeout=5000")
	if err != nil {
		return fmt.Errorf("backing up %s: %w", filepath.Base(path), err)
	}
	defer db.Close()
	if err := store.Backup(ctx, db, dir, nightlyCopies); err != nil {
		return fmt.Errorf("backing up %s: %w", filepath.Base(path), err)
	}
	return nil
}

// writeDoNotContact writes the shared list to dir/do-not-contact.csv. It is
// written beside it first, so a failed write leaves the last good list.
func (h *Host) writeDoNotContact(ctx context.Context, dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("writing the do-not-contact list: %w", err)
	}
	// CreateTemp makes the file readable by its owner only.
	f, err := os.CreateTemp(dir, ".do-not-contact-*.csv")
	if err != nil {
		return fmt.Errorf("writing the do-not-contact list: %w", err)
	}
	if err := errors.Join(h.reg.WriteSuppressionsCSV(ctx, f), f.Close()); err != nil {
		return errors.Join(err, os.Remove(f.Name()))
	}
	if err := os.Rename(f.Name(), filepath.Join(dir, "do-not-contact.csv")); err != nil {
		return errors.Join(fmt.Errorf("writing the do-not-contact list: %w", err), os.Remove(f.Name()))
	}
	return nil
}
