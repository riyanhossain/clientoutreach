package app_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/fleet"
	"github.com/riyanhossain/clientoutreach/internal/fleet/app"
)

// browsers defines the five browser containers, stopped, as compose does.
func (w *world) browsers() {
	for env := 1; env <= 5; env++ {
		w.engine.set(fmt.Sprintf("browser-%d", env), "exited")
	}
}

// accountState is the state of environment 1's LinkedIn account, or "" when
// there is none.
func (f *browserFleet) accountState(t *testing.T) string {
	t.Helper()
	accounts, err := f.store.Accounts(context.Background(), 1)
	if err != nil {
		t.Fatalf("Accounts: %v", err)
	}
	for _, a := range accounts {
		if a.Network == "linkedin" {
			return a.State
		}
	}
	return ""
}

func TestCreateEnvironmentStartsItsContainer(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t)
	w.browsers()
	a := w.started()

	e, err := a.CreateEnvironment(ctx, "Work")
	if err != nil || e.Slot != 1 || e.Name != "Work" || e.Container != "browser-1" {
		t.Fatalf("CreateEnvironment = %+v, %v; want Work in slot 1, browser-1", e, err)
	}
	if got := w.engine.controlCalls(); !slices.Equal(got, []string{"start browser-1"}) {
		t.Errorf("Docker calls = %v, want browser-1 started", got)
	}
	states, err := a.Environments(ctx)
	if err != nil || len(states) != 1 || states[0].Slot != 1 || states[0].Container != "running" {
		t.Errorf("Environments = %+v, %v; want environment 1 running", states, err)
	}
}

func TestArchiveRefusedWhileInUse(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t)
	w.browsers()
	a := w.started(2)
	if _, err := a.CreateEnvironment(ctx, "Work"); err != nil {
		t.Fatalf("CreateEnvironment: %v", err)
	}
	if err := a.UseEnvironment(ctx, w.ids[2], 1); err != nil {
		t.Fatalf("UseEnvironment: %v", err)
	}

	if err := a.ArchiveEnvironment(ctx, 1); !errors.Is(err, fleet.ErrInUse) {
		t.Errorf("ArchiveEnvironment while agent 2 uses it = %v, want ErrInUse", err)
	}
	if w.engine.state("browser-1") != "running" {
		t.Error("a refused archive stopped the browser")
	}

	if err := a.UseEnvironment(ctx, w.ids[2], 0); err != nil {
		t.Fatalf("UseEnvironment(none): %v", err)
	}
	if err := a.ArchiveEnvironment(ctx, 1); err != nil {
		t.Fatalf("ArchiveEnvironment once unused: %v", err)
	}
	if w.engine.state("browser-1") != "exited" {
		t.Error("the archived environment's browser is still running")
	}
}

func TestPrepareStopsEmptyBrowserSlots(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t)
	for _, name := range []string{"browser-1", "browser-2", "browser-3"} {
		w.engine.set(name, "running")
	}
	a := w.newApp()
	if err := w.store.SaveEnvironment(ctx, fleet.Environment{Slot: 2, Name: "Work"}); err != nil {
		t.Fatalf("SaveEnvironment: %v", err)
	}

	if err := app.Prepare(ctx, a); err != nil {
		t.Fatalf("start steps: %v", err)
	}

	if got := w.engine.controlCalls(); !slices.Equal(got, []string{"stop browser-1", "stop browser-3"}) {
		t.Errorf("Docker calls = %v, want browser-1 and browser-3 stopped and nothing else", got)
	}
}

func TestAddAccountNeedsTheTerms(t *testing.T) {
	ctx := context.Background()
	f := newBrowserFleet(t, "", 1)
	if got := f.app.Networks(); !slices.Equal(got, []string{"linkedin"}) {
		t.Errorf("Networks = %v, want linkedin", got)
	}

	for _, tc := range []struct {
		network string
		terms   bool
	}{{"linkedin", false}, {"unknown-network", true}} {
		if err := f.app.AddAccount(ctx, 1, tc.network, tc.terms); !errors.Is(err, fleet.ErrInvalid) {
			t.Errorf("AddAccount(%s, terms %v) = %v, want ErrInvalid", tc.network, tc.terms, err)
		}
	}
	if state := f.accountState(t); state != "" {
		t.Fatalf("an account was added in state %s without the terms", state)
	}

	if err := f.app.AddAccount(ctx, 1, "linkedin", true); err != nil {
		t.Fatalf("AddAccount with the terms: %v", err)
	}
	accounts, err := f.store.Accounts(ctx, 1)
	if err != nil || len(accounts) != 1 || accounts[0].State != "signed_out" || !accounts[0].TermsAcceptedAt.Equal(f.clk.Now()) {
		t.Errorf("accounts = %+v, %v; want LinkedIn signed out, terms accepted now", accounts, err)
	}
}

