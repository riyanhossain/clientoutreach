package web_test

import (
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/approval"
	"github.com/riyanhossain/clientoutreach/internal/campaign"
	"github.com/riyanhossain/clientoutreach/internal/improve"
	"github.com/riyanhossain/clientoutreach/internal/leads"
	"github.com/riyanhossain/clientoutreach/internal/message"
	"github.com/riyanhossain/clientoutreach/internal/notify"
	"github.com/riyanhossain/clientoutreach/internal/results"
	"github.com/riyanhossain/clientoutreach/internal/web"
)

// found and moved record pipeline actions for a lead id; the actions table
// has no foreign key on lead_id, so funnel tests need no lead rows.
func (f screenFixture) found(t *testing.T, leadID int64, at time.Time) {
	f.record(t, actionlog.Entry{At: at, Type: actionlog.LeadFound, LeadID: leadID})
}

func (f screenFixture) moved(t *testing.T, leadID int64, to string, at time.Time) {
	f.record(t, actionlog.Entry{At: at, Type: actionlog.LeadStageChanged, LeadID: leadID,
		Detail: map[string]any{"from": "found", "to": to, "cause": "test"}})
}

// funnelRow returns the count and conversion shown for a funnel stage.
func funnelRow(t *testing.T, body, label string) (count, conv string) {
	t.Helper()
	m := regexp.MustCompile(`<span>` + label + `</span><span><i class="bar"[^>]*></i></span><span class="n">(\d+)</span><span class="conv">([^<]*)</span>`).
		FindStringSubmatch(body)
	if m == nil {
		t.Fatalf("no funnel row %q in:\n%s", label, body)
	}
	return m[1], m[2]
}

func TestOverviewFunnelCountsStageChangesInPeriod(t *testing.T) {
	f := newScreenFixture(t)
	f.found(t, 1, t0.Add(-40*day)) // before both periods
	f.moved(t, 1, "qualified", t0.Add(-40*day))
	f.found(t, 2, t0.Add(-10*day)) // in 30 days, not in 7
	f.moved(t, 2, "qualified", t0.Add(-10*day))
	f.found(t, 3, t0.Add(-2*day))
	f.found(t, 4, t0.Add(-2*day))
	f.moved(t, 3, "qualified", t0.Add(-day))
	f.moved(t, 3, "qualified", t0.Add(-time.Hour)) // the same lead again counts once
	f.moved(t, 3, "contacted", t0.Add(-time.Hour))

	for _, c := range []struct {
		path                        string
		found, qualified, contacted string
	}{
		{"/?days=30", "3", "2", "1"},
		{"/?days=7", "2", "1", "1"},
		{"/", "3", "2", "1"}, // 30 days unless asked
	} {
		body := f.get(t, c.path)
		for label, want := range map[string]string{"Found": c.found, "Qualified": c.qualified, "Contacted": c.contacted, "Replied": "0"} {
			if got, _ := funnelRow(t, body, label); got != want {
				t.Errorf("GET %s: %s = %s, want %s", c.path, label, got, want)
			}
		}
	}
}

func TestOverviewFunnelLabelsLastStageByGoal(t *testing.T) {
	cases := []struct{ goal, want, not string }{
		{"book_calls", "Call booked", "Signed up"},
		{"get_signups", "Signed up", "Call booked"},
	}
	for _, c := range cases {
		t.Run(c.goal, func(t *testing.T) {
			f := newScreenFixture(t)
			if err := f.settings.SetBot(t.Context(), "Example bot", c.goal); err != nil {
				t.Fatalf("SetBot: %v", err)
			}
			f.found(t, 1, t0.Add(-day))
			f.moved(t, 1, "call_booked", t0.Add(-day))

			body := f.get(t, "/")

			if got, _ := funnelRow(t, body, c.want); got != "1" {
				t.Errorf("%s = %s, want 1", c.want, got)
			}
			if strings.Contains(strings.ToLower(body), strings.ToLower(c.not)) {
				t.Errorf("with goal %s the Overview should never say %q:\n%s", c.goal, c.not, body)
			}
		})
	}
}

