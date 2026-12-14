package api

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/api/apitest"
	"github.com/riyanhossain/clientoutreach/internal/notify"
)

// raise stores an alert in agent id and moves the clock on, so each alert is
// newer than the one before.
func (f *fixture) raise(id, title string, leadID int64) {
	f.t.Helper()
	if err := f.svc(id).Notifier.Alert(f.t.Context(), notify.KindNeedsReview, title, "Body of "+title, leadID); err != nil {
		f.t.Fatalf("raising alert %q: %v", title, err)
	}
	f.clk.Advance(time.Minute)
}

// alertsOf answers agent id's alerts.
func (f *fixture) alertsOf(id string) []alertJSON {
	f.t.Helper()
	var got struct {
		Alerts []alertJSON `json:"alerts"`
	}
	f.getJSON("/api/agents/"+id+"/alerts", &got)
	return got.Alerts
}

func TestAlertsListNewestFirstWithReadState(t *testing.T) {
	f := newFixture(t)
	a := f.create("Web clients, Austin")
	lead := f.lead(a.ID, "Brightside Physio")
	f.raise(a.ID, "Mail at hello@example.com matched no lead", 0)
	f.raise(a.ID, "Brightside Physio is a hot lead", lead)
	if err := f.svc(a.ID).Notifier.MarkRead(t.Context(), 1); err != nil {
		t.Fatalf("marking the first alert read: %v", err)
	}

	got := f.alertsOf(a.ID)
	if len(got) != 2 {
		t.Fatalf("GET alerts = %+v, want two", got)
	}
	newest, older := got[0], got[1]
	if newest.Title != "Brightside Physio is a hot lead" || newest.Read || newest.LeadID != lead ||
		newest.Body != "Body of Brightside Physio is a hot lead" || newest.Kind != "needs_review" {
		t.Errorf("newest = %+v, want the unread hot lead with its lead", newest)
	}
	if older.Title != "Mail at hello@example.com matched no lead" || !older.Read || older.LeadID != 0 {
		t.Errorf("older = %+v, want the read mail alert with no lead", older)
	}
	if !newest.At.After(older.At) {
		t.Errorf("newest at %v is not after older at %v", newest.At, older.At)
	}
}

func TestMarkAlertReadDropsItFromNeeds(t *testing.T) {
	f := newFixture(t)
	a := f.create("Web clients, Austin")
	f.raise(a.ID, "Mail at hello@example.com matched no lead", 0)
	if !strings.Contains(f.do(http.MethodGet, "/api/needs", "").Body.String(), "1 alert unread") {
		t.Fatal("Needs you shows no alert before the read, so this check proves nothing")
	}

	for range 2 { // reading an alert already read answers the same
		if rec := f.do(http.MethodPost, "/api/agents/"+a.ID+"/alerts/1/read", ""); rec.Code != http.StatusNoContent {
			t.Fatalf("POST read = %d %s, want 204", rec.Code, rec.Body)
		}
	}

	if body := f.do(http.MethodGet, "/api/needs", "").Body.String(); strings.Contains(body, "alert") {
		t.Errorf("GET /api/needs after the read = %s, want no alert item", body)
	}
}

func TestMarkAlertReadRefusesABadID(t *testing.T) {
	f := newFixture(t)
	a := f.create("Web clients, Austin")
	f.raise(a.ID, "Mail at hello@example.com matched no lead", 0)

	for aid, want := range map[string]int{"x1": http.StatusBadRequest, "1.5": http.StatusBadRequest,
		"99": http.StatusNotFound} {
		if rec := f.do(http.MethodPost, "/api/agents/"+a.ID+"/alerts/"+aid+"/read", ""); rec.Code != want {
			t.Errorf("POST read of alert %s = %d %s, want %d", aid, rec.Code, rec.Body, want)
		}
	}
	if got := f.alertsOf(a.ID); got[0].Read {
		t.Error("a refused read marked the alert read")
	}
}

func TestAlertsAreAgentScoped(t *testing.T) {
	f := newFixture(t)
	a, b := f.create("Web clients, Austin"), f.create("Clients for the pet clinic")
	f.raise(a.ID, "Alert of agent A", 0)
	f.raise(b.ID, "Alert of agent B", 0) // B's alert 1 is its own

	if rec := f.do(http.MethodPost, "/api/agents/"+a.ID+"/alerts/1/read", ""); rec.Code != http.StatusNoContent {
		t.Fatalf("POST read through A = %d %s, want 204", rec.Code, rec.Body)
	}

	if got := f.alertsOf(b.ID); len(got) != 1 || got[0].Read {
		t.Errorf("B's alerts = %+v, want its one alert unread", got)
	}
	apitest.CrossAgent(t, f.h, "/api/agents/{id}/alerts", b.ID, a.ID, "Alert of agent B")
}
