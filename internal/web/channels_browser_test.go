package web_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/approval"
	"github.com/riyanhossain/clientoutreach/internal/channel/browser"
	"github.com/riyanhossain/clientoutreach/internal/channel/email"
	"github.com/riyanhossain/clientoutreach/internal/fleetclient"
	"github.com/riyanhossain/clientoutreach/internal/leads"
	"github.com/riyanhossain/clientoutreach/internal/message"
	"github.com/riyanhossain/clientoutreach/internal/signals"
	"github.com/riyanhossain/clientoutreach/internal/store"
	"github.com/riyanhossain/clientoutreach/internal/web"
)

type fakeBrowserFleet struct {
	mu       sync.Mutex
	accounts []fleetclient.Account
	err      error
}

func (f *fakeBrowserFleet) set(err error, accounts ...fleetclient.Account) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.err = err
	f.accounts = append([]fleetclient.Account{}, accounts...)
}

func (f *fakeBrowserFleet) Accounts(context.Context) ([]fleetclient.Account, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return nil, f.err
	}
	return append([]fleetclient.Account{}, f.accounts...), nil
}

func (f *fakeBrowserFleet) Lease(context.Context) (fleetclient.Lease, error) {
	return fleetclient.Lease{ID: "lease-1"}, nil
}

func (f *fakeBrowserFleet) Release(context.Context, string) error { return nil }

func (f *fakeBrowserFleet) Act(context.Context, fleetclient.Act) (fleetclient.ActResult, error) {
	return fleetclient.ActResult{}, nil
}

func (f *fakeBrowserFleet) Read(context.Context, fleetclient.Read) ([]fleetclient.ReadItem, error) {
	return nil, nil
}

type browserChannelsFixture struct {
	campaignFixture
	fleet   *fakeBrowserFleet
	signals *signals.Store
}

func newBrowserChannelsFixture(t *testing.T) browserChannelsFixture {
	t.Helper()
	f := newCampaignFixture(t)
	ff := &fakeBrowserFleet{}
	sigStore := signals.New(f.db, f.log, f.clk)
	bc := browser.New("linkedin", ff)
	cfg := f.mail.Config
	cfg.Clock = f.clk
	srv := httptest.NewServer(web.New(web.Deps{
		DB: f.db, Settings: f.settings, Log: f.log, Jobs: f.jobs, Clock: f.clk,
		Leads: f.leads, Campaigns: f.campaigns, Email: email.New(cfg), Guard: f.guard,
		Messages: f.messages, Approvals: f.approvals, Signals: sigStore,
		Browsers: []*browser.Channel{bc}, Fleet: ff,
	}).Handler())
	t.Cleanup(srv.Close)
	f.srv = srv
	return browserChannelsFixture{campaignFixture: f, fleet: ff, signals: sigStore}
}

func (f browserChannelsFixture) recordBrowserSend(t *testing.T, leadID int64, action, to string, at time.Time) {
	t.Helper()
	msgID, err := f.messages.Insert(t.Context(), message.Message{
		LeadID: leadID, Channel: "linkedin", Direction: "out", Action: action,
		To: to, Body: "Approved draft.", Status: message.StatusSent, SentAt: at,
	})
	if err != nil {
		t.Fatalf("inserting browser message: %v", err)
	}
	_, err = f.db.ExecContext(t.Context(), `INSERT INTO send_ledger
		(message_id, channel, action, to_addr, intent_at, confirmed_at, external_id, fail_reason)
		VALUES (?, 'linkedin', ?, ?, ?, ?, 'li-1', '')`,
		msgID, action, to, store.Ms(at), store.Ms(at))
	if err != nil {
		t.Fatalf("inserting browser send_ledger: %v", err)
	}
}

