package approval_test

import (
	"database/sql"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/approval"
	"github.com/riyanhossain/clientoutreach/internal/message"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

func TestSubmitLinksDraftsAndRecordsAction(t *testing.T) {
	f := newFixture(t)
	itemID, ids := f.submitSequence(t)

	it, ms, err := f.svc.Get(t.Context(), itemID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	want := approval.Item{ID: itemID, Kind: "sequence", EnrollmentID: f.enrollmentID, LeadID: f.leadID,
		Status: "pending", CreatedAt: start}
	if it != want {
		t.Errorf("item = %+v, want %+v", it, want)
	}
	var gotIDs []int64
	for _, m := range ms {
		gotIDs = append(gotIDs, m.ID)
	}
	if !slices.Equal(gotIDs, ids) {
		t.Errorf("linked messages = %v, want %v", gotIDs, ids)
	}

	es := f.actions(t, actionlog.ApprovalSubmitted)
	if len(es) != 1 {
		t.Fatalf("approval.submitted actions = %d, want 1", len(es))
	}
	if es[0].LeadID != f.leadID || es[0].Detail["item_id"] != float64(itemID) {
		t.Errorf("action = %+v, want lead %d and item_id %d", es[0], f.leadID, itemID)
	}
}

func TestSubmitRejectsNonDraftMessages(t *testing.T) {
	cases := map[string]func(t *testing.T, f fixture) int64{
		"approved": func(t *testing.T, f fixture) int64 {
			id := f.draft(t, 1, "Body.")
			if err := f.messages.SetStatus(t.Context(), id, message.StatusApproved); err != nil {
				t.Fatalf("SetStatus: %v", err)
			}
			return id
		},
		"inbound": func(t *testing.T, f fixture) int64 {
			id, err := f.messages.Insert(t.Context(), message.Message{LeadID: f.leadID, Channel: "email",
				Direction: message.DirectionIn, Status: message.StatusReceived})
			if err != nil {
				t.Fatalf("Insert: %v", err)
			}
			return id
		},
		"missing": func(*testing.T, fixture) int64 { return 999 },
	}
	for name, bad := range cases {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			ids := []int64{f.draft(t, 1, "Body."), bad(t, f)}

			if _, err := f.svc.Submit(t.Context(), f.sequenceItem(), ids); err == nil {
				t.Fatal("Submit succeeded, want an error")
			}
			for _, table := range []string{"approval_items", "approval_messages", "actions"} {
				if n := f.count(t, table); n != 0 {
					t.Errorf("%s rows = %d, want 0", table, n)
				}
			}
		})
	}
}

func TestSubmitRejectsUnknownKindAndNoMessages(t *testing.T) {
	f := newFixture(t)
	id := f.draft(t, 1, "Body.")

	if _, err := f.svc.Submit(t.Context(), approval.Item{Kind: "post", LeadID: f.leadID},
		[]int64{id}); err == nil {
		t.Error("Submit with kind post succeeded, want an error")
	}
	if _, err := f.svc.Submit(t.Context(), f.sequenceItem(), nil); err == nil {
		t.Error("Submit with no messages succeeded, want an error")
	}
	if n := f.count(t, "approval_items"); n != 0 {
		t.Errorf("approval_items rows = %d, want 0", n)
	}
}

func TestApproveMarksMessagesAndActivatesEnrollmentAtomically(t *testing.T) {
	t.Run("commits every change", func(t *testing.T) {
		f := newFixture(t)
		itemID, ids := f.submitSequence(t)
		f.clk.Advance(time.Minute)

		if err := f.svc.Approve(t.Context(), itemID); err != nil {
			t.Fatalf("Approve: %v", err)
		}
		if got := f.statuses(t, ids); !slices.Equal(got, []string{"approved", "approved"}) {
			t.Errorf("message statuses = %v, want approved", got)
		}
		if status, _ := f.enrollment(t); status != "active" {
			t.Errorf("enrollment status = %q, want active", status)
		}
		if got := f.item(t, itemID).Status; got != "approved" {
			t.Errorf("item status = %q, want approved", got)
		}
		var decidedAt int64
		if err := f.db.QueryRowContext(t.Context(), `SELECT decided_at FROM approval_items WHERE id = ?`,
			itemID).Scan(&decidedAt); err != nil {
			t.Fatalf("reading decided_at: %v", err)
		}
		if want := store.Ms(start.Add(time.Minute)); decidedAt != want {
			t.Errorf("decided_at = %d, want %d", decidedAt, want)
		}
		if n := len(f.actions(t, actionlog.ApprovalApproved)); n != 1 {
			t.Errorf("approval.approved actions = %d, want 1", n)
		}
	})

	t.Run("rolls back when the enrolment is missing", func(t *testing.T) {
		f := newFixture(t)
		ids := []int64{f.draft(t, 1, "First email.")}
		it := f.sequenceItem()
		it.EnrollmentID = 999
		itemID, err := f.svc.Submit(t.Context(), it, ids)
		if err != nil {
			t.Fatalf("Submit: %v", err)
		}

		if err := f.svc.Approve(t.Context(), itemID); err == nil {
			t.Fatal("Approve succeeded, want an error")
		}
		if got := f.message(t, ids[0]).Status; got != "draft" {
			t.Errorf("message status = %q, want draft", got)
		}
		if got := f.item(t, itemID).Status; got != "pending" {
			t.Errorf("item status = %q, want pending", got)
		}
		if n := len(f.actions(t, actionlog.ApprovalApproved)); n != 0 {
			t.Errorf("approval.approved actions = %d, want 0", n)
		}
	})
}

