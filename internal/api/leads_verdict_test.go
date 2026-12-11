package api

import (
	"cmp"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/api/apitest"
	"github.com/riyanhossain/clientoutreach/internal/campaign"
	"github.com/riyanhossain/clientoutreach/internal/leads"
	"github.com/riyanhossain/clientoutreach/internal/store"
	"github.com/riyanhossain/clientoutreach/internal/verify"
)

// verdict stores a verification of lead leadID in agent id, as lead.verify
// or the owner would.
func (f *leadsFixture) verdict(id string, leadID int64, verdict, by, reason, sources string, at time.Time) {
	f.t.Helper()
	f.exec(id, `INSERT INTO verifications (lead_id, verdict, decided_by, reason, signals_json, sources_json, model,
		checked_at) VALUES (?, ?, ?, ?, '{}', ?, '', ?)`, leadID, verdict, by, reason, sources, store.Ms(at))
}

// unsureHarbour is a lead of agent id at found that lead.verify was unsure
// about, with an attended address at a domain known to receive mail, scored
// to fit a Segment A campaign in the US.
func (f *leadsFixture) unsureHarbour(id string) leads.Lead {
	f.t.Helper()
	l := f.addLead(id, leads.NewLead{Name: "Harbour Dental Studio", Country: "US", Segment: "A",
		Identities: []leads.Identity{{Channel: "email", Kind: "email", Value: harbourEmail}}})
	f.exec(id, `UPDATE leads SET score = 80 WHERE id = ?`, l.ID)
	f.receivesMail(id, "harbourdental.example", true)
	f.verdict(id, l.ID, "unsure", "agent", "It has no website to read.", `[]`, leadsT0.Add(-time.Hour))
	return l
}

// receivesMail stores DNS's fresh answer for domain in agent id.
func (f *leadsFixture) receivesMail(id, domain string, receives bool) {
	f.t.Helper()
	f.exec(id, `INSERT INTO recipient_domains (domain, receives_mail, checked_at) VALUES (?, ?, ?)`,
		domain, receives, store.Ms(leadsT0))
}

func (f *leadsFixture) decide(id string, leadID int64, body string) *httptest.ResponseRecorder {
	f.t.Helper()
	return f.post(leadsURL(id, fmt.Sprintf("/leads/%d/verdict", leadID)), "application/json", body)
}

func (f *leadsFixture) latest(id string, leadID int64) verify.Verdict {
	f.t.Helper()
	v, ok, err := f.svc(id).Verify.Latest(f.t.Context(), leadID)
	if err != nil || !ok {
		f.t.Fatalf("Latest(%d) = %v, %v; want a verdict", leadID, ok, err)
	}
	return v
}

func (f *leadsFixture) stage(id string, leadID int64) leads.Stage {
	f.t.Helper()
	l, err := f.svc(id).Leads.Get(f.t.Context(), leadID)
	if err != nil {
		f.t.Fatalf("reading lead %d: %v", leadID, err)
	}
	return l.Stage
}

// enrolNow runs agent id's campaign.enroll as its hourly schedule would.
func (f *leadsFixture) enrolNow(id string) {
	f.t.Helper()
	if err := f.svc(id).Campaigns.HandleEnroll(f.t.Context(), json.RawMessage("null")); err != nil {
		f.t.Fatalf("campaign.enroll: %v", err)
	}
}

func TestLeadPageCarriesItsVerdictReasonAndSources(t *testing.T) {
	f := newLeadsFixture(t)
	l := f.addLead(f.a, leads.NewLead{Name: "Harbour Dental Studio", Website: "https://harbourdental.example/"})
	unchecked := f.addLead(f.a, leads.NewLead{Name: "Lakeside Bakery"})
	f.verdict(f.a, l.ID, "verified", "agent", "An older verdict.", `[]`, leadsT0.Add(-48*time.Hour))
	f.verdict(f.a, l.ID, "unsure", "agent", "The site does not name Austin.",
		`[{"title":"Harbour Dental Studio","url":"https://harbourdental.example/"},`+
			`{"title":"Dentists in Austin","url":"https://directory.example/austin"}]`, leadsT0.Add(-time.Hour))

	var d leadDetail
	if rec := f.get(leadsURL(f.a, fmt.Sprintf("/leads/%d", l.ID)), &d); rec.Code != http.StatusOK {
		t.Fatalf("GET lead = %d %s", rec.Code, rec.Body)
	}
	v := d.Verification
	if v == nil || v.Verdict != "unsure" || v.DecidedBy != "agent" || v.Reason != "The site does not name Austin." ||
		!v.CheckedAt.Equal(leadsT0.Add(-time.Hour)) {
		t.Fatalf("verification = %+v, want the newest: unsure by the agent, with its reason and time", v)
	}
	want := []verify.Result{{Title: "Harbour Dental Studio", URL: "https://harbourdental.example/"},
		{Title: "Dentists in Austin", URL: "https://directory.example/austin"}}
	if !slices.Equal(v.Sources, want) {
		t.Errorf("sources = %+v, want %+v", v.Sources, want)
	}

	rec := f.get(leadsURL(f.a, fmt.Sprintf("/leads/%d", unchecked.ID)), nil)
	if !strings.Contains(rec.Body.String(), `"verification":null`) {
		t.Errorf("a lead with no verdict = %s, want \"verification\":null", rec.Body)
	}
}

