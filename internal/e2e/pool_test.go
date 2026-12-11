package e2e

import (
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/approval"
	"github.com/riyanhossain/clientoutreach/internal/channel/email"
	"github.com/riyanhossain/clientoutreach/internal/channel/email/emailtest"
	"github.com/riyanhossain/clientoutreach/internal/leads"
	"github.com/riyanhossain/clientoutreach/internal/message"
)

func TestThreeMailboxesShareTheWork(t *testing.T) {
	t.Parallel()
	bs := dentists(201, 6)
	h := newPoolHarness(t, bs...)
	h.findAndDraft(10)
	if n := h.approveAll(); n != len(bs) {
		t.Fatalf("%d approval items were pending, want %d", n, len(bs))
	}

	// The first contacts spread evenly: each mailbox takes two.
	h.runUntilOutreach(len(bs))
	want := map[string]int{poolAddresses[0]: 2, poolAddresses[1]: 2, poolAddresses[2]: 2}
	if got := h.sentFrom(); !maps.Equal(got, want) {
		t.Fatalf("first contacts by mailbox = %v, want %v", got, want)
	}
	firsts := map[string]emailtest.RawMessage{}
	for _, m := range h.outreach() {
		firsts[m.To[0]] = m
	}

	// Every follow-up goes from the mailbox that sent its step 1.
	h.runUntilOutreach(2 * len(bs))
	for _, m := range h.outreach() {
		if from := firsts[m.To[0]].From; m.From != from {
			t.Errorf("a message to %s went from %s, want %s, which sent step 1", m.To[0], m.From, from)
		}
	}
	for _, b := range bs {
		lead := h.leadAt(b.host)
		mb := h.mailbox(firsts[b.address()].From)
		for _, step := range []int{1, 2, 3} {
			if m := h.step(lead.ID, step); m.MailboxID != mb.ID {
				t.Errorf("%s's step %d is on mailbox %d, want %d", b.host, step, m.MailboxID, mb.ID)
			}
		}
	}

	// A reply arrives at its mailbox, and the answer goes from that mailbox.
	b := bs[0]
	first := firsts[b.address()]
	h.mail.DeliverTo(first.From, answer(h, first, b, "Yes, this sounds useful. Could we talk next week?"))
	h.advance(tick)
	if n := h.approveAll(); n != 1 {
		t.Fatalf("%d approval items were pending after the reply, want the answer to it", n)
	}
	sent := len(h.outreach())
	last := h.runUntilOutreach(sent + 1)[sent]
	if last.To[0] != b.address() || last.From != first.From {
		t.Errorf("the answer went from %s to %v, want from %s to %s", last.From, last.To, first.From, b.address())
	}
}

func TestBouncesPauseOnlyThatMailbox(t *testing.T) {
	t.Parallel()
	// Fifteen first contacts fill the three mailboxes' first day, five each;
	// three wait for the next.
	bs := dentists(301, 18)
	h := newPoolHarness(t, bs...)
	h.findAndDraft(20)
	if n := h.approveAll(); n != len(bs) {
		t.Fatalf("%d approval items were pending, want %d", n, len(bs))
	}
	h.runUntilOutreach(15)
	anna, ben, cara := poolAddresses[0], poolAddresses[1], poolAddresses[2]
	if got, want := h.sentFrom(), map[string]int{anna: 5, ben: 5, cara: 5}; !maps.Equal(got, want) {
		t.Fatalf("first-day sends by mailbox = %v, want %v", got, want)
	}

	// Every one of anna's five bounces: five, and over 5% of her sends.
	for _, m := range h.outreach() {
		if m.From == anna {
			h.deliveryReport(m, "5.1.1", "550 5.1.1 The email account that you tried to reach does not exist")
		}
	}
	h.advance(tick)
	if m := h.mailbox(anna); m.Status != "paused" || m.PauseReason != "bounces" {
		t.Fatalf("anna's mailbox = %s (%s), want paused for bounces", m.Status, m.PauseReason)
	}
	for _, address := range []string{ben, cara} {
		if m := h.mailbox(address); m.Status != "ok" {
			t.Errorf("%s = %s (%s), want ok", address, m.Status, m.PauseReason)
		}
	}
	if n := h.alertsTitled("Mailbox " + anna + " paused"); n != 1 {
		t.Errorf("%d alerts that anna's mailbox paused, want 1", n)
	}

	// The next day the other two send the three that waited; anna sends nothing.
	h.runUntilOutreach(len(bs))
	got := h.sentFrom()
	if got[anna] != 5 {
		t.Errorf("anna sent %d messages, want her 5 before the pause", got[anna])
	}
	if n := h.firstContacts(); n != len(bs) {
		t.Errorf("%d first contacts went out, want all %d", n, len(bs))
	}
	if got[ben]+got[cara] < 13 {
		t.Errorf("ben and cara sent %d and %d messages, want the 3 that waited on top of their 10", got[ben], got[cara])
	}
}

