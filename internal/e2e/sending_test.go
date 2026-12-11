package e2e

import (
	"fmt"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/message"
	"github.com/riyanhossain/clientoutreach/internal/notify"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

func TestNoBurstAfterSleep(t *testing.T) {
	t.Parallel()
	var bs []business
	for i := range 10 {
		bs = append(bs, dentist(int64(201+i), fmt.Sprintf("clinic%d.example.net", i+1)))
	}
	h := newHarness(t, bs...)
	h.findAndDraft(10)
	if n := h.approveAll(); n != 10 {
		t.Fatalf("%d approval items were pending, want 10", n)
	}
	h.advance(tick) // before working hours: all ten are scheduled for 09:00
	if n := h.sentCount(); n != 0 {
		t.Fatalf("%d messages went out before working hours", n)
	}

	h.clock.Advance(72 * time.Hour) // asleep until Thursday morning, no ticks
	wake := h.clock.Now()
	h.runOnce()
	var ticks int
	err := h.db().QueryRowContext(h.ctx, `SELECT COUNT(*) FROM jobs WHERE kind = 'sequence.tick' AND created_at >= ?`,
		store.Ms(wake)).Scan(&ticks)
	h.check(err, "counting ticks")
	if ticks != 1 {
		t.Errorf("sequence.tick ran %d times on wake, want once", ticks)
	}

	caps := map[string]int{} // today's first-contact cap by UTC date
	for h.firstContacts() < 10 {
		if h.clock.Now().After(wake.Add(4 * 24 * time.Hour)) {
			t.Fatalf("only %d of 10 first contacts went out in four days after waking", h.firstContacts())
		}
		before := h.sentCount()
		h.advance(tick)
		sent := h.mail.Sent()
		if n := len(sent) - before; n > 1 {
			t.Fatalf("one tick at %v sent %d messages, want at most one", h.clock.Now(), n)
		}
		for _, raw := range sent[before:] {
			date, err := parseMail(t, raw).Header.Date()
			h.check(err, "reading the Date header")
			if !inWorkingHours(date) {
				t.Errorf("a message was sent at %v, outside working hours", date)
			}
		}
		limit, _, err := h.app.Guard().EffectiveCap(h.ctx, "email", "first_contact")
		h.check(err, "reading today's cap")
		caps[h.clock.Now().Format(time.DateOnly)] = limit
	}
	for day, n := range h.firstContactsByDay() {
		if n > caps[day] {
			t.Errorf("%d first contacts on %s, over that day's cap of %d", n, day, caps[day])
		}
	}
}

func TestUnknownSendOutcomeIsNeverRetried(t *testing.T) {
	t.Parallel()
	h := newHarness(t, brightSmile)
	h.findAndDraft(5)
	h.approveAll()
	h.mail.DropAfterData()
	h.runUntilSent(1)

	for range 24 {
		h.advance(tick)
	}
	h.advanceDays(3)

	if n := h.sentCount(); n != 1 {
		t.Errorf("the SMTP server received %d messages, want the one interrupted send only", n)
	}
	lead := h.leadAt(brightSmile.host)
	step1 := h.step(lead.ID, 1)
	if step1.Status != message.StatusSending {
		t.Errorf("step 1 status = %s, want sending", step1.Status)
	}
	if n := h.alerts(notify.KindNeedsReview, "A send may or may not have gone out", lead.ID); n != 1 {
		t.Errorf("%d alerts about the interrupted send, want 1", n)
	}
	unresolved, err := h.app.Guard().Unresolved(h.ctx)
	h.check(err, "listing unresolved sends")
	if len(unresolved) != 1 || unresolved[0].MessageID != step1.ID {
		t.Errorf("unresolved sends = %+v, want step 1 (message %d)", unresolved, step1.ID)
	}
}

func TestRestartBetweenApprovalAndSendSendsOnce(t *testing.T) {
	t.Parallel()
	h := newHarness(t, brightSmile)
	h.findAndDraft(5)
	h.approveAll()
	h.advance(tick) // before working hours: step 1 is scheduled for 09:00
	lead := h.leadAt(brightSmile.host)
	if s := h.step(lead.ID, 1).Status; s != message.StatusScheduled {
		t.Fatalf("step 1 status before the restart = %s, want scheduled", s)
	}

	h.restart()
	h.runUntilSent(1)
	h.restart()
	for range 24 {
		h.advance(tick)
	}

	if n := h.sentCount(); n != 1 {
		t.Errorf("the SMTP server received %d messages, want step 1 once", n)
	}
	if n := h.firstContacts(); n != 1 {
		t.Errorf("%d first contacts in the send ledger, want 1", n)
	}
	if s := h.step(lead.ID, 1).Status; s != message.StatusSent {
		t.Errorf("step 1 status = %s, want sent", s)
	}
}

// step returns step stepNo of lead leadID's sequence.
func (h *harness) step(leadID int64, stepNo int) message.Message {
	h.t.Helper()
	msgs, err := h.messages().ListByLead(h.ctx, leadID)
	h.check(err, "listing messages")
	for _, m := range msgs {
		if m.Direction == message.DirectionOut && m.StepNo == stepNo {
			return m
		}
	}
	h.t.Fatalf("lead %d has no step %d", leadID, stepNo)
	return message.Message{}
}

// firstContacts counts the first-contact sends in the ledger.
func (h *harness) firstContacts() int {
	h.t.Helper()
	var n int
	err := h.db().QueryRowContext(h.ctx, `SELECT COUNT(*) FROM send_ledger WHERE action = 'first_contact'`).Scan(&n)
	h.check(err, "counting first contacts")
	return n
}

// firstContactsByDay counts the first-contact sends begun on each UTC date.
func (h *harness) firstContactsByDay() map[string]int {
	h.t.Helper()
	rows, err := h.db().QueryContext(h.ctx, `SELECT intent_at FROM send_ledger WHERE action = 'first_contact'`)
	h.check(err, "listing first contacts")
	defer rows.Close()
	days := map[string]int{}
	for rows.Next() {
		var at int64
		h.check(rows.Scan(&at), "reading a first contact")
		days[store.FromMs(at).UTC().Format(time.DateOnly)]++
	}
	h.check(rows.Err(), "listing first contacts")
	return days
}