func TestLeadPageCarriesItsContactReason(t *testing.T) {
	cases := []struct {
		reason, sentence string
		seed             func(f *leadsFixture, leadID int64)
	}{
		{"", "", func(f *leadsFixture, leadID int64) {
			f.address(f.a, leadID, harbourEmail)
			f.receivesMail(f.a, "harbourdental.example", true)
		}},
		{"do_not_contact", "It is on the do-not-contact list.", func(f *leadsFixture, leadID int64) {
			f.address(f.a, leadID, harbourEmail)
			if err := f.svc(f.a).Inbox.StopContact(f.t.Context(), leadID); err != nil {
				f.t.Fatalf("StopContact: %v", err)
			}
		}},
		{"no_address", "It has no email address.", func(*leadsFixture, int64) {}},
		{"unattended_address", "Its only addresses are ones nobody reads, such as noreply@.",
			func(f *leadsFixture, leadID int64) { f.address(f.a, leadID, "noreply@harbourdental.example") }},
		{"no_mail_server", "Its domain has no mail server.", func(f *leadsFixture, leadID int64) {
			f.address(f.a, leadID, harbourEmail)
			f.receivesMail(f.a, "harbourdental.example", false)
		}},
		{"not_checked", "Its domain has not been checked for a mail server yet.",
			func(f *leadsFixture, leadID int64) { f.address(f.a, leadID, harbourEmail) }},
	}
	for _, c := range cases {
		t.Run(cmp.Or(c.reason, "contactable"), func(t *testing.T) {
			f := newLeadsFixture(t)
			l := f.addLead(f.a, leads.NewLead{Name: "Harbour Dental Studio", Country: "US"})
			c.seed(f, l.ID)

			var d leadDetail
			f.get(leadsURL(f.a, fmt.Sprintf("/leads/%d", l.ID)), &d)
			want := contactJSON{Contactable: c.reason == "", Reason: c.reason, Sentence: c.sentence}
			if d.Contact != want {
				t.Errorf("contact = %+v, want %+v", d.Contact, want)
			}
		})
	}
}

// address gives lead leadID of agent id the email identity value, stored
// as it could have been before R9, unattended or not.
func (f *leadsFixture) address(id string, leadID int64, value string) {
	f.t.Helper()
	f.exec(id, `INSERT INTO lead_identities (lead_id, channel, kind, value, normalized, published)
		VALUES (?, 'email', 'email', ?, ?, 1)`, leadID, value, value)
}

func TestOwnersItsRealQualifiesAnUnsureLead(t *testing.T) {
	f := newLeadsFixture(t)
	l := f.unsureHarbour(f.a)
	_, err := f.svc(f.a).Campaigns.Save(t.Context(), campaign.Campaign{Name: "Dentists", Segment: "A",
		Source: "manual", Channel: "email", Countries: []string{"US"}, DailyCap: 20, MinScore: 60,
		Status: "active"}, nil, nil)
	if err != nil {
		t.Fatalf("saving a campaign: %v", err)
	}
	f.enrolNow(f.a)
	if n := f.count(f.a, `SELECT COUNT(*) FROM enrollments WHERE lead_id = ?`, l.ID); n != 0 {
		t.Fatalf("an unsure lead was enrolled %d times, want never", n)
	}

	if rec := f.decide(f.a, l.ID, `{"verdict":"verified","note":"I called them."}`); rec.Code != http.StatusOK {
		t.Fatalf("It's real = %d %s, want 200", rec.Code, rec.Body)
	}

	if v := f.latest(f.a, l.ID); v.Verdict != verify.Verified || v.DecidedBy != "owner" || v.Reason != "I called them." {
		t.Errorf("verdict = %+v, want the owner's verified with the note", v)
	}
	if got := f.stage(f.a, l.ID); got != leads.StageQualified {
		t.Errorf("stage = %s, want qualified", got)
	}
	f.enrolNow(f.a)
	if n := f.count(f.a, `SELECT COUNT(*) FROM enrollments WHERE lead_id = ?`, l.ID); n != 1 {
		t.Errorf("enrolments after the next enrol run = %d, want 1", n)
	}
}