func TestChannelsOffersTurnOnOnlyWhileLive(t *testing.T) {
	f := newBrowserChannelsFixture(t)

	person, _, err := f.leads.Upsert(t.Context(), leads.NewLead{
		Kind: "person", Name: "Maya Lin", Country: "US", City: "Austin", Segment: "B",
		Source: "posts", SourceRef: "linkedin:in/maya-lin",
		Identities: []leads.Identity{{Channel: "linkedin", Kind: "handle", Value: "in/maya-lin", Published: true}},
	})
	if err != nil {
		t.Fatalf("upserting person: %v", err)
	}
	// 3 comments, 1 connection request, and 2 messages today; yesterday's comment is excluded.
	for i := range 3 {
		f.recordBrowserSend(t, person.ID, "comment", "https://linkedin.example/posts/maya-1",
			t0.Add(-time.Duration(40-i*5)*time.Minute))
	}
	f.recordBrowserSend(t, person.ID, "connect", "in/maya-lin", t0.Add(-20*time.Minute))
	f.recordBrowserSend(t, person.ID, "message", "in/maya-lin", t0.Add(-15*time.Minute))
	f.recordBrowserSend(t, person.ID, "message", "in/maya-lin", t0.Add(-10*time.Minute))
	f.recordBrowserSend(t, person.ID, "comment", "https://linkedin.example/posts/old", t0.AddDate(0, 0, -1))

	// Queue one pending social approval item so Waiting for you can reflect it.
	draftID, err := f.messages.Insert(t.Context(), message.Message{
		LeadID: person.ID, Channel: "linkedin", Direction: "out", Action: "comment",
		To: "https://linkedin.example/posts/maya-2", Body: "Queued comment.", Status: message.StatusDraft,
	})
	if err != nil {
		t.Fatalf("inserting draft: %v", err)
	}
	if _, err := f.approvals.Submit(t.Context(), approval.Item{Kind: "social", LeadID: person.ID}, []int64{draftID}); err != nil {
		t.Fatalf("submitting social item: %v", err)
	}

	const turnOnForm = `action="/channels/linkedin/resume"`

	nonLiveCases := []struct {
		name      string
		err       error
		accounts  []fleetclient.Account
		wantState string
		forbid    string
	}{
		{
			name:      "no browser environment",
			err:       fleetclient.ErrNoEnvironment,
			wantState: "No browser",
		},
		{
			name:      "no account added yet",
			accounts:  nil,
			wantState: "Not set up",
		},
		{
			name:      "signed out",
			accounts:  []fleetclient.Account{{Network: "linkedin", State: "signed_out"}},
			wantState: "Signed out",
			forbid:    "signed_out",
		},
		{
			name:      "reading only",
			accounts:  []fleetclient.Account{{Network: "linkedin", State: "read_only"}},
			wantState: "Reading only",
			forbid:    "read_only",
		},
		{
			name:      "stopped for login",
			accounts:  []fleetclient.Account{{Network: "linkedin", State: "stopped", Reason: "login"}},
			wantState: "Stopped: asked to sign in again",
		},
		{
			name:      "stopped for verification",
			accounts:  []fleetclient.Account{{Network: "linkedin", State: "stopped", Reason: "verification"}},
			wantState: "Stopped: asked for a verification step",
		},
		{
			name:      "stopped for warning",
			accounts:  []fleetclient.Account{{Network: "linkedin", State: "stopped", Reason: "warning"}},
			wantState: "Stopped: showed an unusual-activity warning",
		},
		{
			name:      "stopped for unrecognised page",
			accounts:  []fleetclient.Account{{Network: "linkedin", State: "stopped", Reason: "page_changed"}},
			wantState: "Stopped: page layout was not recognised",
			forbid:    "page_changed",
		},
		{
			name:      "fleet unreachable",
			err:       fleetclient.ErrUnreachable,
			wantState: "Fleet unreachable",
		},
	}

	for _, tc := range nonLiveCases {
		t.Run(tc.name, func(t *testing.T) {
			f.fleet.set(tc.err, tc.accounts...)
			raw := f.get(t, "/channels")
			page := text(raw)

			if !strings.Contains(page, "LinkedIn") || !strings.Contains(page, tc.wantState) {
				t.Errorf("GET /channels lacks LinkedIn state %q:\n%s", tc.wantState, page)
			}
			if tc.forbid != "" && strings.Contains(page, tc.forbid) {
				t.Errorf("GET /channels exposes raw code %q:\n%s", tc.forbid, page)
			}
			if strings.Contains(raw, turnOnForm) || strings.Contains(page, "Turn on") {
				t.Errorf("non-live state %q offered Turn on:\n%s", tc.name, raw)
			}

			// Direct POST to /channels/linkedin/resume is refused while not live.
			refused := text(okBody(t, f.postForm(t, "/channels/linkedin/resume", "/channels", nil)))
			if !strings.Contains(refused, "LinkedIn was not turned on") {
				t.Errorf("POST /channels/linkedin/resume when %s reads:\n%s", tc.name, refused)
			}
			if st, err := f.guard.ChannelState(t.Context(), "linkedin"); err != nil || st.Status == "ok" {
				t.Errorf("linkedin channel state after refused turn-on = %+v, err=%v; want not ok", st, err)
			}
		})
	}

	// Account becomes live while this bot's channel is still disabled: Turn on IS offered, alongside today's counts and caps.
	f.fleet.set(nil, fleetclient.Account{Network: "linkedin", State: "live"})
	rawLiveOff := f.get(t, "/channels")
	liveOffPage := text(rawLiveOff)
	if !strings.Contains(rawLiveOff, turnOnForm) || !strings.Contains(liveOffPage, "Turn on") {
		t.Fatalf("live account while channel is off did not offer Turn on:\n%s", rawLiveOff)
	}
	for _, want := range []string{
		"Account: Live",
		"Paused on this bot",
		"Comments", "3 of 10", "10 a day on this bot",
		"Connection requests", "1 of 10",
		"Messages", "2 of 15", "15 a day on this bot",
		"1 LinkedIn draft on Approvals",
	} {
		if !strings.Contains(liveOffPage, want) {
			t.Errorf("live LinkedIn panel lacks %q:\n%s", want, liveOffPage)
		}
	}
	if strings.Contains(liveOffPage, "Shared with another bot") {
		t.Errorf("unshared account claimed Shared with another bot:\n%s", liveOffPage)
	}

	// Pressing Turn on resumes the channel and redirects to /channels; Working channel no longer offers Turn on.
	if where := redirectTo(t, f.postForm(t, "/channels/linkedin/resume", "/channels", nil)); where != "/channels" {
		t.Fatalf("Turn on redirect = %q, want /channels", where)
	}
	if st, err := f.guard.ChannelState(t.Context(), "linkedin"); err != nil || st.Status != "ok" {
		t.Fatalf("linkedin channel state after Turn on = %+v, err=%v; want ok", st, err)
	}
	rawWorking := f.get(t, "/channels")
	workingPage := text(rawWorking)
	if !strings.Contains(workingPage, "Working") {
		t.Errorf("working LinkedIn panel lacks Working pill:\n%s", workingPage)
	}
	if strings.Contains(rawWorking, turnOnForm) || strings.Contains(workingPage, "Turn on") {
		t.Errorf("already-working LinkedIn panel still offered Turn on:\n%s", rawWorking)
	}

	// If the account subsequently stops on the fleet, Turn on stays hidden even if this bot's channel stops too.
	if err := f.guard.StopChannel(t.Context(), "linkedin", "account stopped"); err != nil {
		t.Fatalf("StopChannel linkedin: %v", err)
	}
	f.fleet.set(nil, fleetclient.Account{Network: "linkedin", State: "stopped", Reason: "login"})
	rawStoppedAfter := f.get(t, "/channels")
	if strings.Contains(rawStoppedAfter, turnOnForm) || strings.Contains(text(rawStoppedAfter), "Turn on") {
		t.Errorf("stopped fleet account offered Turn on:\n%s", rawStoppedAfter)
	}
}

