package approval_test

import (
	"database/sql"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/approval"
)

func TestSnoozedItemReturnsWhenDue(t *testing.T) {
	f := newFixture(t)
	itemID, _ := f.submitSequence(t)
	if err := f.svc.Snooze(t.Context(), itemID, start.Add(time.Hour)); err != nil {
		t.Fatalf("Snooze: %v", err)
	}
	if n := len(f.actions(t, actionlog.ApprovalSnoozed)); n != 1 {
		t.Errorf("approval.snoozed actions = %d, want 1", n)
	}

	pending, err := f.svc.Pending(t.Context())
	if err != nil {
		t.Fatalf("Pending: %v", err)
	}
	if len(pending) != 0 {
		t.Fatalf("Pending before due = %+v, want none", pending)
	}
	if got := f.item(t, itemID).Status; got != "snoozed" {
		t.Errorf("item status = %q, want snoozed", got)
	}

	f.clk.Advance(time.Hour)
	pending, err = f.svc.Pending(t.Context())
	if err != nil {
		t.Fatalf("Pending: %v", err)
	}
	if len(pending) != 1 || pending[0].ID != itemID || pending[0].Status != "pending" {
		t.Fatalf("Pending when due = %+v, want item %d pending", pending, itemID)
	}
	if got := f.item(t, itemID).Status; got != "pending" {
		t.Errorf("stored item status = %q, want pending", got)
	}
}

func TestSnoozeInThePastIsRefused(t *testing.T) {
	f := newFixture(t)
	itemID, _ := f.submitSequence(t)

	for _, until := range []time.Time{start, start.Add(-time.Minute)} {
		if err := f.svc.Snooze(t.Context(), itemID, until); err == nil {
			t.Errorf("Snooze(%v) succeeded, want an error", until)
		}
	}
	if got := f.item(t, itemID).Status; got != "pending" {
		t.Errorf("item status = %q, want pending", got)
	}
	if n := len(f.actions(t, actionlog.ApprovalSnoozed)); n != 0 {
		t.Errorf("approval.snoozed actions = %d, want 0", n)
	}
}

func TestPendingOrdersUrgentThenOldest(t *testing.T) {
	f := newFixture(t)
	submit := func(urgent bool) int64 {
		t.Helper()
		id, err := f.svc.Submit(t.Context(),
			approval.Item{Kind: "reply", LeadID: f.leadID, Urgent: urgent},
			[]int64{f.draft(t, 0, "A reply.")})
		if err != nil {
			t.Fatalf("Submit: %v", err)
		}
		f.clk.Advance(time.Minute)
		return id
	}
	oldNormal := submit(false)
	oldUrgent := submit(true)
	newNormal := submit(false)
	newUrgent := submit(true)

	pending, err := f.svc.Pending(t.Context())
	if err != nil {
		t.Fatalf("Pending: %v", err)
	}
	var got []int64
	for _, it := range pending {
		got = append(got, it.ID)
	}
	if want := []int64{oldUrgent, newUrgent, oldNormal, newNormal}; !slices.Equal(got, want) {
		t.Errorf("Pending order = %v, want %v", got, want)
	}
}

func TestAutoModeApprovesImmediately(t *testing.T) {
	f := newFixture(t)
	if err := f.settings.Set(t.Context(), "auto_mode",
		map[string]bool{"email/first_contact": true, "email/follow_up": true}); err != nil {
		t.Fatalf("setting auto_mode: %v", err)
	}
	itemID, ids := f.submitSequence(t)

	if got := f.item(t, itemID).Status; got != "approved" {
		t.Errorf("item status = %q, want approved", got)
	}
	if got := f.statuses(t, ids); !slices.Equal(got, []string{"approved", "approved"}) {
		t.Errorf("message statuses = %v, want approved", got)
	}
	if status, _ := f.enrollment(t); status != "active" {
		t.Errorf("enrollment status = %q, want active", status)
	}
	es := f.actions(t, actionlog.ApprovalApproved)
	if len(es) != 1 || es[0].Detail["cause"] != "auto" {
		t.Errorf("approval.approved actions = %+v, want one with cause auto", es)
	}
}