func TestRefusalNamingServerPausesAll(t *testing.T) {
	t.Parallel()
	bs := dentists(401, 9)
	h := newPoolHarness(t, bs...)
	h.findAndDraft(10)
	if n := h.approveAll(); n != len(bs) {
		t.Fatalf("%d approval items were pending, want %d", n, len(bs))
	}
	h.runUntilOutreach(3)

	// A receiver refuses ben's message, naming the owner's server as listed.
	// One lead could forge that, so one domain pauses only ben.
	anna, ben, cara := poolAddresses[0], poolAddresses[1], poolAddresses[2]
	refuse := func(m emailtest.RawMessage) {
		h.deliveryReport(m, "5.7.1",
			"550 5.7.1 Service unavailable; client host ["+serverIPv4+"] blocked using bl.spamcop.net")
		h.advance(tick)
	}
	i := slices.IndexFunc(h.outreach(), func(m emailtest.RawMessage) bool { return m.From == ben })
	if i < 0 {
		t.Fatalf("ben sent nothing; sent %v", h.sentFrom())
	}
	refuse(h.outreach()[i])
	if m := h.mailbox(ben); m.Status != "paused" || m.PauseReason != "refused" {
		t.Errorf("ben = %s (%s), want paused for refused", m.Status, m.PauseReason)
	}
	for _, address := range []string{anna, cara} {
		if m := h.mailbox(address); m.Status != "ok" {
			t.Errorf("%s = %s (%s) after one domain's refusal, want ok", address, m.Status, m.PauseReason)
		}
	}

	// A second domain refuses another mailbox's message the same way: the
	// server pauses, and every mailbox on it with it.
	i = slices.IndexFunc(h.outreach(), func(m emailtest.RawMessage) bool { return m.From != ben })
	if i < 0 {
		t.Fatalf("only ben sent; sent %v", h.sentFrom())
	}
	refuse(h.outreach()[i])
	for _, address := range []string{anna, cara} {
		if m := h.mailbox(address); m.Status != "paused" || m.PauseReason != "server_refused" {
			t.Errorf("%s = %s (%s), want paused for server_refused", address, m.Status, m.PauseReason)
		}
	}
	if m := h.mailbox(ben); m.Status != "paused" || m.PauseReason != "refused" {
		t.Errorf("ben = %s (%s), want still paused for refused, its first reason", m.Status, m.PauseReason)
	}

	// Nothing goes out while the server is paused, for days.
	paused := len(h.outreach())
	if paused >= len(bs) {
		t.Fatalf("all %d first contacts went before the pause; the scenario needs some to wait", len(bs))
	}
	h.advanceDays(2)
	if n := len(h.outreach()); n != paused {
		t.Fatalf("%d messages went out while every mailbox was paused, want none", n-paused)
	}

	// The owner presses Resume on each mailbox, and the waiting work goes out.
	for _, address := range poolAddresses {
		h.resume(address)
		if m := h.mailbox(address); m.Status != "ok" {
			t.Errorf("%s after Resume = %s, want ok", address, m.Status)
		}
	}
	h.runUntilOutreach(len(bs))
	if n := h.firstContacts(); n != len(bs) {
		t.Errorf("%d first contacts went out after Resume, want all %d", n, len(bs))
	}
}

