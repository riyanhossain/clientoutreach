package inbox_test

import (
	"strings"
	"testing"
	"time"
)

type alert struct{ title, body string }

// stranger delivers to the mailbox at address a message from someone who is
// no lead, with Message-ID <id@unrelated.example.org>.
func (e *env) stranger(address, id string) {
	e.deliverTo(address, "From: "+id+"@unrelated.example.org\nTo: "+address+"\nMessage-ID: <"+id+
		"@unrelated.example.org>\nSubject: Question about "+id, "Private words from "+id+".")
}

// unmatchedAlerts returns the alerts about mail that matched no lead, oldest
// first.
func (e *env) unmatchedAlerts(t *testing.T) []alert {
	t.Helper()
	rows, err := e.db.QueryContext(t.Context(), `SELECT title, body FROM alerts
		WHERE kind = 'needs_review' AND lead_id IS NULL AND title LIKE 'Mail at %' ORDER BY id`)
	if err != nil {
		t.Fatalf("listing alerts: %v", err)
	}
	defer rows.Close()
	var got []alert
	for rows.Next() {
		var a alert
		if err := rows.Scan(&a.title, &a.body); err != nil {
			t.Fatalf("scanning alert: %v", err)
		}
		got = append(got, a)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("listing alerts: %v", err)
	}
	return got
}

// readAlerts marks every alert read, as the owner opening them would.
func (e *env) readAlerts(t *testing.T) {
	t.Helper()
	if _, err := e.db.ExecContext(t.Context(), `UPDATE alerts SET read_at = 1 WHERE read_at IS NULL`); err != nil {
		t.Fatalf("reading alerts: %v", err)
	}
}

func TestMailThatMatchesNoLeadRaisesOneAlertWithACount(t *testing.T) {
	e := newEnv(t)
	e.contacted(t, "acme")
	for _, id := range []string{"first", "second", "third"} {
		e.stranger("outreach@example.com", id)
	}

	e.refresh(t)

	got := e.unmatchedAlerts(t)
	if len(got) != 1 {
		t.Fatalf("alerts = %+v, want one", got)
	}
	if got[0].title != "Mail at outreach@example.com matched no lead" {
		t.Errorf("title = %q, want it to name the mailbox", got[0].title)
	}
	want := "3 messages arrived that belong to no lead. Outreach did not keep them. Read them in your mail app."
	if got[0].body != want {
		t.Errorf("body = %q, want %q", got[0].body, want)
	}
}

func TestTheUnmatchedAlertHoldsNothingFromTheMail(t *testing.T) {
	e := newEnv(t)
	e.stranger("outreach@example.com", "secret")

	e.refresh(t)

	got := e.unmatchedAlerts(t)
	if len(got) != 1 {
		t.Fatalf("alerts = %+v, want one", got)
	}
	if want := "1 message arrived that belongs to no lead. Outreach did not keep them. Read them in your mail app."; got[0].body != want {
		t.Errorf("body = %q, want %q", got[0].body, want)
	}
	text := got[0].title + " " + got[0].body
	for _, part := range []string{"secret@unrelated.example.org", "unrelated", "Question about", "Private words", "secret"} {
		if strings.Contains(text, part) {
			t.Errorf("alert %q holds %q from the message", text, part)
		}
	}
}

func TestUnmatchedMailIsNotStored(t *testing.T) {
	e := newEnv(t)
	e.contacted(t, "acme")
	before := e.count(t, `SELECT COUNT(*) FROM messages`)
	e.stranger("outreach@example.com", "first")
	e.stranger("outreach@example.com", "second")

	e.refresh(t)

	if after := e.count(t, `SELECT COUNT(*) FROM messages`); after != before {
		t.Errorf("messages went from %d to %d, want unchanged", before, after)
	}
	if n := len(e.model.Requests()); n != 0 {
		t.Errorf("model called %d times, want 0", n)
	}
}

func TestRereadingTheSameDayCountsNoMessageTwice(t *testing.T) {
	e := newEnv(t)
	e.stranger("outreach@example.com", "first")
	e.refresh(t)
	e.readAlerts(t)

	e.clock.Advance(5 * time.Minute)
	e.refresh(t)
	// Past AlertDaily's day but inside the overlap, so only the cursor keeps
	// the message from being counted again.
	e.clock.Advance(25 * time.Hour)
	e.refresh(t)

	if got := e.unmatchedAlerts(t); len(got) != 1 {
		t.Errorf("alerts = %+v, want only the first read's", got)
	}
}

