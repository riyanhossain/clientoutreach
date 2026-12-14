package sequence_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/campaign"
	"github.com/riyanhossain/clientoutreach/internal/leads"
	"github.com/riyanhossain/clientoutreach/internal/message"
	"github.com/riyanhossain/clientoutreach/internal/settings"
)

func TestApprovedSequenceSendsOnDaysZeroFourAndTen(t *testing.T) {
	e := newEnv(t)
	s := e.approvedSequence(t, "smile")

	// Each pass is a wake of the queue; the five-minute tick runs once per
	// wake. Fifteen-minute steps keep eleven days fast under -race, and every
	// send still falls due exactly on a wake.
	for end := t0.Add(11 * 24 * time.Hour); e.clock.Now().Before(end); {
		e.clock.Advance(15 * time.Minute)
		e.runQueue(t)
	}

	sent := e.mail.Sent()
	if len(sent) != 3 {
		t.Fatalf("the server received %d messages, want 3", len(sent))
	}
	for i, wantDay := range []int{0, 4, 10} {
		when := sentAt(t, sent[i])
		if day := int(when.Sub(t0) / (24 * time.Hour)); day != wantDay {
			t.Errorf("step %d went out on day %d (%v), want day %d", i+1, day, when, wantDay)
		}
		if wd := when.Weekday(); wd == time.Saturday || wd == time.Sunday || when.Hour() < 9 || when.Hour() >= 17 {
			t.Errorf("step %d went out at %v, outside working hours", i+1, when)
		}
		if got, want := header(t, sent[i], "Subject"), []string{"Step 1 for smile", "Re: Step 1 for smile", "Re: Step 1 for smile"}[i]; got != want {
			t.Errorf("message %d has subject %q, want %q", i+1, got, want)
		}
	}
	if en := e.enrollment(t, s.enrollmentID); en.Status != "completed" {
		t.Errorf("enrolment status = %q, want completed", en.Status)
	}
	if stage := e.leadStage(t, s.leadID); stage != leads.StageContacted {
		t.Errorf("lead stage = %q, want contacted", stage)
	}
}

func TestStepTwoWaitsForStepOneToBeSent(t *testing.T) {
	e := newEnv(t)
	s := e.approvedSequence(t, "smile")

	e.tick(t)
	for i, id := range s.steps[1:] {
		if m := e.message(t, id); m.Status != message.StatusApproved || !m.ScheduledAt.IsZero() {
			t.Errorf("before step 1 was sent, step %d is %q at %v, want approved and unscheduled",
				i+2, m.Status, m.ScheduledAt)
		}
	}

	e.mustSend(t, s.steps[0])
	first := e.message(t, s.steps[0])
	e.tick(t)

	second := e.message(t, s.steps[1])
	if want := first.SentAt.AddDate(0, 0, 4); second.Status != message.StatusScheduled || !second.ScheduledAt.Equal(want) {
		t.Errorf("step 2 is %q at %v, want scheduled at %v (four days after step 1)", second.Status, second.ScheduledAt, want)
	}
	if third := e.message(t, s.steps[2]); third.Status != message.StatusApproved {
		t.Errorf("step 3 is %q before step 2 was sent, want approved", third.Status)
	}
	if en := e.enrollment(t, s.enrollmentID); en.Status != "active" {
		t.Errorf("enrolment status after step 1 = %q, want active", en.Status)
	}
}

func TestNoBurstAfterLongSleep(t *testing.T) {
	e := newEnvAt(t, at(16, 8, 0)) // Monday, before working hours
	var firsts []int64
	for i := range 10 {
		firsts = append(firsts, e.approvedSequence(t, fmt.Sprintf("lead%d", i)).steps[0])
	}
	e.tick(t) // schedules all ten for 09:00; none is due yet
	if queued := e.queuedSends(t); len(queued) != 0 {
		t.Fatalf("before working hours %d sends were enqueued, want 0", len(queued))
	}

	e.clock.Advance(3*24*time.Hour + 2*time.Hour) // the Mac sleeps until Thursday 10:00
	e.tick(t)

	queued := e.queuedSends(t)
	if len(queued) != 1 || queued[0] != firsts[0] {
		t.Fatalf("one tick after the sleep enqueued sends for %v, want only %d", queued, firsts[0])
	}
	for _, id := range firsts[1:] {
		if m := e.message(t, id); m.Status != message.StatusScheduled || m.ScheduledAt.Before(e.clock.Now()) {
			t.Errorf("overdue message %d is %q at %v, want re-slotted no earlier than now", id, m.Status, m.ScheduledAt)
		}
	}
	e.mustSend(t, queued[0])
	if n := len(e.mail.Sent()); n != 1 {
		t.Errorf("the server received %d messages, want 1", n)
	}
}

func TestDispatchSendsOneMessagePerChannel(t *testing.T) {
	e := newEnv(t)
	a := e.approvedSequence(t, "alpha").steps[0]
	b := e.approvedSequence(t, "beta").steps[0]
	c := e.approvedSequence(t, "gamma").steps[0]
	e.exec(t, `UPDATE messages SET channel = 'linkedin' WHERE id = ?`, c)
	for _, id := range []int64{a, b, c} {
		e.schedule(t, id, t0.Add(-time.Hour))
	}

	e.tick(t)

	if queued := e.queuedSends(t); len(queued) != 2 || queued[0] != a || queued[1] != c {
		t.Errorf("enqueued sends for %v, want [%d %d]: the oldest per channel", queued, a, c)
	}
	if m := e.message(t, b); m.ScheduledAt.Before(e.clock.Now()) {
		t.Errorf("the second email is scheduled at %v, want re-slotted no earlier than now", m.ScheduledAt)
	}
}

