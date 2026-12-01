package fleetclient_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/fleetclient"
)

// answering returns a server that answers every request with status and body.
func answering(t *testing.T, status int, body string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestClientWrapsTransportErrorsAsUnreachable(t *testing.T) {
	closed := httptest.NewServer(http.NotFoundHandler())
	refusedURL := closed.URL
	closed.Close()

	// The server sees a client hang up only after reading the body, so the
	// hanging handler waits for the test to end instead of for its request.
	release := make(chan struct{})
	hanging := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-release }))
	t.Cleanup(hanging.Close)
	t.Cleanup(func() { close(release) })

	cases := []struct{ name, url string }{
		{"refused connection", refusedURL},
		{"timeout", hanging.URL},
		{"503", answering(t, http.StatusServiceUnavailable, "starting").URL},
		{"unreadable answer", answering(t, http.StatusOK, "not json").URL},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			// A short client timeout stands in for the five seconds a real call gets.
			client := fleetclient.New(c.url, "token", 1, &http.Client{Timeout: 100 * time.Millisecond})

			_, err := client.Check(t.Context(), fleetclient.CheckRequest{To: "info@example.com"})

			if !errors.Is(err, fleetclient.ErrUnreachable) {
				t.Errorf("err = %v, want ErrUnreachable", err)
			}
		})
	}
}

func TestClientReportsAWrongTokenAsUnauthorized(t *testing.T) {
	srv := answering(t, http.StatusUnauthorized, "unauthorized")

	err := fleetclient.New(srv.URL, "wrong", 1, srv.Client()).
		Suppress(t.Context(), fleetclient.Suppression{Kind: "email", Value: "info@example.com"})

	if !errors.Is(err, fleetclient.ErrUnauthorized) || errors.Is(err, fleetclient.ErrUnreachable) {
		t.Errorf("err = %v, want ErrUnauthorized and not ErrUnreachable", err)
	}
}

func TestClientReportsOtherRefusalsAsPlainErrors(t *testing.T) {
	for _, status := range []int{http.StatusBadRequest, http.StatusUnprocessableEntity} {
		srv := answering(t, status, "refused")

		err := fleetclient.New(srv.URL, "token", 1, srv.Client()).
			Suppress(t.Context(), fleetclient.Suppression{Kind: "domain", Value: "gmail.com"})

		if err == nil || errors.Is(err, fleetclient.ErrUnreachable) || errors.Is(err, fleetclient.ErrUnauthorized) {
			t.Errorf("status %d: err = %v, want a plain error", status, err)
		}
		if err != nil && !strings.Contains(err.Error(), http.StatusText(status)) {
			t.Errorf("status %d: err = %q, want it to name the status", status, err)
		}
	}
}

func TestClientReportsTheServerForItsOwnSlot(t *testing.T) {
	var paths []string
	var got []fleetclient.ServerPause
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var p fleetclient.ServerPause
		if err := json.NewDecoder(r.Body).Decode(&p); err != nil {
			t.Errorf("decoding the report: %v", err)
		}
		paths, got = append(paths, r.URL.Path), append(got, p)
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(srv.Close)
	c := fleetclient.New(srv.URL, "s3cret", 2, srv.Client())

	if err := c.PauseServer(t.Context(), fleetclient.ServerPause{Slot: 5, ServerIPv4: "203.0.113.10", Reason: "blocklisted"}); err != nil {
		t.Fatalf("PauseServer: %v", err)
	}
	if err := c.ResumeServer(t.Context(), fleetclient.ServerPause{ServerIPv4: "203.0.113.10"}); err != nil {
		t.Fatalf("ResumeServer: %v", err)
	}

	wantPaths := []string{"/api/v1/server-pauses", "/api/v1/server-resumes"}
	want := []fleetclient.ServerPause{
		{Slot: 2, ServerIPv4: "203.0.113.10", Reason: "blocklisted"},
		{Slot: 2, ServerIPv4: "203.0.113.10"},
	}
	if !slices.Equal(paths, wantPaths) || !slices.Equal(got, want) {
		t.Errorf("sent %v to %v, want %v to %v: the client's slot, not the caller's", got, paths, want, wantPaths)
	}
}

