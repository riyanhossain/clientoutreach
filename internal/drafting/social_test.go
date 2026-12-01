package drafting_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/leads"
	"github.com/riyanhossain/clientoutreach/internal/llm"
	"github.com/riyanhossain/clientoutreach/internal/message"
	"github.com/riyanhossain/clientoutreach/internal/safety"
	"github.com/riyanhossain/clientoutreach/internal/settings"
	"github.com/riyanhossain/clientoutreach/internal/signals"
)

func TestCommentDraftFromAnIntentPost(t *testing.T) {
	const brief = "Offer one practical tip on mobile booking flows."
	const postText = "Looking for someone to rebuild our clinic booking flow in Go."
	const draftBody = "We build booking flows in Go and React; happy to share how we keep them fast on phones."

	e := newSocialEnv(t, socialReply(t, draftBody))
	lead := e.person(t, "Alex Example", socialHandle)
	campID := e.socialCampaign(t, "LinkedIn Clinics", brief)
	sigID := e.record(t, signals.Signal{
		LeadID: lead.ID, CampaignID: campID, Kind: "intent_post",
		URL: socialPost, Text: postText, ExternalID: "post-101",
	})

	e.run(t)

	reqs := e.llm.Requests()
	if len(reqs) != 1 {
		t.Fatalf("model requests = %d, want 1", len(reqs))
	}
	r := reqs[0]
	if r.Task != "draft" || r.PromptID != "social.v1" || r.PromptVersion != 1 || !r.JSON || r.LeadID != lead.ID {
		t.Errorf("request = task %q prompt %q v%d json %v lead %d, want draft social.v1 v1 true %d",
			r.Task, r.PromptID, r.PromptVersion, r.JSON, r.LeadID, lead.ID)
	}
	for _, want := range []string{brief, postText, profile.Services[0], "quoted"} {
		if !strings.Contains(r.User, want) {
			t.Errorf("user prompt lacks %q:\n%s", want, r.User)
		}
	}
	if strings.Contains(r.User, profile.BookingURL) {
		t.Errorf("comment prompt should omit booking link:\n%s", r.User)
	}

	ms, err := e.messages.ListByLead(t.Context(), lead.ID)
	if err != nil || len(ms) != 1 {
		t.Fatalf("messages = %+v, err = %v; want 1", ms, err)
	}
	m := ms[0]
	if m.Channel != "linkedin" || m.Action != "comment" || m.To != socialPost || m.Body != draftBody ||
		m.Status != message.StatusDraft || m.Direction != message.DirectionOut || m.EnrollmentID != 0 ||
		m.PromptID != "social.v1" || m.PromptVersion != 1 || m.Model != "llmtest/fake" {
		t.Errorf("message = %+v, want linkedin comment draft to %s with prompt social.v1", m, socialPost)
	}

	e.assertPendingSocial(t, lead.ID, m.ID)
	if sg, err := e.signals.Get(t.Context(), sigID); err != nil || sg.DraftedAt.IsZero() {
		t.Errorf("signal drafted_at = %v, err = %v; want non-zero", sg.DraftedAt, err)
	}
	created := e.actions(t, actionlog.DraftCreated)
	if len(created) != 1 || created[0].Channel != "linkedin" || created[0].CampaignID != campID ||
		created[0].PromptID != "social.v1" || created[0].Detail["action"] != "comment" {
		t.Errorf("draft.created = %+v, want one linkedin comment action", created)
	}
}

func TestConnectDraftNamesTheReply(t *testing.T) {
	const replyText = "Thanks, our checkout page is where mobile visitors drop off."
	const noteBody = "Appreciate your reply about mobile checkout drop-offs — would love to connect."

	e := newSocialEnv(t, socialReply(t, noteBody))
	lead := e.person(t, "Alex Example", socialHandle)
	sigID := e.record(t, signals.Signal{
		LeadID: lead.ID, Kind: "comment_reply",
		URL: socialPost, Text: replyText, ExternalID: "reply-1",
	})

	e.run(t)

	reqs := e.llm.Requests()
	if len(reqs) != 1 {
		t.Fatalf("model requests = %d, want 1", len(reqs))
	}
	if !strings.Contains(reqs[0].User, replyText) || !strings.Contains(strings.ToLower(reqs[0].User), "reply") {
		t.Errorf("user prompt does not ask to name the reply:\n%s", reqs[0].User)
	}
	if strings.Contains(reqs[0].User, "campaign_brief") {
		t.Errorf("user prompt should omit campaign_brief when signal has none:\n%s", reqs[0].User)
	}
	if strings.Contains(reqs[0].User, profile.BookingURL) {
		t.Errorf("connect prompt should omit booking link:\n%s", reqs[0].User)
	}

	ms, err := e.messages.ListByLead(t.Context(), lead.ID)
	if err != nil || len(ms) != 1 {
		t.Fatalf("messages = %+v, err = %v; want 1", ms, err)
	}
	if m := ms[0]; m.Channel != "linkedin" || m.Action != "connect" || m.To != socialHandle ||
		m.Body != noteBody || m.Status != message.StatusDraft {
		t.Errorf("message = %+v, want linkedin connect draft to %s", m, socialHandle)
	}
	e.assertPendingSocial(t, lead.ID, ms[0].ID)
	if sg, err := e.signals.Get(t.Context(), sigID); err != nil || sg.DraftedAt.IsZero() {
		t.Errorf("signal drafted_at = %v, err = %v; want non-zero", sg.DraftedAt, err)
	}
}

