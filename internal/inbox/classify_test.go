package inbox_test

import (
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/leads"
	"github.com/riyanhossain/clientoutreach/internal/message"
	"github.com/riyanhossain/clientoutreach/internal/safety"
)

func itoa(id int64) string { return strconv.FormatInt(id, 10) }

func classReply(class string) string {
	return `{"class":"` + class + `","summary":"The lead wrote back."}`
}

func draftReply(body string, missing ...string) string {
	b, _ := json.Marshal(map[string]any{"body": body, "missing_facts": append([]string{}, missing...)})
	return string(b)
}

const (
	callDraft = "Thanks for getting back to me. Would a short call suit you? Pick any time here: https://book.example.com/call"
	ackDraft  = "Thanks for letting me know. I will check back in a few months."
)

// quotedFooter is how a mail client quotes the bot's first message under a
// reply.
const quotedFooter = "\n\nOn Mon, 16 Nov 2026 at 10:00, Example Owner <outreach@example.com> wrote:\n" +
	"> Step one.\n>\n> If you'd rather not hear from me, reply with \"stop\" and I won't contact you again."

func TestStopWordsNeedNoModelCall(t *testing.T) {
	for _, tc := range []struct {
		body     string
		wantStop bool
	}{
		{"STOP", true},
		{"please unsubscribe me", true},
		{"remove me from your list", true},
		{"Stop." + quotedFooter, true},
		{strings.TrimLeft(quotedFooter, "\n") + "\n\nSTOP", true},
		{"On Mon, 16 Nov 2026 at 10:00, Example Owner <\noutreach@example.com> wrote:\n> Step one.\nstop", true},
		{"> Step one.\nPlease remove me.\n> If you'd rather not hear from me, reply with \"stop\".", true},
		{"Please don’t contact me again.", true},
		{"Thanks, but we're not looking for anything right now." + quotedFooter, false},
		{"Sure, send details.\n\n> To unsubscribe from this newsletter, click here.", false},
	} {
		t.Run(tc.body, func(t *testing.T) {
			e := newEnv(t, classReply("not_interested"))
			s, reply := e.received(t, "acme", tc.body)

			if err := e.classify(t, reply.ID); err != nil {
				t.Fatalf("classify: %v", err)
			}

			got := e.stored(t, reply.ExternalID).Classification
			calls := len(e.model.Requests())
			if tc.wantStop && (got != "stop" || calls != 0) {
				t.Errorf("class = %q with %d model calls, want stop with none", got, calls)
			}
			if !tc.wantStop && (got != "not_interested" || calls != 1) {
				t.Errorf("class = %q with %d model calls, want the model's not_interested from one call", got, calls)
			}
			if tc.wantStop && e.stage(t, s.lead) != leads.StageDoNotContact {
				t.Errorf("lead stage = %s, want do_not_contact", e.stage(t, s.lead))
			}
		})
	}
}

func TestStopSuppressesAddressLeadAndBusinessDomain(t *testing.T) {
	t.Run("business domain", func(t *testing.T) {
		e := newEnv(t)
		s, reply := e.received(t, "acme", "Please unsubscribe me.")

		if err := e.classify(t, reply.ID); err != nil {
			t.Fatalf("classify: %v", err)
		}

		for kind, value := range map[string]string{"email": s.address, "lead": itoa(s.lead), "domain": "acme.example.com"} {
			if n := e.count(t, `SELECT COUNT(*) FROM suppressions WHERE kind = ? AND value = ?`, kind, value); n != 1 {
				t.Errorf("%s suppression of %s stored %d times, want 1", kind, value, n)
			}
		}
		if got := e.suppressed(t, s.lead, "new.person@elsewhere.example.org"); got != safety.MatchExact {
			t.Errorf("a send to the lead at a new address = %s, want exact", got)
		}
		if got := e.stage(t, s.lead); got != leads.StageDoNotContact {
			t.Errorf("lead stage = %s, want do_not_contact", got)
		}
		if drafts, _ := e.replyDrafts(t, s.lead); len(drafts) != 0 {
			t.Errorf("%d reply drafts, want none", len(drafts))
		}
	})
	t.Run("free-mail domain", func(t *testing.T) {
		e := newEnv(t)
		s := e.contactedAt(t, "solo", "https://gmail.com", "info@gmail.com")
		e.replyFrom(s.address, "solo", "reply.solo@example.net", "remove me")
		e.refresh(t)

		if err := e.classify(t, e.stored(t, "reply.solo@example.net").ID); err != nil {
			t.Fatalf("classify: %v", err)
		}

		if n := e.count(t, `SELECT COUNT(*) FROM suppressions WHERE kind = 'domain'`); n != 0 {
			t.Errorf("%d domain suppressions, want 0 for a free-mail domain", n)
		}
		if n := e.count(t, `SELECT COUNT(*) FROM suppressions WHERE kind IN ('email', 'lead')`); n != 2 {
			t.Errorf("%d address and lead suppressions, want 2", n)
		}
	})
}