func TestAutoModeNeedsEveryMessage(t *testing.T) {
	f := newFixture(t)
	if err := f.settings.Set(t.Context(), "auto_mode",
		map[string]bool{"email/first_contact": true}); err != nil {
		t.Fatalf("setting auto_mode: %v", err)
	}
	itemID, ids := f.submitSequence(t)

	if got := f.item(t, itemID).Status; got != "pending" {
		t.Errorf("item status = %q, want pending", got)
	}
	if got := f.statuses(t, ids); !slices.Equal(got, []string{"draft", "draft"}) {
		t.Errorf("message statuses = %v, want draft", got)
	}
	if n := len(f.actions(t, actionlog.ApprovalApproved)); n != 0 {
		t.Errorf("approval.approved actions = %d, want 0", n)
	}
}

func TestActionsNeverContainMessageText(t *testing.T) {
	f := newFixture(t)
	const body = "Body text that must stay out of the log."
	const subject = "Subject that must stay out of the log"
	first, err := f.svc.Submit(t.Context(), f.sequenceItem(), []int64{f.draft(t, 1, body)})
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	reply, err := f.svc.Submit(t.Context(), approval.Item{Kind: "reply", LeadID: f.leadID},
		[]int64{f.draft(t, 0, body)})
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	_, ms, err := f.svc.Get(t.Context(), first)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if err := f.svc.EditMessage(t.Context(), ms[0].ID, subject, body+" Edited."); err != nil {
		t.Fatalf("EditMessage: %v", err)
	}
	if err := f.svc.Snooze(t.Context(), reply, start.Add(time.Hour)); err != nil {
		t.Fatalf("Snooze: %v", err)
	}
	if err := f.svc.Approve(t.Context(), first); err != nil {
		t.Fatalf("Approve: %v", err)
	}

	rows, err := f.db.QueryContext(t.Context(), `SELECT type, reason, detail_json FROM actions`)
	if err != nil {
		t.Fatalf("reading actions: %v", err)
	}
	defer rows.Close()
	n := 0
	for rows.Next() {
		var typ, reason, detail string
		if err := rows.Scan(&typ, &reason, &detail); err != nil {
			t.Fatalf("scanning action: %v", err)
		}
		n++
		for _, text := range []string{"must stay out", "Edited."} {
			if strings.Contains(reason, text) || strings.Contains(detail, text) {
				t.Errorf("%s action contains message text: reason %q, detail %s", typ, reason, detail)
			}
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("reading actions: %v", err)
	}
	if n != 5 {
		t.Errorf("actions = %d, want 5 (two submits, edit, snooze, approve)", n)
	}
}

func TestCountsIncludesDueSnoozedItems(t *testing.T) {
	f := newFixture(t)
	urgentReply, err := f.svc.Submit(t.Context(), approval.Item{Kind: "reply", LeadID: f.leadID, Urgent: true},
		[]int64{f.draft(t, 0, "A reply.")})
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	f.submitSequence(t)
	decided, _ := f.submitSequence(t)
	if err := f.svc.Approve(t.Context(), decided); err != nil {
		t.Fatalf("Approve: %v", err)
	}
	if err := f.svc.Snooze(t.Context(), urgentReply, start.Add(time.Hour)); err != nil {
		t.Fatalf("Snooze: %v", err)
	}

	check := func(wantPending, wantUrgent int) {
		t.Helper()
		pending, urgent, err := f.svc.Counts(t.Context())
		if err != nil {
			t.Fatalf("Counts: %v", err)
		}
		if pending != wantPending || urgent != wantUrgent {
			t.Errorf("Counts = %d, %d, want %d, %d", pending, urgent, wantPending, wantUrgent)
		}
	}
	check(1, 0)
	f.clk.Advance(time.Hour)
	check(2, 1)
}

func TestGetMissingItemIsAnError(t *testing.T) {
	f := newFixture(t)
	if _, _, err := f.svc.Get(t.Context(), 999); !errors.Is(err, sql.ErrNoRows) {
		t.Errorf("Get error = %v, want sql.ErrNoRows", err)
	}
}
