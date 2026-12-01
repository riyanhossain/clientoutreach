package app_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/fleet/app"
	"github.com/riyanhossain/clientoutreach/internal/fleet/browser"
	"github.com/riyanhossain/clientoutreach/internal/fleetclient"
)

func TestActOutsideTheLeaseIsRefused(t *testing.T) {
	ctx := context.Background()
	f := newBrowserFleet(t, "live", 1)
	c := f.bot(1)
	opened := f.opens()

	_, err := c.Act(ctx, connect(1, "no-such-lease", 1, "in/ann-example"))
	wantRefusal(t, err, "lease_lost")
	_, err = c.Read(ctx, inbox(1, "no-such-lease"))
	wantRefusal(t, err, "lease_lost")

	expired := f.lease(t, 1)
	f.clk.Advance(3 * time.Minute)
	_, err = c.Act(ctx, connect(1, expired.ID, 2, "in/ann-example"))
	wantRefusal(t, err, "lease_lost")

	released := f.lease(t, 1)
	f.release(t, 1, released)
	_, err = c.Act(ctx, connect(1, released.ID, 3, "in/ann-example"))
	wantRefusal(t, err, "lease_lost")

	if n := f.nw.actCount(); n != 0 || f.opens() != opened {
		t.Errorf("the network acted %d times and %d tabs opened, want none outside a lease", n, f.opens()-opened)
	}
	events := f.events()
	if count(events, "lease.granted 1") != 2 || count(events, "lease.released 1") != 1 {
		t.Errorf("events = %v, want two lease.granted and one lease.released for bot 1", events)
	}
}

func TestActRefusedForASuppressedOrHeldPerson(t *testing.T) {
	ctx := context.Background()
	f := newBrowserFleet(t, "live", 1, 2)
	st := app.Store(f.app)
	if _, err := st.Suppress(ctx, fleetclient.Suppression{Slot: 2, Kind: "handle", Value: "in/said-stop", Reason: "stop"}); err != nil {
		t.Fatalf("Suppress: %v", err)
	}
	if _, err := st.Claim(ctx, fleetclient.Claim{Slot: 2, Channel: "linkedin", Handle: "in/bot-two-person", At: f.clk.Now()}); err != nil {
		t.Fatalf("Claim: %v", err)
	}

	l := f.lease(t, 1)
	for i, tc := range []struct{ handle, reason string }{{"in/said-stop", "suppressed"}, {"in/bot-two-person", "held"}} {
		_, err := f.bot(1).Act(ctx, connect(1, l.ID, int64(i+1), tc.handle))
		wantRefusal(t, err, tc.reason)
	}
	if n := f.nw.actCount(); n != 0 {
		t.Errorf("the network acted %d times, want none", n)
	}
}

func TestActIsOncePerMessage(t *testing.T) {
	ctx := context.Background()
	f := newBrowserFleet(t, "live", 1)
	l := f.lease(t, 1)

	first, err := f.bot(1).Act(ctx, connect(1, l.ID, 7, "in/ann-example"))
	if err != nil || first.ExternalID == "" {
		t.Fatalf("first Act = %+v, %v; want it sent", first, err)
	}
	again, err := f.bot(1).Act(ctx, connect(1, l.ID, 7, "in/ann-example"))
	if err != nil || again != first {
		t.Errorf("second Act = %+v, %v; want the first result %+v back", again, err, first)
	}
	if n := f.nw.actCount(); n != 1 {
		t.Errorf("the network acted %d times, want once", n)
	}
	if events := f.events(); count(events, "browser.acted 1") != 1 {
		t.Errorf("events = %v, want one browser.acted", events)
	}
}

func TestActThatStoppedBeforeItsFinalStepMayActAgain(t *testing.T) {
	ctx := context.Background()
	f := newBrowserFleet(t, "live", 1)
	f.nw.set(func() { f.nw.actErr = fmt.Errorf("%w: the dialog did not open", browser.ErrNotSent) })
	l := f.lease(t, 1)

	_, err := f.bot(1).Act(ctx, connect(1, l.ID, 7, "in/ann-example"))
	wantRefusal(t, err, "not_sent")

	f.nw.set(func() { f.nw.actErr = nil })
	if res, err := f.bot(1).Act(ctx, connect(1, l.ID, 7, "in/ann-example")); err != nil || res.ExternalID == "" {
		t.Errorf("Act again = %+v, %v; want it sent", res, err)
	}
	if n := f.nw.actCount(); n != 2 {
		t.Errorf("the network acted %d times, want twice", n)
	}
}

