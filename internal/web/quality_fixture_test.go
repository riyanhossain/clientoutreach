package web_test

import (
	"fmt"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/approval"
	"github.com/riyanhossain/clientoutreach/internal/campaign"
	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/jobs"
	"github.com/riyanhossain/clientoutreach/internal/leads"
	"github.com/riyanhossain/clientoutreach/internal/message"
	"github.com/riyanhossain/clientoutreach/internal/notify"
	"github.com/riyanhossain/clientoutreach/internal/results"
	"github.com/riyanhossain/clientoutreach/internal/safety"
	"github.com/riyanhossain/clientoutreach/internal/settings"
	"github.com/riyanhossain/clientoutreach/internal/store/storetest"
	"github.com/riyanhossain/clientoutreach/internal/web"
)

type qualityFixture struct {
	fixture
	leads     *leads.Service
	campaigns *campaign.Service
	messages  *message.Store
	approvals *approval.Service
	results   *results.Service
	leadSeq   int
}

func newQualityFixture(t *testing.T) *qualityFixture {
	t.Helper()
	db := storetest.New(t)
	clk := clock.NewFake(t0)
	st := settings.New(db)
	if err := st.SeedCountries(t.Context()); err != nil {
		t.Fatalf("seeding countries: %v", err)
	}
	utc := settings.WorkingHours{Timezone: "UTC", StartHour: 9, EndHour: 17, Weekdays: []time.Weekday{1, 2, 3, 4, 5}}
	if err := st.Set(t.Context(), "working_hours", utc); err != nil {
		t.Fatalf("setting working hours: %v", err)
	}
	log := actionlog.New(db, clk)
	q := jobs.New(db, clk, log)
	n := notify.New(db, clk, notify.WithRunner(func(string, ...string) error { return nil }))
	g := safety.New(db, st, log, n, clk)
	ld := leads.New(db, log, clk)
	campaigns := campaign.New(db, st, ld, g, log, clk)
	approvals := approval.New(db, st, log, clk)
	messages := message.New(db, clk)
	res := results.New(db, st, clk)

	srv := httptest.NewServer(web.New(web.Deps{
		DB: db, Settings: st, Log: log, Jobs: q, Clock: clk,
		Leads: ld, Guard: g, Approvals: approvals, Notifier: n,
		Campaigns: campaigns, Messages: messages, Results: res,
	}).Handler())
	t.Cleanup(srv.Close)

	return &qualityFixture{
		fixture:   fixture{db: db, clk: clk, settings: st, log: log, jobs: q, srv: srv},
		leads:     ld,
		campaigns: campaigns,
		messages:  messages,
		approvals: approvals,
		results:   res,
	}
}

func (f *qualityFixture) at(target time.Time, fn func()) {
	d := target.Sub(f.clk.Now())
	f.clk.Advance(d)
	defer f.clk.Advance(-d)
	fn()
}

func (f *qualityFixture) addCampaign(t *testing.T, name string) campaign.Campaign {
	t.Helper()
	c, err := f.campaigns.Save(t.Context(), campaign.Campaign{
		Name: name, Segment: "A", Source: "manual", Channel: "email",
		Countries: []string{"US"}, DailyCap: 20, MinScore: 50, Status: "active",
	}, nil, nil)
	if err != nil {
		t.Fatalf("Save campaign %q: %v", name, err)
	}
	return c
}

func (f *qualityFixture) newLead(t *testing.T) leads.Lead {
	t.Helper()
	f.leadSeq++
	email := fmt.Sprintf("contact%d@shop%d.example.com", f.leadSeq, f.leadSeq)
	website := fmt.Sprintf("https://shop%d.example.com", f.leadSeq)
	l, _, err := f.leads.Upsert(t.Context(), leads.NewLead{
		Kind: "business", Name: fmt.Sprintf("Shop %d", f.leadSeq),
		Website: website, Country: "US", City: "Austin", Segment: "A",
		Source: "manual", SourceRef: email,
		Identities: []leads.Identity{{Channel: "email", Kind: "email", Value: email, Published: true}},
	})
	if err != nil {
		t.Fatalf("Upsert lead: %v", err)
	}
	if err := f.leads.SetScore(t.Context(), l.ID, 80, "good fit"); err != nil {
		t.Fatalf("SetScore: %v", err)
	}
	if err := f.leads.SetStage(t.Context(), l.ID, leads.StageQualified, "test"); err != nil {
		t.Fatalf("SetStage: %v", err)
	}
	return l
}

