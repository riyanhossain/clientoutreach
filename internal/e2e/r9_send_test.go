package e2e

import (
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/channel/email/emailtest"
)

// The map campaign's dentists in step 5: twenty sequences earn it trust;
// then one new sequence with "Send without my review" off, one with it on,
// and one with it off again.
var (
	trustBatch = dentists(501, 20)
	waits      = dentist(521, "dentist521.example.net")
	goesAlone  = dentist(522, "dentist522.example.net")
	waitsAgain = dentist(523, "dentist523.example.net")
)

// The leads of step 6: one whose follow-up is the day's twentieth message,
// the nineteen that go before it, and the second agent's.
var (
	followUp = lead("Follow-up Dental", "followup.example.net")
	nineteen = ceilingLeads(19)
	second   = lead("Second Agent Dental", "secondagent.example.net")
)

func ceilingLeads(n int) []business {
	out := make([]business, n)
	for i := range out {
		id := strconv.Itoa(i + 1)
		out[i] = lead("Ceiling Dental "+id, "ceiling"+id+".example.net")
	}
	return out
}

func (r *r9) approvalStep(t *testing.T) {
	for _, b := range trustBatch {
		r.places.add(b)
	}
	campaignID := strconv.FormatInt(r.createCampaign(springfieldCampaign(50)), 10)
	// The map search runs daily; enrolment hourly.
	r.pass(24 * time.Hour)
	r.pass(time.Hour)
	for _, b := range trustBatch {
		r.approve("sequence", b)
	}
	var c struct {
		Trust struct {
			Level string `json:"level"`
		} `json:"trust"`
	}
	r.getOK("/campaigns/"+campaignID, &c)
	if c.Trust.Level != "trusted" {
		t.Fatalf("the campaign's trust after twenty approvals without an edit = %q, want trusted", c.Trust.Level)
	}

	// Off: trust alone sends nothing.
	r.newSequence(waits)
	r.requireWaiting("sequence", waits)
	r.settle(r.clock.Now().Add(24 * time.Hour))
	if n := r.sentTo(waits); n != 0 {
		t.Fatalf("the mail server received %d messages for %s before the owner approved", n, waits.name)
	}
	r.approve("sequence", waits)
	r.runUntil(r.clock.Now().AddDate(0, 0, 7), waits.name+"'s first email", func() bool { return r.sentTo(waits) == 1 })

	// On: the next fact-checked sequence goes without the owner.
	var st struct {
		WillStart []struct {
			Name string `json:"name"`
		} `json:"will_start"`
	}
	r.getOK("/settings", &st)
	if len(st.WillStart) != 1 || st.WillStart[0].Name != "Springfield dentists" {
		t.Errorf("Settings lists %+v as starting at once when it is turned on, want the trusted campaign", st.WillStart)
	}
	r.do(http.MethodPatch, "/settings", map[string]bool{"send_without_review": true}, nil)
	reviews := r.calls()["review"]
	r.newSequence(goesAlone)
	if _, ok := r.pending("sequence")[goesAlone.name]; ok {
		t.Fatalf("%s's sequence waits in Approvals with the setting on", goesAlone.name)
	}
	if r.calls()["review"] == reviews {
		t.Errorf("%s's sequence went without a fact check", goesAlone.name)
	}
	r.runUntil(r.clock.Now().AddDate(0, 0, 7), goesAlone.name+"'s first email",
		func() bool { return r.sentTo(goesAlone) == 1 })

	// A reply still waits for the owner.
	raw := r.lastTo(waits)
	r.mail.DeliverTo(raw.From, answer(r.harness, raw, waits, "Yes, this sounds useful. Could we talk next week?"))
	r.pass(tick)
	r.requireWaiting("reply", waits)
	r.settle(r.clock.Now().Add(24 * time.Hour))
	if n := r.sentTo(waits); n != 1 {
		t.Fatalf("the mail server received %d messages for %s, want only its first email", n, waits.name)
	}

	// Off again: the next sequence waits.
	r.do(http.MethodPatch, "/settings", map[string]bool{"send_without_review": false}, nil)
	r.newSequence(waitsAgain)
	r.requireWaiting("sequence", waitsAgain)
	r.settle(r.clock.Now().Add(24 * time.Hour))
	if n := r.sentTo(waitsAgain); n != 0 {
		t.Fatalf("the mail server received %d messages for %s with the setting off again", n, waitsAgain.name)
	}
}

// newSequence lists b in the map data and runs the map campaign's next daily
// search and the hourly enrolment after it: b is found, checked, scored,
// verified and drafted.
func (r *r9) newSequence(b business) {
	r.t.Helper()
	r.places.add(b)
	r.pass(24 * time.Hour)
	r.pass(time.Hour)
}