func TestClientSendsTheTokenAndItsOwnSlot(t *testing.T) {
	var gotAuth, gotPath string
	var got fleetclient.Claim
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth, gotPath = r.Header.Get("Authorization"), r.URL.Path
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Errorf("decoding the claim: %v", err)
		}
		_ = json.NewEncoder(w).Encode(fleetclient.CheckResult{Allowed: true})
	}))
	t.Cleanup(srv.Close)
	at := time.Date(2026, 11, 16, 9, 0, 0, 0, time.UTC)

	res, err := fleetclient.New(srv.URL, "s3cret", 2, srv.Client()).Claim(t.Context(),
		fleetclient.Claim{Slot: 5, Email: "info@example.com", Domain: "example.com", At: at, Replied: true})

	if err != nil || !res.Allowed {
		t.Fatalf("Claim = %+v, %v, want allowed", res, err)
	}
	if gotAuth != "Bearer s3cret" || gotPath != "/api/v1/contacts" {
		t.Errorf("request = %q to %s, want the bearer token to /api/v1/contacts", gotAuth, gotPath)
	}
	want := fleetclient.Claim{Slot: 2, Email: "info@example.com", Domain: "example.com", At: at, Replied: true}
	if !got.At.Equal(want.At) || got.Slot != want.Slot || got.Email != want.Email || got.Domain != want.Domain || !got.Replied {
		t.Errorf("sent %+v, want %+v: the client's slot, not the caller's", got, want)
	}
}

func TestClientSearchMapsStatuses(t *testing.T) {
	closed := httptest.NewServer(http.NotFoundHandler())
	refusedURL := closed.URL
	closed.Close()

	cases := []struct {
		name   string
		status int // 0: the fleet cannot be reached at all
		want   error
	}{
		{"401", http.StatusUnauthorized, fleetclient.ErrUnauthorized},
		{"429", http.StatusTooManyRequests, fleetclient.ErrRateLimited},
		{"500", http.StatusInternalServerError, fleetclient.ErrUnreachable},
		{"503", http.StatusServiceUnavailable, fleetclient.ErrUnreachable},
		{"refused connection", 0, fleetclient.ErrUnreachable},
		{"403", http.StatusForbidden, nil},
		{"400", http.StatusBadRequest, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var calls int
			url := refusedURL
			if c.status != 0 {
				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
					calls++
					w.WriteHeader(c.status)
				}))
				t.Cleanup(srv.Close)
				url = srv.URL
			}

			_, err := fleetclient.New(url, "token", 1, &http.Client{}).
				Search(t.Context(), fleetclient.SearchRequest{Query: "dental clinic austin", Country: "US"})

			switch {
			case c.want != nil && !errors.Is(err, c.want):
				t.Errorf("err = %v, want %v", err, c.want)
			case c.want == nil && (err == nil || errors.Is(err, fleetclient.ErrUnreachable) ||
				errors.Is(err, fleetclient.ErrUnauthorized) || errors.Is(err, fleetclient.ErrRateLimited) ||
				!strings.Contains(err.Error(), http.StatusText(c.status))):
				t.Errorf("err = %v, want a plain error naming %q", err, http.StatusText(c.status))
			}
			if c.status != 0 && calls != 1 {
				t.Errorf("the fleet was asked %d times, want once: Search never retries", calls)
			}
		})
	}
}

func TestClientSearchSendsItsOwnSlotAndReadsTheHits(t *testing.T) {
	var gotPath string
	var got fleetclient.SearchRequest
	hits := []fleetclient.SearchHit{{URL: "https://clinic.example.com/", Title: "Example Clinic", Snippet: "Family dentistry"}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Errorf("decoding the search: %v", err)
		}
		_ = json.NewEncoder(w).Encode(fleetclient.SearchResult{Hits: hits})
	}))
	t.Cleanup(srv.Close)

	res, err := fleetclient.New(srv.URL, "s3cret", 3, srv.Client()).
		Search(t.Context(), fleetclient.SearchRequest{Slot: 5, Query: "dental clinic austin", Country: "US"})

	if err != nil || !slices.Equal(res.Hits, hits) {
		t.Fatalf("Search = %+v, %v, want %+v", res, err, hits)
	}
	want := fleetclient.SearchRequest{Slot: 3, Query: "dental clinic austin", Country: "US"}
	if gotPath != "/api/v1/search" || got != want {
		t.Errorf("sent %+v to %s, want %+v to /api/v1/search: the client's slot, not the caller's", got, gotPath, want)
	}
}

