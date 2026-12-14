package api

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/api/apitest"
	"github.com/riyanhossain/clientoutreach/internal/auth"
	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/fleet"
	"github.com/riyanhossain/clientoutreach/internal/fleetclient"
)

// newSuppressionFixture serves the API over a real registry and sign-in, and
// returns the handler, the registry and a signed-in owner's session.
func newSuppressionFixture(t *testing.T) (http.Handler, *fleet.Store, string) {
	t.Helper()
	dir, clk := t.TempDir(), clock.NewFake(t0)
	reg, err := fleet.Open(t.Context(), filepath.Join(dir, "outreach.db"), clk)
	if err != nil {
		t.Fatalf("opening the registry: %v", err)
	}
	t.Cleanup(func() { reg.Close() })
	signIn, err := auth.Open(t.Context(), filepath.Join(dir, "auth.db"), clk, auth.Config{})
	if err != nil {
		t.Fatalf("opening the sign-in database: %v", err)
	}
	t.Cleanup(func() { signIn.Close() })
	link, _, err := signIn.SetupLink(t.Context())
	if err != nil {
		t.Fatalf("SetupLink: %v", err)
	}
	u, _ := url.Parse(link)
	session, err := signIn.CreateOwner(t.Context(), u.Query().Get("code"), "owner@example.com", "correct horse battery")
	if err != nil {
		t.Fatalf("CreateOwner: %v", err)
	}
	h := New(Deps{Agents: apitest.Agents{}, Registry: reg, Gate: signIn.Gate, Auth: signIn, UI: testUI, Clock: clk})
	return h, reg, session
}

// downloadSuppressions downloads the shared list as the signed-in owner.
func downloadSuppressions(t *testing.T, h http.Handler, session string) string {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/api/suppressions.csv", nil)
	req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: session})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("downloading the list: %d %s, want 200", rec.Code, rec.Body)
	}
	return rec.Body.String()
}

func TestSuppressionsCSVHoldsEverySharedEntryAndNeedsASession(t *testing.T) {
	h, reg, session := newSuppressionFixture(t)
	a, err := reg.CreateAgent(t.Context(), "Agent", "book_calls")
	if err != nil {
		t.Fatalf("registering an agent: %v", err)
	}
	for _, e := range []fleetclient.Suppression{
		{AgentID: a.ID, Kind: "email", Value: "stop@example.com", Reason: "unsubscribe"},
		{AgentID: a.ID, Kind: "domain", Value: "example.org", Reason: "complaint"},
	} {
		if _, err := reg.Suppress(t.Context(), e); err != nil {
			t.Fatalf("Suppress: %v", err)
		}
	}

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/suppressions.csv", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("signed out: %d, want 401", rec.Code)
	}

	req := httptest.NewRequest(http.MethodGet, "/api/suppressions.csv", nil)
	req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: session})
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("signed in: %d %s, want 200", rec.Code, rec.Body)
	}
	for header, want := range map[string]string{"Cache-Control": "no-store",
		"Content-Type":        "text/csv; charset=utf-8",
		"Content-Disposition": `attachment; filename="do-not-contact.csv"`} {
		if got := rec.Header().Get(header); got != want {
			t.Errorf("%s: %q, want %q", header, got, want)
		}
	}
	want := "kind,value,reason,added_at\n" +
		"email,stop@example.com,unsubscribe,2026-12-10T11:44:00Z\n" +
		"domain,example.org,complaint,2026-12-10T11:44:00Z\n"
	if rec.Body.String() != want {
		t.Errorf("body is\n%s\nwant\n%s", rec.Body, want)
	}
}
