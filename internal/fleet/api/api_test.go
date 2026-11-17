package api_test

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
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

// tokens are the five bots' own tokens: tokens[n-1] is bot n's.
var tokens = [5]string{"bot-1-token", "bot-2-token", "bot-3-token", "bot-4-token", "bot-5-token"}

func bearer(slot int) string { return "Bearer " + tokens[slot-1] }

// client calls the API as the bot in slot, with tok as its token.
func client(srv *httptest.Server, tok string, slot int) *fleetclient.Client {
	return fleetclient.New(srv.URL, tok, slot, srv.Client())
}

// openStore returns a migrated fleet store in t.TempDir() on a fake clock,
// and the path of its database.
func openStore(t *testing.T) (*fleet.Store, *clock.Fake, string) {
	t.Helper()
	clk := clock.NewFake(time.Date(2026, 11, 16, 9, 0, 0, 0, time.UTC))
	path := filepath.Join(t.TempDir(), "fleet.db")
	st, err := fleet.Open(t.Context(), path, clk)
	if err != nil {
		t.Fatalf("opening the fleet store: %v", err)
	}
	return st, clk, path
}

// newServer serves the API with toks over a fresh store, and returns the
// path of its database.
func newServer(t *testing.T, toks [5]string) (*httptest.Server, *clock.Fake, string) {
	t.Helper()
	st, clk, path := openStore(t)
	t.Cleanup(func() {
		if err := st.Close(); err != nil {
			t.Errorf("closing the fleet store: %v", err)
		}
	})
	srv := httptest.NewServer(api.New(st, toks))
	t.Cleanup(srv.Close)
	return srv, clk, path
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

// written counts the rows of every table the API can write.
func written(t *testing.T, path string) string {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("opening fleet.db: %v", err)
	}
	defer db.Close()
	var suppressions, contacts, events int
	err = db.QueryRowContext(t.Context(), `SELECT (SELECT COUNT(*) FROM suppressions),
		(SELECT COUNT(*) FROM contacts), (SELECT COUNT(*) FROM events)`).Scan(&suppressions, &contacts, &events)
	if err != nil {
		t.Fatalf("counting rows: %v", err)
	}
	return fmt.Sprintf("%d suppressions, %d contacts, %d events", suppressions, contacts, events)
}

func TestAPIRefusesUnknownToken(t *testing.T) {
	srv, _, _ := newServer(t, tokens)
	const body = `{"Slot":1,"To":"info@example.com"}`

	for _, path := range []string{"/api/v1/check", "/api/v1/suppressions", "/api/v1/contacts", "/api/v1/unknown"} {
		for _, auth := range []string{"", "Bearer wrong", "Basic " + tokens[0], tokens[0], bearer(1) + "x",
			"Bearer " + strings.Join(tokens[:], ""), "Bearer "} {
			if got := post(t, srv, path, auth, body); got != http.StatusUnauthorized {
				t.Errorf("POST %s with %q = %d, want 401", path, auth, got)
			}
		}
	}
	if got := post(t, srv, "/api/v1/check", bearer(1), body); got != http.StatusOK {
		t.Errorf("POST /api/v1/check with bot 1's token = %d, want 200", got)
	}

	// A fleet missing a bot's token lets nobody in as that bot, not everybody.
	partial := tokens
	partial[1] = ""
	open, _, _ := newServer(t, partial)
	if got := post(t, open, "/api/v1/check", "Bearer ", `{"Slot":2,"To":"info@example.com"}`); got != http.StatusUnauthorized {
		t.Errorf("POST with an empty token to a fleet without bot 2's = %d, want 401", got)
	}
}

func TestAPITokenIdentifiesSlot(t *testing.T) {
	srv, clk, _ := newServer(t, tokens)
	ctx := t.Context()
	lead := fleetclient.CheckRequest{To: "info@example.com", Domain: "example.com"}

	for slot := 1; slot <= 5; slot++ {
		if res, err := client(srv, tokens[slot-1], slot).Check(ctx, lead); err != nil || !res.Allowed {
			t.Errorf("bot %d with its own token: Check = %+v, %v; want allowed", slot, res, err)
		}
	}

	// Bot 3's claim is held by slot 3, the slot its token names.
	if _, err := client(srv, tokens[2], 3).Claim(ctx, fleetclient.Claim{Email: lead.To, Domain: lead.Domain, At: clk.Now()}); err != nil {
		t.Fatalf("bot 3 Claim: %v", err)
	}
	held := fleetclient.CheckResult{Reason: "held", HolderSlot: 3, HeldUntil: clk.Now().Add(30 * 24 * time.Hour)}
	if res, err := client(srv, tokens[0], 1).Check(ctx, lead); err != nil || res != held {
		t.Errorf("bot 1 Check after bot 3's claim = %+v, %v; want %+v", res, err, held)
	}

	// A token speaks for its own bot only.
	_, err := client(srv, tokens[2], 4).Check(ctx, lead)
	if err == nil || errors.Is(err, fleetclient.ErrUnauthorized) || !strings.Contains(err.Error(), "403") {
		t.Errorf("bot 3's token asking for slot 4 = %v, want a 403", err)
	}
}