func TestRejectRequiresReasonAndStopsEnrollment(t *testing.T) {
	f := newFixture(t)
	itemID, ids := f.submitSequence(t)

	for _, reason := range []string{"", "  \n"} {
		if err := f.svc.Reject(t.Context(), itemID, reason); err == nil {
			t.Errorf("Reject(%q) succeeded, want an error", reason)
		}
	}
	if got := f.item(t, itemID).Status; got != "pending" {
		t.Fatalf("item status after refused rejects = %q, want pending", got)
	}

	reason := " Too pushy for a dentist. "
	if err := f.svc.Reject(t.Context(), itemID, reason); err != nil {
		t.Fatalf("Reject: %v", err)
	}
	if got := f.statuses(t, ids); !slices.Equal(got, []string{"rejected", "rejected"}) {
		t.Errorf("message statuses = %v, want rejected", got)
	}
	if status, stopReason := f.enrollment(t); status != "stopped" || stopReason != "rejected" {
		t.Errorf("enrollment = %q/%q, want stopped/rejected", status, stopReason)
	}
	var stored string
	if err := f.db.QueryRowContext(t.Context(), `SELECT reject_reason FROM approval_items WHERE id = ?`,
		itemID).Scan(&stored); err != nil {
		t.Fatalf("reading reject_reason: %v", err)
	}
	if stored != reason {
		t.Errorf("reject_reason = %q, want %q", stored, reason)
	}
	es := f.actions(t, actionlog.ApprovalRejected)
	if len(es) != 1 || es[0].Reason != reason {
		t.Errorf("approval.rejected actions = %+v, want one with reason %q", es, reason)
	}
}

func TestEditKeepsFirstOriginalBody(t *testing.T) {
	f := newFixture(t)
	_, ids := f.submitSequence(t)

	if err := f.svc.EditMessage(t.Context(), ids[0], "New subject", "Edited once."); err != nil {
		t.Fatalf("first EditMessage: %v", err)
	}
	if err := f.svc.EditMessage(t.Context(), ids[0], "Newer subject", "Edited twice, longer."); err != nil {
		t.Fatalf("second EditMessage: %v", err)
	}

	m := f.message(t, ids[0])
	if m.OriginalBody != "First email." || m.Body != "Edited twice, longer." || m.Subject != "Newer subject" {
		t.Errorf("message = original %q, body %q, subject %q", m.OriginalBody, m.Body, m.Subject)
	}
	es := f.actions(t, actionlog.ApprovalEdited)
	if len(es) != 2 {
		t.Fatalf("approval.edited actions = %d, want 2", len(es))
	}
	newest := es[0].Detail
	if newest["message_id"] != float64(ids[0]) || newest["old_length"] != float64(len("Edited once.")) ||
		newest["new_length"] != float64(len("Edited twice, longer.")) {
		t.Errorf("newest approval.edited detail = %v", newest)
	}
}

func TestEditAfterDecisionIsRefused(t *testing.T) {
	f := newFixture(t)
	itemID, ids := f.submitSequence(t)
	if err := f.svc.Approve(t.Context(), itemID); err != nil {
		t.Fatalf("Approve: %v", err)
	}

	err := f.svc.EditMessage(t.Context(), ids[0], "New subject", "Too late.")
	if !errors.Is(err, approval.ErrNotPending) {
		t.Fatalf("EditMessage error = %v, want ErrNotPending", err)
	}
	if m := f.message(t, ids[0]); m.Body != "First email." || m.OriginalBody != "" {
		t.Errorf("message changed: body %q, original %q", m.Body, m.OriginalBody)
	}
	if n := len(f.actions(t, actionlog.ApprovalEdited)); n != 0 {
		t.Errorf("approval.edited actions = %d, want 0", n)
	}
}

func TestEditOfMessageOutsideTheQueueIsRefused(t *testing.T) {
	f := newFixture(t)
	id := f.draft(t, 1, "Not submitted.")

	if err := f.svc.EditMessage(t.Context(), id, "Subject", "Edited."); err == nil {
		t.Fatal("EditMessage succeeded, want an error")
	}
	if m := f.message(t, id); m.Body != "Not submitted." {
		t.Errorf("body = %q, want it unchanged", m.Body)
	}
}