func TestActionsPerClass(t *testing.T) {
	for _, tc := range []struct {
		class        string
		draft        string
		wantStage    leads.Stage
		wantDrafts   int
		wantUrgent   bool
		wantAlert    string
		wantFollowUp bool
	}{
		{"interested", draftReply(callDraft), leads.StagePositive, 1, true, "hot_lead", false},
		{"question", draftReply("We build both websites and mobile apps."), leads.StageReplied, 1, true, "", false},
		{"not_now", draftReply(ackDraft), leads.StageReplied, 1, false, "", true},
		{"not_interested", "", leads.StageLost, 0, false, "", false},
		{"stop", "", leads.StageDoNotContact, 0, false, "", false},
		{"spam", "", leads.StageReplied, 0, false, "", false},
		{"out_of_office", "", leads.StageReplied, 0, false, "", false},
		{"other", "", leads.StageReplied, 0, false, "needs_review", false},
	} {
		t.Run(tc.class, func(t *testing.T) {
			replies := []string{classReply(tc.class)}
			if tc.draft != "" {
				replies = append(replies, tc.draft)
			}
			e := newEnv(t, replies...)
			s, reply := e.received(t, "acme", "A reply that needs the model.")

			if err := e.classify(t, reply.ID); err != nil {
				t.Fatalf("classify: %v", err)
			}

			if got := e.stored(t, reply.ExternalID).Classification; got != tc.class {
				t.Errorf("stored class = %q, want %q", got, tc.class)
			}
			if n := e.count(t, `SELECT COUNT(*) FROM actions WHERE type = 'reply.classified' AND lead_id = ?`, s.lead); n != 1 {
				t.Errorf("reply.classified recorded %d times, want 1", n)
			}
			if got := e.stage(t, s.lead); got != tc.wantStage {
				t.Errorf("lead stage = %s, want %s", got, tc.wantStage)
			}
			drafts, urgent := e.replyDrafts(t, s.lead)
			if len(drafts) != tc.wantDrafts || (len(drafts) == 1 && urgent[0] != tc.wantUrgent) {
				t.Errorf("reply drafts = %d (urgent %v), want %d (urgent %v)", len(drafts), urgent, tc.wantDrafts, tc.wantUrgent)
			}
			for _, kind := range []string{"hot_lead", "needs_review"} {
				want := 0
				if kind == tc.wantAlert {
					want = 1
				}
				if got := len(e.alerts(t, kind, s.lead)); got != want {
					t.Errorf("%d %s alerts, want %d", got, kind, want)
				}
			}
			if _, _, ok := e.job(t, "inbox.followup", "followup:"+itoa(reply.ID)); ok != tc.wantFollowUp {
				t.Errorf("follow-up queued = %v, want %v", ok, tc.wantFollowUp)
			}
		})
	}
}

