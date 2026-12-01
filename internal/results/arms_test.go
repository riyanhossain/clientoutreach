package results_test

import (
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/results"
)

func (f *fixture) arms(campaignID int64, variantIDs []int64, from, to time.Time) []results.Arm {
	f.t.Helper()
	arms, err := f.svc.Arms(f.t.Context(), campaignID, variantIDs, from, to)
	if err != nil {
		f.t.Fatalf("Arms: %v", err)
	}
	return arms
}

func TestOnlySettledContactsAreCounted(t *testing.T) {
	f := newFixture(t)
	c := f.campaign("Cafés")
	v := f.variant(c, "A")
	f.contacted(c, v, 15)
	f.contacted(c, v, 13)
	f.enrol(c, v, daysAgo(20)) // never contacted
	// The first contact is the earliest send, so a later follow-up does not
	// make this one unsettled.
	enr, lead := f.enrol(c, v, daysAgo(30))
	f.sent(enr, lead, daysAgo(2))
	f.sent(enr, lead, daysAgo(20))

	a := f.arms(c, []int64{v}, time.Time{}, time.Time{})[0]
	if a.Enrolled != 4 || a.Contacted != 3 || a.Counted != 2 {
		t.Fatalf("enrolled %d, contacted %d, counted %d; want 4, 3, 2", a.Enrolled, a.Contacted, a.Counted)
	}
}

func TestAutoRepliesBouncesAndSpamAreNotReplies(t *testing.T) {
	f := newFixture(t)
	c := f.campaign("Cafés")
	v := f.variant(c, "A")
	for _, class := range []string{"out_of_office", "bounce", "spam", "question", "stop"} {
		f.inbound(f.contacted(c, v, 20), class, daysAgo(19))
	}
	// A reply to a lead who is not yet counted is not counted either.
	f.inbound(f.contacted(c, v, 5), "interested", daysAgo(4))

	a := f.arms(c, []int64{v}, time.Time{}, time.Time{})[0]
	if a.Counted != 5 || a.Replied != 2 || a.Stops != 1 || a.Positive != 0 {
		t.Fatalf("counted %d, replied %d, stops %d, positive %d; want 5, 2, 1, 0",
			a.Counted, a.Replied, a.Stops, a.Positive)
	}
}

func TestPositiveIncludesStagesMarkedByHand(t *testing.T) {
	f := newFixture(t)
	c := f.campaign("Cafés")
	v := f.variant(c, "A")
	f.inbound(f.contacted(c, v, 20), "interested", daysAgo(18))
	for _, stage := range []string{"positive", "call_booked", "won", "lost"} {
		lead := f.contacted(c, v, 20)
		f.exec(`UPDATE leads SET stage = ? WHERE id = ?`, stage, lead)
	}
	f.inbound(f.contacted(c, v, 20), "not_interested", daysAgo(18))

	a := f.arms(c, []int64{v}, time.Time{}, time.Time{})[0]
	if a.Positive != 4 || a.Replied != 2 {
		t.Fatalf("positive %d, replied %d; want 4, 2", a.Positive, a.Replied)
	}
}

func TestArmsCountOnlyLeadsEnrolledInTheWindow(t *testing.T) {
	f := newFixture(t)
	c := f.campaign("Cafés")
	a, b := f.variant(c, "A"), f.variant(c, "B")
	from, to := daysAgo(60), daysAgo(30)
	f.enrol(c, a, daysAgo(61))
	f.enrol(c, a, from)
	f.enrol(c, b, daysAgo(45))
	f.enrol(c, b, daysAgo(31))
	f.enrol(c, b, to)

	arms := f.arms(c, []int64{b, a}, from, to)
	if len(arms) != 2 || arms[0].Name != "B" || arms[1].Name != "A" {
		t.Fatalf("arms = %+v, want B then A", arms)
	}
	if arms[0].Enrolled != 2 || arms[1].Enrolled != 1 || arms[0].VariantID != b || arms[0].CampaignID != c {
		t.Fatalf("arms = %+v, want B with 2 enrolled and A with 1", arms)
	}
}

func TestCostCountsOnlyTheArmsLeads(t *testing.T) {
	f := newFixture(t)
	c := f.campaign("Cafés")
	a, b := f.variant(c, "A"), f.variant(c, "B")
	_, leadA := f.enrol(c, a, daysAgo(3))
	_, leadB := f.enrol(c, b, daysAgo(3))
	for _, call := range []struct {
		lead any
		cost int64
	}{{leadA, 300}, {leadA, 20}, {leadB, 5000}, {nil, 7000}} {
		f.exec(`INSERT INTO llm_calls (at, task, model, prompt_id, prompt_version, input_tokens, output_tokens,
			cost_micros, duration_ms, lead_id, status, error) VALUES (0, 'draft', 'm', 'p', 1, 0, 0, ?, 0, ?, 'ok', '')`,
			call.cost, call.lead)
	}

	arms := f.arms(c, []int64{a, b}, time.Time{}, time.Time{})
	if arms[0].CostMicros != 320 || arms[1].CostMicros != 5000 {
		t.Fatalf("costs %d and %d, want 320 and 5000", arms[0].CostMicros, arms[1].CostMicros)
	}
}

func TestCampaignsGivesEachCampaignItsLeads(t *testing.T) {
	f := newFixture(t)
	c1, c2 := f.campaign("Cafés"), f.campaign("Dentists")
	v1, v2 := f.variant(c1, "A"), f.variant(c2, "A")
	f.contacted(c1, v1, 20)
	f.contacted(c1, v1, 20)
	f.contacted(c2, v2, 20)

	got, err := f.svc.Campaigns(t.Context(), time.Time{}, time.Time{})
	if err != nil {
		t.Fatalf("Campaigns: %v", err)
	}
	if len(got) != 2 || got[0].Name != "Cafés" || got[0].Counted != 2 || got[0].VariantID != 0 ||
		got[1].Name != "Dentists" || got[1].Counted != 1 {
		t.Fatalf("campaigns = %+v, want Cafés with 2 counted and Dentists with 1", got)
	}
}

func TestActivityCountsWhatHappenedInTheWindow(t *testing.T) {
	f := newFixture(t)
	c := f.campaign("Cafés")
	v := f.variant(c, "A")
	from, to := daysAgo(7), now
	f.inbound(f.contacted(c, v, 10), "interested", daysAgo(3)) // contacted before, replied in the window
	f.inbound(f.contacted(c, v, 5), "stop", daysAgo(4))
	f.inbound(f.contacted(c, v, 2), "bounce", daysAgo(1))
	booked := f.contacted(c, v, 20)
	f.inbound(booked, "question", daysAgo(9)) // replied before the window
	f.action(daysAgo(2), "lead.stage_changed", c, booked, "success", "", `{"from":"replied","to":"call_booked"}`)

	got, err := f.svc.Activity(t.Context(), from, to)
	if err != nil {
		t.Fatalf("Activity: %v", err)
	}
	want := results.Activity{CampaignID: c, FirstContacts: 2, Replies: 2, Positive: 2, Stops: 1}
	if len(got) != 1 || got[0] != want {
		t.Fatalf("activity = %+v, want %+v", got, want)
	}
}
