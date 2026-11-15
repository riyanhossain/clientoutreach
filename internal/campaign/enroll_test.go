package campaign_test

import (
	"encoding/json"
	"fmt"
	"strconv"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/campaign"
	"github.com/riyanhossain/clientoutreach/internal/message"
	"github.com/riyanhossain/clientoutreach/internal/safety"
)

func TestEnrollSelectsOnlyEligibleLeads(t *testing.T) {
	e := newEnv(t)
	c := e.campaign(t, validCampaign("Dentists"))
	other := validCampaign("Elsewhere")
	other.Status = "draft"
	elsewhere := e.campaign(t, other)

	e.lead(t, leadSpec{name: "pass"})
	e.lead(t, leadSpec{name: "found", stage: "found"})
	e.lead(t, leadSpec{name: "segment", segment: "B"})
	e.lead(t, leadSpec{name: "country", country: "AU"})
	e.lead(t, leadSpec{name: "score", score: 59})
	enrolled := e.lead(t, leadSpec{name: "enrolled"})
	if _, err := e.svc.Enroll(t.Context(), enrolled, elsewhere.ID); err != nil {
		t.Fatalf("enrolling elsewhere: %v", err)
	}
	e.lead(t, leadSpec{name: "noemail", noEmail: true})
	e.lead(t, leadSpec{name: "suppressed"})
	if err := e.guard.Suppress(t.Context(), safety.Suppression{Kind: "email", Value: emailOf("suppressed"), Reason: "stop"}); err != nil {
		t.Fatalf("suppressing: %v", err)
	}
	e.lead(t, leadSpec{name: "modeoff", country: "GB"})

	e.runEnroll(t)

	if got := e.enrolledNames(t, c.ID); !sameStrings(got, []string{"pass"}) {
		t.Fatalf("enrolled = %v, want only [pass]", got)
	}
}

func TestEnrollRespectsDailyCapAndBacklogLimit(t *testing.T) {
	e := newEnv(t)
	spec := validCampaign("Dentists")
	spec.DailyCap = 2
	c := e.campaign(t, spec)
	for i := range 10 {
		e.lead(t, leadSpec{name: fmt.Sprintf("lead%d", i)})
	}
	enrolled := func() int { return len(e.enrolledNames(t, c.ID)) }

	e.runEnroll(t)
	e.runEnroll(t)
	if n := enrolled(); n != 2 {
		t.Fatalf("after two runs on day 1: %d enrolled, want the daily cap of 2", n)
	}

	e.clock.Advance(24 * time.Hour)
	e.runEnroll(t)
	if n := enrolled(); n != 4 {
		t.Fatalf("day 2: %d enrolled, want 4", n)
	}

	e.clock.Advance(24 * time.Hour)
	e.runEnroll(t)
	if n := enrolled(); n != 4 {
		t.Fatalf("day 3 with 4 awaiting drafting or approval: %d enrolled, want none added", n)
	}

	e.exec(t, `UPDATE enrollments SET status = 'active' WHERE id = (SELECT MIN(id) FROM enrollments)`)
	e.clock.Advance(24 * time.Hour)
	e.runEnroll(t)
	if n := enrolled(); n != 5 {
		t.Fatalf("day 4 with a backlog of 3: %d enrolled, want 5", n)
	}
}

func TestEnrollHighestScoreFirst(t *testing.T) {
	e := newEnv(t)
	spec := validCampaign("Dentists")
	spec.DailyCap = 2
	c := e.campaign(t, spec)
	// Inserted so that neither newest nor oldest first gives the right answer.
	e.lead(t, leadSpec{name: "seventy", score: 70})
	e.lead(t, leadSpec{name: "ninetyfive", score: 95})
	e.lead(t, leadSpec{name: "eightyfive", score: 85})
	e.lead(t, leadSpec{name: "sixty", score: 60})

	e.runEnroll(t)

	if got := e.enrolledNames(t, c.ID); !sameStrings(got, []string{"ninetyfive", "eightyfive"}) {
		t.Fatalf("enrolled = %v, want [ninetyfive eightyfive]", got)
	}
}

func TestEnrollAssignsVariantsAcrossActiveOnes(t *testing.T) {
	choices := func() []string {
		e := newEnv(t)
		c, err := e.svc.Save(t.Context(), validCampaign("Dentists"), nil, []campaign.Variant{
			{Name: "a", Active: true}, {Name: "b", Active: true}, {Name: "off", Active: false}})
		if err != nil {
			t.Fatalf("Save: %v", err)
		}
		_, _, variants, err := e.svc.Get(t.Context(), c.ID)
		if err != nil {
			t.Fatalf("Get: %v", err)
		}
		names := map[int64]string{}
		for _, v := range variants {
			names[v.ID] = v.Name
		}
		var got []string
		for i := range 20 {
			en, err := e.svc.Enroll(t.Context(), e.lead(t, leadSpec{name: "lead" + strconv.Itoa(i)}), c.ID)
			if err != nil {
				t.Fatalf("Enroll: %v", err)
			}
			got = append(got, names[en.VariantID])
		}
		return got
	}

	first := choices()
	seen := map[string]int{}
	for _, n := range first {
		seen[n]++
	}
	if seen["a"] == 0 || seen["b"] == 0 || seen["off"] != 0 {
		t.Fatalf("variant counts = %v, want both active ones and never the inactive one", seen)
	}
	if again := choices(); !sameStrings(again, first) {
		t.Fatalf("same seed gave %v then %v, want the same choices", first, again)
	}
}