func TestInterestedCreatesUrgentReplyItemAndAlert(t *testing.T) {
	e := newEnv(t, classReply("interested"), draftReply(callDraft))
	s, reply := e.received(t, "acme", "Yes, I'd like to talk. When are you free?")

	if err := e.classify(t, reply.ID); err != nil {
		t.Fatalf("classify: %v", err)
	}

	drafts, urgent := e.replyDrafts(t, s.lead)
	if len(drafts) != 1 || !urgent[0] {
		t.Fatalf("reply drafts = %d (urgent %v), want one urgent", len(drafts), urgent)
	}
	d := drafts[0]
	if want := callDraft + "\n\nExample Owner\nExample Studio"; d.Body != want {
		t.Errorf("draft body = %q, want %q", d.Body, want)
	}
	if strings.Contains(d.Body, message.OptOutLine) || strings.Contains(d.Body, profile.BusinessAddress) {
		t.Errorf("draft body %q repeats the opt-out line or address", d.Body)
	}
	if d.Status != message.StatusDraft || d.Direction != message.DirectionOut || d.To != s.address ||
		d.InReplyTo != reply.ExternalID || d.Subject != "Re: Quick idea" || d.PromptID != "inbox.reply" {
		t.Errorf("draft = %+v, want an outbound draft to %s in reply to %s", d, s.address, reply.ExternalID)
	}
	if got := e.alerts(t, "hot_lead", s.lead); len(got) != 1 {
		t.Errorf("hot_lead alerts = %q, want one", got)
	}
	reqs := e.model.Requests()
	if len(reqs) != 2 || reqs[0].Task != "classify" || reqs[0].PromptID != "inbox.classify" || !reqs[0].JSON ||
		reqs[1].Task != "reply" || reqs[1].PromptID != "inbox.reply" || !reqs[1].JSON {
		t.Fatalf("model requests = %+v, want classify then reply, both JSON", reqs)
	}
	if !strings.Contains(reqs[1].User, profile.BookingURL) || !strings.Contains(reqs[1].User, "When are you free?") {
		t.Errorf("reply prompt %q lacks the booking link or the lead's message", reqs[1].User)
	}
}

func TestQuestionWithMissingFactsEscalates(t *testing.T) {
	e := newEnv(t, classReply("question"), draftReply("", "the price of a mobile app"))
	s, reply := e.received(t, "acme", "How much would an app cost?")

	if err := e.classify(t, reply.ID); err != nil {
		t.Fatalf("classify: %v", err)
	}

	if drafts, _ := e.replyDrafts(t, s.lead); len(drafts) != 0 {
		t.Errorf("%d reply drafts submitted, want none", len(drafts))
	}
	if n := e.count(t, `SELECT COUNT(*) FROM messages WHERE direction = 'out' AND status = 'draft'`); n != 0 {
		t.Errorf("%d drafts stored, want none", n)
	}
	if got := e.alerts(t, "needs_review", s.lead); len(got) != 1 {
		t.Errorf("needs_review alerts = %q, want one", got)
	}
	if n := e.count(t, `SELECT COUNT(*) FROM actions WHERE type = 'draft.escalated' AND lead_id = ?`, s.lead); n != 1 {
		t.Errorf("draft.escalated recorded %d times, want 1", n)
	}
}

func TestReplyDraftWithProblemsIsRetriedOnceThenEscalated(t *testing.T) {
	bad := draftReply("See our work at https://unrelated.example.org")
	t.Run("fixed on retry", func(t *testing.T) {
		e := newEnv(t, classReply("question"), bad, draftReply("We build websites and mobile apps."))
		s, reply := e.received(t, "acme", "What do you build?")

		if err := e.classify(t, reply.ID); err != nil {
			t.Fatalf("classify: %v", err)
		}

		if drafts, _ := e.replyDrafts(t, s.lead); len(drafts) != 1 {
			t.Errorf("%d reply drafts, want 1", len(drafts))
		}
		if reqs := e.model.Requests(); len(reqs) != 3 || !strings.Contains(reqs[2].User, "unrelated.example.org") {
			t.Errorf("the retry does not list the problem: %+v", reqs)
		}
	})
	t.Run("still wrong", func(t *testing.T) {
		e := newEnv(t, classReply("question"), bad, bad)
		s, reply := e.received(t, "acme", "What do you build?")

		if err := e.classify(t, reply.ID); err != nil {
			t.Fatalf("classify: %v", err)
		}

		if drafts, _ := e.replyDrafts(t, s.lead); len(drafts) != 0 {
			t.Errorf("%d reply drafts, want none", len(drafts))
		}
		if got := e.alerts(t, "needs_review", s.lead); len(got) != 1 {
			t.Errorf("needs_review alerts = %q, want one", got)
		}
	})
}