func TestChannelsNeverNamesTheOtherBot(t *testing.T) {
	// Serve the fleet's /api/v1/browser/accounts over httptest through real fleetclient.Client + browser.Channel.
	const token = "bot-1-secret-token"
	var shared bool
	var mu sync.Mutex
	fleetSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/browser/accounts" {
			http.NotFound(w, r)
			return
		}
		mu.Lock()
		sh := shared
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode([]fleetclient.Account{{
			Network: "linkedin",
			State:   "live",
			Shared:  sh,
		}})
	}))
	t.Cleanup(fleetSrv.Close)

	f := newCampaignFixture(t)
	fc := fleetclient.New(fleetSrv.URL, token, 1, fleetSrv.Client())
	bc := browser.New("linkedin", fc)
	cfg := f.mail.Config
	cfg.Clock = f.clk
	srv := httptest.NewServer(web.New(web.Deps{
		DB: f.db, Settings: f.settings, Log: f.log, Jobs: f.jobs, Clock: f.clk,
		Leads: f.leads, Campaigns: f.campaigns, Email: email.New(cfg), Guard: f.guard,
		Messages: f.messages, Approvals: f.approvals,
		Browsers: []*browser.Channel{bc}, Fleet: fc,
	}).Handler())
	t.Cleanup(srv.Close)
	f.srv = srv

	// Unshared: never says Shared with another bot.
	unsharedPage := text(f.get(t, "/channels"))
	if strings.Contains(unsharedPage, "Shared with another bot") {
		t.Errorf("unshared environment showed 'Shared with another bot':\n%s", unsharedPage)
	}

	// Shared: says "Shared with another bot", and never names another bot, slot, or container.
	mu.Lock()
	shared = true
	mu.Unlock()

	rawShared := f.get(t, "/channels")
	sharedPage := text(rawShared)
	if !strings.Contains(sharedPage, "Shared with another bot") {
		t.Fatalf("shared environment lacked 'Shared with another bot':\n%s", sharedPage)
	}
	for _, forbidden := range []string{
		"bot-1", "bot-2", "bot-3", "bot-4", "bot-5",
		"Bot 1", "Bot 2", "Bot 3", "Bot 4", "Bot 5",
		"slot 1", "slot 2", "browser-1", "browser-2",
		"Accounting firm leads", "Studio browser", "secrets.env", "in/maya-lin",
	} {
		if strings.Contains(rawShared, forbidden) {
			t.Errorf("shared Channels page leaked %q:\n%s", forbidden, sharedPage)
		}
	}
}