func TestAPIRefusesSlotMismatch(t *testing.T) {
	srv, clk, path := newServer(t, tokens)
	// Bot 1 has stopped this address, so checking it records send.refused.
	stopped := "stop@example.com"
	if err := client(srv, tokens[0], 1).Suppress(t.Context(), fleetclient.Suppression{Kind: "email", Value: stopped, Reason: "stop"}); err != nil {
		t.Fatalf("bot 1 Suppress: %v", err)
	}

	tests := []struct {
		path string
		body any
	}{
		{"/api/v1/check", fleetclient.CheckRequest{Slot: 1, To: stopped}},
		{"/api/v1/suppressions", fleetclient.Suppression{Slot: 1, Kind: "email", Value: "info@example.com", Reason: "stop"}},
		{"/api/v1/contacts", fleetclient.Claim{Slot: 1, Email: "info@example.com", Domain: "example.com", At: clk.Now()}},
	}
	for _, tt := range tests {
		t.Run(tt.path, func(t *testing.T) {
			b, err := json.Marshal(tt.body)
			if err != nil {
				t.Fatal(err)
			}
			before := written(t, path)

			// Bot 2's token with bot 1's slot: bot 2 acting as bot 1.
			if got := post(t, srv, tt.path, bearer(2), string(b)); got != http.StatusForbidden {
				t.Errorf("bot 2's token with slot 1 = %d, want 403", got)
			}
			if got := written(t, path); got != before {
				t.Errorf("the refused call wrote to fleet.db: %s, was %s", got, before)
			}

			// The same body with bot 1's own token writes, so the refusal above is what kept it out.
			if got := post(t, srv, tt.path, bearer(1), string(b)); got/100 != 2 {
				t.Fatalf("bot 1's own call = %d, want success", got)
			}
			if written(t, path) == before {
				t.Error("bot 1's own call wrote nothing; this body cannot show a refused write")
			}
		})
	}
}

func TestAPICheckSuppressClaimRoundTrip(t *testing.T) {
	srv, clk, _ := newServer(t, tokens)
	ctx := t.Context()
	bot1 := client(srv, tokens[0], 1)
	bot2 := client(srv, tokens[1], 2)
	lead := fleetclient.CheckRequest{To: "info@example.com", Domain: "example.com", Name: "Example Dental", Country: "US"}

	// Bot 1 may write to the lead, writes, and claims it.
	if res, err := bot1.Check(ctx, lead); err != nil || !res.Allowed {
		t.Fatalf("bot 1 Check = %+v, %v, want allowed", res, err)
	}
	if res, err := bot1.Claim(ctx, fleetclient.Claim{Email: lead.To, Domain: lead.Domain, At: clk.Now()}); err != nil || !res.Allowed {
		t.Fatalf("bot 1 Claim = %+v, %v, want allowed", res, err)
	}

	// Bot 2 is told bot 1 holds it.
	held := fleetclient.CheckResult{Reason: "held", HolderSlot: 1, HeldUntil: clk.Now().Add(30 * 24 * time.Hour)}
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
	_, err = client(srv, "wrong", 1).Check(ctx, lead)
	if !errors.Is(err, fleetclient.ErrUnauthorized) {
		t.Errorf("Check with a wrong token = %v, want ErrUnauthorized", err)
	}
}

func TestAPIRefusesOversizedAndMalformedBodies(t *testing.T) {
	srv, _, _ := newServer(t, tokens)

	huge := `{"Slot":1,"To":"` + strings.Repeat("a", 64<<10) + `@example.com"}`
	if got := post(t, srv, "/api/v1/check", bearer(1), huge); got != http.StatusRequestEntityTooLarge {
		t.Errorf("a body over 64 KB = %d, want 413", got)
	}
	if got := post(t, srv, "/api/v1/contacts", bearer(1), `{"Slot":`); got != http.StatusBadRequest {
		t.Errorf("malformed JSON = %d, want 400", got)
	}
}

func TestAPIStoreFailureReachesTheBotAsUnreachable(t *testing.T) {
	st, _, _ := openStore(t)
	srv := httptest.NewServer(api.New(st, tokens))
	t.Cleanup(srv.Close)
	if err := st.Close(); err != nil {
		t.Fatalf("closing the store: %v", err)
	}

	_, err := client(srv, tokens[0], 1).Check(t.Context(), fleetclient.CheckRequest{To: "info@example.com"})

	if !errors.Is(err, fleetclient.ErrUnreachable) {
		t.Errorf("Check against a failing store = %v, want ErrUnreachable so the bot holds its send", err)
	}
}