func TestClientBrowserMethodsFillSlotAndUsePaths(t *testing.T) {
	now := time.Date(2026, 12, 1, 9, 30, 0, 0, time.UTC)
	wantLease := fleetclient.Lease{Slot: 2, ID: "lease-abc", ExpiresAt: now.Add(2 * time.Minute)}
	wantActResult := fleetclient.ActResult{ExternalID: "urn:li:comment:9"}
	wantItems := []fleetclient.ReadItem{{
		Kind: "post", URL: "https://example.com/posts/1", AuthorName: "Example Person",
		AuthorHandle: "in/example", Text: "Looking for help.", ExternalID: "urn:li:activity:1", At: now,
	}}
	wantAccounts := []fleetclient.Account{{Network: "linkedin", State: "live", Shared: true}}

	var calls []string
	var gotLease, gotRelease fleetclient.Lease
	var gotAct fleetclient.Act
	var gotRead fleetclient.Read
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if auth := r.Header.Get("Authorization"); auth != "Bearer s3cret" {
			t.Errorf("%s %s: Authorization = %q, want Bearer s3cret", r.Method, r.URL.Path, auth)
		}
		calls = append(calls, r.Method+" "+r.URL.Path)
		switch r.Method + " " + r.URL.Path {
		case "POST /api/v1/browser/lease":
			_ = json.NewDecoder(r.Body).Decode(&gotLease)
			_ = json.NewEncoder(w).Encode(wantLease)
		case "POST /api/v1/browser/release":
			_ = json.NewDecoder(r.Body).Decode(&gotRelease)
			w.WriteHeader(http.StatusNoContent)
		case "POST /api/v1/browser/act":
			_ = json.NewDecoder(r.Body).Decode(&gotAct)
			_ = json.NewEncoder(w).Encode(wantActResult)
		case "POST /api/v1/browser/read":
			_ = json.NewDecoder(r.Body).Decode(&gotRead)
			_ = json.NewEncoder(w).Encode(wantItems)
		case "GET /api/v1/browser/accounts":
			if ct := r.Header.Get("Content-Type"); ct != "" {
				t.Errorf("GET accounts Content-Type = %q, want empty", ct)
			}
			_ = json.NewEncoder(w).Encode(wantAccounts)
		default:
			t.Errorf("unexpected call %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)

	c, ctx := fleetclient.New(srv.URL, "s3cret", 2, srv.Client()), t.Context()
	lease, err := c.Lease(ctx)
	if err != nil || !reflect.DeepEqual(lease, wantLease) {
		t.Fatalf("Lease = %+v, %v; want %+v", lease, err, wantLease)
	}
	actRes, err := c.Act(ctx, fleetclient.Act{
		Slot: 5, LeaseID: lease.ID, Network: "linkedin", Action: "comment",
		Handle: "in/example", Target: "https://example.com/posts/1", Text: "Happy to help.", MessageID: 42,
	})
	if err != nil || actRes != wantActResult {
		t.Fatalf("Act = %+v, %v; want %+v", actRes, err, wantActResult)
	}
	items, err := c.Read(ctx, fleetclient.Read{
		Slot: 5, LeaseID: lease.ID, Network: "linkedin", Kind: "search", Query: "booking page", Since: now,
	})
	if err != nil || !reflect.DeepEqual(items, wantItems) {
		t.Fatalf("Read = %+v, %v; want %+v", items, err, wantItems)
	}
	if err := c.Release(ctx, lease.ID); err != nil {
		t.Fatalf("Release: %v", err)
	}
	accounts, err := c.Accounts(ctx)
	if err != nil || !slices.Equal(accounts, wantAccounts) {
		t.Fatalf("Accounts = %+v, %v; want %+v", accounts, err, wantAccounts)
	}

	wantCalls := []string{
		"POST /api/v1/browser/lease", "POST /api/v1/browser/act", "POST /api/v1/browser/read",
		"POST /api/v1/browser/release", "GET /api/v1/browser/accounts",
	}
	if !slices.Equal(calls, wantCalls) {
		t.Errorf("calls = %v, want %v", calls, wantCalls)
	}
	if gotLease != (fleetclient.Lease{Slot: 2}) || gotRelease != (fleetclient.Lease{Slot: 2, ID: "lease-abc"}) {
		t.Errorf("lease=%+v release=%+v, want slot 2", gotLease, gotRelease)
	}
	if gotAct.Slot != 2 || gotAct.LeaseID != "lease-abc" || gotAct.MessageID != 42 {
		t.Errorf("act req = %+v, want client's slot 2", gotAct)
	}
	if gotRead.Slot != 2 || gotRead.LeaseID != "lease-abc" || !gotRead.Since.Equal(now) {
		t.Errorf("read req = %+v, want client's slot 2", gotRead)
	}
}

func TestClientBrowserMapsRefusalNoEnvAndStatuses(t *testing.T) {
	retryAt := time.Date(2026, 12, 1, 9, 35, 0, 0, time.UTC)

	t.Run("409 decodes into Refusal", func(t *testing.T) {
		cases := []struct {
			name string
			want fleetclient.Refusal
			call func(*fleetclient.Client) error
		}{
			{"lease", fleetclient.Refusal{Reason: "lease_held", HolderSlot: 3, RetryAt: retryAt}, func(c *fleetclient.Client) error {
				_, err := c.Lease(t.Context())
				return err
			}},
			{"act", fleetclient.Refusal{Reason: "account_cap"}, func(c *fleetclient.Client) error {
				_, err := c.Act(t.Context(), fleetclient.Act{LeaseID: "l", Network: "linkedin", Action: "comment"})
				return err
			}},
			{"read", fleetclient.Refusal{Reason: "read_limit"}, func(c *fleetclient.Client) error {
				_, err := c.Read(t.Context(), fleetclient.Read{LeaseID: "l", Network: "linkedin", Kind: "inbox"})
				return err
			}},
		}
		for _, tc := range cases {
			body, _ := json.Marshal(tc.want)
			srv := answering(t, http.StatusConflict, string(body))
			err := tc.call(fleetclient.New(srv.URL, "token", 1, srv.Client()))
			var ref *fleetclient.Refusal
			if !errors.As(err, &ref) || ref.Reason != tc.want.Reason || ref.HolderSlot != tc.want.HolderSlot || !ref.RetryAt.Equal(tc.want.RetryAt) {
				t.Errorf("%s: err = %v (ref %+v), want %+v", tc.name, err, ref, tc.want)
			}
		}
		for _, bad := range []string{"not json", `{"Reason":""}`} {
			srv := answering(t, http.StatusConflict, bad)
			_, err := fleetclient.New(srv.URL, "token", 1, srv.Client()).Act(t.Context(), fleetclient.Act{LeaseID: "l"})
			var ref *fleetclient.Refusal
			if errors.As(err, &ref) || !errors.Is(err, fleetclient.ErrUnreachable) {
				t.Errorf("bad 409 %q: err = %v, want ErrUnreachable and not *Refusal", bad, err)
			}
		}
	})

	t.Run("404 is ErrNoEnvironment on browser calls only", func(t *testing.T) {
		srv := answering(t, http.StatusNotFound, "no environment")
		c, ctx := fleetclient.New(srv.URL, "token", 1, srv.Client()), t.Context()
		for name, call := range map[string]func() error{
			"Lease":    func() error { _, err := c.Lease(ctx); return err },
			"Release":  func() error { return c.Release(ctx, "l") },
			"Act":      func() error { _, err := c.Act(ctx, fleetclient.Act{LeaseID: "l"}); return err },
			"Read":     func() error { _, err := c.Read(ctx, fleetclient.Read{LeaseID: "l"}); return err },
			"Accounts": func() error { _, err := c.Accounts(ctx); return err },
		} {
			if err := call(); !errors.Is(err, fleetclient.ErrNoEnvironment) || errors.Is(err, fleetclient.ErrUnreachable) {
				t.Errorf("%s: err = %v, want ErrNoEnvironment", name, err)
			}
		}
		if _, err := c.Check(ctx, fleetclient.CheckRequest{To: "info@example.com"}); errors.Is(err, fleetclient.ErrNoEnvironment) {
			t.Errorf("Check 404 = %v, must not be ErrNoEnvironment", err)
		}
	})

	t.Run("401, 5xx, timeout and refused", func(t *testing.T) {
		closed := httptest.NewServer(http.NotFoundHandler())
		refusedURL := closed.URL
		closed.Close()
		done := make(chan struct{})
		hanging := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-done }))
		t.Cleanup(hanging.Close)
		t.Cleanup(func() { close(done) })

		for _, tc := range []struct {
			name, url string
			want      error
		}{
			{"401", answering(t, http.StatusUnauthorized, "unauthorized").URL, fleetclient.ErrUnauthorized},
			{"502", answering(t, http.StatusBadGateway, "unknown").URL, fleetclient.ErrUnreachable},
			{"503", answering(t, http.StatusServiceUnavailable, "starting").URL, fleetclient.ErrUnreachable},
			{"refused", refusedURL, fleetclient.ErrUnreachable},
			{"timeout", hanging.URL, fleetclient.ErrUnreachable},
			{"bad json", answering(t, http.StatusOK, "not json").URL, fleetclient.ErrUnreachable},
		} {
			c := fleetclient.New(tc.url, "token", 1, &http.Client{Timeout: 80 * time.Millisecond})
			if _, err := c.Act(t.Context(), fleetclient.Act{LeaseID: "l"}); !errors.Is(err, tc.want) {
				t.Errorf("%s Act: err = %v, want %v", tc.name, err, tc.want)
			}
			if _, err := c.Accounts(t.Context()); !errors.Is(err, tc.want) {
				t.Errorf("%s Accounts: err = %v, want %v", tc.name, err, tc.want)
			}
		}
	})
}

