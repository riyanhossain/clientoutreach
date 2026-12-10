package browser_test

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/channel"
	"github.com/riyanhossain/clientoutreach/internal/fleetclient"
)

func TestFetchMapsInboxItems(t *testing.T) {
	since := time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)
	t1 := since.Add(10 * time.Minute)
	t2 := since.Add(20 * time.Minute)
	t3 := since.Add(30 * time.Minute)
	t4 := since.Add(40 * time.Minute)

	f := &fakeFleet{onRead: func() ([]fleetclient.ReadItem, error) {
		return []fleetclient.ReadItem{
			{Kind: "message", AuthorHandle: "in/alice", Text: "Happy to chat.", ExternalID: "m-1", InReplyTo: "m-0", At: t1},
			{Kind: "comment_reply", AuthorHandle: "in/bob", Text: "Send me a note.", ExternalID: "c-2", InReplyTo: "c-1", At: t2},
			{Kind: "connection_accepted", AuthorHandle: "in/carol", ExternalID: "a-1", At: t3},
			{Kind: "message", AuthorHandle: "in/alice", Text: "Owner private reply", ExternalID: "m-2", InReplyTo: "m-1", At: t4, FromSelf: true},
		}, nil
	}}

	got, err := f.channel("linkedin").Fetch(t.Context(), since)
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	want := []channel.Inbound{
		{ExternalID: "m-1", From: "in/alice", Body: "Happy to chat.", InReplyTo: "m-0", ReceivedAt: t1},
		{ExternalID: "c-2", From: "in/bob", Body: "Send me a note.", InReplyTo: "c-1", ReceivedAt: t2, Signal: "comment_reply"},
		{ExternalID: "a-1", From: "in/carol", ReceivedAt: t3, Signal: "connection_accepted"},
		{ExternalID: "m-2", From: "in/alice", Body: "", InReplyTo: "m-1", ReceivedAt: t4, FromOwner: true},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Fetch =\n%+v\nwant\n%+v", got, want)
	}

	if !slices.Equal(f.calls, []string{"lease", "read", "release"}) || !slices.Equal(f.released, []string{"lease-1"}) {
		t.Errorf("calls=%v released=%v, want [lease read release] [lease-1]", f.calls, f.released)
	}
	wantRead := fleetclient.Read{LeaseID: "lease-1", Network: "linkedin", Kind: "inbox", Since: since}
	if !reflect.DeepEqual(f.lastRead, wantRead) {
		t.Errorf("read = %+v, want %+v", f.lastRead, wantRead)
	}
}

func TestSearchLeasesReadsAndReleases(t *testing.T) {
	at := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	wantItems := []fleetclient.ReadItem{
		{Kind: "post", URL: "https://example.com/posts/7", AuthorName: "Example Person",
			AuthorHandle: "in/example", Text: "Who builds booking pages?", ExternalID: "urn:li:activity:7", At: at},
	}

	f := &fakeFleet{onRead: func() ([]fleetclient.ReadItem, error) { return wantItems, nil }}
	got, err := f.channel("linkedin").Search(t.Context(), "booking pages")
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if !reflect.DeepEqual(got, wantItems) {
		t.Errorf("Search = %+v, want %+v", got, wantItems)
	}
	if !slices.Equal(f.calls, []string{"lease", "read", "release"}) {
		t.Errorf("calls = %v, want [lease read release]", f.calls)
	}
	wantRead := fleetclient.Read{LeaseID: "lease-1", Network: "linkedin", Kind: "search", Query: "booking pages"}
	if !reflect.DeepEqual(f.lastRead, wantRead) {
		t.Errorf("read = %+v, want %+v", f.lastRead, wantRead)
	}

	f.onLease = func() (fleetclient.Lease, error) { return fleetclient.Lease{}, fleetclient.ErrNoEnvironment }
	if _, err := f.channel("linkedin").Search(t.Context(), "booking pages"); !errors.Is(err, fleetclient.ErrNoEnvironment) {
		t.Errorf("Search without environment: err = %v, want ErrNoEnvironment", err)
	}
}

