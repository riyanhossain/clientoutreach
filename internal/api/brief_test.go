package api

import (
	"net/http"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/settings"
)

func TestBriefSavesOnceAndShowsWhoTheAgentSpeaksAs(t *testing.T) {
	f := newStrategyFixture(t)
	profile := approvalsProfile
	profile.Portfolio = []settings.PortfolioItem{{Title: "A", URL: "https://a.example.com"}, {Title: "B"}}
	profile.PriceRanges = []settings.PriceRange{{Service: "Booking page", From: 900, To: 1800},
		{Service: "Audit", From: 200, To: 400, Currency: "EUR"}}
	if err := f.svc.Settings.SetProfile(t.Context(), profile); err != nil {
		t.Fatalf("SetProfile: %v", err)
	}

	var b briefView
	f.ok(f.do(http.MethodGet, agentA, "/brief", nil), &b)
	if b.Saved || b.Brief != "" {
		t.Errorf("a new agent's brief = %+v, want none saved", b)
	}

	for range 2 {
		f.ok(f.do(http.MethodPut, agentA, "/brief", map[string]string{"brief": "  Booking pages for clinics. \n"}), &b)
	}
	want := briefView{Brief: "Booking pages for clinics.", Saved: true, SpeaksAs: "Sam Example, Example Studio",
		PostalAddress: "1 Example Street, Springfield", BookingURL: "https://book.example.com/call",
		ProofAndPrices: "2 past projects linked; Booking page $900 to $1800, Audit 200 to 400 EUR"}
	if b != want {
		t.Errorf("saved brief = %+v\nwant %+v", b, want)
	}
	es, err := f.svc.Log.List(t.Context(), actionlog.Filter{Types: []string{actionlog.SettingsChanged}, Limit: 10})
	if err != nil {
		t.Fatalf("listing actions: %v", err)
	}
	if len(es) != 1 {
		t.Errorf("saving the same brief twice recorded %d settings_changed actions, want 1", len(es))
	}

	f.errorCode(f.do(http.MethodPut, agentA, "/brief", map[string]any{"brief": 3}), http.StatusBadRequest)
}
