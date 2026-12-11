package e2e

import (
	"fmt"
	"io"
	"mime/quotedprintable"
	"net/mail"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/channel/email/emailtest"
	"github.com/riyanhossain/clientoutreach/internal/leads"
	"github.com/riyanhossain/clientoutreach/internal/message"
	"github.com/riyanhossain/clientoutreach/internal/notify"
	"github.com/riyanhossain/clientoutreach/internal/sitecheck"
)

var brightSmile = dentist(101, "brightsmile.example.net")

func TestMainPathFoundToReplied(t *testing.T) {
	t.Parallel()
	h := newHarness(t, brightSmile)

	// Found, checked and scored on the first pass.
	h.createCampaign(springfieldCampaign(5))
	h.runOnce()
	lead := h.leadAt(brightSmile.host)
	check, ok, err := sitecheck.Latest(h.ctx, h.db(), lead.ID)
	h.check(err, "reading the site check")
	if !ok || !slices.ContainsFunc(check.Findings, func(f sitecheck.Finding) bool { return f.Code == sitecheck.NotMobile }) {
		t.Fatalf("site check = %+v, want a not_mobile finding", check)
	}
	if !slices.Equal(check.Emails, []string{brightSmile.address()}) {
		t.Fatalf("site check found %v, want the published %s", check.Emails, brightSmile.address())
	}
	if lead.Stage != leads.StageQualified {
		t.Fatalf("lead stage = %s, want qualified", lead.Stage)
	}

	// Enrolled and drafted at the next hourly enrolment; one item waits.
	h.advance(time.Hour)
	if n := h.approveAll(); n != 1 {
		t.Fatalf("%d approval items were pending, want 1", n)
	}

	sent := h.runUntilSent(1)
	requireStepOne(t, h, sent[0], brightSmile)

	h.mail.Deliver(replyTo(h, sent[0], brightSmile, "Yes, this sounds useful. Could we talk next week?"))
	h.advance(tick)

	lead = h.leadAt(brightSmile.host)
	if lead.Stage != leads.StagePositive {
		t.Errorf("lead stage after the reply = %s, want positive", lead.Stage)
	}
	if n := h.alerts(notify.KindHotLead, "", lead.ID); n != 1 {
		t.Errorf("%d hot_lead alerts, want 1", n)
	}
	items, err := h.app.Approvals().Pending(h.ctx)
	h.check(err, "listing pending approvals")
	if len(items) != 1 || items[0].Kind != "reply" || !items[0].Urgent {
		t.Errorf("pending approval items = %+v, want one urgent reply", items)
	}

	h.advanceDays(14)
	if n := h.sentCount(); n != 1 {
		t.Errorf("the SMTP server received %d messages after the reply, want only step 1", n)
	}
	// The inbox stops the enrolment before it stores the reply, so a slow
	// or failing model can never let a follow-up out (PM decision, CO-026).
	requireInOrder(t, h.actionTypes(lead.ID), []string{
		actionlog.LeadFound, actionlog.SitecheckDone, actionlog.LeadScored, actionlog.EnrollmentCreated,
		actionlog.DraftCreated, actionlog.ApprovalSubmitted, actionlog.ApprovalApproved, actionlog.SendAttempted,
		actionlog.SendSucceeded, actionlog.EnrollmentStopped, actionlog.ReplyReceived, actionlog.ReplyClassified,
	})
}