func TestOverviewHidesPercentageBelowTwentyLeads(t *testing.T) {
	cases := []struct {
		name             string
		found, qualified int
		want             string
	}{
		{"few", 15, 9, "9 of 15, too few to say"},
		{"enough", 60, 30, "50% of 60 found"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := newScreenFixture(t)
			for id := int64(1); id <= int64(c.found); id++ {
				f.found(t, id, t0.Add(-day))
				if id <= int64(c.qualified) {
					f.moved(t, id, "qualified", t0.Add(-day))
				}
			}
			if _, conv := funnelRow(t, f.get(t, "/"), "Qualified"); conv != c.want {
				t.Errorf("qualified conversion = %q, want %q", conv, c.want)
			}
		})
	}
}

func TestOverviewNeedsYouLinksAndCounts(t *testing.T) {
	f := newScreenFixture(t)
	l := f.addLead(t, leads.NewLead{Name: "Harbour Dental"})
	for i, st := range []string{"pending", "pending", "pending", "approved"} {
		f.exec(t, `INSERT INTO approval_items (kind, lead_id, urgent, status, reject_reason, created_at)
			VALUES ('sequence', ?, ?, ?, '', ?)`, l.ID, i == 0, st, t0.UnixMilli())
	}
	if err := f.notifier.Alert(t.Context(), notify.Kind("hot_lead"), "A lead replied", "", l.ID); err != nil {
		t.Fatalf("alerting: %v", err)
	}
	if err := f.guard.StopChannel(t.Context(), "email", "login prompt"); err != nil { // also alerts
		t.Fatalf("stopping email: %v", err)
	}
	m := f.addMessage(t, message.Message{LeadID: l.ID, Direction: "out", Status: "sending", To: "info@example.com"})
	f.addLedger(t, m, "first_contact", t0.Add(-10*time.Minute), false)

	body := f.get(t, "/")

	approvals := links(t, body, "/approvals")
	for _, want := range []string{"3 drafts to approve", "1 urgent"} {
		if !strings.Contains(approvals, want) {
			t.Errorf("approvals link %q lacks %q", approvals, want)
		}
	}
	if alerts := links(t, body, "/inbox"); !strings.Contains(alerts, "2 unread alerts") {
		t.Errorf("alerts link %q lacks the count", alerts)
	}
	channels := links(t, body, "/channels")
	for _, want := range []string{"1 channel stopped", "login prompt", "1 send to check"} {
		if !strings.Contains(channels, want) {
			t.Errorf("channels links %q lack %q", channels, want)
		}
	}
}

func TestOverviewShowsChannelStatusAndCap(t *testing.T) {
	f := newScreenFixture(t)
	a := f.addLead(t, leads.NewLead{Name: "Harbour Dental"})
	b := f.addLead(t, leads.NewLead{Name: "Mesa Landscaping"})
	f.addMessage(t, message.Message{LeadID: a.ID, Direction: "out", Status: "sent", SentAt: t0.Add(-2 * day)})
	f.addMessage(t, message.Message{LeadID: b.ID, Direction: "out", Status: "sent", SentAt: t0.Add(-2 * day)})
	f.addMessage(t, message.Message{LeadID: a.ID, Direction: "in", Status: "received", Classification: "not_now"})
	f.addMessage(t, message.Message{LeadID: b.ID, Direction: "in", Status: "received", Classification: "interested"})
	for _, s := range []struct {
		at     time.Time
		failed bool
	}{
		{t0.Add(-time.Hour), false},
		{t0.Add(-2 * time.Hour), false},
		{t0.Add(-3 * time.Hour), true}, // a failed send leaves room under the cap
		{t0.Add(-day), false},          // yesterday
	} {
		m := f.addMessage(t, message.Message{LeadID: a.ID, Direction: "out", Status: "approved"})
		f.addLedger(t, m, "first_contact", s.at, s.failed)
	}
	if err := f.guard.StopChannel(t.Context(), "email", "login prompt"); err != nil {
		t.Fatalf("stopping email: %v", err)
	}

	body := f.get(t, "/")

	row := regexp.MustCompile(`(?s)<tr><td class="id">Email</td>.*?</tr>`).FindString(body)
	if row == "" {
		t.Fatalf("no email row in:\n%s", body)
	}
	for _, want := range []string{
		`<td class="num">2</td><td class="num">2</td><td class="num">1</td>`, // contacted, replied, positive
		"Stopped", "login prompt",
		"2 of 5", // no live send yet, so the guard holds email to the ramp's start
	} {
		if !strings.Contains(row, want) {
			t.Errorf("email row lacks %q:\n%s", want, row)
		}
	}
}