func TestMessageDraftAfterAcceptance(t *testing.T) {
	body := "Thanks for connecting! If you want to walk through a redesign, you can pick a time at " + profile.BookingURL
	e := newSocialEnv(t, socialReply(t, body))
	lead := e.person(t, "Alex Example", socialHandle)
	sigID := e.record(t, signals.Signal{
		LeadID: lead.ID, Kind: "connection_accepted", ExternalID: "accept-1",
	})

	e.run(t)

	reqs := e.llm.Requests()
	if len(reqs) != 1 || !strings.Contains(reqs[0].User, profile.BookingURL) {
		t.Fatalf("requests = %+v, want 1 carrying booking link", reqs)
	}
	ms, err := e.messages.ListByLead(t.Context(), lead.ID)
	if err != nil || len(ms) != 1 {
		t.Fatalf("messages = %+v, err = %v; want 1", ms, err)
	}
	if m := ms[0]; m.Channel != "linkedin" || m.Action != "message" || m.To != socialHandle ||
		m.Body != body || m.Status != message.StatusDraft {
		t.Errorf("message = %+v, want linkedin message draft to %s", m, socialHandle)
	}
	e.assertPendingSocial(t, lead.ID, ms[0].ID)
	if sg, err := e.signals.Get(t.Context(), sigID); err != nil || sg.DraftedAt.IsZero() {
		t.Errorf("signal drafted_at = %v, err = %v; want non-zero", sg.DraftedAt, err)
	}
}

func TestAnswerDraftForAMessage(t *testing.T) {
	const inbound = "Do you work with Go and React, and when could you start?"
	body := "Yes, we work with Go and React and take two projects a month. You can pick a time at " + profile.BookingURL
	e := newSocialEnv(t, socialReply(t, body))
	lead := e.person(t, "Alex Example", socialHandle)
	sigID := e.record(t, signals.Signal{
		LeadID: lead.ID, Kind: "message", Text: inbound, ExternalID: "msg-1",
	})

	e.run(t)

	reqs := e.llm.Requests()
	if len(reqs) != 1 || !strings.Contains(reqs[0].User, inbound) {
		t.Fatalf("requests = %+v, want 1 quoting the inbound message", reqs)
	}
	ms, err := e.messages.ListByLead(t.Context(), lead.ID)
	if err != nil || len(ms) != 1 {
		t.Fatalf("messages = %+v, err = %v; want 1", ms, err)
	}
	if m := ms[0]; m.Channel != "linkedin" || m.Action != "message" || m.To != socialHandle ||
		m.Body != body || m.Status != message.StatusDraft {
		t.Errorf("message = %+v, want linkedin message answer to %s", m, socialHandle)
	}
	e.assertPendingSocial(t, lead.ID, ms[0].ID)
	if sg, err := e.signals.Get(t.Context(), sigID); err != nil || sg.DraftedAt.IsZero() {
		t.Errorf("signal drafted_at = %v, err = %v; want non-zero", sg.DraftedAt, err)
	}
}