func TestActAfterItsFinalStepIsUnknownAndNeverRepeated(t *testing.T) {
	ctx := context.Background()
	f := newBrowserFleet(t, "live", 1)
	f.nw.set(func() { f.nw.actErr = errors.New("the page stopped answering after the click") })
	l := f.lease(t, 1)

	_, err := f.bot(1).Act(ctx, connect(1, l.ID, 7, "in/ann-example"))
	var ref *fleetclient.Refusal
	if !errors.Is(err, fleetclient.ErrUnreachable) || !strings.Contains(err.Error(), "502") || errors.As(err, &ref) {
		t.Errorf("Act = %v, want 502: the outcome is unknown", err)
	}

	f.nw.set(func() { f.nw.actErr = nil })
	if _, err := f.bot(1).Act(ctx, connect(1, l.ID, 7, "in/ann-example")); err != nil {
		t.Errorf("Act again = %v, want the first act's answer back", err)
	}
	if n := f.nw.actCount(); n != 1 {
		t.Errorf("the network acted %d times, want once", n)
	}
}

func TestActOnAnUnknownNetworkIsRefused(t *testing.T) {
	ctx := context.Background()
	f := newBrowserFleet(t, "live", 1)
	l := f.lease(t, 1)
	opened := f.opens()

	act := connect(1, l.ID, 1, "in/ann-example")
	act.Network = "unknown-network"
	if _, err := f.bot(1).Act(ctx, act); err == nil || !strings.Contains(err.Error(), "400") {
		t.Errorf("Act on an unknown network = %v, want 400", err)
	}
	if n := f.nw.actCount(); n != 0 || f.opens() != opened {
		t.Errorf("the network acted %d times and %d tabs opened, want none", n, f.opens()-opened)
	}
}

func TestActOnAPersonOtherThanItsHandleIsRefused(t *testing.T) {
	ctx := context.Background()
	f := newBrowserFleet(t, "live", 1)
	l := f.lease(t, 1)

	// The fleet checks Handle, so a connection or message goes only to that
	// exact value: case folding would let "ſ" pass for "s".
	for i, target := range []string{"in/someone-else", "in/ſam-example"} {
		act := connect(1, l.ID, int64(i+1), "in/sam-example")
		act.Target = target
		if _, err := f.bot(1).Act(ctx, act); err == nil || !strings.Contains(err.Error(), "400") {
			t.Errorf("Act with the target %q = %v, want 400", target, err)
		}
	}
	if n := f.nw.actCount(); n != 0 {
		t.Errorf("the network acted %d times, want none", n)
	}
}

func TestSharedCapRefusesTheNextAct(t *testing.T) {
	ctx := context.Background()
	f := newBrowserFleet(t, "live", 1, 2)

	// A newly live account may connect twice a day, across every bot.
	l := f.lease(t, 1)
	for msg := int64(1); msg <= 2; msg++ {
		if _, err := f.bot(1).Act(ctx, connect(1, l.ID, msg, fmt.Sprintf("in/person-%d", msg))); err != nil {
			t.Fatalf("bot 1's act %d: %v", msg, err)
		}
	}
	f.release(t, 1, l)

	l = f.lease(t, 2)
	_, err := f.bot(2).Act(ctx, connect(2, l.ID, 1, "in/person-3"))
	wantRefusal(t, err, "account_cap")
	if n := f.nw.actCount(); n != 2 {
		t.Errorf("the network acted %d times, want 2", n)
	}
}