func TestLaterStepOutsideWorkingHoursMovesToTheNextWindow(t *testing.T) {
	e := newEnvAt(t, at(18, 12, 0)) // Wednesday
	s := e.approvedSequence(t, "smile")
	e.markSent(t, s.steps[0], at(18, 11, 0))

	e.tick(t)

	// Four days after Wednesday 11:00 is Sunday; the next window opens Monday.
	if m := e.message(t, s.steps[1]); m.Status != message.StatusScheduled || !m.ScheduledAt.Equal(at(23, 9, 0)) {
		t.Errorf("step 2 is %q at %v, want scheduled at %v", m.Status, m.ScheduledAt, at(23, 9, 0))
	}
}

func TestLaterStepKeepsItsLocalTimeAcrossDaylightSaving(t *testing.T) {
	// New York leaves daylight saving on Sunday 1 November 2026.
	e := newEnvAt(t, time.Date(2026, time.October, 30, 15, 0, 0, 0, time.UTC))
	e.setWorkingHours(t, "America/New_York")
	s := e.approvedSequence(t, "smile")
	e.markSent(t, s.steps[0], time.Date(2026, time.October, 30, 14, 0, 0, 0, time.UTC)) // Friday 10:00 EDT

	e.tick(t)

	want := time.Date(2026, time.November, 3, 15, 0, 0, 0, time.UTC) // Tuesday 10:00 EST
	if m := e.message(t, s.steps[1]); !m.ScheduledAt.Equal(want) {
		t.Errorf("step 2 is scheduled at %v, want %v: four calendar days later at the same local time",
			m.ScheduledAt, want)
	}
}

func TestTickFailsWhenWorkingHoursHaveNoRealWeekday(t *testing.T) {
	e := newEnv(t)
	s := e.approvedSequence(t, "smile")
	e.markSent(t, s.steps[0], t0.Add(-time.Hour))
	e.set(t, "working_hours", settings.WorkingHours{Timezone: "UTC", StartHour: 9, EndHour: 17,
		Weekdays: []time.Weekday{9}})

	if err := e.runner.HandleTick(t.Context(), nil); err == nil {
		t.Error("sequence.tick succeeded, want an error naming the working hours")
	}
	if m := e.message(t, s.steps[1]); m.Status != message.StatusApproved {
		t.Errorf("step 2 is %q, want left approved", m.Status)
	}
}

func TestStepRemovedFromTheCampaignCompletesTheEnrollment(t *testing.T) {
	e := newEnv(t)
	s := e.approvedSequence(t, "smile")
	e.markSent(t, s.steps[0], t0.Add(-time.Hour))
	_, err := e.campaigns.Save(t.Context(), campaign.Campaign{ID: e.campaignID, Name: "Dentists", Segment: "A",
		Source: "manual", Channel: "email", Countries: []string{"US"}, DailyCap: 20, MinScore: 60, Status: "active"},
		[]campaign.Step{{StepNo: 1, OffsetDays: 0, Brief: "One observation about their site."}}, nil)
	if err != nil {
		t.Fatalf("cutting the campaign to one step: %v", err)
	}

	e.tick(t)

	if en := e.enrollment(t, s.enrollmentID); en.Status != "completed" {
		t.Errorf("enrolment status = %q, want completed", en.Status)
	}
	if m := e.message(t, s.steps[1]); m.Status != message.StatusApproved || !m.ScheduledAt.IsZero() {
		t.Errorf("step 2 is %q at %v, want left unscheduled", m.Status, m.ScheduledAt)
	}
}

func TestApprovedReplyIsScheduledAndSentAsReply(t *testing.T) {
	e := newEnv(t)
	leadID := e.lead(t, "smile")
	reply := e.approvedReply(t, leadID, "smile", "lead.1@smile.example.com")

	e.tick(t)
	if queued := e.queuedSends(t); len(queued) != 1 || queued[0] != reply {
		t.Fatalf("enqueued sends for %v, want [%d]", queued, reply)
	}
	e.mustSend(t, reply)

	sent := e.mail.Sent()
	if len(sent) != 1 {
		t.Fatalf("the server received %d messages, want 1", len(sent))
	}
	for _, key := range []string{"In-Reply-To", "References"} {
		if got := header(t, sent[0], key); got != "<lead.1@smile.example.com>" {
			t.Errorf("%s = %q, want <lead.1@smile.example.com>", key, got)
		}
	}
	m := e.message(t, reply)
	if m.Status != message.StatusSent || m.ExternalID == "" || !m.SentAt.Equal(t0) {
		t.Errorf("reply is %q, sent at %v with external id %q; want sent at %v with an id", m.Status, m.SentAt, m.ExternalID, t0)
	}
	var action string
	if err := e.db.QueryRow(`SELECT action FROM send_ledger WHERE message_id = ?`, reply).Scan(&action); err != nil {
		t.Fatalf("reading the ledger: %v", err)
	}
	if action != "reply" {
		t.Errorf("ledger action = %q, want reply", action)
	}
	if stage := e.leadStage(t, leadID); stage != leads.StageQualified {
		t.Errorf("lead stage = %q, want qualified: a reply is not a first contact", stage)
	}
}