func TestClientBrowserLogsAndErrorsCarryNoContent(t *testing.T) {
	var logs bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(prev) })

	const (
		secretToken  = "tok-secret-9911"
		secretHandle = "in/private-handle-88"
		secretTarget = "https://example.com/posts/private-77"
		secretText   = "Confidential outreach draft text"
		secretQuery  = "private search phrase 66"
	)
	closed := httptest.NewServer(http.NotFoundHandler())
	refusedURL := closed.URL
	closed.Close()
	refusalBody, _ := json.Marshal(fleetclient.Refusal{Reason: "account_stopped"})
	urls := []string{
		answering(t, http.StatusOK, `{"ExternalID":"ok-1"}`).URL,
		answering(t, http.StatusConflict, string(refusalBody)).URL,
		answering(t, http.StatusNotFound, "no env").URL,
		answering(t, http.StatusUnauthorized, "nope").URL,
		answering(t, http.StatusBadGateway, "unknown").URL,
		refusedURL,
	}

	forbidden := []string{secretToken, secretHandle, secretTarget, secretText, secretQuery}
	for _, u := range urls {
		c := fleetclient.New(u, secretToken, 1, &http.Client{})
		_, err1 := c.Act(t.Context(), fleetclient.Act{
			LeaseID: "lease-1", Network: "linkedin", Action: "comment",
			Handle: secretHandle, Target: secretTarget, Text: secretText, MessageID: 10,
		})
		_, err2 := c.Read(t.Context(), fleetclient.Read{
			LeaseID: "lease-1", Network: "linkedin", Kind: "search", Query: secretQuery,
		})
		for _, err := range []error{err1, err2} {
			for _, s := range forbidden {
				if err != nil && strings.Contains(err.Error(), s) {
					t.Errorf("error %q leaked %q", err.Error(), s)
				}
			}
		}
	}
	for _, s := range forbidden {
		if strings.Contains(logs.String(), s) {
			t.Errorf("logs %q leaked %q", logs.String(), s)
		}
	}
}