func TestEnrollCreatesEnrollmentActionAndDraftJobAtomically(t *testing.T) {
	e := newEnv(t)
	c := e.campaign(t, validCampaign("Dentists"))
	leadID := e.lead(t, leadSpec{name: "pass"})

	en, err := e.svc.Enroll(t.Context(), leadID, c.ID)
	if err != nil {
		t.Fatalf("Enroll: %v", err)
	}
	got, err := e.svc.Enrollment(t.Context(), en.ID)
	if err != nil {
		t.Fatalf("Enrollment: %v", err)
	}
	if got != en || got.Status != "drafting" || got.LeadID != leadID || got.CampaignID != c.ID || got.VariantID == 0 {
		t.Fatalf("Enrollment = %+v, returned %+v; want a drafting enrolment of the lead", got, en)
	}
	actions, err := e.log.List(t.Context(), actionlog.Filter{Types: []string{actionlog.EnrollmentCreated}})
	if err != nil {
		t.Fatalf("listing actions: %v", err)
	}
	if len(actions) != 1 || actions[0].LeadID != leadID || actions[0].CampaignID != c.ID || actions[0].VariantID != en.VariantID {
		t.Fatalf("enrollment.created actions = %+v, want one for the enrolment", actions)
	}
	var payload string
	err = e.db.QueryRowContext(t.Context(), `SELECT payload_json FROM jobs WHERE kind = 'draft.sequence' AND dedupe_key = ?`,
		"draft:"+strconv.FormatInt(en.ID, 10)).Scan(&payload)
	if err != nil {
		t.Fatalf("finding the draft.sequence job: %v", err)
	}
	var p struct {
		EnrollmentID int64 `json:"enrollment_id"`
	}
	if err := json.Unmarshal([]byte(payload), &p); err != nil || p.EnrollmentID != en.ID {
		t.Fatalf("draft.sequence payload = %s, want enrollment_id %d", payload, en.ID)
	}

	// A failure at the last step, enqueueing the job, must leave nothing behind.
	e.exec(t, `CREATE TRIGGER no_jobs BEFORE INSERT ON jobs BEGIN SELECT RAISE(ABORT, 'jobs refused'); END`)
	second := e.lead(t, leadSpec{name: "second"})
	if _, err := e.svc.Enroll(t.Context(), second, c.ID); err == nil {
		t.Fatal("Enroll succeeded with the jobs insert refused")
	}
	if n := e.count(t, `SELECT COUNT(*) FROM enrollments WHERE lead_id = ?`, second); n != 0 {
		t.Fatalf("enrolments of the failed lead = %d, want 0", n)
	}
	if n := e.count(t, `SELECT COUNT(*) FROM actions WHERE type = 'enrollment.created' AND lead_id = ?`, second); n != 0 {
		t.Fatalf("enrollment.created actions of the failed lead = %d, want 0", n)
	}
}

func TestEnrollRefusesLeadEnrolledInAnyCampaign(t *testing.T) {
	e := newEnv(t)
	first := e.campaign(t, validCampaign("First"))
	second := e.campaign(t, validCampaign("Second"))
	leadID := e.lead(t, leadSpec{name: "pass"})
	if _, err := e.svc.Enroll(t.Context(), leadID, first.ID); err != nil {
		t.Fatalf("first Enroll: %v", err)
	}

	if _, err := e.svc.Enroll(t.Context(), leadID, second.ID); err == nil {
		t.Fatal("second Enroll succeeded, want an error: a lead joins one campaign, ever")
	}
}

func TestStuckDraftIsReEnqueued(t *testing.T) {
	e := newEnv(t)
	c := e.campaign(t, validCampaign("Dentists"))
	en, err := e.svc.Enroll(t.Context(), e.lead(t, leadSpec{name: "pass"}), c.ID)
	if err != nil {
		t.Fatalf("Enroll: %v", err)
	}
	// The draft job ran out of attempts without moving the enrolment on.
	e.exec(t, `UPDATE jobs SET status = 'dead', dedupe_key = NULL WHERE kind = 'draft.sequence'`)
	queued := func() int {
		return e.count(t, `SELECT COUNT(*) FROM jobs WHERE kind = 'draft.sequence' AND status = 'queued' AND dedupe_key = ?`,
			"draft:"+strconv.FormatInt(en.ID, 10))
	}

	e.clock.Advance(59 * time.Minute)
	e.runEnroll(t)
	if n := queued(); n != 0 {
		t.Fatalf("after 59 minutes: %d draft jobs queued, want 0", n)
	}

	e.clock.Advance(2 * time.Minute)
	e.runEnroll(t)
	e.runEnroll(t)
	if n := queued(); n != 1 {
		t.Fatalf("after 61 minutes: %d draft jobs queued, want 1", n)
	}
}

