package app_test

import (
	"context"
	"errors"
	"fmt"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/fleet/app"
	"github.com/riyanhossain/clientoutreach/internal/fleet/browser"
	"github.com/riyanhossain/clientoutreach/internal/fleet/browser/browsertest"
	"github.com/riyanhossain/clientoutreach/internal/fleetclient"
)

// network is a fake browser.Network called linkedin, so LinkedIn's caps and
// read limits apply. It records every act; during, when set, runs inside
// every call while the call runs.
type network struct {
	mu       sync.Mutex
	signedIn bool
	actErr   error
	readErr  error
	items    []fleetclient.ReadItem
	acts     int
	during   func()
}

// set changes n under its lock: the fleet calls n from its server.
func (n *network) set(f func()) {
	n.mu.Lock()
	defer n.mu.Unlock()
	f()
}

func (n *network) actCount() int {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.acts
}

func (n *network) run() {
	n.mu.Lock()
	during := n.during
	n.mu.Unlock()
	if during != nil {
		during()
	}
}

func (n *network) Name() string    { return "linkedin" }
func (n *network) Hosts() []string { return []string{"linkedin.example"} }

func (n *network) SignedIn(context.Context, browser.Page) (bool, error) {
	n.run()
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.signedIn, nil
}

func (n *network) Act(context.Context, browser.Page, fleetclient.Act) (string, error) {
	n.run()
	n.mu.Lock()
	defer n.mu.Unlock()
	n.acts++
	if n.actErr != nil {
		return "", n.actErr
	}
	return fmt.Sprintf("urn:example:%d", n.acts), nil
}

func (n *network) Read(context.Context, browser.Page, fleetclient.Read) ([]fleetclient.ReadItem, error) {
	n.run()
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.items, n.readErr
}

// browserFleet is the fleet with a fake network and browser, serving its
// internal API.
type browserFleet struct {
	*world
	app    *app.App
	nw     *network
	dialer *browsertest.Dialer
	srv    *httptest.Server
}

// newBrowserFleet builds the fleet with the bots in slots sharing
// environment 1. Its LinkedIn account is in state: "" for none, else added
// with the terms accepted and moved there by the owner's own steps.
func newBrowserFleet(t *testing.T, state string, slots ...int) *browserFleet {
	t.Helper()
	ctx := context.Background()
	w := newWorld(t)
	w.browsers()
	f := &browserFleet{world: w, nw: &network{signedIn: true}, dialer: browsertest.NewDialer(nil)}
	cfg := w.config()
	cfg.Networks, cfg.Dialer = []browser.Network{f.nw}, f.dialer
	a, err := app.New(ctx, cfg, w.clk, w.client())
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	t.Cleanup(func() { _ = a.Close() })
	f.app = a
	for _, slot := range slots {
		w.saveBot(a, slot)
	}
	if err := app.Prepare(ctx, a); err != nil {
		t.Fatalf("start steps: %v", err)
	}
	if _, err := a.CreateEnvironment(ctx, "Work"); err != nil {
		t.Fatalf("CreateEnvironment: %v", err)
	}
	for _, slot := range slots {
		if err := a.UseEnvironment(ctx, slot, 1); err != nil {
			t.Fatalf("UseEnvironment(%d): %v", slot, err)
		}
	}
	f.moveAccount(t, state)
	f.srv = httptest.NewServer(a.API())
	t.Cleanup(f.srv.Close)
	return f
}

// moveAccount takes environment 1's LinkedIn account to state as the owner
// does: accept the terms, sign in, go live.
func (f *browserFleet) moveAccount(t *testing.T, state string) {
	t.Helper()
	ctx := context.Background()
	steps := []func() error{
		func() error { return f.app.AddAccount(ctx, 1, "linkedin", true) },
		func() error { _, err := f.app.CheckSignIn(ctx, 1, "linkedin"); return err },
		func() error { return f.app.GoLive(ctx, 1, "linkedin") },
	}
	n := map[string]int{"": 0, "signed_out": 1, "read_only": 2, "live": 3}[state]
	for _, step := range steps[:n] {
		if err := step(); err != nil {
			t.Fatalf("moving the account to %s: %v", state, err)
		}
	}
}

// bot is the fleet's client for the bot in slot, with its own token.
func (f *browserFleet) bot(slot int) *fleetclient.Client {
	return fleetclient.New(f.srv.URL, tokenOf(slot), slot, f.srv.Client())
}

func (f *browserFleet) lease(t *testing.T, slot int) fleetclient.Lease {
	t.Helper()
	l, err := f.bot(slot).Lease(context.Background())
	if err != nil {
		t.Fatalf("Lease for bot %d: %v", slot, err)
	}
	return l
}

func (f *browserFleet) release(t *testing.T, slot int, l fleetclient.Lease) {
	t.Helper()
	if err := f.bot(slot).Release(context.Background(), l.ID); err != nil {
		t.Fatalf("Release for bot %d: %v", slot, err)
	}
}

// opens counts the tabs opened so far.
func (f *browserFleet) opens() int {
	n := 0
	for _, c := range f.dialer.Calls() {
		if c.Op == "Open" {
			n++
		}
	}
	return n
}

// connect is the bot in slot's connection request for message msg to handle.
func connect(slot int, leaseID string, msg int64, handle string) fleetclient.Act {
	return fleetclient.Act{Slot: slot, LeaseID: leaseID, Network: "linkedin", Action: "connect",
		Handle: handle, Target: handle, Text: "Hello from the example studio.", MessageID: msg}
}

func inbox(slot int, leaseID string) fleetclient.Read {
	return fleetclient.Read{Slot: slot, LeaseID: leaseID, Network: "linkedin", Kind: "inbox"}
}

func wantRefusal(t *testing.T, err error, reason string) *fleetclient.Refusal {
	t.Helper()
	var ref *fleetclient.Refusal
	if !errors.As(err, &ref) || ref.Reason != reason {
		t.Errorf("error = %v, want the refusal %s", err, reason)
	}
	return ref
}
