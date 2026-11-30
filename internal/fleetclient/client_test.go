package fleetclient_test

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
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
