package results_test

import (
	"reflect"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/results"
)

// campaignSteps gives campaignID the steps 1 to n.
func (f *fixture) campaignSteps(campaignID int64, n int) {
	for i := 1; i <= n; i++ {
		f.exec(`INSERT INTO campaign_steps (campaign_id, step_no, offset_days, brief) VALUES (?, ?, ?, '')`,
			campaignID, i, 3*(i-1))
	}
}

func (f *fixture) sentStep(enrollmentID, leadID int64, stepNo int, at time.Time) {
	f.message(leadID, enrollmentID, "out", "sent", stepNo, nil, at, "")
}

func (f *fixture) steps(campaignID int64) []results.StepCount {
	f.t.Helper()
	got, err := f.svc.Steps(f.t.Context(), campaignID)
	if err != nil {
		f.t.Fatalf("Steps: %v", err)
	}
	return got
}

func (f *fixture) wantSteps(campaignID int64, want ...results.StepCount) {
	f.t.Helper()
	if got := f.steps(campaignID); !reflect.DeepEqual(got, want) {
		f.t.Fatalf("steps = %+v\nwant    %+v", got, want)
	}
}

func TestStepsCountsSendsForEachStep(t *testing.T) {
	f := newFixture(t)
	c := f.campaign("Cafés")
	v := f.variant(c, "A")
	f.campaignSteps(c, 3)
	for range 2 {
		enr, lead := f.enrol(c, v, daysAgo(10))
		f.sentStep(enr, lead, 1, daysAgo(9))
	}
	enr, lead := f.enrol(c, v, daysAgo(10))
	f.sentStep(enr, lead, 1, daysAgo(9))
	f.sentStep(enr, lead, 2, daysAgo(6))
	// A draft waiting for approval is not a send.
	f.message(lead, enr, "out", "draft", 3, nil, time.Time{}, "")

	f.wantSteps(c,
		results.StepCount{StepNo: 1, Sent: 3},
		results.StepCount{StepNo: 2, Sent: 1},
		results.StepCount{StepNo: 3, Sent: 0})
}

func TestAReplyIsCountedUnderTheNewestStepSentBeforeIt(t *testing.T) {
	f := newFixture(t)
	c := f.campaign("Cafés")
	v := f.variant(c, "A")
	f.campaignSteps(c, 3)
	// Email 3 still went out after this reply, but the reply answered email 2.
	enr, lead := f.enrol(c, v, daysAgo(11))
	f.sentStep(enr, lead, 1, daysAgo(10))
	f.sentStep(enr, lead, 2, daysAgo(7))
	f.inbound(lead, "question", daysAgo(5))
	f.sentStep(enr, lead, 3, daysAgo(4))
	enr, lead = f.enrol(c, v, daysAgo(11))
	f.sentStep(enr, lead, 1, daysAgo(10))
	f.inbound(lead, "not_now", daysAgo(9))

	f.wantSteps(c,
		results.StepCount{StepNo: 1, Sent: 2, Replied: 1},
		results.StepCount{StepNo: 2, Sent: 1, Replied: 1},
		results.StepCount{StepNo: 3, Sent: 1})
}

func TestAnEnrolmentAddsOneReplyHoweverManyMessagesArrive(t *testing.T) {
	f := newFixture(t)
	c := f.campaign("Cafés")
	v := f.variant(c, "A")
	f.campaignSteps(c, 2)
	enr, lead := f.enrol(c, v, daysAgo(11))
	f.inbound(lead, "question", daysAgo(11)) // before the first send: not a reply to it
	f.sentStep(enr, lead, 1, daysAgo(10))
	f.inbound(lead, "other", daysAgo(9))
	f.sentStep(enr, lead, 2, daysAgo(7))
	f.inbound(lead, "question", daysAgo(6))
	f.inbound(lead, "not_interested", daysAgo(5))

	f.wantSteps(c,
		results.StepCount{StepNo: 1, Sent: 1, Replied: 1},
		results.StepCount{StepNo: 2, Sent: 1})
}

func TestAPositiveReplyIsCountedUnderItsStep(t *testing.T) {
	f := newFixture(t)
	c := f.campaign("Cafés")
	v := f.variant(c, "A")
	f.campaignSteps(c, 2)
	// Interested, after email 2.
	enr, lead := f.enrol(c, v, daysAgo(11))
	f.sentStep(enr, lead, 1, daysAgo(10))
	f.sentStep(enr, lead, 2, daysAgo(7))
	f.inbound(lead, "interested", daysAgo(6))
	// A question after email 1, then the owner booked a call.
	enr, lead = f.enrol(c, v, daysAgo(11))
	f.sentStep(enr, lead, 1, daysAgo(10))
	f.inbound(lead, "question", daysAgo(9))
	f.exec(`UPDATE leads SET stage = 'call_booked' WHERE id = ?`, lead)
	// A reply that is not positive.
	enr, lead = f.enrol(c, v, daysAgo(11))
	f.sentStep(enr, lead, 1, daysAgo(10))
	f.inbound(lead, "not_interested", daysAgo(9))
	// Won without a reply: there is no step to count it under.
	enr, lead = f.enrol(c, v, daysAgo(11))
	f.sentStep(enr, lead, 1, daysAgo(10))
	f.exec(`UPDATE leads SET stage = 'won' WHERE id = ?`, lead)

	f.wantSteps(c,
		results.StepCount{StepNo: 1, Sent: 4, Replied: 2, Positive: 1},
		results.StepCount{StepNo: 2, Sent: 1, Replied: 1, Positive: 1})
}

func TestOutOfOfficeAndBouncesAreNotReplies(t *testing.T) {
	f := newFixture(t)
	c := f.campaign("Cafés")
	v := f.variant(c, "A")
	f.campaignSteps(c, 1)
	for _, class := range []string{"out_of_office", "bounce", "spam", "", "stop"} {
		enr, lead := f.enrol(c, v, daysAgo(11))
		f.sentStep(enr, lead, 1, daysAgo(10))
		f.inbound(lead, class, daysAgo(9))
	}

	f.wantSteps(c, results.StepCount{StepNo: 1, Sent: 5, Replied: 1})
}

func TestStepsStaysInItsCampaign(t *testing.T) {
	f := newFixture(t)
	a, b := f.campaign("Cafés"), f.campaign("Bakeries")
	va, vb := f.variant(a, "A"), f.variant(b, "A")
	f.campaignSteps(a, 2)
	f.campaignSteps(b, 2)
	enr, lead := f.enrol(a, va, daysAgo(11))
	f.sentStep(enr, lead, 1, daysAgo(10))
	f.inbound(lead, "interested", daysAgo(9))
	enr, lead = f.enrol(b, vb, daysAgo(11))
	f.sentStep(enr, lead, 1, daysAgo(10))
	f.sentStep(enr, lead, 2, daysAgo(7))
	f.inbound(lead, "interested", daysAgo(6))

	f.wantSteps(a,
		results.StepCount{StepNo: 1, Sent: 1, Replied: 1, Positive: 1},
		results.StepCount{StepNo: 2})
}