// requireWaiting fails unless an item of kind waits in Approvals for b.
func (r *r9) requireWaiting(kind string, b business) {
	r.t.Helper()
	if _, ok := r.pending(kind)[b.name]; !ok {
		r.t.Fatalf("no %s waits in Approvals for %s: %v", kind, b.name, r.pending(kind))
	}
}

func (r *r9) ceilingStep(t *testing.T) {
	// A Thursday well after step 5's sequences have all ended.
	thursday := nextWeekday(r.clock.Now().AddDate(0, 0, 14), time.Thursday, 13)
	r.settle(thursday)
	first := r.id

	// A second agent on the same mail server, with a sequence ready.
	r.createAgent(agentName(2))
	r.addMailboxes("dan@" + poolDomain)
	r.sites.add(second, "Family dentistry in Springfield.")
	r.createCampaign(importedCampaign())
	r.addLead(second, true)
	r.runAll()
	r.pass(time.Hour)
	r.requireWaiting("sequence", second)
	other := r.id
	r.switchTo(first)

	rows := []string{followUp.row(true)}
	r.sites.add(followUp, "Family dentistry in Springfield.")
	for _, b := range nineteen {
		r.sites.add(b, "Family dentistry in Springfield.")
		rows = append(rows, b.row(true))
	}
	r.importCSV(strings.Join(rows, "\n") + "\n")
	r.runAll()
	r.pass(time.Hour)

	// The follow-up's first email goes late on Thursday, so its second, four
	// days on, is due late on Monday, after the nineteen.
	r.settle(thursday.Add(150 * time.Minute))
	r.approve("sequence", followUp)
	r.runUntil(thursday.Add(4*time.Hour), followUp.name+"'s first email", func() bool { return r.sentTo(followUp) == 1 })
	monday := thursday.AddDate(0, 0, 4).Add(-5 * time.Hour) // 08:00, before working hours
	r.settle(monday)
	for _, b := range nineteen {
		r.approve("sequence", b)
	}
	before := len(r.outreach())
	r.runUntil(monday.Add(9*time.Hour), followUp.name+"'s follow-up", func() bool { return r.sentTo(followUp) == 2 })
	today := r.outreach()[before:]
	if len(today) != 20 || !slices.Contains(today[19].To, followUp.address()) {
		t.Fatalf("Monday's messages up to the follow-up: %d, the last to %v; want 19 then the follow-up",
			len(today), today[len(today)-1].To)
	}

	// The day is full: an approved reply, an approved first contact and the
	// second agent's approved first contact all wait.
	r.approve("reply", waits)
	r.approve("sequence", waitsAgain)
	r.switchTo(other)
	r.approve("sequence", second)
	r.switchTo(first)
	tuesday := monday.Add(16 * time.Hour) // 00:00
	r.settle(tuesday)
	if n := len(r.outreach()) - before; n != 20 {
		t.Fatalf("the mail server sent %d messages on Monday, want the ceiling of 20", n)
	}
	for _, b := range []business{waits, waitsAgain, second} {
		if n := r.sentTo(b); n != map[business]int{waits: 1}[b] {
			t.Errorf("%d messages went to %s on Monday after the twentieth", n, b.name)
		}
	}

	r.requireHeld("fleet_server_cap")
	r.switchTo(other)
	r.requireHeld("fleet_server_cap")
	r.switchTo(first)

	r.runUntil(tuesday.Add(17*time.Hour), "Tuesday's three messages", func() bool {
		return r.sentTo(waits) == 2 && r.sentTo(waitsAgain) == 1 && r.sentTo(second) == 1
	})
	sent := r.outreach()[before+20:]
	reply := slices.IndexFunc(sent, func(m emailtest.RawMessage) bool { return slices.Contains(m.To, waits.address()) })
	contact := slices.IndexFunc(sent, func(m emailtest.RawMessage) bool { return slices.Contains(m.To, waitsAgain.address()) })
	if reply < 0 || reply > contact {
		t.Errorf("on Tuesday the first contact went before the reply (positions %d and %d)", contact, reply)
	}
}

// requireHeld fails unless the agent's guard held a send for reason.
func (r *r9) requireHeld(reason string) {
	r.t.Helper()
	if !slices.Contains(r.blocked(), reason) {
		r.t.Errorf("agent %s held no send for %s: %v", r.id, reason, r.blocked())
	}
}

