package approval_test

import (
	"slices"
	"testing"
)

// trustedSequence submits a two-step sequence that the trusted campaign
// approves at once, gives its messages statuses, and returns the item and
// message ids.
func (f fixture) trustedSequence(t *testing.T, statuses ...string) (int64, []int64) {
	t.Helper()
	itemID, ids := f.newSequence(t, true)
	if got := f.item(t, itemID).Status; got != "approved" {
		t.Fatalf("trusted sequence is %s, want approved", got)
	}
	for i, st := range statuses {
		f.exec(t, `UPDATE messages SET status = ? WHERE id = ?`, st, ids[i])
	}
	return itemID, ids
}

// pendingSequences returns the pending sequence items and their messages.
func (f fixture) pendingSequences(t *testing.T) map[int64][]int64 {
	t.Helper()
	items, err := f.svc.Pending(t.Context())
	if err != nil {
		t.Fatalf("Pending: %v", err)
	}
	got := map[int64][]int64{}
	for _, it := range items {
		if it.Kind != "sequence" {
			continue
		}
		_, ms, err := f.svc.Get(t.Context(), it.ID)
		if err != nil {
			t.Fatalf("Get: %v", err)
		}
		for _, m := range ms {
			got[it.EnrollmentID] = append(got[it.EnrollmentID], m.ID)
		}
	}
	return got
}

func TestReturnUnreviewedQueuesOnlyStepsNoPersonApproved(t *testing.T) {
	f := newFixture(t)
	f.setTrusted(t, f.campaignID)
	f.sendWithoutReview(t, true)

	_, waiting := f.trustedSequence(t)                          // nothing sent yet
	partItem, part := f.trustedSequence(t, "sent", "scheduled") // step 1 sent
	_, inFlight := f.trustedSequence(t, "sent", "sending")      // step 2 going out now
	stoppedItem, stopped := f.trustedSequence(t, "sent", "scheduled")
	f.exec(t, `UPDATE enrollments SET status = 'stopped', stop_reason = 'replied' WHERE id = ?`,
		f.item(t, stoppedItem).EnrollmentID)
	ownedItem, owned := f.newSequence(t, false)
	if err := f.svc.Approve(t.Context(), ownedItem); err != nil {
		t.Fatalf("Approve: %v", err)
	}
	f.exec(t, `UPDATE messages SET status = 'scheduled' WHERE id = ?`, owned[0])

	if err := f.svc.ReturnUnreviewed(t.Context()); err != nil {
		t.Fatalf("ReturnUnreviewed: %v", err)
	}

	got := f.pendingSequences(t)
	want := map[int64][]int64{
		f.item(t, f.itemOf(t, waiting[0])).EnrollmentID: waiting,
		f.item(t, partItem).EnrollmentID:                part[1:],
	}
	if len(got) != len(want) {
		t.Fatalf("pending sequences = %v, want %v", got, want)
	}
	for en, ids := range want {
		if !slices.Equal(got[en], ids) {
			t.Errorf("pending messages of enrolment %d = %v, want %v", en, got[en], ids)
		}
	}
	for _, c := range []struct {
		name string
		ids  []int64
		want []string
	}{
		{"waiting", waiting, []string{"draft", "draft"}},
		{"part sent", part, []string{"sent", "draft"}},
		{"in flight", inFlight, []string{"sent", "sending"}},
		{"stopped", stopped, []string{"sent", "scheduled"}},
		{"owner approved", owned, []string{"scheduled", "approved"}},
	} {
		if got := f.statuses(t, c.ids); !slices.Equal(got, c.want) {
			t.Errorf("%s message statuses = %v, want %v", c.name, got, c.want)
		}
	}
}

func TestReturnUnreviewedLeavesWhatTheOwnerApproved(t *testing.T) {
	f := newFixture(t)
	sc, ids := f.spotCheck(t) // step 1 sent, step 2 scheduled
	if err := f.svc.Approve(t.Context(), sc.ID); err != nil {
		t.Fatalf("Approve: %v", err)
	}

	if err := f.svc.ReturnUnreviewed(t.Context()); err != nil {
		t.Fatalf("ReturnUnreviewed: %v", err)
	}
	if got := f.statuses(t, ids); !slices.Equal(got, []string{"sent", "scheduled"}) {
		t.Errorf("spot-checked message statuses = %v, want them as they were", got)
	}
	// The nine other trusted sequences go back; the owner approves one, and
	// a second pass leaves it alone.
	pending := f.pendingSequences(t)
	if len(pending) != 9 || pending[sc.EnrollmentID] != nil {
		t.Fatalf("pending sequences = %v, want the nine not spot-checked", pending)
	}
	var en int64
	for en = range pending {
		break
	}
	if err := f.svc.Approve(t.Context(), f.itemOf(t, pending[en][0])); err != nil {
		t.Fatalf("Approve: %v", err)
	}
	if err := f.svc.ReturnUnreviewed(t.Context()); err != nil {
		t.Fatalf("second ReturnUnreviewed: %v", err)
	}
	if again := f.pendingSequences(t); len(again) != 8 || again[en] != nil {
		t.Errorf("pending sequences after the second pass = %v, want the eight still waiting", again)
	}
	if got := f.statuses(t, pending[en]); !slices.Equal(got, []string{"approved", "approved"}) {
		t.Errorf("owner-approved message statuses = %v, want approved", got)
	}
}

func TestApprovingASequenceWhoseEnrolmentStoppedSendsNothing(t *testing.T) {
	for _, status := range []string{"stopped", "completed"} {
		t.Run(status, func(t *testing.T) {
			f := newFixture(t)
			itemID, ids := f.submitSequence(t)
			f.exec(t, `UPDATE enrollments SET status = ?, stop_reason = 'replied' WHERE id = ?`, status, f.enrollmentID)
			f.exec(t, `UPDATE messages SET status = 'cancelled' WHERE enrollment_id = ?`, f.enrollmentID)

			if err := f.svc.Approve(t.Context(), itemID); err != nil {
				t.Fatalf("Approve: %v", err)
			}

			if got := f.item(t, itemID).Status; got != "approved" {
				t.Errorf("item status = %q, want approved", got)
			}
			if got := f.statuses(t, ids); !slices.Equal(got, []string{"cancelled", "cancelled"}) {
				t.Errorf("message statuses = %v, want them left cancelled", got)
			}
			if got, reason := f.enrollment(t); got != status || reason != "replied" {
				t.Errorf("enrollment = %s/%s, want %s/replied", got, reason, status)
			}
		})
	}
}

// itemOf returns the newest item holding message id.
func (f fixture) itemOf(t *testing.T, messageID int64) int64 {
	t.Helper()
	var id int64
	if err := f.db.QueryRowContext(t.Context(), `SELECT max(item_id) FROM approval_messages WHERE message_id = ?`,
		messageID).Scan(&id); err != nil {
		t.Fatalf("finding the item of message %d: %v", messageID, err)
	}
	return id
}
