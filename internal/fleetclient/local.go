package fleetclient

import (
	"context"
	"errors"
)

// ErrNoEnvironment is a browser call from an agent that uses no environment.
var ErrNoEnvironment = errors.New("this agent uses no environment")

// Client is the registry and the browser service as one agent calls them:
// what its guard, browser channels, post search and summary use.
type Client interface {
	Check(ctx context.Context, r CheckRequest) (CheckResult, error)
	Suppress(ctx context.Context, s Suppression) error
	Claim(ctx context.Context, c Claim) (CheckResult, error)
	PauseServer(ctx context.Context, p ServerPause) error
	ResumeServer(ctx context.Context, p ServerPause) error
	Lease(ctx context.Context) (Lease, error)
	Release(ctx context.Context, id string) error
	Act(ctx context.Context, a Act) (ActResult, error)
	Read(ctx context.Context, r Read) ([]ReadItem, error)
	Accounts(ctx context.Context) ([]Account, error)
}

// Registry is the shared lists and contact register; *fleet.Store is the one.
type Registry interface {
	Check(ctx context.Context, r CheckRequest) (CheckResult, error)
	Suppress(ctx context.Context, s Suppression) (added bool, err error)
	Claim(ctx context.Context, c Claim) (CheckResult, error)
	PauseServer(ctx context.Context, p ServerPause) error
	ResumeServer(ctx context.Context, p ServerPause) error
}

// Browsers runs agents' browser calls (architecture-fleet §16.5); the fleet
// app is the one. A refusal is a *Refusal, and an agent that uses no
// environment gets ErrNoEnvironment.
type Browsers interface {
	Lease(ctx context.Context, agentID string) (Lease, error)
	Release(ctx context.Context, agentID, id string) error
	Act(ctx context.Context, a Act) (ActResult, error)
	Read(ctx context.Context, r Read) ([]ReadItem, error)
	Accounts(ctx context.Context, agentID string) ([]Account, error)
}

// LocalDeps are what an in-process client calls.
type LocalDeps struct {
	Registry Registry
	Browsers Browsers
}

// Local returns the client of the agent agentID, which calls deps in-process.
// It is bound to that ID: every call is made as that agent, whatever ID the
// caller's request names (R8-2).
func Local(deps LocalDeps, agentID string) Client {
	return &local{deps: deps, agentID: agentID}
}

type local struct {
	deps    LocalDeps
	agentID string
}

func (c *local) Check(ctx context.Context, r CheckRequest) (CheckResult, error) {
	r.AgentID = c.agentID
	return c.deps.Registry.Check(ctx, r)
}

func (c *local) Suppress(ctx context.Context, s Suppression) error {
	s.AgentID = c.agentID
	_, err := c.deps.Registry.Suppress(ctx, s)
	return err
}

func (c *local) Claim(ctx context.Context, cl Claim) (CheckResult, error) {
	cl.AgentID = c.agentID
	return c.deps.Registry.Claim(ctx, cl)
}

func (c *local) PauseServer(ctx context.Context, p ServerPause) error {
	p.AgentID = c.agentID
	return c.deps.Registry.PauseServer(ctx, p)
}

func (c *local) ResumeServer(ctx context.Context, p ServerPause) error {
	p.AgentID = c.agentID
	return c.deps.Registry.ResumeServer(ctx, p)
}

func (c *local) Lease(ctx context.Context) (Lease, error) {
	return c.deps.Browsers.Lease(ctx, c.agentID)
}

func (c *local) Release(ctx context.Context, id string) error {
	return c.deps.Browsers.Release(ctx, c.agentID, id)
}

func (c *local) Act(ctx context.Context, a Act) (ActResult, error) {
	a.AgentID = c.agentID
	return c.deps.Browsers.Act(ctx, a)
}

func (c *local) Read(ctx context.Context, r Read) ([]ReadItem, error) {
	r.AgentID = c.agentID
	return c.deps.Browsers.Read(ctx, r)
}

func (c *local) Accounts(ctx context.Context) ([]Account, error) {
	return c.deps.Browsers.Accounts(ctx, c.agentID)
}
