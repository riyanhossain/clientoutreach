package notify_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/notify"
	"github.com/riyanhossain/clientoutreach/internal/store/storetest"
)

type call struct {
	name string
	args []string
}

// recorder stands in for the command runner so tests never start a process.
type recorder struct {
	calls []call
	err   error
}

func (r *recorder) run(name string, args ...string) error {
	r.calls = append(r.calls, call{name, args})
	return r.err
}

func newNotifier(t *testing.T) (*notify.Notifier, *clock.Fake, *recorder) {
	t.Helper()
	clk := clock.NewFake(time.Date(2026, 11, 15, 9, 0, 0, 0, time.UTC))
	rec := &recorder{}
	return notify.New(storetest.New(t), clk, notify.WithRunner(rec.run)), clk, rec
}

func mustAlert(t *testing.T, n *notify.Notifier, k notify.Kind, title string, leadID int64) {
	t.Helper()
	if err := n.Alert(t.Context(), k, title, "body", leadID); err != nil {
		t.Fatalf("Alert(%q): %v", title, err)
	}
}

func mustList(t *testing.T, n *notify.Notifier, unreadOnly bool) []notify.Alert {
	t.Helper()
	got, err := n.List(t.Context(), unreadOnly)
	if err != nil {
		t.Fatalf("List(unreadOnly=%v): %v", unreadOnly, err)
	}
	return got
}

func mustUnreadCount(t *testing.T, n *notify.Notifier) int {
	t.Helper()
	got, err := n.UnreadCount(t.Context())
	if err != nil {
		t.Fatalf("UnreadCount: %v", err)
	}
	return got
}

func TestDuplicateUnreadAlertIsSkipped(t *testing.T) {
	n, _, _ := newNotifier(t)

	mustAlert(t, n, notify.KindHotLead, "Reply from Example Dental", 7)
	mustAlert(t, n, notify.KindHotLead, "Reply from Example Dental", 7)
	stored := mustList(t, n, false)
	if len(stored) != 1 {
		t.Fatalf("after a duplicate, got %d alerts, want 1", len(stored))
	}

	if err := n.MarkRead(t.Context(), stored[0].ID); err != nil {
		t.Fatalf("MarkRead: %v", err)
	}
	mustAlert(t, n, notify.KindHotLead, "Reply from Example Dental", 7)
	if got := len(mustList(t, n, false)); got != 2 {
		t.Errorf("after MarkRead, got %d alerts, want the same alert stored again (2)", got)
	}
	if got := mustUnreadCount(t, n); got != 1 {
		t.Errorf("UnreadCount = %d, want 1", got)
	}
}

func TestAlertsDifferingInKindLeadOrTitleAreNotDuplicates(t *testing.T) {
	tests := []struct {
		name   string
		kind   notify.Kind
		title  string
		leadID int64
	}{
		{"other kind", notify.KindNeedsReview, "Title", 7},
		{"other lead", notify.KindHotLead, "Title", 8},
		{"no lead", notify.KindHotLead, "Title", 0},
		{"other title", notify.KindHotLead, "Other title", 7},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			n, _, _ := newNotifier(t)
			mustAlert(t, n, notify.KindHotLead, "Title", 7)
			mustAlert(t, n, tt.kind, tt.title, tt.leadID)
			if got := len(mustList(t, n, false)); got != 2 {
				t.Errorf("got %d alerts, want 2", got)
			}
		})
	}
}

func TestAlertWithoutLeadIsSkippedWhenDuplicated(t *testing.T) {
	n, _, _ := newNotifier(t)

	mustAlert(t, n, notify.KindBudgetReached, "Model budget reached", 0)
	mustAlert(t, n, notify.KindBudgetReached, "Model budget reached", 0)

	stored := mustList(t, n, false)
	if len(stored) != 1 {
		t.Fatalf("got %d alerts, want 1", len(stored))
	}
	if stored[0].LeadID != 0 {
		t.Errorf("LeadID = %d, want 0 for an alert about no lead", stored[0].LeadID)
	}
}

