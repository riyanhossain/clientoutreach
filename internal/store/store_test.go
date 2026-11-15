package store_test

import (
	"database/sql"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/store"
	"github.com/riyanhossain/clientoutreach/internal/store/storetest"
)

func TestOpenSetsPragmas(t *testing.T) {
	db := storetest.New(t)

	for _, c := range []struct{ pragma, want string }{
		{"journal_mode", "wal"},
		{"foreign_keys", "1"},
		{"busy_timeout", "5000"},
	} {
		var got string
		if err := db.QueryRowContext(t.Context(), "PRAGMA "+c.pragma).Scan(&got); err != nil {
			t.Fatalf("reading %s: %v", c.pragma, err)
		}
		if got != c.want {
			t.Errorf("%s = %q, want %q", c.pragma, got, c.want)
		}
	}
}

func TestConcurrentWritersDoNotFail(t *testing.T) {
	db := storetest.New(t)
	const writers, rowsEach = 8, 200

	// Each insert reads first, as read-modify-write code does. That is the
	// case SQLite's busy timeout cannot rescue: a read transaction that tries
	// to become a write transaction after another connection has committed
	// fails at once.
	insert := func(key string) error {
		return store.InTx(t.Context(), db, func(tx *sql.Tx) error {
			var n int
			if err := tx.QueryRowContext(t.Context(), `SELECT COUNT(*) FROM settings`).Scan(&n); err != nil {
				return err
			}
			_, err := tx.ExecContext(t.Context(), insertSettingSQL, key)
			return err
		})
	}

	errs := make(chan error, writers)
	var wg sync.WaitGroup
	for w := range writers {
		wg.Go(func() {
			for i := range rowsEach {
				if err := insert(fmt.Sprintf("writer%d.row%d", w, i)); err != nil {
					errs <- err
					return
				}
			}
		})
	}
	wg.Wait()
	close(errs)

	for err := range errs {
		t.Errorf("writer failed: %v", err)
	}
	if n := countRows(t, db, "settings"); n != writers*rowsEach {
		t.Errorf("%d settings rows, want %d", n, writers*rowsEach)
	}
}

func TestInTxCommitsWhenFnReturnsNil(t *testing.T) {
	db := storetest.New(t)

	err := store.InTx(t.Context(), db, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(t.Context(), insertSettingSQL, "paused")
		return err
	})
	if err != nil {
		t.Fatalf("InTx: %v", err)
	}
	if n := countRows(t, db, "settings"); n != 1 {
		t.Errorf("%d settings rows, want 1", n)
	}
}

func TestInTxRollsBackOnErrorAndPanic(t *testing.T) {
	t.Run("error", func(t *testing.T) {
		db := storetest.New(t)
		errFn := errors.New("fn failed")

		err := store.InTx(t.Context(), db, func(tx *sql.Tx) error {
			if _, err := tx.ExecContext(t.Context(), insertSettingSQL, "paused"); err != nil {
				return err
			}
			return errFn
		})
		if !errors.Is(err, errFn) {
			t.Errorf("InTx returned %v, want fn's error", err)
		}
		if n := countRows(t, db, "settings"); n != 0 {
			t.Errorf("%d settings rows after rollback, want 0", n)
		}
	})

	t.Run("panic", func(t *testing.T) {
		db := storetest.New(t)

		recovered := func() (r any) {
			defer func() { r = recover() }()
			_ = store.InTx(t.Context(), db, func(tx *sql.Tx) error {
				if _, err := tx.ExecContext(t.Context(), insertSettingSQL, "paused"); err != nil {
					return err
				}
				panic("boom")
			})
			return nil
		}()
		if recovered != "boom" {
			t.Errorf("recovered %v, want fn's panic to reach the caller", recovered)
		}
		if n := countRows(t, db, "settings"); n != 0 {
			t.Errorf("%d settings rows after rollback, want 0", n)
		}
	})
}

func TestMsIsUTCUnixMilliseconds(t *testing.T) {
	at := time.Date(2026, 11, 15, 9, 30, 0, 123_456_789, time.FixedZone("UTC-5", -5*60*60))
	want := time.Date(2026, 11, 15, 14, 30, 0, 0, time.UTC).Unix()*1000 + 123

	if got := store.Ms(at); got != want {
		t.Errorf("Ms = %d, want %d", got, want)
	}
}

func TestFromMsReturnsUTC(t *testing.T) {
	want := time.Date(2026, 11, 15, 14, 30, 0, 123_000_000, time.UTC)

	got := store.FromMs(want.Unix()*1000 + 123)
	if !got.Equal(want) || got.Location() != time.UTC {
		t.Errorf("FromMs = %v, want %v", got, want)
	}
}

func TestZeroTimeIsStoredAsZero(t *testing.T) {
	if got := store.Ms(time.Time{}); got != 0 {
		t.Errorf("Ms(zero time) = %d, want 0", got)
	}
	if got := store.FromMs(0); !got.IsZero() {
		t.Errorf("FromMs(0) = %v, want the zero time", got)
	}
}
