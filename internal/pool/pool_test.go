package pool_test

import (
	"database/sql"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/pool"
)

func TestAddPutsAMailboxInThePool(t *testing.T) {
	f := newFixture(t)
	id := f.add(t, gmail("outreach@example.com"))

	want := gmail("outreach@example.com")
	want.ID, want.Domain, want.CapPerDay, want.Status, want.CreatedAt = id, "example.com", 20, "ok", start
	if got := f.get(t, id); got != want {
		t.Errorf("Get = %+v\nwant %+v", got, want)
	}
	list, err := f.pool.List(t.Context())
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(list) != 1 || list[0] != want {
		t.Errorf("List = %+v, want just %+v", list, want)
	}
	if got := f.actions(t); !slices.Equal(got, []string{"mailbox.added"}) {
		t.Errorf("actions = %v, want one mailbox.added", got)
	}
}

func TestAddStartsANewMailboxAtTheBottomOfItsRamp(t *testing.T) {
	f := newFixture(t)
	m := gmail("outreach@example.com")
	m.RampStartedAt, m.InboxCursorAt = start.AddDate(0, -1, 0), start.AddDate(0, -1, 0)

	got := f.get(t, f.add(t, m))
	if !got.RampStartedAt.IsZero() || !got.InboxCursorAt.IsZero() {
		t.Errorf("ramp started %v, cursor %v; want both unset for a new mailbox", got.RampStartedAt, got.InboxCursorAt)
	}
}

func TestCapPerDayDefaultsByWay(t *testing.T) {
	other := gmail("other@example.com")
	other.Way, other.IMAPAddr, other.SMTPAddr = "other", "imap.example.com:993", "smtp.example.com:587"
	for _, c := range []struct {
		m    pool.Mailbox
		want int
	}{{gmail("gmail@example.com"), 20}, {other, 20}, {ownServer("own@example.com"), 30}} {
		t.Run(c.m.Way, func(t *testing.T) {
			f := newFixture(t)
			f.setMailServer(t)
			if got := f.get(t, f.add(t, c.m)).CapPerDay; got != c.want {
				t.Errorf("CapPerDay = %d, want %d", got, c.want)
			}
		})
	}
}

func TestAddAcceptsCapFromOneToFifty(t *testing.T) {
	f := newFixture(t)
	for i, c := range []struct {
		capPerDay int
		ok        bool
	}{{1, true}, {50, true}, {51, false}, {-1, false}} {
		m := gmail(string(rune('a'+i)) + "@example.com")
		m.CapPerDay = c.capPerDay
		_, err := f.pool.Add(t.Context(), m)
		if c.ok && err != nil {
			t.Errorf("cap %d: %v, want accepted", c.capPerDay, err)
		}
		if !c.ok && (err == nil || !strings.Contains(err.Error(), "between 1 and 50")) {
			t.Errorf("cap %d: err = %v, want a refusal naming 1 to 50", c.capPerDay, err)
		}
	}
}

func TestAddRefusesAMailboxThatCannotConnect(t *testing.T) {
	f := newFixture(t)
	m := gmail("outreach@example.com")
	m.SMTPAddr = "smtp.gmail.com"

	if _, err := f.pool.Add(t.Context(), m); err == nil || !strings.Contains(err.Error(), "SMTP") {
		t.Errorf("Add = %v, want the settings.Mailbox refusal about SMTP", err)
	}
	if list, err := f.pool.List(t.Context()); err != nil || len(list) != 0 {
		t.Errorf("List = %v, %v; want an empty pool", list, err)
	}
}

func TestOwnServerNeedsMailServer(t *testing.T) {
	f := newFixture(t)

	_, err := f.pool.Add(t.Context(), ownServer("own@example.com"))
	if err == nil || !strings.Contains(err.Error(), "mail server") {
		t.Fatalf("Add before the mail server is set = %v, want a refusal naming the mail server", err)
	}
	if list, err := f.pool.List(t.Context()); err != nil || len(list) != 0 {
		t.Errorf("List = %v, %v; want an empty pool", list, err)
	}

	f.setMailServer(t)
	if _, err := f.pool.Add(t.Context(), ownServer("own@example.com")); err != nil {
		t.Errorf("Add after the mail server is set: %v", err)
	}
}

func TestRemoveTakesAMailboxOutOfThePool(t *testing.T) {
	f := newFixture(t)
	gone := f.add(t, gmail("gone@example.com"))
	kept := f.add(t, gmail("kept@example.com"))

	for range 2 { // removing twice changes nothing more
		if err := f.pool.Remove(t.Context(), gone); err != nil {
			t.Fatalf("Remove: %v", err)
		}
	}

	list, err := f.pool.List(t.Context())
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if got := ids(list); !slices.Equal(got, []int64{kept}) {
		t.Errorf("List ids = %v, want [%d]", got, kept)
	}
	if got := f.get(t, gone).Status; got != "removed" {
		t.Errorf("removed mailbox status = %q, want its row kept as removed", got)
	}
	want := []string{"mailbox.added", "mailbox.added", "mailbox.removed"}
	if got := f.actions(t); !slices.Equal(got, want) {
		t.Errorf("actions = %v, want %v", got, want)
	}
}

func TestMissingMailboxIsAnError(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()

	_, err := f.pool.Get(ctx, 999)
	_, _, readyErr := f.pool.Ready(ctx, 999)
	for name, err := range map[string]error{"Get": err, "Ready": readyErr, "Remove": f.pool.Remove(ctx, 999),
		"Pause": f.pool.Pause(ctx, 999, "bounces"), "Resume": f.pool.Resume(ctx, 999)} {
		if !errors.Is(err, sql.ErrNoRows) {
			t.Errorf("%s(999) = %v, want an error wrapping sql.ErrNoRows", name, err)
		}
	}
}
