package email_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/channel"
	"github.com/riyanhossain/clientoutreach/internal/channel/email"
	"github.com/riyanhossain/clientoutreach/internal/channel/email/emailtest"
)

// poolWithUnreadable returns the channel over the fake servers' first mailbox
// as mailbox 1 of a pool, and the ids OnUnreadable is called with.
func poolWithUnreadable(t *testing.T, srv *emailtest.Servers) (*email.Channel, *[]int64) {
	t.Helper()
	var calls []int64
	cfg := srv.Config
	cfg.OnUnreadable = func(_ context.Context, id int64) { calls = append(calls, id) }
	return email.New(withPool(t, cfg, srv.Config)), &calls
}

func fetchMailbox1(t *testing.T, ch *email.Channel, since time.Time) []channel.Inbound {
	t.Helper()
	got, err := ch.FetchMailbox(t.Context(), 1, since)
	if err != nil {
		t.Fatalf("FetchMailbox: %v", err)
	}
	return got
}

func TestOneUnparseableMessageAmongThreeLeavesTwo(t *testing.T) {
	srv := emailtest.NewServers(t)
	srv.Deliver(mailAt(t0, "From: a@example.com\nTo: outreach@example.com\nMessage-ID: <one@example.com>", "One."))
	srv.DeliverUnreadable(t0)
	srv.Deliver(mailAt(t0, "From: b@example.com\nTo: outreach@example.com\nMessage-ID: <three@example.com>", "Three."))
	ch, calls := poolWithUnreadable(t, srv)

	got := fetchMailbox1(t, ch, t0.Add(-time.Hour))

	if want := []string{"one@example.com", "three@example.com"}; !slices.Equal(ids(got), want) {
		t.Errorf("FetchMailbox returned %q, want %q", ids(got), want)
	}
	if want := []int64{1}; !slices.Equal(*calls, want) {
		t.Errorf("OnUnreadable was called with %v, want %v", *calls, want)
	}
}

// The inbox moves a mailbox's cursor to the newest message Fetch returns, so
// a later message carries the cursor past a skipped one, and a read from
// there does not meet the skipped one again.
func TestTheCursorMovesPastASkippedMessage(t *testing.T) {
	srv := emailtest.NewServers(t)
	srv.DeliverUnreadable(t0)
	srv.Deliver(mailAt(t0.Add(time.Hour), "From: a@example.com\nTo: outreach@example.com\nMessage-ID: <later@example.com>", "Later."))
	ch, calls := poolWithUnreadable(t, srv)

	first := fetchMailbox1(t, ch, t0.Add(-time.Hour))
	if len(first) != 1 || !first[0].ReceivedAt.After(t0) {
		t.Fatalf("first read returned %+v, want only the later message, received after the skipped one", first)
	}
	again := fetchMailbox1(t, ch, first[0].ReceivedAt)

	if want := []string{"later@example.com"}; !slices.Equal(ids(again), want) {
		t.Errorf("read from the cursor returned %q, want %q", ids(again), want)
	}
	if len(*calls) != 1 {
		t.Errorf("OnUnreadable was called %d times, want once: the read from the cursor must not meet the skipped message", len(*calls))
	}
}

func TestFetchWithoutOnUnreadableStillSkips(t *testing.T) {
	srv := emailtest.NewServers(t)
	srv.DeliverUnreadable(t0)
	srv.Deliver(mailAt(t0, "From: a@example.com\nTo: outreach@example.com\nMessage-ID: <one@example.com>", "One."))

	got := fetch(t, srv.Config, t0.Add(-time.Hour))

	if want := []string{"one@example.com"}; !slices.Equal(ids(got), want) {
		t.Errorf("Fetch returned %q, want %q", ids(got), want)
	}
}
