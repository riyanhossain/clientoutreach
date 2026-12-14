package api

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/leads"
	"github.com/riyanhossain/clientoutreach/internal/message"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

// stageSequence enrols lead in a campaign of agent A whose email 1 is sent
// and emails 2 and 3 are scheduled, and returns the enrolment and the three
// message IDs.
func stageSequence(f *leadsFixture, l leads.Lead) (int64, []int64) {
	f.t.Helper()
	insert := func(query string, args ...any) int64 {
		res, err := f.svc(f.a).DB.ExecContext(f.t.Context(), query, args...)
		if err != nil {
			f.t.Fatalf("exec %q: %v", query, err)
		}
		id, err := res.LastInsertId()
		if err != nil {
			f.t.Fatalf("last insert id: %v", err)
		}
		return id
	}
	now := store.Ms(f.clk.Now())
	campaignID := insert(`INSERT INTO campaigns (name, segment, source, source_config_json, channel,
		countries_json, daily_cap, min_score, status, created_at)
		VALUES (?, 'A', 'osm', '{}', 'email', '["US"]', 20, 50, 'active', ?)`, "Clinics for "+l.Name, now)
	variantID := insert(`INSERT INTO variants (campaign_id, name, brief, active) VALUES (?, 'A', 'Brief.', 1)`, campaignID)
	enrollmentID := insert(`INSERT INTO enrollments (lead_id, campaign_id, variant_id, status, stop_reason,
		created_at, updated_at) VALUES (?, ?, ?, 'active', '', ?, ?)`, l.ID, campaignID, variantID, now, now)
	var ids []int64
	for step, status := range []string{message.StatusSent, message.StatusScheduled, message.StatusScheduled} {
		ids = append(ids, f.addMessage(f.a, message.Message{LeadID: l.ID, EnrollmentID: enrollmentID,
			Direction: message.DirectionOut, StepNo: step + 1, To: "info@example.com", From: "sam@example.com",
			Subject: fmt.Sprintf("Step %d", step+1), Body: "Hello.", Status: status}))
	}
	return enrollmentID, ids
}

// stageMove posts the owner's move of lead l to stage to, in agent A.
func stageMove(f *leadsFixture, l leads.Lead, to leads.Stage) {
	f.t.Helper()
	rec := f.post(leadsURL(f.a, fmt.Sprintf("/leads/%d/stage", l.ID)), "application/json", `{"to":"`+string(to)+`"}`)
	if rec.Code != http.StatusOK {
		f.t.Fatalf("moving to %s = %d %s, want 200", to, rec.Code, rec.Body)
	}
}

// stageStatuses is the status of each message in ids.
func stageStatuses(f *leadsFixture, ids []int64) []string {
	f.t.Helper()
	var got []string
	for _, id := range ids {
		m, err := f.svc(f.a).Messages.Get(f.t.Context(), id)
		if err != nil {
			f.t.Fatalf("getting message %d: %v", id, err)
		}
		got = append(got, m.Status)
	}
	return got
}

// stageStops is the enrollment.stopped entries recorded for lead l.
func stageStops(f *leadsFixture, l leads.Lead) []actionlog.Entry {
	f.t.Helper()
	es, err := f.svc(f.a).Log.List(f.t.Context(), actionlog.Filter{Types: []string{actionlog.EnrollmentStopped}, LeadID: l.ID})
	if err != nil {
		f.t.Fatalf("listing stops: %v", err)
	}
	return es
}

// stageStoppedByOwner checks the follow-ups of lead l were cancelled by the
// owner's move: email 1 still sent, the enrolment stopped once for owner_stage.
func stageStoppedByOwner(t *testing.T, f *leadsFixture, l leads.Lead, enrollmentID int64, ids []int64) {
	t.Helper()
	if got := stageStatuses(f, ids); fmt.Sprint(got) != "[sent cancelled cancelled]" {
		t.Errorf("messages = %v, want [sent cancelled cancelled]", got)
	}
	en, err := f.svc(f.a).Campaigns.Enrollment(t.Context(), enrollmentID)
	if err != nil || en.Status != "stopped" || en.StopReason != "owner_stage" {
		t.Errorf("enrolment = %+v, %v; want stopped for owner_stage", en, err)
	}
	if es := stageStops(f, l); len(es) != 1 || es[0].Reason != "owner_stage" {
		t.Errorf("enrollment.stopped = %+v, want one for owner_stage", es)
	}
}