func TestVersionOneBecomesPoolOfOne(t *testing.T) {
	t.Parallel()
	bs := dentists(501, 8)
	h := bootHarness(t, start, func(h *harness) email.Config {
		writeVersionOneDatabase(t, h.cfg.DBPath, h.mail.Config.Address)
		return h.mail.Config
	}, bs...)
	h.turnOnEmail()
	address := h.mail.Config.Address

	all, err := h.pool().List(h.ctx)
	h.check(err, "listing mailboxes")
	if len(all) != 1 || all[0].Address != address || !all[0].RampStartedAt.Equal(start.AddDate(0, 0, -30)) {
		t.Fatalf("pool = %+v, want only %s, keeping version 1's ramp start", all, address)
	}
	mb := all[0]
	old, err := h.messages().Get(h.ctx, 1)
	h.check(err, "reading version 1's message")
	if old.MailboxID != mb.ID {
		t.Errorf("version 1's message is on mailbox %d, want %d", old.MailboxID, mb.ID)
	}

	// New work sends from the one mailbox at the ramp version 1 had
	// reached: all eight on the first day, where a new mailbox sends five.
	h.findAndDraft(10)
	if n := h.approveAll(); n != len(bs) {
		t.Fatalf("%d approval items were pending, want %d", n, len(bs))
	}
	h.runUntilOutreach(len(bs))
	if got := h.sentFrom(); !maps.Equal(got, map[string]int{address: len(bs)}) {
		t.Errorf("sends by mailbox = %v, want all %d from %s", got, len(bs), address)
	}
	if got := h.firstContactsByDay()[start.Format(time.DateOnly)]; got != len(bs) {
		t.Errorf("%d first contacts on the first day, want %d", got, len(bs))
	}
	for _, b := range bs {
		if m := h.step(h.leadAt(b.host).ID, 1); m.MailboxID != mb.ID {
			t.Errorf("%s's step 1 is on mailbox %d, want %d", b.host, m.MailboxID, mb.ID)
		}
	}

	// The conversation version 1 started goes on: the reply is read at the
	// mailbox, and the answer goes from it.
	h.mail.Deliver(fmt.Sprintf("From: %s <%s>\nTo: %s\nSubject: Re: Your site on phones\nDate: %s\n"+
		"Message-ID: <reply.v1@%s>\nIn-Reply-To: %s\nReferences: %s\nContent-Type: text/plain; charset=utf-8\n\n"+
		"Yes, this sounds useful. Could we talk next week?\n",
		oldClient.name, oldClient.address(), address, h.clock.Now().Format(time.RFC1123Z), oldClient.host,
		oldStepOneID, oldStepOneID))
	h.advance(tick)
	lead := h.leadAt(oldClient.host)
	if lead.Stage != leads.StagePositive {
		t.Errorf("version 1's lead after the reply = %s, want positive", lead.Stage)
	}
	if n := h.approveAll(); n != 1 {
		t.Fatalf("%d approval items were pending after the reply, want the answer to it", n)
	}
	sent := len(h.outreach())
	if last := h.runUntilOutreach(sent + 1)[sent]; last.From != address || last.To[0] != oldClient.address() {
		t.Errorf("the answer went from %s to %v, want from %s to %s", last.From, last.To, address, oldClient.address())
	}
}

