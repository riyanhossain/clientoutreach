package e2e

import (
	"encoding/csv"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/channel/email/emailtest"
)

// editedSubject is the subject the owner gives threaded's first email.
const editedSubject = "Your phone layout, Threaded Dental"

// The R10 exit check (architecture-r10 §14): through the JSON API only, the
// app is ready for real replies. The harness's own part is the outside
// world: it moves the fake clock, runs the agents' queues, delivers mail to
// the fake mail server and reads what the server holds.
func TestReadyForRealReplies(t *testing.T) {
	t.Parallel()
	r := newR10(t)
	r.step("1 a stage move stops follow-ups", r.stageStep)
	r.step("2 an imported entry refuses a send", r.importedStep)
	r.step("3 email 2 is threaded to email 1", r.threadStep)
	r.step("4 a copy lands in Sent", r.sentCopyStep)
	r.step("5 mail that matches no lead raises one alert", r.strangerStep)
	r.step("6 per-step counts appear", r.stepCountsStep)
	r.step("7 a note appears on the timeline", r.noteStep)
	r.step("8 the CSV downloads", r.csvStep)
}

func (r *r10) stageStep(t *testing.T) {
	r.sendFirst(moved)
	p := r.page(moved)
	if !p.planned(2) || !p.planned(3) {
		t.Fatalf("%s's lead page after email 1 = %+v, want steps 2 and 3 planned", moved.name, p.Timeline)
	}
	r.postOK("/leads/"+strconv.FormatInt(p.Lead.ID, 10)+"/stage", map[string]string{"to": "won"})
	p = r.page(moved)
	if p.Lead.Stage != "won" || !p.has("Step 2 cancelled", "") || !p.has("Step 3 cancelled", "") ||
		!p.has("Sequence stopped", "") {
		t.Fatalf("%s after the move to Won = %s, %+v; want won with steps 2 and 3 cancelled", moved.name,
			p.Lead.Stage, p.Timeline)
	}
	// A day at a time, past step 3's day 10: a follow-up left planned would
	// be overdue at the next pass and go out then.
	for range 12 {
		r.pass(24 * time.Hour)
	}
	if n := r.sentTo(moved); n != 1 {
		t.Fatalf("the mail server received %d messages for %s, want only email 1", n, moved.name)
	}
}

func (r *r10) importedStep(t *testing.T) {
	var added struct{ Added, Skipped, Invalid int }
	r.owner.expect(http.MethodPost, "/api/suppressions", map[string]any{"confirm": true,
		"entries": listedAddress.address() + "\n" + listedDomain.host + "\n"}, &added, http.StatusOK)
	if added.Added != 2 || added.Skipped != 0 || added.Invalid != 0 {
		t.Fatalf("the import answered %+v, want 2 added", added)
	}
	r.approve("sequence", listedAddress)
	r.approve("sequence", listedDomain)
	r.requireRefused(listedAddress, listedDomain)

	r.createAgent(agentName(2))
	r.addGmail(gmailAddress)
	r.createCampaign(importedCampaign())
	r.draftFor(listedAddress)
	r.approve("sequence", listedAddress)
	r.requireRefused(listedAddress)
}

// requireRefused runs the current agent until each of bs's lead pages says
// its send was refused because the lead is on the shared do-not-contact
// list, and fails if anything reached the mail server for one of them.
func (r *r10) requireRefused(bs ...business) {
	r.t.Helper()
	r.runUntil(r.clock.Now().AddDate(0, 0, 4), "the refusals", func() bool {
		return !slices.ContainsFunc(bs, func(b business) bool { return !r.page(b).has("Send blocked", "fleet_suppressed") })
	})
	for _, b := range bs {
		if n := r.sentTo(b); n != 0 {
			r.t.Errorf("the mail server received %d messages for %s", n, b.name)
		}
		if p := r.page(b); !p.has("Sequence stopped", "") {
			r.t.Errorf("%s's sequence was not stopped: %+v", b.name, p.Timeline)
		}
	}
}

func (r *r10) threadStep(t *testing.T) {
	r.switchTo(r.first)
	steps := r.drafts(threaded)
	r.postOK("/messages/"+strconv.FormatInt(steps[0].ID, 10), map[string]string{"subject": editedSubject,
		"body": steps[0].Body})
	want := "Re: " + editedSubject
	for _, m := range r.drafts(threaded)[1:] {
		if m.Subject != want || !m.Threaded {
			t.Fatalf("Approvals shows a follow-up as %q, threaded %v; want %q, threaded", m.Subject, m.Threaded, want)
		}
	}
	r.sendFirst(threaded)
	first := parseMail(t, r.lastTo(threaded))
	if s := first.Header.Get("Subject"); s != editedSubject {
		t.Fatalf("email 1 went out as %q, want the edited %q", s, editedSubject)
	}
	r.runUntil(r.clock.Now().AddDate(0, 0, 7), threaded.name+"'s email 2", func() bool { return r.sentTo(threaded) == 2 })
	second := parseMail(t, r.lastTo(threaded))
	id := first.Header.Get("Message-ID")
	if got := [3]string{second.Header.Get("In-Reply-To"), second.Header.Get("References"),
		second.Header.Get("Subject")}; got != [3]string{id, id, want} {
		t.Errorf("email 2's In-Reply-To, References and Subject = %q, want %q, %q, %q", got, id, id, want)
	}
}

