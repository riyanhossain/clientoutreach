package api_test

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/fleet"
	"github.com/riyanhossain/clientoutreach/internal/fleet/api"
	"github.com/riyanhossain/clientoutreach/internal/fleetclient"
)

const token = "s3cret"

// openStore returns a migrated fleet store in t.TempDir() on a fake clock.
func openStore(t *testing.T) (*fleet.Store, *clock.Fake) {
	t.Helper()
	clk := clock.NewFake(time.Date(2026, 11, 16, 9, 0, 0, 0, time.UTC))
	st, err := fleet.Open(t.Context(), filepath.Join(t.TempDir(), "fleet.db"), clk)
	if err != nil {
		t.Fatalf("opening the fleet store: %v", err)
	}
	return st, clk
}

// newServer serves the API over a fresh store with the given token.
func newServer(t *testing.T, tok string) (*httptest.Server, *clock.Fake) {
	t.Helper()
	st, clk := openStore(t)
	t.Cleanup(func() {
		if err := st.Close(); err != nil {
			t.Errorf("closing the fleet store: %v", err)
		}
	})
	srv := httptest.NewServer(api.New(st, tok))
	t.Cleanup(srv.Close)
	return srv, clk
}

// post sends body to path with the Authorization header auth, when not empty.
func post(t *testing.T, srv *httptest.Server, path, auth, body string) int {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, srv.URL+path, strings.NewReader(body))
	if err != nil {
		t.Fatalf("building the request: %v", err)
	}
	if auth != "" {
		req.Header.Set("Authorization", auth)
	}
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatalf("POST %s: %v", path, err)
	}
	if err := resp.Body.Close(); err != nil {
		t.Fatalf("closing the answer: %v", err)
	}
	return resp.StatusCode
}

func TestAPIRequiresToken(t *testing.T) {
	srv, _ := newServer(t, token)
	const body = `{"Slot":1,"To":"info@example.com"}`

	for _, path := range []string{"/api/v1/check", "/api/v1/suppressions", "/api/v1/contacts", "/api/v1/unknown"} {
		for _, auth := range []string{"", "Bearer wrong", "Basic " + token, token, "Bearer " + token + "x"} {
			if got := post(t, srv, path, auth, body); got != http.StatusUnauthorized {
				t.Errorf("POST %s with %q = %d, want 401", path, auth, got)
			}
		}
	}
	if got := post(t, srv, "/api/v1/check", "Bearer "+token, body); got != http.StatusOK {
		t.Errorf("POST /api/v1/check with the token = %d, want 200", got)
	}

	// A fleet started without a token lets nobody in, not everybody.
	open, _ := newServer(t, "")
	if got := post(t, open, "/api/v1/check", "Bearer ", body); got != http.StatusUnauthorized {
		t.Errorf("POST with an empty token to a fleet without one = %d, want 401", got)
	}
}

func TestAPICheckSuppressClaimRoundTrip(t *testing.T) {
	srv, clk := newServer(t, token)
	ctx := t.Context()
	bot1 := fleetclient.New(srv.URL, token, 1, srv.Client())
	bot2 := fleetclient.New(srv.URL, token, 2, srv.Client())
	lead := fleetclient.CheckRequest{To: "info@example.com", Domain: "example.com", Name: "Example Dental", Country: "US"}

	// Bot 1 may write to the lead, writes, and claims it.
	if res, err := bot1.Check(ctx, lead); err != nil || !res.Allowed {
		t.Fatalf("bot 1 Check = %+v, %v, want allowed", res, err)
	}
	if res, err := bot1.Claim(ctx, fleetclient.Claim{Email: lead.To, Domain: lead.Domain, At: clk.Now()}); err != nil || !res.Allowed {
		t.Fatalf("bot 1 Claim = %+v, %v, want allowed", res, err)
	}

	// Bot 2 is told bot 1 holds it.
	held := fleetclient.CheckResult{Reason: "held", HolderSlot: 1}
	if res, err := bot2.Check(ctx, lead); err != nil || res != held {
		t.Errorf("bot 2 Check = %+v, %v, want %+v", res, err, held)
	}
	if res, err := bot2.Claim(ctx, fleetclient.Claim{Email: lead.To, At: clk.Now()}); err != nil || res != held {
		t.Errorf("bot 2 Claim = %+v, %v, want %+v", res, err, held)
	}

	// A stop request to bot 1 stops every bot.
	if err := bot1.Suppress(ctx, fleetclient.Suppression{Kind: "email", Value: lead.To, Reason: "stop"}); err != nil {
		t.Fatalf("bot 1 Suppress: %v", err)
	}
	if res, err := bot2.Check(ctx, lead); err != nil || res.Reason != "suppressed" {
		t.Errorf("bot 2 Check after the stop = %+v, %v, want suppressed", res, err)
	}

	// The fleet's refusals are plain errors, not an unreachable fleet.
	err := bot1.Suppress(ctx, fleetclient.Suppression{Kind: "domain", Value: "gmail.com", Reason: "stop"})
	if err == nil || errors.Is(err, fleetclient.ErrUnreachable) || !strings.Contains(err.Error(), "422") {
		t.Errorf("Suppress(gmail.com) = %v, want a 422", err)
	}
	_, err = bot1.Check(ctx, fleetclient.CheckRequest{To: "not an address"})
	if err == nil || errors.Is(err, fleetclient.ErrUnreachable) || !strings.Contains(err.Error(), "400") {
		t.Errorf("Check(not an address) = %v, want a 400", err)
	}
	_, err = fleetclient.New(srv.URL, "wrong", 1, srv.Client()).Check(ctx, lead)
	if !errors.Is(err, fleetclient.ErrUnauthorized) {
		t.Errorf("Check with a wrong token = %v, want ErrUnauthorized", err)
	}
}

func TestAPIRefusesOversizedAndMalformedBodies(t *testing.T) {
	srv, _ := newServer(t, token)

	huge := `{"Slot":1,"To":"` + strings.Repeat("a", 64<<10) + `@example.com"}`
	if got := post(t, srv, "/api/v1/check", "Bearer "+token, huge); got != http.StatusRequestEntityTooLarge {
		t.Errorf("a body over 64 KB = %d, want 413", got)
	}
	if got := post(t, srv, "/api/v1/contacts", "Bearer "+token, `{"Slot":`); got != http.StatusBadRequest {
		t.Errorf("malformed JSON = %d, want 400", got)
	}
}

func TestAPIStoreFailureReachesTheBotAsUnreachable(t *testing.T) {
	st, _ := openStore(t)
	srv := httptest.NewServer(api.New(st, token))
	t.Cleanup(srv.Close)
	if err := st.Close(); err != nil {
		t.Fatalf("closing the store: %v", err)
	}

	_, err := fleetclient.New(srv.URL, token, 1, srv.Client()).
		Check(t.Context(), fleetclient.CheckRequest{To: "info@example.com"})

	if !errors.Is(err, fleetclient.ErrUnreachable) {
		t.Errorf("Check against a failing store = %v, want ErrUnreachable so the bot holds its send", err)
	}
}