func TestALaterMessageTheSameDayRaisesNoSecondAlert(t *testing.T) {
	e := newEnv(t)
	e.stranger("outreach@example.com", "first")
	e.refresh(t)
	e.readAlerts(t)

	e.clock.Advance(3 * time.Hour)
	e.stranger("outreach@example.com", "second")
	e.refresh(t)

	if got := e.unmatchedAlerts(t); len(got) != 1 {
		t.Errorf("alerts = %+v, want one for the day", got)
	}
}

func TestTheNextDayRaisesANewAlert(t *testing.T) {
	e := newEnv(t)
	e.stranger("outreach@example.com", "first")
	e.stranger("outreach@example.com", "second")
	e.refresh(t)
	e.readAlerts(t) // an unread alert is never repeated, as with every alert

	e.clock.Advance(25 * time.Hour)
	e.stranger("outreach@example.com", "third")
	e.refresh(t)

	got := e.unmatchedAlerts(t)
	if len(got) != 2 {
		t.Fatalf("alerts = %+v, want one for each day", got)
	}
	if !strings.HasPrefix(got[1].body, "1 message arrived") {
		t.Errorf("next day's body = %q, want it to count only the new message", got[1].body)
	}
}

func TestAutoRepliesReportsAndUnsubscribesAreNotCounted(t *testing.T) {
	e := newEnv(t)
	e.deliver("From: away@unrelated.example.org\nTo: outreach@example.com\nMessage-ID: <away@unrelated.example.org>\n"+
		"Auto-Submitted: auto-replied\nSubject: Out of office", "I am away.")
	e.deliver("From: MAILER-DAEMON@mail.example.net\nTo: outreach@example.com\nMessage-ID: <orphan@mail.example.net>\n"+
		"In-Reply-To: <unknown@outreach.example.com>\nSubject: Delivery Status Notification (Failure)",
		"Address not found.")
	e.headerUnsubscribe("leaver@unrelated.example.org", "unsub@unrelated.example.org", "unsubscribe", "")
	e.srv.DeliverToSent("Date: " + e.clock.Now().Format(time.RFC1123Z) + "\nFrom: owner@example.com\n" +
		"To: friend@unrelated.example.org\nMessage-ID: <owner.own@example.com>\nSubject: Lunch\n\nSee you there.")

	e.refresh(t)

	if got := e.unmatchedAlerts(t); len(got) != 0 {
		t.Errorf("alerts = %+v, want none counting these", got)
	}
	for _, title := range []string{"A delivery report matched no email the bot sent", "Someone who is no lead unsubscribed"} {
		if n := e.count(t, `SELECT COUNT(*) FROM alerts WHERE kind = 'needs_review' AND title = ?`, title); n != 1 {
			t.Errorf("alert %q stored %d times, want 1", title, n)
		}
	}
	if n := e.count(t, `SELECT COUNT(*) FROM suppressions WHERE kind = 'email' AND value = ? AND reason = 'stop'`,
		"leaver@unrelated.example.org"); n != 1 {
		t.Errorf("the unsubscriber is suppressed %d times, want 1", n)
	}
	if n := e.count(t, `SELECT COUNT(*) FROM messages`); n != 0 {
		t.Errorf("%d messages stored, want 0", n)
	}
}

func TestEachMailboxGetsItsOwnAlert(t *testing.T) {
	e := newEnv(t)
	e.addMailbox(t, salesAddress)
	e.stranger("outreach@example.com", "first")
	e.stranger(salesAddress, "second")
	e.stranger(salesAddress, "third")

	e.refresh(t)

	got := e.unmatchedAlerts(t)
	want := []alert{
		{"Mail at outreach@example.com matched no lead",
			"1 message arrived that belongs to no lead. Outreach did not keep them. Read them in your mail app."},
		{"Mail at " + salesAddress + " matched no lead",
			"2 messages arrived that belong to no lead. Outreach did not keep them. Read them in your mail app."},
	}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Errorf("alerts = %+v, want %+v", got, want)
	}
}
