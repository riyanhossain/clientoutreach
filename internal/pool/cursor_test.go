package pool_test

import (
	"database/sql"
	"errors"
	"testing"
	"time"
)

func TestSetInboxCursor(t *testing.T) {
	t.Run("saves the time Get reads back, for that mailbox only", func(t *testing.T) {
		f := newFixture(t)
		id := f.add(t, gmail("outreach@example.com"))
		other := f.add(t, gmail("sales@example.com"))
		at := start.Add(-time.Hour)

		// Saving an unchanged cursor must not look like an unknown mailbox.
		for range 2 {
			if err := f.pool.SetInboxCursor(t.Context(), id, at); err != nil {
				t.Fatalf("SetInboxCursor: %v", err)
			}
		}
		if got := f.get(t, id).InboxCursorAt; !got.Equal(at) {
			t.Errorf("InboxCursorAt = %v, want %v", got, at)
		}
		if got := f.get(t, other).InboxCursorAt; !got.IsZero() {
			t.Errorf("other mailbox's InboxCursorAt = %v, want it unset", got)
		}
	})

	t.Run("refuses an unknown mailbox", func(t *testing.T) {
		f := newFixture(t)
		if err := f.pool.SetInboxCursor(t.Context(), 99, start); !errors.Is(err, sql.ErrNoRows) {
			t.Errorf("SetInboxCursor(99) = %v, want an error wrapping sql.ErrNoRows", err)
		}
	})
}