func TestMovingALeadToWonCancelsItsPlannedFollowUps(t *testing.T) {
	f := newLeadsFixture(t)
	l := f.addLead(f.a, leads.NewLead{Name: "Harbour Dental Studio"})
	enrollmentID, ids := stageSequence(f, l)

	stageMove(f, l, leads.StageWon)

	stageStoppedByOwner(t, f, l, enrollmentID, ids)
}

func TestEachStageFromRepliedOnStopsFollowUps(t *testing.T) {
	for _, to := range []leads.Stage{leads.StageReplied, leads.StagePositive, leads.StageCallBooked,
		leads.StageWon, leads.StageLost, leads.StageDisqualified, leads.StageDoNotContact} {
		t.Run(string(to), func(t *testing.T) {
			f := newLeadsFixture(t)
			l := f.addLead(f.a, leads.NewLead{Name: "Harbour Dental Studio"})
			enrollmentID, ids := stageSequence(f, l)

			stageMove(f, l, to)

			stageStoppedByOwner(t, f, l, enrollmentID, ids)
		})
	}
}

func TestMovingALeadToFoundQualifiedOrContactedCancelsNothing(t *testing.T) {
	for _, to := range []leads.Stage{leads.StageFound, leads.StageQualified, leads.StageContacted} {
		t.Run(string(to), func(t *testing.T) {
			f := newLeadsFixture(t)
			l := f.addLead(f.a, leads.NewLead{Name: "Harbour Dental Studio"})
			enrollmentID, ids := stageSequence(f, l)

			stageMove(f, l, to)

			if got := stageStatuses(f, ids); fmt.Sprint(got) != "[sent scheduled scheduled]" {
				t.Errorf("messages = %v, want [sent scheduled scheduled]", got)
			}
			if en, err := f.svc(f.a).Campaigns.Enrollment(t.Context(), enrollmentID); err != nil || en.Status != "active" {
				t.Errorf("enrolment = %+v, %v; want active", en, err)
			}
			if es := stageStops(f, l); len(es) != 0 {
				t.Errorf("enrollment.stopped = %+v, want none", es)
			}
		})
	}
}

func TestAStageMoveAddsNothingToTheDoNotContactList(t *testing.T) {
	f := newLeadsFixture(t)
	l := f.addLead(f.a, leads.NewLead{Name: "Harbour Dental Studio", Website: "https://harbour.example"})
	stageSequence(f, l)

	stageMove(f, l, leads.StageLost)

	var n int
	if err := f.svc(f.a).DB.QueryRowContext(t.Context(), `SELECT COUNT(*) FROM suppressions`).Scan(&n); err != nil || n != 0 {
		t.Errorf("suppressions = %d, %v; want none", n, err)
	}
}

func TestALeadWithNoEnrolmentStillMoves(t *testing.T) {
	f := newLeadsFixture(t)
	l := f.addLead(f.a, leads.NewLead{Name: "Harbour Dental Studio"})

	stageMove(f, l, leads.StageLost)

	if got, err := f.svc(f.a).Leads.Get(t.Context(), l.ID); err != nil || got.Stage != leads.StageLost {
		t.Errorf("stage = %s, %v; want lost", got.Stage, err)
	}
}

func TestMovingALeadTwiceStopsOnce(t *testing.T) {
	f := newLeadsFixture(t)
	l := f.addLead(f.a, leads.NewLead{Name: "Harbour Dental Studio"})
	enrollmentID, ids := stageSequence(f, l)

	stageMove(f, l, leads.StageReplied)
	stageMove(f, l, leads.StageWon)

	stageStoppedByOwner(t, f, l, enrollmentID, ids)
}