func TestChallengeStopsTheAccountForEveryBot(t *testing.T) {
	for _, tc := range []struct{ stop, refusal string }{
		{"verification", "challenge"},
		{"page_changed", "page_changed"},
	} {
		t.Run(tc.stop, func(t *testing.T) {
			ctx := context.Background()
			f := newBrowserFleet(t, "live", 1, 2)
			f.nw.set(func() { f.nw.actErr = fmt.Errorf("%w: %w", browser.ErrNotSent, &browser.StopError{Reason: tc.stop}) })

			l := f.lease(t, 1)
			_, err := f.bot(1).Act(ctx, connect(1, l.ID, 1, "in/ann-example"))
			wantRefusal(t, err, tc.refusal)
			f.release(t, 1, l)

			accounts, err := f.bot(2).Accounts(ctx)
			want := []fleetclient.Account{{Network: "linkedin", State: "stopped", Reason: tc.stop, Shared: true}}
			if err != nil || !slices.Equal(accounts, want) {
				t.Errorf("bot 2's accounts = %+v, %v; want %+v", accounts, err, want)
			}
			l = f.lease(t, 2)
			_, err = f.bot(2).Act(ctx, connect(2, l.ID, 1, "in/bob-example"))
			wantRefusal(t, err, "account_stopped")
			if n := f.nw.actCount(); n != 1 {
				t.Errorf("the network acted %d times, want once", n)
			}
			if events := f.events(); count(events, "account.stopped 0") != 1 {
				t.Errorf("events = %v, want one account.stopped", events)
			}
		})
	}
}

func TestChallengeDuringAReadStopsAReadOnlyAccount(t *testing.T) {
	ctx := context.Background()
	f := newBrowserFleet(t, "read_only", 1)
	f.nw.set(func() { f.nw.readErr = &browser.StopError{Reason: "warning"} })

	l := f.lease(t, 1)
	_, err := f.bot(1).Read(ctx, inbox(1, l.ID))
	wantRefusal(t, err, "challenge")

	accounts, err := f.bot(1).Accounts(ctx)
	want := []fleetclient.Account{{Network: "linkedin", State: "stopped", Reason: "warning"}}
	if err != nil || !slices.Equal(accounts, want) {
		t.Errorf("accounts = %+v, %v; want %+v", accounts, err, want)
	}
}

func TestInboxGivesEachBotOnlyItsPeople(t *testing.T) {
	ctx := context.Background()
	f := newBrowserFleet(t, "live", 1, 2)
	for slot, handle := range map[int]string{1: "in/ann-example", 2: "in/bob-example"} {
		if _, err := app.Store(f.app).Claim(ctx, fleetclient.Claim{Slot: slot, Channel: "linkedin", Handle: handle, At: f.clk.Now()}); err != nil {
			t.Fatalf("Claim: %v", err)
		}
	}
	f.nw.set(func() {
		f.nw.items = []fleetclient.ReadItem{
			{Kind: "message", AuthorHandle: "in/ann-example", Text: "Happy to talk.", ExternalID: "m1"},
			{Kind: "message", AuthorHandle: "in/ann-example", Text: "Great, Tuesday?", ExternalID: "m2", FromSelf: true},
			{Kind: "connection_accepted", AuthorHandle: "in/bob-example", ExternalID: "c1"},
			{Kind: "message", AuthorHandle: "in/owners-friend", Text: "Dinner on Friday?", ExternalID: "m3"},
		}
	})

	for _, tc := range []struct {
		slot int
		want []string
	}{{1, []string{"m1", "m2"}}, {2, []string{"c1"}}} {
		l := f.lease(t, tc.slot)
		items, err := f.bot(tc.slot).Read(ctx, inbox(tc.slot, l.ID))
		var got []string
		for _, it := range items {
			got = append(got, it.ExternalID)
		}
		if err != nil || !slices.Equal(got, tc.want) {
			t.Errorf("bot %d's inbox = %v, %v; want %v", tc.slot, got, err, tc.want)
		}
		f.release(t, tc.slot, l)
	}

	// A search finds public posts, so every post goes back.
	l := f.lease(t, 1)
	posts, err := f.bot(1).Read(ctx, fleetclient.Read{Slot: 1, LeaseID: l.ID, Network: "linkedin", Kind: "search", Query: "studio"})
	if err != nil || len(posts) != 4 {
		t.Errorf("search = %d items, %v; want all 4", len(posts), err)
	}
}