func TestApproveRecordsWhetherEdited(t *testing.T) {
	for _, edited := range []bool{false, true} {
		f := newFixture(t)
		itemID, ids := f.submitSequence(t)
		if edited {
			if err := f.svc.EditMessage(t.Context(), ids[1], "Subject", "Edited."); err != nil {
				t.Fatalf("EditMessage: %v", err)
			}
		}
		if err := f.svc.Approve(t.Context(), itemID); err != nil {
			t.Fatalf("Approve: %v", err)
		}
		es := f.actions(t, actionlog.ApprovalApproved)
		if len(es) != 1 || es[0].Detail["edited"] != edited || es[0].Detail["cause"] != "owner" {
			t.Errorf("edited=%v: approval.approved actions = %+v", edited, es)
		}
	}
}

func TestActingTwiceReturnsErrNotPending(t *testing.T) {
	acts := map[string]func(t *testing.T, f fixture, itemID int64) error{
		"approve": func(t *testing.T, f fixture, itemID int64) error {
			return f.svc.Approve(t.Context(), itemID)
		},
		"reject": func(t *testing.T, f fixture, itemID int64) error {
			return f.svc.Reject(t.Context(), itemID, "No.")
		},
		"snooze": func(t *testing.T, f fixture, itemID int64) error {
			return f.svc.Snooze(t.Context(), itemID, start.Add(time.Hour))
		},
	}
	for name, act := range acts {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			itemID, ids := f.submitSequence(t)
			if err := act(t, f, itemID); err != nil {
				t.Fatalf("first %s: %v", name, err)
			}
			statuses := f.statuses(t, ids)
			itemStatus := f.item(t, itemID).Status
			actions := f.count(t, "actions")

			if err := act(t, f, itemID); !errors.Is(err, approval.ErrNotPending) {
				t.Fatalf("second %s error = %v, want ErrNotPending", name, err)
			}
			if got := f.statuses(t, ids); !slices.Equal(got, statuses) {
				t.Errorf("message statuses = %v, want %v", got, statuses)
			}
			if got := f.item(t, itemID).Status; got != itemStatus {
				t.Errorf("item status = %q, want %q", got, itemStatus)
			}
			if got := f.count(t, "actions"); got != actions {
				t.Errorf("actions = %d, want %d", got, actions)
			}
		})
	}
}

func TestSubmitTxSeesDraftsInsertedInTheSameTransaction(t *testing.T) {
	f := newFixture(t)
	var itemID int64
	err := store.InTx(t.Context(), f.db, func(tx *sql.Tx) error {
		id, err := f.messages.InsertTx(t.Context(), tx, message.Message{
			LeadID: f.leadID, EnrollmentID: f.enrollmentID, Channel: "email", Direction: message.DirectionOut,
			StepNo: 1, To: "info@example.com", Subject: "Step subject", Body: "Body.", Status: message.StatusDraft,
		})
		if err != nil {
			return err
		}
		itemID, err = f.svc.SubmitTx(t.Context(), tx, f.sequenceItem(), []int64{id})
		return err
	})
	if err != nil {
		t.Fatalf("InTx: %v", err)
	}
	if got := f.item(t, itemID).Status; got != "pending" {
		t.Errorf("item status = %q, want pending", got)
	}
	if n := len(f.actions(t, actionlog.ApprovalSubmitted)); n != 1 {
		t.Errorf("approval.submitted actions = %d, want 1", n)
	}
}

func TestSubmitTxRollsBackWithTheCallersTransaction(t *testing.T) {
	f := newFixture(t)
	if err := f.settings.Set(t.Context(), "auto_mode", map[string]bool{"email/first_contact": true}); err != nil {
		t.Fatalf("Set: %v", err)
	}
	id := f.draft(t, 1, "Body.")
	callerErr := errors.New("caller failed after submitting")

	err := store.InTx(t.Context(), f.db, func(tx *sql.Tx) error {
		if _, err := f.svc.SubmitTx(t.Context(), tx, f.sequenceItem(), []int64{id}); err != nil {
			return err
		}
		return callerErr
	})
	if !errors.Is(err, callerErr) {
		t.Fatalf("InTx error = %v, want %v", err, callerErr)
	}
	for _, table := range []string{"approval_items", "approval_messages", "actions"} {
		if n := f.count(t, table); n != 0 {
			t.Errorf("%s rows = %d, want 0", table, n)
		}
	}
	if got := f.message(t, id).Status; got != message.StatusDraft {
		t.Errorf("message status = %q, want draft", got)
	}
	if status, _ := f.enrollment(t); status != "pending_approval" {
		t.Errorf("enrollment status = %q, want pending_approval", status)
	}
}
