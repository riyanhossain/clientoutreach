package email_test

import (
	"slices"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/channel/email/emailtest"
)

func TestAStopFiledAsJunkIsFetched(t *testing.T) {
	srv := emailtest.NewServers(t)
	srv.DeliverToJunk(mailAt(t0, "From: lead@example.net\nTo: outreach@example.com\nMessage-ID: <stop@example.net>\nSubject: unsubscribe", ""))

	got := fetch(t, srv.Config, t0.Add(-time.Hour))

	if len(got) != 1 || got[0].ExternalID != "stop@example.net" || got[0].Subject != "unsubscribe" || got[0].From != "lead@example.net" {
		t.Errorf("Fetch = %+v, want the unsubscribe from the junk folder", got)
	}
}

func TestAJunkMessageAddressedToSomeoneElseIsNeverFetchedInFull(t *testing.T) {
	srv := emailtest.NewServers(t)
	// IMAP SEARCH matches substrings, so the server finds this one too.
	srv.DeliverToJunk(mailAt(t0, "From: a@example.com\nTo: teamoutreach@example.com\nMessage-ID: <lookalike@example.com>", "Not ours."))
	srv.DeliverToJunk(mailAt(t0, "From: b@example.com\nTo: outreach@example.com\nMessage-ID: <ours@example.com>", "Ours."))

	got := fetch(t, srv.Config, t0.Add(-time.Hour))

	if want := []string{"ours@example.com"}; !slices.Equal(ids(got), want) {
		t.Errorf("Fetch returned %q, want %q", ids(got), want)
	}
	if n := srv.ReadInFull(); n != 1 {
		t.Errorf("the server sent the text of %d messages, want 1: only the one addressed to the mailbox", n)
	}
}

func TestAServerWithNoJunkFolderIsReadAsBefore(t *testing.T) {
	srv := emailtest.NewServers(t)
	srv.NoJunkFolder()
	srv.Deliver(mailAt(t0, "From: a@example.com\nTo: outreach@example.com\nMessage-ID: <inbox@example.com>", "Inbox."))
	srv.DeliverToJunk(mailAt(t0, "From: b@example.com\nTo: outreach@example.com\nMessage-ID: <spam@example.com>", "Spam."))

	got := fetch(t, srv.Config, t0.Add(-time.Hour))

	if want := []string{"inbox@example.com"}; !slices.Equal(ids(got), want) {
		t.Errorf("Fetch returned %q, want %q", ids(got), want)
	}
}