// submitSequence enrols a new lead in campaignID and submits a 3-step sequence
// drafted with promptVersion. It returns the approval item ID and message IDs.
func (f *qualityFixture) submitSequence(t *testing.T, at time.Time, campaignID int64, promptVersion int, factsMatched bool) (int64, [3]int64) {
	t.Helper()
	var itemID int64
	var msgIDs [3]int64
	f.at(at, func() {
		lead := f.newLead(t)
		en, err := f.campaigns.Enroll(t.Context(), lead.ID, campaignID)
		if err != nil {
			t.Fatalf("Enroll: %v", err)
		}
		for step := 1; step <= 3; step++ {
			id, err := f.messages.Insert(t.Context(), message.Message{
				LeadID: lead.ID, EnrollmentID: en.ID, Channel: "email", Direction: "out",
				StepNo: step, To: fmt.Sprintf("contact@shop%d.example.com", lead.ID),
				From: "bot@northlane.example.com", Subject: fmt.Sprintf("Step %d", step),
				Body: fmt.Sprintf("Draft step %d body.", step), Status: message.StatusDraft,
				PromptID: "draft.sequence", PromptVersion: promptVersion, Model: "llmtest/fake",
			})
			if err != nil {
				t.Fatalf("Insert message: %v", err)
			}
			msgIDs[step-1] = id
		}
		itemID, err = f.approvals.Submit(t.Context(), approval.Item{
			Kind: "sequence", EnrollmentID: en.ID, LeadID: lead.ID, FactsMatched: factsMatched,
		}, msgIDs[:])
		if err != nil {
			t.Fatalf("Submit sequence: %v", err)
		}
	})
	return itemID, msgIDs
}

// decideSingle submits and decides a single-message item (such as "reply" or "social").
func (f *qualityFixture) decideSingle(t *testing.T, at time.Time, kind, promptID string, version int, outcome, reason string) {
	t.Helper()
	f.at(at, func() {
		lead := f.newLead(t)
		ch := "email"
		if kind == "social" {
			ch = "linkedin"
		}
		msgID, err := f.messages.Insert(t.Context(), message.Message{
			LeadID: lead.ID, Channel: ch, Direction: "out",
			To: "lead@example.com", From: "bot@northlane.example.com",
			Subject: "Re: hello", Body: "Draft reply.", Status: message.StatusDraft,
			PromptID: promptID, PromptVersion: version, Model: "llmtest/fake",
		})
		if err != nil {
			t.Fatalf("Insert single message: %v", err)
		}
		itemID, err := f.approvals.Submit(t.Context(), approval.Item{
			Kind: kind, LeadID: lead.ID,
		}, []int64{msgID})
		if err != nil {
			t.Fatalf("Submit %s: %v", kind, err)
		}
		switch outcome {
		case "unchanged":
			if err := f.approvals.Approve(t.Context(), itemID); err != nil {
				t.Fatalf("Approve: %v", err)
			}
		case "edited":
			if err := f.approvals.EditMessage(t.Context(), msgID, "Re: hello", "Edited reply."); err != nil {
				t.Fatalf("EditMessage: %v", err)
			}
			if err := f.approvals.Approve(t.Context(), itemID); err != nil {
				t.Fatalf("Approve edited: %v", err)
			}
		case "rejected":
			if err := f.approvals.Reject(t.Context(), itemID, reason); err != nil {
				t.Fatalf("Reject: %v", err)
			}
		default:
			t.Fatalf("unknown outcome %q", outcome)
		}
	})
}

func (f *qualityFixture) decideSequence(t *testing.T, at time.Time, campaignID int64, version int, outcome, reason string, editedSteps ...int) {
	t.Helper()
	itemID, msgIDs := f.submitSequence(t, at, campaignID, version, false)
	f.at(at, func() {
		for _, step := range editedSteps {
			if err := f.approvals.EditMessage(t.Context(), msgIDs[step-1], fmt.Sprintf("Step %d", step), "Edited body."); err != nil {
				t.Fatalf("EditMessage step %d: %v", step, err)
			}
		}
		switch outcome {
		case "unchanged", "edited":
			if err := f.approvals.Approve(t.Context(), itemID); err != nil {
				t.Fatalf("Approve sequence: %v", err)
			}
		case "rejected":
			if err := f.approvals.Reject(t.Context(), itemID, reason); err != nil {
				t.Fatalf("Reject sequence: %v", err)
			}
		default:
			t.Fatalf("unknown outcome %q", outcome)
		}
	})
}

func (f *qualityFixture) recordCheck(t *testing.T, at time.Time, result actionlog.Result, reason string) {
	t.Helper()
	if _, err := f.log.Record(t.Context(), actionlog.Entry{
		At: at, Type: actionlog.DraftChecked, Channel: "email", Result: result, Reason: reason,
	}); err != nil {
		t.Fatalf("Record draft.checked: %v", err)
	}
}

func (f *qualityFixture) recordMissingFacts(t *testing.T, at time.Time) {
	t.Helper()
	if _, err := f.log.Record(t.Context(), actionlog.Entry{
		At: at, Type: actionlog.DraftEscalated, Channel: "email",
		Result: actionlog.ResultFailed, Reason: "missing_facts",
	}); err != nil {
		t.Fatalf("Record draft.escalated: %v", err)
	}
}