func TestOwnersSkipItDisqualifiesTheLead(t *testing.T) {
	f := newLeadsFixture(t)
	l := f.unsureHarbour(f.a)

	if rec := f.decide(f.a, l.ID, `{"verdict":"reject"}`); rec.Code != http.StatusOK {
		t.Fatalf("Skip it = %d %s, want 200", rec.Code, rec.Body)
	}

	if v := f.latest(f.a, l.ID); v.Verdict != verify.Reject || v.DecidedBy != "owner" || v.Reason != "The owner skipped it." {
		t.Errorf("verdict = %+v, want the owner's reject with the stock reason", v)
	}
	if got := f.stage(f.a, l.ID); got != leads.StageDisqualified {
		t.Errorf("stage = %s, want disqualified", got)
	}
}

func TestOwnersItsRealBringsBackARejectedLead(t *testing.T) {
	f := newLeadsFixture(t)
	l := f.unsureHarbour(f.a)
	f.verdict(f.a, l.ID, "reject", "agent", "The site says it has closed.", `[]`, leadsT0)
	if err := f.svc(f.a).Leads.SetStage(t.Context(), l.ID, leads.StageDisqualified, "verify: closed"); err != nil {
		t.Fatalf("disqualifying: %v", err)
	}

	if rec := f.decide(f.a, l.ID, `{"verdict":"verified","note":""}`); rec.Code != http.StatusOK {
		t.Fatalf("It's real = %d %s, want 200", rec.Code, rec.Body)
	}

	if got := f.stage(f.a, l.ID); got != leads.StageQualified {
		t.Errorf("stage = %s, want qualified again", got)
	}
}

func TestVerdictRouteRefusesAnUnknownVerdict(t *testing.T) {
	f := newLeadsFixture(t)
	l := f.unsureHarbour(f.a)

	for _, body := range []string{`{"verdict":"unsure"}`, `{"verdict":"Verified"}`, `{"verdict":""}`, `{}`} {
		rec := f.decide(f.a, l.ID, body)
		var e errorBody
		if rec.Code != http.StatusUnprocessableEntity {
			t.Errorf("%s = %d %s, want 422", body, rec.Code, rec.Body)
		} else if apitest.JSON(t, rec, &e); e.Error.Fields["verdict"] == "" {
			t.Errorf("%s fields = %v, want a message for verdict", body, e.Error.Fields)
		}
	}
	if n := f.count(f.a, `SELECT COUNT(*) FROM verifications WHERE lead_id = ?`, l.ID); n != 1 {
		t.Errorf("verifications = %d after refused verdicts, want the agent's 1", n)
	}
	if rec := f.decide(f.a, 999, `{"verdict":"verified"}`); rec.Code != http.StatusNotFound {
		t.Errorf("a verdict on a missing lead = %d, want 404", rec.Code)
	}
	if rec := f.post(leadsURL(f.a, "/leads/x1/verdict"), "application/json", `{"verdict":"verified"}`); rec.Code != http.StatusNotFound {
		t.Errorf("a verdict on lead x1 = %d, want 404", rec.Code)
	}
}

func TestVerdictsStayInTheirAgent(t *testing.T) {
	f := newLeadsFixture(t)
	l := f.unsureHarbour(f.a)
	other := f.addLead(f.b, leads.NewLead{Name: "Lakeside Bakery"}) // B's lead with the same ID is its own
	if other.ID != l.ID {
		t.Fatalf("B's lead is %d, want the same ID as A's %d", other.ID, l.ID)
	}

	apitest.CrossAgent(t, f.h, fmt.Sprintf("/api/agents/{id}/leads/%d", l.ID), f.a, f.b, "It has no website to read.")
	if rec := f.decide(f.b, l.ID, `{"verdict":"verified"}`); rec.Code != http.StatusOK {
		t.Fatalf("B's verdict on its own lead = %d %s", rec.Code, rec.Body)
	}

	if v := f.latest(f.a, l.ID); v.DecidedBy != "agent" || v.Verdict != verify.Unsure {
		t.Errorf("A's verdict = %+v after B's decision, want the agent's unsure", v)
	}
	if got := f.stage(f.a, l.ID); got != leads.StageFound {
		t.Errorf("A's lead is %s after B's decision, want found", got)
	}
	if v := f.latest(f.b, other.ID); v.DecidedBy != "owner" {
		t.Errorf("B's verdict = %+v, want the owner's", v)
	}
}
