package api

import (
	"net/http"
	"slices"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/api/apitest"
	"github.com/riyanhossain/clientoutreach/internal/leads"
	"github.com/riyanhossain/clientoutreach/internal/notify"
	"github.com/riyanhossain/clientoutreach/internal/safety"
)

// ownerAlertAddress is the owner's own address for alert emails.
const ownerAlertAddress = "owner-alerts@example.net"

// putAlertEmail saves address as agent id's alert address and returns the
// answer.
func (f *channelsFixture) putAlertEmail(id, address string) (int, map[string]string) {
	f.t.Helper()
	rec := f.do(http.MethodPut, id, "/system/alerts", map[string]any{"alert_email": address})
	var body struct {
		Error struct {
			Fields map[string]string `json:"fields"`
		} `json:"error"`
	}
	apitest.JSON(f.t, rec, &body)
	return rec.Code, body.Error.Fields
}

// alertEmail is agent id's saved alert address, as the screen reads it.
func (f *channelsFixture) alertEmail(id string) string {
	f.t.Helper()
	var v struct {
		AlertEmail string `json:"alert_email"`
	}
	f.get(id, "/system/alerts", &v)
	return v.AlertEmail
}

func TestAlertAddressThatBelongsToALeadIsRefused(t *testing.T) {
	f := newChannelsFixture(t)
	svc := f.svc(f.a)
	_, _, err := svc.Leads.Upsert(t.Context(), leads.NewLead{Kind: "business", Name: "Smile Dental",
		Website: "https://smile.example.com", Country: "US", Segment: "A", Source: "manual", SourceRef: "smile",
		Identities: []leads.Identity{{Channel: "email", Kind: "email", Value: "hello@smile.example.com"}}})
	if err != nil {
		t.Fatalf("adding a lead: %v", err)
	}
	err = svc.Guard.Suppress(t.Context(), safety.Suppression{Kind: "email", Value: "gone@example.org", Reason: "manual"})
	if err != nil {
		t.Fatalf("suppressing an address: %v", err)
	}

	for _, address := range []string{"hello@smile.example.com", "owner@smile.example.com", "gone@example.org",
		"Owner <me@example.org>", "not an address"} {
		code, fields := f.putAlertEmail(f.a, address)
		if code != http.StatusUnprocessableEntity || fields["alert_email"] == "" {
			t.Errorf("saving %q = %d %v, want 422 with a field error", address, code, fields)
		}
	}

	if got := f.alertEmail(f.a); got != "" {
		t.Errorf("the alert address is %q after refusals, want none", got)
	}
	if code, _ := f.putAlertEmail(f.a, ownerAlertAddress); code != http.StatusOK {
		t.Fatalf("saving the owner's own address = %d, want 200", code)
	}
	if code, _ := f.putAlertEmail(f.a, ""); code != http.StatusOK || f.alertEmail(f.a) != "" {
		t.Errorf("clearing the address = %d and left %q, want it cleared", code, f.alertEmail(f.a))
	}
}

func TestTestAlertRaisesOneAlertAndRunsTheJob(t *testing.T) {
	f := newChannelsFixture(t)
	if rec := f.do(http.MethodPost, f.a, "/system/alerts/test", nil); rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("a test with no address = %d, want 422", rec.Code)
	}
	f.addMailbox(f.a, "outreach@example.org")
	if err := f.svc(f.a).Guard.ResumeChannel(t.Context(), "email"); err != nil {
		t.Fatalf("turning email on: %v", err)
	}
	f.putAlertEmail(f.a, ownerAlertAddress)

	rec := f.do(http.MethodPost, f.a, "/system/alerts/test", nil)

	var res struct {
		Sent bool `json:"sent"`
	}
	if apitest.JSON(t, rec, &res); rec.Code != http.StatusOK || !res.Sent {
		t.Fatalf("POST /system/alerts/test = %d %s, want 200 and sent", rec.Code, rec.Body)
	}
	alerts, err := f.svc(f.a).Notifier.List(t.Context(), true)
	if err != nil {
		t.Fatalf("listing alerts: %v", err)
	}
	if i := slices.IndexFunc(alerts, func(a notify.Alert) bool { return a.Title == "Test alert" }); i < 0 {
		t.Errorf("unread alerts are %+v, want a Test alert", alerts)
	}
	sent := f.mail.Sent()
	if len(sent) != 1 || !slices.Equal(sent[0].To, []string{ownerAlertAddress}) {
		t.Errorf("the server received %+v, want one alert email to the owner", sent)
	}
}

func TestAlertRoutesKeepAgentsApart(t *testing.T) {
	f := newChannelsFixture(t)
	f.addMailbox(f.a, "outreach@example.org")
	if err := f.svc(f.a).Guard.ResumeChannel(t.Context(), "email"); err != nil {
		t.Fatalf("turning email on: %v", err)
	}
	f.putAlertEmail(f.a, ownerAlertAddress)

	apitest.CrossAgent(t, f.h, "/api/agents/{id}/system/alerts", f.a, f.b, ownerAlertAddress)
	if code, _ := f.putAlertEmail(f.b, "other-owner@example.net"); code != http.StatusOK || f.alertEmail(f.a) != ownerAlertAddress {
		t.Errorf("saving B's address = %d and left A's as %q, want A's unchanged", code, f.alertEmail(f.a))
	}
	if rec := f.do(http.MethodPost, f.b, "/system/alerts/test", nil); rec.Code != http.StatusOK {
		t.Fatalf("B's test = %d %s, want 200", rec.Code, rec.Body)
	}
	if n := len(f.mail.Sent()); n != 0 {
		t.Errorf("B's test sent %d messages, want none: B has no mailbox, and A's is not B's", n)
	}
	alerts, err := f.svc(f.a).Notifier.List(t.Context(), true)
	if err != nil {
		t.Fatalf("listing alerts: %v", err)
	}
	if slices.ContainsFunc(alerts, func(a notify.Alert) bool { return a.Title == "Test alert" }) {
		t.Error("B's test raised an alert on A")
	}
}
