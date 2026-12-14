package api

import (
	"fmt"
	"net/http"
	"reflect"
	"strconv"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/api/apitest"
	"github.com/riyanhossain/clientoutreach/internal/app"
	"github.com/riyanhossain/clientoutreach/internal/campaign"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

// stepsTestLead enrols a new lead in campaignID and returns the enrolment
// and the lead.
func stepsTestLead(t *testing.T, a *app.App, campaignID, variantID int64, n int) (int64, int64) {
	t.Helper()
	lead := stepsTestExec(t, a, `INSERT INTO leads (kind, name, website, domain, country, city, segment, stage,
		score_reason, source, source_ref, created_at, updated_at) VALUES ('business', ?, '', 'example.com', 'US', '',
		'', 'contacted', '', 'manual', ?, 0, 0)`, fmt.Sprintf("Lead %d", n), strconv.Itoa(n))
	enr := stepsTestExec(t, a, `INSERT INTO enrollments (lead_id, campaign_id, variant_id, status, stop_reason,
		created_at, updated_at) VALUES (?, ?, ?, 'active', '', 0, 0)`, lead, campaignID, variantID)
	return enr, lead
}

// stepsTestMessage stores an outbound send of stepNo when enrollmentID is
// not 0, and otherwise an inbound reply of class.
func stepsTestMessage(t *testing.T, a *app.App, leadID, enrollmentID int64, stepNo int, class string, at time.Time) {
	t.Helper()
	direction, status, enr, step := "in", "received", any(nil), any(nil)
	if enrollmentID != 0 {
		direction, status, enr, step = "out", "sent", enrollmentID, stepNo
	}
	stepsTestExec(t, a, `INSERT INTO messages (lead_id, enrollment_id, channel, direction, step_no, to_addr,
		from_addr, subject, body, status, sent_at, external_id, in_reply_to, prompt_id, prompt_version, model,
		classification, created_at) VALUES (?, ?, 'email', ?, ?, 'lead@example.com', 'me@example.com', '', 'hi', ?,
		?, '', '', '', 0, '', ?, ?)`,
		leadID, enr, direction, step, status, store.Ms(at), class, store.Ms(at))
}

func stepsTestExec(t *testing.T, a *app.App, q string, args ...any) int64 {
	t.Helper()
	res, err := a.Services().DB.ExecContext(t.Context(), q, args...)
	if err != nil {
		t.Fatalf("seeding: %v", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		t.Fatalf("seeding: %v", err)
	}
	return id
}

func TestCampaignJSONCarriesStepResults(t *testing.T) {
	a := campaignTestApp(t, "ag_steps_a")
	c, err := a.Services().Campaigns.Save(t.Context(), campaign.Campaign{
		Name: "Example clinics", Segment: "A", Source: "manual", Channel: "email",
		Countries: []string{"US"}, DailyCap: 5, MinScore: 50, Status: "active",
	}, []campaign.Step{{StepNo: 1, OffsetDays: 0, Brief: "Open"}, {StepNo: 2, OffsetDays: 3, Brief: "Nudge"}},
		[]campaign.Variant{{Name: "A", Active: true}})
	if err != nil {
		t.Fatal(err)
	}
	_, _, variants, err := a.Services().Campaigns.Get(t.Context(), c.ID)
	if err != nil {
		t.Fatal(err)
	}
	// 20 leads get email 1; the first 14 get email 2. Three of the rest
	// answer email 1, and two of the 14 answer email 2, one of them
	// interested.
	t0 := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	for i := range 20 {
		enr, lead := stepsTestLead(t, a, c.ID, variants[0].ID, i)
		stepsTestMessage(t, a, lead, enr, 1, "", t0)
		switch {
		case i < 14:
			stepsTestMessage(t, a, lead, enr, 2, "", t0.AddDate(0, 0, 3))
			if i < 2 {
				stepsTestMessage(t, a, lead, 0, 0, []string{"interested", "question"}[i], t0.AddDate(0, 0, 4))
			}
		case i < 17:
			stepsTestMessage(t, a, lead, 0, 0, "not_now", t0.AddDate(0, 0, 1))
		}
	}
	h := campaignTestHandler(t, apitest.Agents{"ag_steps_a": a})

	rec := campaignRequest(t, h, http.MethodGet, "/api/agents/ag_steps_a/campaigns/"+strconv.FormatInt(c.ID, 10), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET campaign = %d: %s", rec.Code, rec.Body.String())
	}
	type rate struct {
		Count int    `json:"count"`
		Of    int    `json:"of"`
		Words string `json:"words"`
	}
	type step struct {
		StepNo   int  `json:"step_no"`
		Sent     int  `json:"sent"`
		Replies  rate `json:"replies"`
		Positive rate `json:"positive"`
	}
	var body struct {
		StepResults []step `json:"step_results"`
	}
	apitest.JSON(t, rec, &body)
	want := []step{
		{StepNo: 1, Sent: 20, Replies: rate{3, 20, "15 per 100 (likely 5 to 36)"}, Positive: rate{0, 20, "0 per 100 (likely 0 to 16)"}},
		{StepNo: 2, Sent: 14, Replies: rate{2, 14, "2 of 14: too few to say"}, Positive: rate{1, 14, "1 of 14: too few to say"}},
	}
	if !reflect.DeepEqual(body.StepResults, want) {
		t.Fatalf("step_results = %+v\nwant %+v", body.StepResults, want)
	}
}
