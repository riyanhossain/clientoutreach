package app_test

import (
	"context"
	"errors"
	"fmt"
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

// browserFleet is the fleet with a fake network and browser.
type browserFleet struct {
	*world
	app    *app.App
	nw     *network
	dialer *browsertest.Dialer
}

// newBrowserFleet builds the fleet with agents ns sharing environment 1. Its
// LinkedIn account is in state: "" for none, else added with the terms
// accepted and moved there by the owner's own steps.
func newBrowserFleet(t *testing.T, state string, ns ...int) *browserFleet {
	t.Helper()
	ctx := context.Background()
	w := newWorld(t)
	w.browsers()
	f := &browserFleet{world: w, nw: &network{signedIn: true}, dialer: browsertest.NewDialer(nil)}
	cfg := w.config()
	cfg.Networks, cfg.Dialer = []browser.Network{f.nw}, f.dialer
	a := app.New(cfg, w.store, w.clk, w.client())
	f.app = a
	for _, n := range ns {
		w.agent(n)
	}
	if err := app.Prepare(ctx, a); err != nil {
		t.Fatalf("start steps: %v", err)
	}
	if _, err := a.CreateEnvironment(ctx, "Work"); err != nil {
		t.Fatalf("CreateEnvironment: %v", err)
	}
	for _, n := range ns {
		if err := a.UseEnvironment(ctx, w.ids[n], 1); err != nil {
			t.Fatalf("UseEnvironment(%d): %v", n, err)
		}
	}
	f.moveAccount(t, state)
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

// bot is agent n's in-process client.
func (f *browserFleet) bot(n int) fleetclient.Client {
	return fleetclient.Local(fleetclient.LocalDeps{Registry: f.store, Browsers: f.app}, f.ids[n])
}

func (f *browserFleet) lease(t *testing.T, n int) fleetclient.Lease {
	t.Helper()
	l, err := f.bot(n).Lease(context.Background())
	if err != nil {
		t.Fatalf("Lease for agent %d: %v", n, err)
	}
	return l
}

func (f *browserFleet) release(t *testing.T, n int, l fleetclient.Lease) {
	t.Helper()
	if err := f.bot(n).Release(context.Background(), l.ID); err != nil {
		t.Fatalf("Release for agent %d: %v", n, err)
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

// connect is a connection request for message msg to handle.
func connect(leaseID string, msg int64, handle string) fleetclient.Act {
	return fleetclient.Act{LeaseID: leaseID, Network: "linkedin", Action: "connect",
		Handle: handle, Target: handle, Text: "Hello from the example studio.", MessageID: msg}
}

func inbox(leaseID string) fleetclient.Read {
	return fleetclient.Read{LeaseID: leaseID, Network: "linkedin", Kind: "inbox"}
}

func wantRefusal(t *testing.T, err error, reason string) *fleetclient.Refusal {
	t.Helper()
	var ref *fleetclient.Refusal
	if !errors.As(err, &ref) || ref.Reason != reason {
		t.Errorf("error = %v, want the refusal %s", err, reason)
	}
	return ref
}