func TestStopCancelsUnsentMessagesAndIsIdempotent(t *testing.T) {
	e := newEnv(t)
	c := e.campaign(t, validCampaign("Dentists"))
	leadID := e.lead(t, leadSpec{name: "pass"})
	en, err := e.svc.Enroll(t.Context(), leadID, c.ID)
	if err != nil {
		t.Fatalf("Enroll: %v", err)
	}
	ids := map[string]int64{}
	for i, status := range []string{"draft", "approved", "scheduled", "sent", "rejected"} {
		id, err := e.messages.Insert(t.Context(), message.Message{LeadID: leadID, EnrollmentID: en.ID, Channel: "email",
			Direction: "out", StepNo: i + 1, To: emailOf("pass"), Status: status})
		if err != nil {
			t.Fatalf("inserting %s message: %v", status, err)
		}
		ids[status] = id
	}

	if err := e.svc.Stop(t.Context(), en.ID, "replied"); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	if err := e.svc.Stop(t.Context(), en.ID, "manual"); err != nil {
		t.Fatalf("second Stop: %v", err)
	}

	got, err := e.svc.Enrollment(t.Context(), en.ID)
	if err != nil {
		t.Fatalf("Enrollment: %v", err)
	}
	if got.Status != "stopped" || got.StopReason != "replied" {
		t.Fatalf("enrolment = %+v, want stopped with the first reason", got)
	}
	want := map[string]string{"draft": "cancelled", "approved": "cancelled", "scheduled": "cancelled",
		"sent": "sent", "rejected": "rejected"}
	for before, after := range want {
		m, err := e.messages.Get(t.Context(), ids[before])
		if err != nil {
			t.Fatalf("Get message: %v", err)
		}
		if m.Status != after {
			t.Errorf("%s message is %s, want %s", before, m.Status, after)
		}
	}
	actions, err := e.log.List(t.Context(), actionlog.Filter{Types: []string{actionlog.EnrollmentStopped}})
	if err != nil {
		t.Fatalf("listing actions: %v", err)
	}
	if len(actions) != 1 || actions[0].Reason != "replied" || actions[0].LeadID != leadID {
		t.Fatalf("enrollment.stopped actions = %+v, want one with reason replied", actions)
	}
}

func TestStopLeavesCompletedEnrollmentAlone(t *testing.T) {
	e := newEnv(t)
	c := e.campaign(t, validCampaign("Dentists"))
	en, err := e.svc.Enroll(t.Context(), e.lead(t, leadSpec{name: "pass"}), c.ID)
	if err != nil {
		t.Fatalf("Enroll: %v", err)
	}
	e.exec(t, `UPDATE enrollments SET status = 'completed' WHERE id = ?`, en.ID)

	if err := e.svc.Stop(t.Context(), en.ID, "replied"); err != nil {
		t.Fatalf("Stop: %v", err)
	}

	if got, err := e.svc.Enrollment(t.Context(), en.ID); err != nil || got.Status != "completed" {
		t.Fatalf("enrolment = %+v, %v; want still completed", got, err)
	}
}

func TestStopForLeadStopsItsEnrollment(t *testing.T) {
	e := newEnv(t)
	c := e.campaign(t, validCampaign("Dentists"))
	leadID := e.lead(t, leadSpec{name: "pass"})
	en, err := e.svc.Enroll(t.Context(), leadID, c.ID)
	if err != nil {
		t.Fatalf("Enroll: %v", err)
	}

	if err := e.svc.StopForLead(t.Context(), leadID, "bounced"); err != nil {
		t.Fatalf("StopForLead: %v", err)
	}
	if err := e.svc.StopForLead(t.Context(), e.lead(t, leadSpec{name: "never"}), "replied"); err != nil {
		t.Fatalf("StopForLead of a lead with no enrolment: %v", err)
	}

	got, err := e.svc.Enrollment(t.Context(), en.ID)
	if err != nil || got.Status != "stopped" || got.StopReason != "bounced" {
		t.Fatalf("enrolment = %+v, %v; want stopped for bounced", got, err)
	}
	counts, err := e.svc.Counts(t.Context(), c.ID)
	if err != nil || counts["stopped"] != 1 || len(counts) != 1 {
		t.Fatalf("Counts = %v, %v; want {stopped: 1}", counts, err)
	}
}