func TestNoMoreDraftsThanADaysCap(t *testing.T) {
	t.Run("default daily cap stops comments while another action still drafts", func(t *testing.T) {
		replies := make([]string, 0, 15)
		for i := range 15 {
			replies = append(replies, socialReply(t, fmt.Sprintf("Helpful reply number %d.", i+1)))
		}
		e := newSocialEnv(t, replies...)
		var postIDs []int64
		for i := range 12 {
			h := fmt.Sprintf("in/person-%d", i+1)
			l := e.person(t, fmt.Sprintf("Person %d", i+1), h)
			id := e.record(t, signals.Signal{
				LeadID: l.ID, Kind: "intent_post",
				URL:        fmt.Sprintf("https://www.linkedin.com/feed/update/urn:li:activity:%d", i+1),
				Text:       "Need help with our site.",
				ExternalID: fmt.Sprintf("post-%d", i+1),
				At:         t0.Add(time.Duration(i) * time.Minute),
			})
			postIDs = append(postIDs, id)
		}
		acceptedLead := e.person(t, "Accepted Lead", "in/accepted-example")
		acceptedID := e.record(t, signals.Signal{
			LeadID: acceptedLead.ID, Kind: "connection_accepted",
			ExternalID: "acc-1", At: t0.Add(20 * time.Minute),
		})

		e.run(t)

		if got := len(e.llm.Requests()); got != 11 {
			t.Fatalf("model calls = %d, want 11 (10 comments + 1 message)", got)
		}
		undrafted, err := e.signals.Undrafted(t.Context(), 50)
		if err != nil {
			t.Fatalf("Undrafted: %v", err)
		}
		if len(undrafted) != 2 || undrafted[0].ID != postIDs[10] || undrafted[1].ID != postIDs[11] {
			t.Errorf("undrafted = %+v, want the 2 newest intent posts [%d %d]", undrafted, postIDs[10], postIDs[11])
		}
		if sg, err := e.signals.Get(t.Context(), acceptedID); err != nil || sg.DraftedAt.IsZero() {
			t.Errorf("accepted signal drafted_at = %v, err = %v; want drafted", sg.DraftedAt, err)
		}
	})

	t.Run("approved and scheduled drafts count toward the cap", func(t *testing.T) {
		e := newSocialEnv(t, socialReply(t, "Draft 1."), socialReply(t, "Draft 2."))
		if err := e.settings.Set(t.Context(), "caps", []settings.Cap{
			{Channel: "linkedin", Action: "comment", PerDay: 3},
		}); err != nil {
			t.Fatalf("setting caps: %v", err)
		}
		lead := e.person(t, "Alex Example", socialHandle)
		var scheduledID int64
		for _, status := range []string{message.StatusApproved, message.StatusScheduled} {
			id, err := e.messages.Insert(t.Context(), message.Message{
				LeadID: lead.ID, Channel: "linkedin", Direction: message.DirectionOut,
				Action: "comment", To: socialPost, Body: "Existing.", Status: status,
			})
			if err != nil {
				t.Fatalf("inserting existing message: %v", err)
			}
			if status == message.StatusScheduled {
				scheduledID = id
			}
		}
		for i := range 2 {
			e.record(t, signals.Signal{
				LeadID: lead.ID, Kind: "intent_post",
				URL:        fmt.Sprintf("https://www.linkedin.com/feed/update/urn:li:activity:%d", 200+i),
				Text:       "Need website help.",
				ExternalID: fmt.Sprintf("cap-post-%d", i),
				At:         t0.Add(time.Duration(i) * time.Minute),
			})
		}

		e.run(t)

		if got := len(e.llm.Requests()); got != 1 {
			t.Fatalf("model calls = %d, want 1 (cap 3 minus 2 existing)", got)
		}
		if undrafted, err := e.signals.Undrafted(t.Context(), 10); err != nil || len(undrafted) != 1 {
			t.Fatalf("undrafted = %+v, err = %v; want 1 left for later", undrafted, err)
		}

		// Once a scheduled comment goes out, the next pass drafts the waiting signal.
		if err := e.messages.SetStatus(t.Context(), scheduledID, message.StatusSent); err != nil {
			t.Fatalf("SetStatus: %v", err)
		}
		e.run(t)
		if got := len(e.llm.Requests()); got != 2 {
			t.Fatalf("model calls after send = %d, want 2", got)
		}
		if undrafted, err := e.signals.Undrafted(t.Context(), 10); err != nil || len(undrafted) != 0 {
			t.Errorf("undrafted after room opened = %+v, err = %v; want 0", undrafted, err)
		}
	})
}