func TestOverviewShowsEffectiveCapDuringRamp(t *testing.T) {
	f := newScreenFixture(t)
	if err := f.guard.ResumeChannel(t.Context(), "email"); err != nil {
		t.Fatalf("resuming email: %v", err)
	}
	// Day 7 of the default ramp from 5 to 20 a day over 21 days allows 10.
	if err := f.settings.Set(t.Context(), "ramp_started_at", t0.AddDate(0, 0, -7)); err != nil {
		t.Fatalf("setting ramp start: %v", err)
	}

	row := element(t, f.get(t, "/"), "tr", `<td class="id">Email</td>`)

	if !strings.HasSuffix(row, " 0 of 10") {
		t.Errorf("email row %q, want today's cap of 10 the guard enforces, not the configured 20", row)
	}
}

func TestOverviewShowsModelSpendToday(t *testing.T) {
	f := newScreenFixture(t)
	f.addCall(t, t0.Add(-time.Hour), "draft", "provider/model", 140_000)
	f.addCall(t, t0.Add(-day), "draft", "provider/model", 500_000) // yesterday

	body := f.get(t, "/")

	if !strings.Contains(body, "$0.14<small>of $1.00</small>") {
		t.Errorf("model spend today missing from:\n%s", body)
	}
}

func TestOverviewShowsSuggestionsWaiting(t *testing.T) {
	f := newScreenFixture(t)
	cs := campaign.New(f.db, f.settings, f.leads, f.guard, f.log, f.clk)
	imp := improve.New(f.db, cs, results.New(f.db, f.settings, f.clk), nil, nil, f.settings, f.log, f.clk)
	f.srv = httptest.NewServer(web.New(web.Deps{
		DB: f.db, Settings: f.settings, Log: f.log, Jobs: f.jobs, Clock: f.clk,
		Leads: f.leads, Guard: f.guard, Approvals: approval.New(f.db, f.settings, f.log, f.clk),
		Notifier: f.notifier, Messages: f.messages, Campaigns: cs, Improve: imp,
	}).Handler())
	t.Cleanup(f.srv.Close)

	needsCard := func(body string) string {
		t.Helper()
		at := strings.Index(body, "<h2>Needs you</h2>")
		if at < 0 {
			t.Fatalf("Overview has no Needs you card:\n%s", body)
		}
		start := strings.LastIndex(body[:at], "<section")
		end := strings.Index(body[at:], "</section>")
		return body[start : at+end]
	}

	if card := needsCard(f.get(t, "/")); strings.Contains(card, "suggestion") || strings.Contains(card, "/suggestions") {
		t.Fatalf("empty Overview Needs you should not mention suggestions:\n%s", card)
	}

	var campID, varID int64
	if err := f.db.QueryRowContext(t.Context(), `INSERT INTO campaigns (name, segment, source, source_config_json, channel,
		countries_json, daily_cap, min_score, status, created_at)
		VALUES ('Dentists', 'A', 'manual', '{}', 'email', '[]', 10, 0, 'active', 0) RETURNING id`).Scan(&campID); err != nil {
		t.Fatalf("seeding campaign: %v", err)
	}
	f.exec(t, `INSERT INTO campaign_steps (campaign_id, step_no, offset_days, brief) VALUES (?, 1, 0, 'open'), (?, 2, 3, 'follow up')`, campID, campID)
	if err := f.db.QueryRowContext(t.Context(), `INSERT INTO variants (campaign_id, name, brief, active)
		VALUES (?, 'Angle A', 'current angle', 1) RETURNING id`, campID).Scan(&varID); err != nil {
		t.Fatalf("seeding variant: %v", err)
	}

	sg1, err := imp.Save(t.Context(), improve.Suggestion{
		Kind:       improve.KindTryVariant,
		CampaignID: campID,
		NewName:    "Secret second angle",
		NewBrief:   "Secret angle brief text",
		Evidence: improve.Evidence{
			From: t0.Add(-28 * day), To: t0,
			Arms: []results.Arm{{CampaignID: campID, VariantID: varID, Name: "Angle A", Contacted: 120, Counted: 120, Positive: 6}},
		},
	})
	if err != nil {
		t.Fatalf("saving first suggestion: %v", err)
	}

	body := f.get(t, "/")
	card := needsCard(body)
	if link := links(t, card, "/suggestions"); !strings.Contains(link, "1 suggestion") || strings.Contains(link, "1 suggestions") {
		t.Errorf("1 open suggestion link = %q, want '1 suggestion'", link)
	}
	for _, secret := range []string{"Secret second angle", "Secret angle brief text"} {
		if strings.Contains(body, secret) {
			t.Errorf("Overview leaked suggestion text %q", secret)
		}
	}

	l := f.addLead(t, leads.NewLead{Name: "Harbour Dental"})
	f.exec(t, `INSERT INTO approval_items (kind, lead_id, urgent, status, reject_reason, created_at)
		VALUES ('sequence', ?, 0, 'pending', '', ?)`, l.ID, t0.UnixMilli())
	if err := f.notifier.Alert(t.Context(), notify.Kind("hot_lead"), "A lead replied", "", l.ID); err != nil {
		t.Fatalf("alerting: %v", err)
	}
	sg2, err := imp.Save(t.Context(), improve.Suggestion{
		Kind:       improve.KindRewriteStep,
		CampaignID: campID,
		StepNo:     2,
		NewBrief:   "Secret rewritten step brief",
		Evidence: improve.Evidence{
			From: t0.Add(-28 * day), To: t0,
			Steps: []results.StepEdit{{StepNo: 1, Decided: 30, Edited: 2}, {StepNo: 2, Decided: 30, Edited: 15}},
		},
	})
	if err != nil {
		t.Fatalf("saving second suggestion: %v", err)
	}

	card = needsCard(f.get(t, "/"))
	if link := links(t, card, "/suggestions"); !strings.Contains(link, "2 suggestions") {
		t.Errorf("2 open suggestions link = %q, want '2 suggestions'", link)
	}
	draftsIdx := strings.Index(card, "1 draft to approve")
	alertsIdx := strings.Index(card, "1 unread alert")
	suggestionsIdx := strings.Index(card, "2 suggestions")
	if !(draftsIdx >= 0 && draftsIdx < alertsIdx && alertsIdx < suggestionsIdx) {
		t.Errorf("Overview Needs you order wrong: drafts=%d alerts=%d suggestions=%d\n%s",
			draftsIdx, alertsIdx, suggestionsIdx, card)
	}

	if err := imp.Dismiss(t.Context(), sg1); err != nil {
		t.Fatalf("dismissing sg1: %v", err)
	}
	if err := imp.Dismiss(t.Context(), sg2); err != nil {
		t.Fatalf("dismissing sg2: %v", err)
	}
	if card = needsCard(f.get(t, "/")); strings.Contains(card, "suggestion") || strings.Contains(card, "/suggestions") {
		t.Errorf("after dismissing all suggestions, Overview Needs you still mentions them:\n%s", card)
	}
}