func (r *r9) restartStep(t *testing.T) {
	var sendJob, tickJob int64
	r.check(r.db().QueryRowContext(r.ctx, `SELECT max(id) FROM jobs WHERE kind = 'message.send' AND status = 'done'`).
		Scan(&sendJob), "finding the last send")
	r.check(r.db().QueryRowContext(r.ctx, `SELECT max(id) FROM jobs WHERE kind = 'sequence.tick'`).Scan(&tickJob),
		"finding the last tick")
	sent := r.outreach()
	// The harness plays the process: the service is killed while both jobs
	// run, after the email went out and before either was marked done, then
	// started again (PM decision, CO-195).
	_, err := r.db().ExecContext(r.ctx, `UPDATE jobs SET status = 'running', finished_at = NULL WHERE id IN (?, ?)`,
		sendJob, tickJob)
	r.check(err, "leaving the jobs running")
	restarted := r.clock.Now()
	r.check(r.host.Stop(r.ctx, r.id), "stopping the agent")
	r.check(r.host.Start(r.ctx, r.id), "starting the agent")
	r.switchTo(r.id)

	r.runAll()
	for _, id := range []int64{sendJob, tickJob} {
		var status string
		r.check(r.db().QueryRowContext(r.ctx, `SELECT status FROM jobs WHERE id = ?`, id).Scan(&status), "reading a job")
		if status != "done" {
			t.Errorf("job %d after the restart is %s, want run again and done", id, status)
		}
	}
	if n := len(r.outreach()); n != len(sent) {
		t.Errorf("the re-run sent %d more messages", n-len(sent))
	}
	r.pass(tick)
	var ticks int
	r.check(r.db().QueryRowContext(r.ctx, `SELECT COUNT(*) FROM jobs WHERE kind = 'sequence.tick' AND id > ?`,
		tickJob).Scan(&ticks), "counting ticks")
	if ticks == 0 {
		t.Errorf("sequence.tick's schedule enqueued nothing after the restart at %v", restarted)
	}
	ids := map[string]bool{}
	for _, m := range r.outreach() {
		id := parseMail(t, m).Header.Get("Message-ID")
		if ids[id] {
			t.Errorf("message %s was sent twice", id)
		}
		ids[id] = true
	}
}

func (r *r9) stopStep(t *testing.T) {
	calls := r.calls()
	raw := r.lastTo(waitsAgain)
	r.mail.DeliverTo(raw.From, fmt.Sprintf("From: %s <%s>\nTo: %s\nSubject: unsubscribe\nDate: %s\n"+
		"Message-ID: <unsubscribe.%d@%s>\n\n", waitsAgain.name, waitsAgain.address(), raw.From,
		r.clock.Now().Format(time.RFC1123Z), r.clock.Now().UnixNano(), waitsAgain.host))
	auto := r.lastTo(nineteen[0])
	m := parseMail(t, auto)
	r.mail.DeliverTo(auto.From, fmt.Sprintf("From: %s <%s>\nTo: %s\nSubject: Automatic reply: %s\n"+
		"Auto-Submitted: auto-replied\nDate: %s\nMessage-ID: <away.%d@%s>\nIn-Reply-To: %s\n"+
		"Content-Type: text/plain; charset=utf-8\n\nI am out of the office until Monday. Please remove me from your list.\n",
		nineteen[0].name, nineteen[0].address(), auto.From, m.Header.Get("Subject"),
		r.clock.Now().Format(time.RFC1123Z), r.clock.Now().UnixNano(), nineteen[0].host, m.Header.Get("Message-ID")))
	r.pass(tick)

	for _, b := range []business{waitsAgain, nineteen[0]} {
		v := r.leadOf(b)
		if v.Lead.Stage != "do_not_contact" || v.Contact.Reason != "do_not_contact" {
			t.Errorf("%s after its stop = %s, contact %+v; want do_not_contact", b.name, v.Lead.Stage, v.Contact)
		}
		var planned, cancelled int
		r.check(r.db().QueryRowContext(r.ctx, `SELECT COUNT(*) FILTER (WHERE status IN ('approved', 'scheduled')),
			COUNT(*) FILTER (WHERE status = 'cancelled') FROM messages WHERE lead_id = ? AND direction = 'out'`,
			v.Lead.ID).Scan(&planned, &cancelled), "counting planned steps")
		if planned != 0 || cancelled != 2 {
			t.Errorf("%s's steps after its stop: %d planned, %d cancelled; want none planned, 2 cancelled",
				b.name, planned, cancelled)
		}
	}
	if got := r.calls(); !maps.Equal(got, calls) {
		t.Errorf("the stops called the model: %v, then %v", calls, got)
	}
}