func TestNoSendBypassesTheGuard(t *testing.T) {
	t.Parallel()
	h := newHarness(t, brightSmile)
	h.findAndDraft(5)
	h.approveAll()
	sent := h.runUntilSent(1)
	h.mail.Deliver(replyTo(h, sent[0], brightSmile, "Yes, this sounds useful. Could we talk next week?"))
	h.advance(tick)
	if n := h.approveAll(); n != 1 {
		t.Fatalf("%d approval items were pending after the reply, want the drafted answer", n)
	}
	sent = h.runUntilSent(2)

	for _, raw := range sent {
		m := parseMail(t, raw)
		id := strings.Trim(m.Header.Get("Message-ID"), "<>")
		var to string
		var confirmed bool
		err := h.db().QueryRowContext(h.ctx, `SELECT to_addr, confirmed_at IS NOT NULL FROM send_ledger
			WHERE external_id = ?`, id).Scan(&to, &confirmed)
		if err != nil {
			t.Errorf("message %s to %v has no send_ledger row: %v", id, raw.To, err)
			continue
		}
		if !confirmed || !slices.Equal(raw.To, []string{to}) {
			t.Errorf("message %s went to %v; its ledger row is to %s, confirmed %v", id, raw.To, to, confirmed)
		}
	}
}

// requireStepOne checks that raw is step 1 to b: sent inside working hours,
// from the alias, in plain text, ending with the owner's footer.
func requireStepOne(t *testing.T, h *harness, raw emailtest.RawMessage, b business) {
	t.Helper()
	m := parseMail(t, raw)
	if !slices.Equal(raw.To, []string{b.address()}) {
		t.Errorf("step 1 went to %v, want %s", raw.To, b.address())
	}
	date, err := m.Header.Date()
	h.check(err, "reading the Date header")
	if !inWorkingHours(date) {
		t.Errorf("step 1 was sent at %v, outside working hours", date)
	}
	from, err := mail.ParseAddress(m.Header.Get("From"))
	if err != nil || from.Address != h.mail.Config.Address || raw.From != h.mail.Config.Address {
		t.Errorf("step 1 is from %q (envelope %s), want the alias %s", m.Header.Get("From"), raw.From, h.mail.Config.Address)
	}
	if ct := m.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/plain") {
		t.Errorf("step 1 Content-Type = %q, want text/plain", ct)
	}
	body, err := io.ReadAll(quotedprintable.NewReader(m.Body))
	h.check(err, "decoding the body")
	text := strings.TrimRight(strings.ReplaceAll(string(body), "\r\n", "\n"), "\n")
	if footer := message.Footer(profile); !strings.HasSuffix(text, footer) {
		t.Errorf("step 1 does not end with the footer %q:\n%s", footer, text)
	}
}

func inWorkingHours(t time.Time) bool {
	t = t.UTC()
	return slices.Contains(workingHours.Weekdays, t.Weekday()) &&
		t.Hour() >= workingHours.StartHour && t.Hour() < workingHours.EndHour
}

func parseMail(t *testing.T, raw emailtest.RawMessage) *mail.Message {
	t.Helper()
	m, err := mail.ReadMessage(strings.NewReader(raw.Data))
	if err != nil {
		t.Fatalf("parsing a sent message: %v", err)
	}
	return m
}

// replyTo is b's answer to the bot's message raw, sent now and threaded by
// its headers.
func replyTo(h *harness, raw emailtest.RawMessage, b business, text string) string {
	h.t.Helper()
	m := parseMail(h.t, raw)
	id := m.Header.Get("Message-ID")
	return fmt.Sprintf("From: %s <%s>\nTo: %s\nSubject: Re: %s\nDate: %s\nMessage-ID: <reply.%d@%s>\n"+
		"In-Reply-To: %s\nReferences: %s\nContent-Type: text/plain; charset=utf-8\n\n%s\n",
		b.name, b.address(), h.mail.Config.Address, m.Header.Get("Subject"), h.clock.Now().Format(time.RFC1123Z),
		h.clock.Now().UnixNano(), b.host, id, id, text)
}

// requireInOrder fails unless want appears in got in order; other entries
// may come between.
func requireInOrder(t *testing.T, got, want []string) {
	t.Helper()
	i := 0
	for _, g := range got {
		if i < len(want) && g == want[i] {
			i++
		}
	}
	if i < len(want) {
		t.Errorf("action log is missing %q in order (matched %d of %d)\n got: %v\nwant: %v",
			want[i], i, len(want), got, want)
	}
}