func TestHealthFollowsTheAccount(t *testing.T) {
	accountsResp := func(as ...fleetclient.Account) func() ([]fleetclient.Account, error) {
		return func() ([]fleetclient.Account, error) { return as, nil }
	}
	failing := func() ([]fleetclient.Account, error) { return nil, errors.New("reading the registry: disk I/O error") }

	cases := []struct {
		name       string
		onAccounts func() ([]fleetclient.Account, error)
		wantStatus string
		wantReason bool
		forbidRaw  string
	}{
		{"live is ok", accountsResp(fleetclient.Account{Network: "linkedin", State: "live"}), "ok", false, ""},
		{"stopped login", accountsResp(fleetclient.Account{Network: "linkedin", State: "stopped", Reason: "login"}), "stopped", true, ""},
		{"stopped verification", accountsResp(fleetclient.Account{Network: "linkedin", State: "stopped", Reason: "verification"}), "stopped", true, ""},
		{"stopped warning", accountsResp(fleetclient.Account{Network: "linkedin", State: "stopped", Reason: "warning"}), "stopped", true, ""},
		{"stopped page_changed", accountsResp(fleetclient.Account{Network: "linkedin", State: "stopped", Reason: "page_changed"}), "stopped", true, "page_changed"},
		{"stopped empty reason", accountsResp(fleetclient.Account{Network: "linkedin", State: "stopped"}), "stopped", true, ""},
		{"stopped unknown reason", accountsResp(fleetclient.Account{Network: "linkedin", State: "stopped", Reason: "other"}), "stopped", true, ""},
		{"read_only is disabled", accountsResp(fleetclient.Account{Network: "linkedin", State: "read_only"}), "disabled", true, "read_only"},
		{"signed_out is disabled", accountsResp(fleetclient.Account{Network: "linkedin", State: "signed_out"}), "disabled", true, "signed_out"},
		{"unknown state is disabled", accountsResp(fleetclient.Account{Network: "linkedin", State: "mystery"}), "disabled", true, ""},
		{"other network only is disabled", accountsResp(fleetclient.Account{Network: "x", State: "live"}), "disabled", true, ""},
		{"a registry error is stopped", failing, "stopped", true, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := &fakeFleet{onAccounts: tc.onAccounts}
			h := f.channel("linkedin").Health(t.Context())
			if h.Status != tc.wantStatus {
				t.Errorf("Health.Status = %q, want %q (reason %q)", h.Status, tc.wantStatus, h.Reason)
			}
			if tc.wantReason && h.Reason == "" {
				t.Errorf("Health.Reason is empty, want a plain reason")
			}
			if !tc.wantReason && h.Reason != "" {
				t.Errorf("Health.Reason = %q, want empty", h.Reason)
			}
			if tc.forbidRaw != "" && strings.Contains(h.Reason, tc.forbidRaw) {
				t.Errorf("Health.Reason = %q, want plain wording without raw code %q", h.Reason, tc.forbidRaw)
			}
		})
	}
}

func TestNoEnvironmentIsDisabled(t *testing.T) {
	t.Run("empty accounts list", func(t *testing.T) {
		f := &fakeFleet{onAccounts: func() ([]fleetclient.Account, error) { return []fleetclient.Account{}, nil }}
		h := f.channel("linkedin").Health(t.Context())
		if h.Status != "disabled" || h.Reason == "" {
			t.Errorf("Health = %+v, want disabled with reason", h)
		}
	})

	t.Run("no environment", func(t *testing.T) {
		f := &fakeFleet{onAccounts: func() ([]fleetclient.Account, error) { return nil, fleetclient.ErrNoEnvironment }}
		h := f.channel("linkedin").Health(t.Context())
		if h.Status != "disabled" || h.Reason == "" {
			t.Errorf("Health = %+v, want disabled with reason", h)
		}
	})
}
