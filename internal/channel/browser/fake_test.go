package browser_test

import (
	"context"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/channel/browser"
	"github.com/riyanhossain/clientoutreach/internal/fleetclient"
)

// fakeFleet is an in-process browser.Fleet. Each on* hook, when set, answers
// its call; otherwise the call succeeds.
type fakeFleet struct {
	calls      []string
	released   []string
	lastAct    fleetclient.Act
	lastRead   fleetclient.Read
	onLease    func() (fleetclient.Lease, error)
	onRelease  func() error
	onAct      func(context.Context) (fleetclient.ActResult, error)
	onRead     func() ([]fleetclient.ReadItem, error)
	onAccounts func() ([]fleetclient.Account, error)
}

func (f *fakeFleet) channel(network string) *browser.Channel { return browser.New(network, f) }

func (f *fakeFleet) Lease(context.Context) (fleetclient.Lease, error) {
	f.calls = append(f.calls, "lease")
	if f.onLease != nil {
		return f.onLease()
	}
	return fleetclient.Lease{ID: "lease-1", ExpiresAt: time.Date(2026, 12, 1, 9, 32, 0, 0, time.UTC)}, nil
}

func (f *fakeFleet) Release(_ context.Context, id string) error {
	f.calls, f.released = append(f.calls, "release"), append(f.released, id)
	if f.onRelease != nil {
		return f.onRelease()
	}
	return nil
}

func (f *fakeFleet) Act(ctx context.Context, a fleetclient.Act) (fleetclient.ActResult, error) {
	f.calls, f.lastAct = append(f.calls, "act"), a
	if f.onAct != nil {
		return f.onAct(ctx)
	}
	return fleetclient.ActResult{ExternalID: "urn:li:comment:1"}, nil
}

func (f *fakeFleet) Read(_ context.Context, r fleetclient.Read) ([]fleetclient.ReadItem, error) {
	f.calls, f.lastRead = append(f.calls, "read"), r
	if f.onRead != nil {
		return f.onRead()
	}
	return []fleetclient.ReadItem{}, nil
}

func (f *fakeFleet) Accounts(context.Context) ([]fleetclient.Account, error) {
	f.calls = append(f.calls, "accounts")
	if f.onAccounts != nil {
		return f.onAccounts()
	}
	return []fleetclient.Account{{Network: "linkedin", State: "live"}}, nil
}

// refusal answers a call with the fleet's refusal r.
func refusal(r fleetclient.Refusal) error { return &r }
