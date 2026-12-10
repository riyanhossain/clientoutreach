package fleetclient_test

import (
	"context"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/fleetclient"
)

const (
	agentA = "ag_aaaaaaaaaaaa"
	agentB = "ag_bbbbbbbbbbbb"
)

// recorder is the registry and the browser service, keeping the agent ID
// every call reached them with.
type recorder struct{ ids []string }

func (r *recorder) seen(id string) { r.ids = append(r.ids, id) }

func (r *recorder) Check(_ context.Context, c fleetclient.CheckRequest) (fleetclient.CheckResult, error) {
	r.seen(c.AgentID)
	return fleetclient.CheckResult{Allowed: true}, nil
}

func (r *recorder) Suppress(_ context.Context, s fleetclient.Suppression) (bool, error) {
	r.seen(s.AgentID)
	return true, nil
}

func (r *recorder) Claim(_ context.Context, c fleetclient.Claim) (fleetclient.CheckResult, error) {
	r.seen(c.AgentID)
	return fleetclient.CheckResult{Allowed: true}, nil
}

func (r *recorder) PauseServer(_ context.Context, p fleetclient.ServerPause) error {
	r.seen(p.AgentID)
	return nil
}

func (r *recorder) ResumeServer(_ context.Context, p fleetclient.ServerPause) error {
	r.seen(p.AgentID)
	return nil
}

func (r *recorder) Lease(_ context.Context, agentID string) (fleetclient.Lease, error) {
	r.seen(agentID)
	return fleetclient.Lease{AgentID: agentID, ID: "lease-1"}, nil
}

func (r *recorder) Release(_ context.Context, agentID, _ string) error {
	r.seen(agentID)
	return nil
}

func (r *recorder) Act(_ context.Context, a fleetclient.Act) (fleetclient.ActResult, error) {
	r.seen(a.AgentID)
	return fleetclient.ActResult{}, nil
}

func (r *recorder) Read(_ context.Context, rd fleetclient.Read) ([]fleetclient.ReadItem, error) {
	r.seen(rd.AgentID)
	return nil, nil
}

func (r *recorder) Accounts(_ context.Context, agentID string) ([]fleetclient.Account, error) {
	r.seen(agentID)
	return nil, nil
}

// Every call names B where the shape has room for an agent ID; each must
// still reach the registry and the browser service as A's.
func TestLocalClientActsOnlyAsItsAgent(t *testing.T) {
	rec := &recorder{}
	a := fleetclient.Local(fleetclient.LocalDeps{Registry: rec, Browsers: rec}, agentA)
	ctx := t.Context()

	calls := map[string]func() error{
		"check": func() error {
			_, err := a.Check(ctx, fleetclient.CheckRequest{AgentID: agentB, To: "info@example.com"})
			return err
		},
		"suppress": func() error {
			return a.Suppress(ctx, fleetclient.Suppression{AgentID: agentB, Kind: "email", Value: "info@example.com"})
		},
		"claim": func() error {
			_, err := a.Claim(ctx, fleetclient.Claim{AgentID: agentB, Email: "info@example.com"})
			return err
		},
		"pause server":  func() error { return a.PauseServer(ctx, fleetclient.ServerPause{AgentID: agentB}) },
		"resume server": func() error { return a.ResumeServer(ctx, fleetclient.ServerPause{AgentID: agentB}) },
		"lease": func() error {
			l, err := a.Lease(ctx)
			if err == nil && l.AgentID != agentA {
				t.Errorf("lease holder = %q, want A's ID", l.AgentID)
			}
			return err
		},
		"release": func() error { return a.Release(ctx, "lease-1") },
		"act": func() error {
			_, err := a.Act(ctx, fleetclient.Act{AgentID: agentB, LeaseID: "lease-1", Network: "linkedin"})
			return err
		},
		"read": func() error {
			_, err := a.Read(ctx, fleetclient.Read{AgentID: agentB, LeaseID: "lease-1", Network: "linkedin"})
			return err
		},
		"accounts": func() error {
			_, err := a.Accounts(ctx)
			return err
		},
	}
	for name, call := range calls {
		rec.ids = nil
		if err := call(); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if len(rec.ids) != 1 || rec.ids[0] != agentA {
			t.Errorf("%s reached the registry as %q, want only A's ID", name, rec.ids)
		}
	}
}
