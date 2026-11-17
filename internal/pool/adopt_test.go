package pool_test

import (
	"slices"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/config"
	"github.com/riyanhossain/clientoutreach/internal/pool"
	"github.com/riyanhossain/clientoutreach/internal/settings"
)

// versionOneFile is a version 1 secrets file for a Gmail mailbox.
var versionOneFile = config.Secrets{EmailAddress: "outreach@example.com", EmailLogin: "owner@example.com",
	EmailAppPassword: "app-password", IMAPAddr: "imap.gmail.com:993", SMTPAddr: "smtp.gmail.com:587"}

// writeVersionOneHistory stores what a version 1 bot has written: its ramp
// start, its inbox cursor, a sent message with its ledger row, and a reply.
func (f fixture) writeVersionOneHistory(t *testing.T, rampStartedAt, cursorAt time.Time) {
	t.Helper()
	ctx := t.Context()
	if err := f.settings.Set(ctx, "ramp_started_at", rampStartedAt); err != nil {
		t.Fatalf("Set ramp_started_at: %v", err)
	}
	if err := f.settings.Set(ctx, "inbox_cursor_at", cursorAt); err != nil {
		t.Fatalf("Set inbox_cursor_at: %v", err)
	}
	for _, q := range []string{
		`INSERT INTO leads (id, kind, name, website, domain, country, city, segment, stage, score_reason, source,
			source_ref, created_at, updated_at)
		 VALUES (1, 'business', 'Example Dental', 'https://example.com', 'example.com', 'US', 'Austin', 'A',
			'contacted', '', 'osm', 'node/1', 0, 0)`,
		`INSERT INTO messages (id, lead_id, channel, direction, to_addr, from_addr, subject, body, status,
			external_id, in_reply_to, prompt_id, prompt_version, model, classification, created_at)
		 VALUES (1, 1, 'email', 'out', 'info@example.com', 'outreach@example.com', 'Hello', 'Hi', 'sent',
			'<1@example.com>', '', '', 0, '', '', 0),
			(2, 1, 'email', 'in', 'outreach@example.com', 'info@example.com', 'Re: Hello', 'Thanks', 'received',
			'<2@example.com>', '<1@example.com>', '', 0, '', 'interested', 0)`,
		`INSERT INTO send_ledger (message_id, channel, action, to_addr, intent_at, confirmed_at, external_id,
			fail_reason)
		 VALUES (1, 'email', 'first_contact', 'info@example.com', 0, 0, '<1@example.com>', '')`,
	} {
		if _, err := f.db.ExecContext(ctx, q); err != nil {
			t.Fatalf("writing version 1 rows: %v", err)
		}
	}
}

// rowsWithMailbox counts, per table, the rows whose mailbox_id is id and the
// rows that have none.
func (f fixture) rowsWithMailbox(t *testing.T, id int64) (with, without int) {
	t.Helper()
	err := f.db.QueryRowContext(t.Context(), `SELECT
		(SELECT COUNT(*) FROM messages WHERE mailbox_id = ?) + (SELECT COUNT(*) FROM send_ledger WHERE mailbox_id = ?),
		(SELECT COUNT(*) FROM messages WHERE mailbox_id IS NULL) + (SELECT COUNT(*) FROM send_ledger WHERE mailbox_id IS NULL)`,
		id, id).Scan(&with, &without)
	if err != nil {
		t.Fatalf("counting rows by mailbox: %v", err)
	}
	return with, without
}

func TestAdoptMakesVersionOneMailboxAPoolOfOne(t *testing.T) {
	f := newFixture(t)
	rampStartedAt, cursorAt := start.AddDate(0, 0, -30), start.Add(-10*time.Minute)
	f.writeVersionOneHistory(t, rampStartedAt, cursorAt)

	if err := f.pool.Adopt(t.Context(), versionOneFile); err != nil {
		t.Fatalf("Adopt: %v", err)
	}

	list, err := f.pool.List(t.Context())
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	want := pool.Mailbox{ID: 1, Way: "gmail", Address: "outreach@example.com", Login: "owner@example.com",
		IMAPAddr: "imap.gmail.com:993", SMTPAddr: "smtp.gmail.com:587", Domain: "example.com", CapPerDay: 20,
		Status: "ok", RampStartedAt: rampStartedAt, InboxCursorAt: cursorAt, CreatedAt: start}
	if len(list) != 1 || list[0] != want {
		t.Errorf("pool = %+v\nwant just %+v", list, want)
	}
	if with, without := f.rowsWithMailbox(t, 1); with != 3 || without != 0 {
		t.Errorf("%d rows carry mailbox 1 and %d none; want all 3 old rows on mailbox 1", with, without)
	}
}

func TestAdoptPrefersTheMailboxSetting(t *testing.T) {
	f := newFixture(t)
	set := settings.Mailbox{Way: "other", Address: "hello@example.org", Login: "hello@example.org",
		IMAPAddr: "imap.example.org:993", SMTPAddr: "smtp.example.org:587"}
	if err := f.settings.Set(t.Context(), "mailbox", set); err != nil {
		t.Fatalf("Set mailbox: %v", err)
	}

	if err := f.pool.Adopt(t.Context(), versionOneFile); err != nil {
		t.Fatalf("Adopt: %v", err)
	}

	m := f.get(t, 1)
	if m.Way != set.Way || m.Address != set.Address || m.IMAPAddr != set.IMAPAddr || m.Domain != "example.org" {
		t.Errorf("mailbox 1 = %+v, want the one set on screen, %+v", m, set)
	}
}

func TestAdoptIsIdempotent(t *testing.T) {
	f := newFixture(t)
	f.writeVersionOneHistory(t, start.AddDate(0, 0, -30), start)
	file := versionOneFile
	file.IMAPAddr, file.SMTPAddr = "imap.example.com:993", "smtp.example.com:587"
	if err := f.pool.Adopt(t.Context(), file); err != nil {
		t.Fatalf("first Adopt: %v", err)
	}
	first := f.get(t, 1)
	f.clock.Advance(time.Hour)

	changed := file
	changed.EmailAddress = "new@example.com"
	for range 2 {
		if err := f.pool.Adopt(t.Context(), changed); err != nil {
			t.Fatalf("Adopt again: %v", err)
		}
	}

	list, err := f.pool.List(t.Context())
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(list) != 1 || list[0] != first || first.Way != "other" {
		t.Errorf("pool = %+v, want only the first adoption, %+v, as another mailbox", list, first)
	}
	if got := f.actions(t); !slices.Equal(got, []string{"mailbox.added"}) {
		t.Errorf("actions = %v, want one mailbox.added", got)
	}
	if with, without := f.rowsWithMailbox(t, 1); with != 3 || without != 0 {
		t.Errorf("%d rows carry mailbox 1 and %d none; want 3 and 0", with, without)
	}
}

func TestAdoptWithoutAMailboxAddsNothing(t *testing.T) {
	f := newFixture(t)
	f.writeVersionOneHistory(t, time.Time{}, time.Time{})
	noAddress := config.Secrets{IMAPAddr: "imap.gmail.com:993", SMTPAddr: "smtp.gmail.com:587"} // LoadSecrets' defaults

	if err := f.pool.Adopt(t.Context(), noAddress); err != nil {
		t.Fatalf("Adopt: %v", err)
	}

	if list, err := f.pool.List(t.Context()); err != nil || len(list) != 0 {
		t.Errorf("List = %+v, %v; want an empty pool", list, err)
	}
	if _, without := f.rowsWithMailbox(t, 1); without != 3 {
		t.Errorf("%d rows have no mailbox, want all 3", without)
	}
}