func (r *r10) sentCopyStep(t *testing.T) {
	for _, m := range r.outreach() {
		if !slices.Contains(m.To, threaded.address()) {
			continue
		}
		copies := r.mail.SentFolder(m.From)
		if !slices.Contains(copies, emailtest.SentMessage{Data: m.Data, Seen: true}) {
			t.Errorf("%s's Sent folder holds no seen copy of what it sent to %s: %d messages", m.From,
				threaded.name, len(copies))
		}
	}

	r.switchTo(r.ids[1])
	r.draftFor(gmailWay)
	r.sendFirst(gmailWay)
	if copies := r.mail.SentFolder(gmailAddress); len(copies) != 0 {
		t.Errorf("the Gmail-way mailbox's Sent folder got %d copies, want none", len(copies))
	}

	r.switchTo(r.first)
	r.pass(tick)
	if p := r.page(threaded); p.Lead.Stage != "contacted" || !p.planned(3) || p.has("Sequence stopped", "") {
		t.Errorf("%s after the next read = %s, %+v; want contacted with step 3 planned", threaded.name,
			p.Lead.Stage, p.Timeline)
	}
}

func (r *r10) strangerStep(t *testing.T) {
	// The owner has read what came before, so Needs you counts only what
	// this step raises.
	for _, a := range r.alertList() {
		if !a.Read {
			r.readAlert(a.ID)
		}
	}
	mailbox := poolAddresses[0]
	r.mail.DeliverTo(mailbox, r.stranger(1, mailbox))
	r.mail.DeliverTo(mailbox, r.stranger(2, mailbox))
	r.pass(tick)
	alerts := r.strangerAlerts(mailbox)
	if len(alerts) != 1 || !strings.Contains(alerts[0].Body, "2 messages") {
		t.Fatalf("alerts naming %s after the read = %+v, want one saying 2 messages", mailbox, alerts)
	}
	for _, leak := range []string{"stranger", "Stranger", "Question", "website"} {
		if strings.Contains(alerts[0].Title+alerts[0].Body, leak) {
			t.Errorf("the alert %+v holds %q from the mail", alerts[0], leak)
		}
	}
	if n := r.alertNeeds(); !slices.Equal(n, []string{"1 alert unread"}) {
		t.Errorf("Needs you shows %q, want one alert unread", n)
	}

	r.pass(tick)
	if n := len(r.strangerAlerts(mailbox)); n != 1 {
		t.Fatalf("a second read the same day left %d alerts, want 1", n)
	}
	r.readAlert(alerts[0].ID)
	r.pass(tick)
	if n := len(r.strangerAlerts(mailbox)); n != 1 {
		t.Errorf("a read after the alert was read left %d alerts, want 1", n)
	}
	if n := r.alertNeeds(); len(n) != 0 {
		t.Errorf("Needs you shows %q after the alert was read, want no alert", n)
	}
}

// strangerAlerts lists the current agent's alerts that name mailbox.
func (r *r10) strangerAlerts(mailbox string) []r10Alert {
	r.t.Helper()
	return slices.DeleteFunc(r.alertList(), func(a r10Alert) bool { return !strings.Contains(a.Title, mailbox) })
}

func (r *r10) stepCountsStep(t *testing.T) {
	raw := r.lastTo(threaded)
	r.mail.DeliverTo(raw.From, answer(r.harness, raw, threaded, "Yes, this sounds useful. Could we talk next week?"))
	r.pass(tick)
	var c struct {
		StepResults []struct {
			StepNo  int `json:"step_no"`
			Replies struct {
				Count int `json:"count"`
			} `json:"replies"`
		} `json:"step_results"`
	}
	r.getOK("/campaigns/"+r.campaignID, &c)
	got := map[int]int{}
	for _, s := range c.StepResults {
		got[s.StepNo] = s.Replies.Count
	}
	if len(c.StepResults) != 3 || got[1] != 0 || got[2] != 1 {
		t.Errorf("the campaign's replies by step = %v, want none under step 1 and one under step 2", got)
	}
}

func (r *r10) noteStep(t *testing.T) {
	const note = "Called them; the owner is away until January."
	before := r.page(threaded)
	r.owner.expect(http.MethodPost, "/api/agents/"+r.id+"/leads/"+strconv.FormatInt(before.Lead.ID, 10)+"/notes",
		map[string]string{"text": note}, nil, http.StatusCreated)
	if p := r.page(threaded); !p.has("You noted", note) || p.Lead.Stage != before.Lead.Stage {
		t.Errorf("%s after the note = %s, %+v; want the note and still %s", threaded.name, p.Lead.Stage,
			p.Timeline, before.Lead.Stage)
	}
}

func (r *r10) csvStep(t *testing.T) {
	rec := r.call(http.MethodGet, "/leads.csv?stage=won", nil)
	if rec.Code != http.StatusOK || rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("leads.csv answered %d with Cache-Control %q, want 200 and no-store", rec.Code,
			rec.Header().Get("Cache-Control"))
	}
	rows, err := csv.NewReader(rec.Body).ReadAll()
	if err != nil {
		t.Fatalf("reading leads.csv: %v", err)
	}
	var names []string
	for _, row := range rows[1:] {
		names = append(names, row[0])
	}
	if !slices.Equal(names, []string{moved.name}) {
		t.Errorf("leads.csv with stage won lists %q, want only %s", names, moved.name)
	}
}