func TestSignInCheckMovesToReadOnly(t *testing.T) {
	ctx := context.Background()
	f := newBrowserFleet(t, "signed_out", 1)
	f.nw.set(func() { f.nw.signedIn = false })

	if ok, err := f.app.CheckSignIn(ctx, 1, "linkedin"); ok || err != nil || f.accountState(t) != "signed_out" {
		t.Errorf("CheckSignIn while signed out = %v, %v; state %s, want false and signed_out", ok, err, f.accountState(t))
	}

	// The check runs under the owner's hold, so an agent is refused meanwhile.
	var during error
	f.nw.set(func() {
		f.nw.signedIn = true
		f.nw.during = func() { _, during = f.bot(1).Lease(ctx) }
	})
	if ok, err := f.app.CheckSignIn(ctx, 1, "linkedin"); !ok || err != nil || f.accountState(t) != "read_only" {
		t.Errorf("CheckSignIn once signed in = %v, %v; state %s, want true and read_only", ok, err, f.accountState(t))
	}
	if ref := wantRefusal(t, during, "lease_held"); ref != nil && ref.HolderAgentID != "" {
		t.Errorf("an agent's lease during the check = %+v, want the owner holding", ref)
	}
	f.nw.set(func() { f.nw.during = nil })

	// A stopped account comes back through read_only too.
	if err := f.store.SetAccountState(ctx, 1, "linkedin", "stopped", "login"); err != nil {
		t.Fatalf("stopping the account: %v", err)
	}
	if ok, err := f.app.CheckSignIn(ctx, 1, "linkedin"); !ok || err != nil || f.accountState(t) != "read_only" {
		t.Errorf("CheckSignIn of a stopped account = %v, %v; state %s, want true and read_only", ok, err, f.accountState(t))
	}

	var opens, closes int
	for _, c := range f.dialer.Calls() {
		if c.Env != 1 {
			t.Errorf("a tab was opened or closed in environment %d, want 1", c.Env)
		}
		switch c.Op {
		case "Open":
			opens++
		case "Close":
			closes++
		}
	}
	if opens != 3 || closes != 3 {
		t.Errorf("tabs opened %d, closed %d; want a fresh tab for each of 3 checks, each closed", opens, closes)
	}
}

func TestGoLiveOnlyFromReadOnly(t *testing.T) {
	ctx := context.Background()
	f := newBrowserFleet(t, "signed_out", 1)

	if err := f.app.GoLive(ctx, 1, "linkedin"); !errors.Is(err, fleet.ErrInvalid) || f.accountState(t) != "signed_out" {
		t.Errorf("GoLive while signed out = %v; state %s, want ErrInvalid and signed_out", err, f.accountState(t))
	}
	if _, err := f.app.CheckSignIn(ctx, 1, "linkedin"); err != nil {
		t.Fatalf("CheckSignIn: %v", err)
	}
	if err := f.app.GoLive(ctx, 1, "linkedin"); err != nil || f.accountState(t) != "live" {
		t.Errorf("GoLive from read_only = %v; state %s, want live", err, f.accountState(t))
	}
	if err := f.app.GoLive(ctx, 1, "linkedin"); !errors.Is(err, fleet.ErrInvalid) {
		t.Errorf("GoLive while live = %v, want ErrInvalid", err)
	}
}

func TestEnvironmentsShowTheirAgentsAccountsAndHolder(t *testing.T) {
	ctx := context.Background()
	f := newBrowserFleet(t, "live", 1, 2)
	f.lease(t, 2)

	states, err := f.app.Environments(ctx)
	if err != nil || len(states) != 1 {
		t.Fatalf("Environments = %+v, %v; want one", states, err)
	}
	s := states[0]
	if !slices.Equal(s.Agents, []string{f.ids[1], f.ids[2]}) || !s.Held || s.Holder != f.ids[2] ||
		s.Container != "running" || len(s.Accounts) != 1 || s.Accounts[0].State != "live" {
		t.Errorf("environment 1 = %+v, want agents 1 and 2, held by agent 2, running, its account live", s)
	}
}