func TestListAndUnreadCount(t *testing.T) {
	n, clk, _ := newNotifier(t)
	first := clk.Now()
	mustAlert(t, n, notify.KindHotLead, "first", 7)
	clk.Advance(time.Minute)
	mustAlert(t, n, notify.KindChannelStopped, "second", 0)
	clk.Advance(time.Minute)
	mustAlert(t, n, notify.KindNeedsReview, "third", 9)

	all := mustList(t, n, false)
	if len(all) != 3 || all[0].Title != "third" || all[1].Title != "second" || all[2].Title != "first" {
		t.Fatalf("List(false) = %+v, want third, second, first", all)
	}
	if got := mustUnreadCount(t, n); got != 3 {
		t.Errorf("UnreadCount = %d, want 3", got)
	}

	oldest := all[2]
	if oldest.Kind != notify.KindHotLead || oldest.Body != "body" || oldest.LeadID != 7 || !oldest.At.Equal(first) || !oldest.ReadAt.IsZero() {
		t.Errorf("stored alert = %+v, want kind hot_lead, body, lead 7, at %v and unread", oldest, first)
	}

	clk.Advance(time.Minute)
	if err := n.MarkRead(t.Context(), all[1].ID); err != nil {
		t.Fatalf("MarkRead: %v", err)
	}
	unread := mustList(t, n, true)
	if len(unread) != 2 || unread[0].Title != "third" || unread[1].Title != "first" {
		t.Errorf("List(true) = %+v, want third, first", unread)
	}
	if got := mustUnreadCount(t, n); got != 2 {
		t.Errorf("UnreadCount after MarkRead = %d, want 2", got)
	}
	if read := mustList(t, n, false)[1]; !read.ReadAt.Equal(clk.Now()) {
		t.Errorf("ReadAt = %v, want %v", read.ReadAt, clk.Now())
	}
}

func TestListReturnsAtMost200Newest(t *testing.T) {
	n, clk, _ := newNotifier(t)
	for i := range 201 {
		mustAlert(t, n, notify.KindNeedsReview, fmt.Sprintf("alert %d", i), 0)
		clk.Advance(time.Second)
	}

	got := mustList(t, n, false)
	if len(got) != 200 {
		t.Fatalf("got %d alerts, want 200", len(got))
	}
	if got[0].Title != "alert 200" || got[199].Title != "alert 1" {
		t.Errorf("got %q first and %q last, want alert 200 and alert 1", got[0].Title, got[199].Title)
	}
}

func mustAlertDaily(t *testing.T, n *notify.Notifier, title string) {
	t.Helper()
	if err := n.AlertDaily(t.Context(), notify.KindNeedsReview, title, "body"); err != nil {
		t.Fatalf("AlertDaily(%q): %v", title, err)
	}
}

func TestAlertDailyStoresOneAlertInADay(t *testing.T) {
	n, clk, rec := newNotifier(t)

	mustAlertDaily(t, n, "Mail at outreach@example.com matched no lead")
	clk.Advance(time.Hour)
	mustAlertDaily(t, n, "Mail at outreach@example.com matched no lead")
	stored := mustList(t, n, false)
	if len(stored) != 1 {
		t.Fatalf("an hour later, got %d alerts, want 1", len(stored))
	}
	if stored[0].LeadID != 0 || stored[0].Kind != notify.KindNeedsReview {
		t.Errorf("stored alert = %+v, want a needs_review alert with no lead", stored[0])
	}

	if err := n.MarkRead(t.Context(), stored[0].ID); err != nil {
		t.Fatalf("MarkRead: %v", err)
	}
	mustAlertDaily(t, n, "Mail at outreach@example.com matched no lead")
	if got := len(mustList(t, n, false)); got != 1 {
		t.Errorf("after the first was read, got %d alerts, want 1", got)
	}

	clk.Advance(24 * time.Hour)
	mustAlertDaily(t, n, "Mail at outreach@example.com matched no lead")
	if got := len(mustList(t, n, false)); got != 2 {
		t.Errorf("25 hours after the first, got %d alerts, want 2", got)
	}
	if len(rec.calls) != 2 {
		t.Errorf("%d desktop notifications, want one for each stored alert (2)", len(rec.calls))
	}
}

func TestAlertDailyTellsTitlesApart(t *testing.T) {
	n, _, _ := newNotifier(t)

	mustAlertDaily(t, n, "Mail at outreach@example.com matched no lead")
	mustAlertDaily(t, n, "Mail at sales@example.com matched no lead")

	if got := len(mustList(t, n, false)); got != 2 {
		t.Errorf("got %d alerts, want one for each mailbox (2)", got)
	}
}