func TestNotNowSchedulesFollowUpAfterSixtyDays(t *testing.T) {
	e := newEnv(t, classReply("not_now"), draftReply(ackDraft))
	s, reply := e.received(t, "acme", "Not right now, maybe next year.")

	if err := e.classify(t, reply.ID); err != nil {
		t.Fatalf("classify: %v", err)
	}

	payload, runAt, ok := e.job(t, "inbox.followup", "followup:"+itoa(reply.ID))
	if !ok {
		t.Fatal("no inbox.followup job queued")
	}
	if want := t0.Add(60 * 24 * time.Hour); !runAt.Equal(want) {
		t.Errorf("follow-up runs at %v, want %v", runAt, want)
	}
	if drafts, urgent := e.replyDrafts(t, s.lead); len(drafts) != 1 || urgent[0] {
		t.Errorf("reply drafts = %d (urgent %v), want one not urgent", len(drafts), urgent)
	}

	if err := e.inbox.HandleFollowUp(t.Context(), json.RawMessage(payload)); err != nil {
		t.Fatalf("follow-up: %v", err)
	}
	if got := e.alerts(t, "needs_review", s.lead); len(got) != 1 || got[0] != "Time to follow up with acme" {
		t.Errorf("needs_review alerts = %q, want [Time to follow up with acme]", got)
	}
}

func TestMalformedClassificationIsRetried(t *testing.T) {
	e := newEnv(t, "not json", `{"class":"maybe","summary":"Unsure."}`, `{"summary":"No class."}`, classReply("spam"))
	_, reply := e.received(t, "acme", "Buy cheap watches.")

	for range 3 {
		if err := e.classify(t, reply.ID); err == nil {
			t.Fatal("classify accepted a malformed reply")
		}
		if got := e.stored(t, reply.ExternalID).Classification; got != "" {
			t.Fatalf("class stored after a malformed reply: %q", got)
		}
	}
	if err := e.classify(t, reply.ID); err != nil {
		t.Fatalf("classify: %v", err)
	}
	if got := e.stored(t, reply.ExternalID).Classification; got != "spam" {
		t.Errorf("class = %q, want spam", got)
	}
}

func TestIsBotThread(t *testing.T) {
	e := newEnv(t)
	e.received(t, "acme", "Thanks.")

	for _, tc := range []struct {
		name string
		ids  []string
		want bool
	}{
		{"the bot's message among others", []string{"unknown@example.org", firstID("acme")}, true},
		{"only unknown ids", []string{"unknown@example.org"}, false},
		{"a lead's reply is not the bot's", []string{"reply.acme@example.net"}, false},
		{"no ids", nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := e.inbox.IsBotThread(t.Context(), tc.ids); got != tc.want {
				t.Errorf("IsBotThread(%q) = %v, want %v", tc.ids, got, tc.want)
			}
		})
	}
}

func TestModelFailureLeavesReplyUnclassifiedForRetry(t *testing.T) {
	e := newEnv(t, classReply("spam"))
	_, reply := e.received(t, "acme", "Buy cheap watches.")
	e.model.FailNext(errors.New("model unavailable"))

	if err := e.classify(t, reply.ID); err == nil {
		t.Fatal("classify succeeded while the model failed")
	}
	if got := e.stored(t, reply.ExternalID).Classification; got != "" {
		t.Fatalf("class stored after a model failure: %q", got)
	}
	if err := e.classify(t, reply.ID); err != nil {
		t.Fatalf("retry: %v", err)
	}
	if got := e.stored(t, reply.ExternalID).Classification; got != "spam" {
		t.Errorf("class = %q, want spam", got)
	}
}

func TestClassifiedReplyIsNotClassifiedAgain(t *testing.T) {
	e := newEnv(t, classReply("spam"))
	_, reply := e.received(t, "acme", "Buy cheap watches.")

	for range 2 {
		if err := e.classify(t, reply.ID); err != nil {
			t.Fatalf("classify: %v", err)
		}
	}

	if n := len(e.model.Requests()); n != 1 {
		t.Errorf("model called %d times, want 1", n)
	}
}

func TestUndecodableReplyDraftGetsTheOneRetry(t *testing.T) {
	e := newEnv(t, classReply("question"), "Sure! Here is my answer.", draftReply("We build websites and mobile apps."))
	s, reply := e.received(t, "acme", "What do you build?")

	if err := e.classify(t, reply.ID); err != nil {
		t.Fatalf("classify: %v", err)
	}

	if drafts, _ := e.replyDrafts(t, s.lead); len(drafts) != 1 {
		t.Errorf("%d reply drafts, want 1", len(drafts))
	}
}