func TestSuppressedPeopleGetNoDraft(t *testing.T) {
	cases := map[string]func(t *testing.T, e socialEnv, l leads.Lead){
		"do_not_contact stage": func(t *testing.T, e socialEnv, l leads.Lead) {
			if err := e.leads.SetStage(t.Context(), l.ID, leads.StageDoNotContact, "stop"); err != nil {
				t.Fatalf("SetStage: %v", err)
			}
		},
		"suppressed lead": func(t *testing.T, e socialEnv, l leads.Lead) {
			if err := e.guard.Suppress(t.Context(), safety.Suppression{
				Kind: "lead", LeadID: l.ID, Reason: "stop",
			}); err != nil {
				t.Fatalf("Suppress lead: %v", err)
			}
		},
		"suppressed handle": func(t *testing.T, e socialEnv, _ leads.Lead) {
			if err := e.guard.Suppress(t.Context(), safety.Suppression{
				Kind: "handle", Value: "@IN/Alex-Example", Reason: "stop",
			}); err != nil {
				t.Fatalf("Suppress handle: %v", err)
			}
		},
		"suppressed email identity": func(t *testing.T, e socialEnv, l leads.Lead) {
			if err := e.leads.AddIdentity(t.Context(), leads.Identity{
				LeadID: l.ID, Channel: "email", Kind: "email", Value: "alex@example.org", Published: true,
			}); err != nil {
				t.Fatalf("AddIdentity: %v", err)
			}
			if err := e.guard.Suppress(t.Context(), safety.Suppression{
				Kind: "email", Value: "alex@example.org", Reason: "stop",
			}); err != nil {
				t.Fatalf("Suppress email: %v", err)
			}
		},
		"suppressed domain": func(t *testing.T, e socialEnv, l leads.Lead) {
			if err := e.leads.AddIdentity(t.Context(), leads.Identity{
				LeadID: l.ID, Channel: "email", Kind: "email", Value: "alex@clinic.example.org", Published: true,
			}); err != nil {
				t.Fatalf("AddIdentity: %v", err)
			}
			if err := e.guard.Suppress(t.Context(), safety.Suppression{
				Kind: "domain", Value: "clinic.example.org", Reason: "stop",
			}); err != nil {
				t.Fatalf("Suppress domain: %v", err)
			}
		},
	}

	for name, suppress := range cases {
		t.Run(name, func(t *testing.T) {
			e := newSocialEnv(t, socialReply(t, "Should never be requested."))
			lead := e.person(t, "Alex Example", socialHandle)
			suppress(t, e, lead)
			sigID := e.record(t, signals.Signal{
				LeadID: lead.ID, Kind: "intent_post",
				URL: socialPost, Text: "Need a developer.", ExternalID: "sup-1",
			})

			e.run(t)

			if got := len(e.llm.Requests()); got != 0 {
				t.Errorf("model calls = %d, want 0", got)
			}
			if ms, err := e.messages.ListByLead(t.Context(), lead.ID); err != nil || len(ms) != 0 {
				t.Errorf("messages = %+v, err = %v; want 0", ms, err)
			}
			if items, err := e.approvals.Pending(t.Context()); err != nil || len(items) != 0 {
				t.Errorf("pending approvals = %+v, err = %v; want 0", items, err)
			}
			if es := e.actions(t, actionlog.DraftEscalated); len(es) != 0 {
				t.Errorf("draft.escalated = %+v, want 0", es)
			}
			if sg, err := e.signals.Get(t.Context(), sigID); err != nil || sg.DraftedAt.IsZero() {
				t.Errorf("signal drafted_at = %v, err = %v; want marked drafted", sg.DraftedAt, err)
			}
		})
	}
}

func TestSocialModelErrorLeavesSignalUndrafted(t *testing.T) {
	e := newSocialEnv(t)
	e.llm.FailNext(llm.ErrBudgetExceeded)
	lead := e.person(t, "Alex Example", socialHandle)
	sigID := e.record(t, signals.Signal{
		LeadID: lead.ID, Kind: "intent_post",
		URL: socialPost, Text: "Looking for help.", ExternalID: "budget-1",
	})

	err := e.social.HandleSocial(t.Context(), nil)
	if !errors.Is(err, llm.ErrBudgetExceeded) {
		t.Fatalf("HandleSocial error = %v, want ErrBudgetExceeded", err)
	}
	if sg, err := e.signals.Get(t.Context(), sigID); err != nil || !sg.DraftedAt.IsZero() {
		t.Errorf("signal drafted_at = %v, err = %v; want still undrafted", sg.DraftedAt, err)
	}
	if items, err := e.approvals.Pending(t.Context()); err != nil || len(items) != 0 {
		t.Errorf("pending approvals = %+v, err = %v; want 0", items, err)
	}
}