func TestTrustedCampaignWithSpotChecks(t *testing.T) {
	t.Parallel()
	h := newPoolHarness(t, dentists(601, 20)...)
	h.do(http.MethodPatch, "/settings", map[string]bool{"send_without_review": true}, nil)
	h.findAndDraft(50)

	// Twenty sequences approved without an edit earn the campaign trust.
	if n := h.approveAll(); n != 20 {
		t.Fatalf("%d approval items were pending, want 20", n)
	}
	campaignID := h.campaignID()
	h.requireTrust(campaignID, "trusted")

	// Ten more leads are found at the next daily search. Their sequences
	// pass the fact check and go without the owner; the tenth is also queued
	// as a spot check.
	for _, b := range dentists(621, 10) {
		h.places.add(b)
	}
	h.advance(24 * time.Hour)
	h.advance(time.Hour)
	if n := h.trustedApprovals(campaignID); n != 10 {
		t.Errorf("%d sequences were approved as trusted, want 10", n)
	}
	items, err := h.app.Approvals().Pending(h.ctx)
	h.check(err, "listing pending approvals")
	if len(items) != 1 || items[0].Kind != "spot_check" {
		t.Fatalf("pending items = %+v, want one spot check", items)
	}

	// The owner edits the spot check's last step, which has not gone yet:
	// the campaign is back to review all.
	_, msgs, err := h.app.Approvals().Get(h.ctx, items[0].ID)
	h.check(err, "reading the spot check")
	i := slices.IndexFunc(msgs, func(m message.Message) bool { return m.StepNo == 3 })
	if i < 0 || msgs[i].Status == message.StatusSent {
		t.Fatalf("spot check messages = %+v, want an unsent step 3", msgs)
	}
	h.postOK("/messages/"+strconv.FormatInt(msgs[i].ID, 10),
		map[string]string{"subject": "Closing the loop", "body": "I will leave it here. Reply any time."})
	h.requireTrust(campaignID, "review_all")

	// The next lead's sequence waits for the owner again.
	h.places.add(dentist(631, "dentist631.example.net"))
	h.advance(24 * time.Hour)
	h.advance(time.Hour)
	items, err = h.app.Approvals().Pending(h.ctx)
	h.check(err, "listing pending approvals")
	if !slices.ContainsFunc(items, func(it approval.Item) bool { return it.Kind == "sequence" }) {
		t.Errorf("pending items = %+v, want the new sequence waiting", items)
	}
	if n := h.trustedApprovals(campaignID); n != 10 {
		t.Errorf("%d sequences were approved as trusted, want still 10", n)
	}
}

// answer is b's reply to the bot's message raw, addressed to the mailbox
// that sent it and threaded by its headers.
func answer(h *harness, raw emailtest.RawMessage, b business, text string) string {
	h.t.Helper()
	m := parseMail(h.t, raw)
	id := m.Header.Get("Message-ID")
	return fmt.Sprintf("From: %s <%s>\nTo: %s\nSubject: Re: %s\nDate: %s\nMessage-ID: <reply.%d@%s>\n"+
		"In-Reply-To: %s\nReferences: %s\nContent-Type: text/plain; charset=utf-8\n\n%s\n",
		b.name, b.address(), raw.From, m.Header.Get("Subject"), h.clock.Now().Format(time.RFC1123Z),
		h.clock.Now().UnixNano(), b.host, id, id, text)
}

func (h *harness) alertsTitled(title string) int {
	h.t.Helper()
	var n int
	h.check(h.db().QueryRowContext(h.ctx, `SELECT COUNT(*) FROM alerts WHERE title = ?`, title).Scan(&n),
		"counting alerts")
	return n
}

// campaignID returns the one campaign's id.
func (h *harness) campaignID() int64 {
	h.t.Helper()
	var id int64
	h.check(h.db().QueryRowContext(h.ctx, `SELECT id FROM campaigns`).Scan(&id), "reading the campaign")
	return id
}

func (h *harness) requireTrust(campaignID int64, want string) {
	h.t.Helper()
	level, streak, err := h.app.Approvals().Trust(h.ctx, campaignID)
	h.check(err, "reading trust")
	if level != want {
		h.t.Fatalf("campaign trust = %s (streak %d), want %s", level, streak, want)
	}
}

// trustedApprovals counts campaignID's sequences approved because the
// campaign is trusted, not by the owner.
func (h *harness) trustedApprovals(campaignID int64) int {
	h.t.Helper()
	var n int
	h.check(h.db().QueryRowContext(h.ctx, `SELECT COUNT(*) FROM actions WHERE type = ? AND campaign_id = ?
		AND json_extract(detail_json, '$.cause') = 'trusted'`, actionlog.ApprovalApproved, campaignID).Scan(&n),
		"counting trusted approvals")
	return n
}
