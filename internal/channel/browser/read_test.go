package browser_test

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/channel"
	"github.com/riyanhossain/clientoutreach/internal/channel/browser"
	"github.com/riyanhossain/clientoutreach/internal/fleetclient"
)

func TestFetchMapsInboxItems(t *testing.T) {
	since := time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)
	t1 := since.Add(10 * time.Minute)
	t2 := since.Add(20 * time.Minute)
	t3 := since.Add(30 * time.Minute)
	t4 := since.Add(40 * time.Minute)

	f := newFakeFleet(t)
	f.onRead = func(w http.ResponseWriter, _ *http.Request, _ fleetclient.Read) {
		writeJSON(w, http.StatusOK, []fleetclient.ReadItem{
			{Kind: "message", AuthorHandle: "in/alice", Text: "Happy to chat.", ExternalID: "m-1", InReplyTo: "m-0", At: t1},
			{Kind: "comment_reply", AuthorHandle: "in/bob", Text: "Send me a note.", ExternalID: "c-2", InReplyTo: "c-1", At: t2},
			{Kind: "connection_accepted", AuthorHandle: "in/carol", ExternalID: "a-1", At: t3},
			{Kind: "message", AuthorHandle: "in/alice", Text: "Owner private reply", ExternalID: "m-2", InReplyTo: "m-1", At: t4, FromSelf: true},
		})
	}

	got, err := f.channel("linkedin", nil).Fetch(t.Context(), since)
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

	calls, released, _, read := f.snapshot()
	if !slices.Equal(calls, []string{"lease", "read", "release"}) || !slices.Equal(released, []string{"lease-1"}) {
		t.Errorf("calls=%v released=%v, want [lease read release] [lease-1]", calls, released)
	}
	wantRead := fleetclient.Read{Slot: 2, LeaseID: "lease-1", Network: "linkedin", Kind: "inbox", Since: since}
	if !reflect.DeepEqual(read, wantRead) {
		t.Errorf("read = %+v, want %+v", read, wantRead)
	}
}

func TestSearchLeasesReadsAndReleases(t *testing.T) {
	at := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	wantItems := []fleetclient.ReadItem{
		{Kind: "post", URL: "https://example.com/posts/7", AuthorName: "Example Person",
			AuthorHandle: "in/example", Text: "Who builds booking pages?", ExternalID: "urn:li:activity:7", At: at},
	}

	f := newFakeFleet(t)
	f.onRead = func(w http.ResponseWriter, _ *http.Request, _ fleetclient.Read) {
		writeJSON(w, http.StatusOK, wantItems)
	}
	got, err := f.channel("linkedin", nil).Search(t.Context(), "booking pages")
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if !reflect.DeepEqual(got, wantItems) {
		t.Errorf("Search = %+v, want %+v", got, wantItems)
	}
	calls, _, _, read := f.snapshot()
	if !slices.Equal(calls, []string{"lease", "read", "release"}) {
		t.Errorf("calls = %v, want [lease read release]", calls)
	}
	wantRead := fleetclient.Read{Slot: 2, LeaseID: "lease-1", Network: "linkedin", Kind: "search", Query: "booking pages"}
	if !reflect.DeepEqual(read, wantRead) {
		t.Errorf("read = %+v, want %+v", read, wantRead)
	}

	f.onLease = func(w http.ResponseWriter, _ *http.Request, _ fleetclient.Lease) {
		w.WriteHeader(http.StatusNotFound)
	}
	if _, err := f.channel("linkedin", nil).Search(t.Context(), "booking pages"); !errors.Is(err, fleetclient.ErrNoEnvironment) {
		t.Errorf("Search without environment: err = %v, want ErrNoEnvironment", err)
	}
}

func TestHealthFollowsTheAccount(t *testing.T) {
	accountsResp := func(as ...fleetclient.Account) func(http.ResponseWriter, *http.Request) {
		return func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, http.StatusOK, as) }
	}
	statusResp := func(code int) func(http.ResponseWriter, *http.Request) {
		return func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(code) }
	}

	cases := []struct {
		name       string
		onAccounts func(http.ResponseWriter, *http.Request)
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
		{"fleet 503 is stopped", statusResp(http.StatusServiceUnavailable), "stopped", true, ""},
		{"fleet 401 is stopped", statusResp(http.StatusUnauthorized), "stopped", true, ""},
		{"fleet 400 is stopped", statusResp(http.StatusBadRequest), "stopped", true, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFakeFleet(t)
			f.onAccounts = tc.onAccounts
			h := f.channel("linkedin", nil).Health(t.Context())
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

	t.Run("unreachable fleet is stopped", func(t *testing.T) {
		closed := httptest.NewServer(http.NotFoundHandler())
		url := closed.URL
		closed.Close()

		h := browser.New("linkedin", fleetclient.New(url, testToken, 2, &http.Client{})).Health(t.Context())
		if h.Status != "stopped" || h.Reason == "" {
			t.Errorf("Health = %+v, want stopped with reason", h)
		}
	})
}

func TestNoEnvironmentIsDisabled(t *testing.T) {
	t.Run("empty accounts list", func(t *testing.T) {
		f := newFakeFleet(t)
		f.onAccounts = func(w http.ResponseWriter, _ *http.Request) {
			writeJSON(w, http.StatusOK, []fleetclient.Account{})
		}
		h := f.channel("linkedin", nil).Health(t.Context())
		if h.Status != "disabled" || h.Reason == "" {
			t.Errorf("Health = %+v, want disabled with reason", h)
		}
	})

	t.Run("404 no environment", func(t *testing.T) {
		f := newFakeFleet(t)
		f.onAccounts = func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusNotFound)
		}
		h := f.channel("linkedin", nil).Health(t.Context())
		if h.Status != "disabled" || h.Reason == "" {
			t.Errorf("Health = %+v, want disabled with reason", h)
		}
	})
}