func TestBotWithoutAnEnvironmentGets404(t *testing.T) {
	ctx := context.Background()
	f := newBrowserFleet(t, "live", 1)
	f.saveBot(f.app, 3)
	c := f.bot(3)

	if _, err := c.Lease(ctx); !errors.Is(err, fleetclient.ErrNoEnvironment) {
		t.Errorf("Lease = %v, want ErrNoEnvironment", err)
	}
	if _, err := c.Act(ctx, connect(3, "no-lease", 1, "in/ann-example")); !errors.Is(err, fleetclient.ErrNoEnvironment) {
		t.Errorf("Act = %v, want ErrNoEnvironment", err)
	}
	if _, err := c.Read(ctx, inbox(3, "no-lease")); !errors.Is(err, fleetclient.ErrNoEnvironment) {
		t.Errorf("Read = %v, want ErrNoEnvironment", err)
	}
	if accounts, err := c.Accounts(ctx); err != nil || len(accounts) != 0 {
		t.Errorf("Accounts = %+v, %v; want none", accounts, err)
	}
}

func TestAnotherSlotsBodyIs403(t *testing.T) {
	f := newBrowserFleet(t, "live", 1, 2)
	for _, path := range []string{"lease", "release", "act", "read"} {
		req, err := http.NewRequest(http.MethodPost, f.srv.URL+"/api/v1/browser/"+path,
			strings.NewReader(`{"Slot": 2, "LeaseID": "x", "ID": "x", "Network": "linkedin", "Kind": "inbox"}`))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+tokenOf(1))
		resp, err := f.srv.Client().Do(req)
		if err != nil {
			t.Fatalf("POST %s: %v", path, err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusForbidden {
			t.Errorf("POST %s with bot 2's slot and bot 1's token = %d, want 403", path, resp.StatusCode)
		}
	}
	if events := f.events(); count(events, "lease.granted 2") != 0 || count(events, "lease.granted 1") != 0 {
		t.Errorf("events = %v, want no lease granted", events)
	}
}

func TestNoLeaseIsGrantedWhileAnOperationRuns(t *testing.T) {
	ctx := context.Background()
	f := newBrowserFleet(t, "live", 1, 2)
	acting, finish := make(chan struct{}), make(chan struct{})
	f.nw.set(func() { f.nw.during = func() { close(acting); <-finish } })
	l := f.lease(t, 1)
	acted := make(chan error, 1)
	go func() {
		_, err := f.bot(1).Act(ctx, connect(1, l.ID, 1, "in/ann-example"))
		acted <- err
	}()
	select {
	case <-acting:
	case err := <-acted:
		t.Fatalf("bot 1's act ended before the network ran: %v", err)
	}

	f.release(t, 1, l)
	_, err := f.bot(2).Lease(ctx)
	if ref := wantRefusal(t, err, "lease_held"); ref != nil && ref.HolderSlot != 1 {
		t.Errorf("refusal = %+v, want bot 1's running act holding", ref)
	}
	close(finish)
	if err := <-acted; err != nil {
		t.Errorf("bot 1's act = %v, want it to run to its end", err)
	}
	f.lease(t, 2)
}

func TestOwnerHoldRefusesBots(t *testing.T) {
	ctx := context.Background()
	f := newBrowserFleet(t, "live", 1)
	l := f.lease(t, 1)

	release, err := f.app.OpenView(ctx, 1)
	if err != nil {
		t.Fatalf("OpenView: %v", err)
	}
	_, err = f.bot(1).Lease(ctx)
	if ref := wantRefusal(t, err, "lease_held"); ref != nil &&
		(ref.HolderSlot != 0 || !ref.RetryAt.Equal(f.clk.Now().Add(5*time.Minute))) {
		t.Errorf("refusal = %+v, want the owner holding, retry in five minutes", ref)
	}
	_, err = f.bot(1).Act(ctx, connect(1, l.ID, 1, "in/ann-example"))
	wantRefusal(t, err, "lease_lost")

	release()
	f.lease(t, 1)
	if n := f.nw.actCount(); n != 0 {
		t.Errorf("the network acted %d times, want none while the owner held", n)
	}
}
