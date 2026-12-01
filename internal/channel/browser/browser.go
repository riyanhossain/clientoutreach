// Package browser implements channel.Sender and channel.Fetcher for a browser
// network reached through the fleet's internal API (architecture-fleet §16.4,
// §16.5, §16.7 and §16.8). Every send, inbox read and search leases the
// environment, runs one operation and releases the lease on every outcome.
package browser

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/channel"
	"github.com/riyanhossain/clientoutreach/internal/fleetclient"
)

// releaseTimeout bounds the release call after an operation ends, even when
// the operation's own context has already expired.
const releaseTimeout = 5 * time.Second

// ErrBusy means the environment is in another holder's turn. It wraps
// channel.ErrNotSent, and errors wrapping it also carry the *fleetclient.Refusal
// with its RetryAt.
var ErrBusy = fmt.Errorf("browser environment is busy: %w", channel.ErrNotSent)

// Fleet is the part of *fleetclient.Client that a browser channel calls.
type Fleet interface {
	Lease(ctx context.Context) (fleetclient.Lease, error)
	Release(ctx context.Context, id string) error
	Act(ctx context.Context, a fleetclient.Act) (fleetclient.ActResult, error)
	Read(ctx context.Context, r fleetclient.Read) ([]fleetclient.ReadItem, error)
	Accounts(ctx context.Context) ([]fleetclient.Account, error)
}

// Channel drives one browser network through the fleet.
type Channel struct {
	network string
	fleet   Fleet
}

var (
	_ Fleet           = (*fleetclient.Client)(nil)
	_ channel.Sender  = (*Channel)(nil)
	_ channel.Fetcher = (*Channel)(nil)
)

// New returns a browser channel for network calling the fleet through f.
func New(network string, f Fleet) *Channel {
	return &Channel{network: network, fleet: f}
}

// Name is the network.
func (c *Channel) Name() string { return c.network }

// Health reports the network's account state from the fleet: ok while the
// account is live, stopped with a plain reason when it is stopped or the fleet
// cannot be reached, and disabled otherwise.
func (c *Channel) Health(ctx context.Context) channel.Health {
	accounts, err := c.fleet.Accounts(ctx)
	switch {
	case errors.Is(err, fleetclient.ErrNoEnvironment):
		return channel.Health{Status: "disabled", Reason: "this bot uses no browser environment"}
	case errors.Is(err, fleetclient.ErrUnreachable):
		return channel.Health{Status: "stopped", Reason: "the fleet cannot be reached"}
	case errors.Is(err, fleetclient.ErrUnauthorized):
		return channel.Health{Status: "stopped", Reason: "the fleet refused this bot's token"}
	case err != nil:
		return channel.Health{Status: "stopped", Reason: err.Error()}
	}
	for _, a := range accounts {
		if a.Network != c.network {
			continue
		}
		switch a.State {
		case "live":
			return channel.Health{Status: "ok"}
		case "stopped":
			return channel.Health{Status: "stopped", Reason: stopReason(a.Reason)}
		case "read_only":
			return channel.Health{Status: "disabled", Reason: "the account is read-only; go live from the fleet"}
		case "signed_out":
			return channel.Health{Status: "disabled", Reason: "the account is signed out; sign in from the fleet"}
		default:
			return channel.Health{Status: "disabled", Reason: "the account is not live"}
		}
	}
	return channel.Health{Status: "disabled", Reason: fmt.Sprintf("no %s account is set up", c.network)}
}

// Send leases the environment, runs the action through the fleet, and releases
// the lease on every outcome. A lease_held refusal wraps ErrBusy (and therefore
// channel.ErrNotSent) with its *fleetclient.Refusal; any other 409 refusal, or
// no environment before acting, wraps channel.ErrNotSent. Any other failure
// leaves the outcome unknown and never wraps channel.ErrNotSent.
func (c *Channel) Send(ctx context.Context, o channel.Outbound) (string, error) {
	lease, err := c.lease(ctx)
	if err != nil {
		return "", leaseSendError(err)
	}
	defer c.release(ctx, lease.ID)

	res, err := c.fleet.Act(ctx, fleetclient.Act{
		LeaseID:   lease.ID,
		Network:   c.network,
		Action:    o.Action,
		Handle:    o.Handle,
		Target:    o.To,
		Text:      o.Body,
		MessageID: o.MessageID,
	})
	if err != nil {
		var ref *fleetclient.Refusal
		if errors.As(err, &ref) {
			return "", fmt.Errorf("browser %s send: %w: %w", c.network, channel.ErrNotSent, err)
		}
		return "", fmt.Errorf("browser %s send: %w", c.network, err)
	}
	return res.ExternalID, nil
}

// Fetch leases the environment, reads inbox items since since, releases the
// lease, and maps each item to channel.Inbound.
func (c *Channel) Fetch(ctx context.Context, since time.Time) ([]channel.Inbound, error) {
	lease, err := c.lease(ctx)
	if err != nil {
		return nil, err
	}
	defer c.release(ctx, lease.ID)

	items, err := c.fleet.Read(ctx, fleetclient.Read{
		LeaseID: lease.ID,
		Network: c.network,
		Kind:    "inbox",
		Since:   since,
	})
	if err != nil {
		return nil, fmt.Errorf("browser %s fetch: %w", c.network, err)
	}
	out := make([]channel.Inbound, 0, len(items))
	for _, item := range items {
		out = append(out, toInbound(item))
	}
	return out, nil
}

// Search leases the environment, reads public posts matching phrase, and
// releases the lease on every outcome.
func (c *Channel) Search(ctx context.Context, phrase string) ([]fleetclient.ReadItem, error) {
	lease, err := c.lease(ctx)
	if err != nil {
		return nil, err
	}
	defer c.release(ctx, lease.ID)

	items, err := c.fleet.Read(ctx, fleetclient.Read{
		LeaseID: lease.ID,
		Network: c.network,
		Kind:    "search",
		Query:   phrase,
	})
	if err != nil {
		return nil, fmt.Errorf("browser %s search: %w", c.network, err)
	}
	return items, nil
}

func (c *Channel) lease(ctx context.Context) (fleetclient.Lease, error) {
	l, err := c.fleet.Lease(ctx)
	if err == nil {
		return l, nil
	}
	var ref *fleetclient.Refusal
	if errors.As(err, &ref) && ref.Reason == "lease_held" {
		return fleetclient.Lease{}, fmt.Errorf("browser %s lease: %w: %w", c.network, ErrBusy, err)
	}
	return fleetclient.Lease{}, fmt.Errorf("browser %s lease: %w", c.network, err)
}

func leaseSendError(err error) error {
	if errors.Is(err, ErrBusy) {
		return err
	}
	var ref *fleetclient.Refusal
	if errors.As(err, &ref) || errors.Is(err, fleetclient.ErrNoEnvironment) {
		return fmt.Errorf("%w: %w", channel.ErrNotSent, err)
	}
	return err
}

// release ends leaseID even when ctx has already expired or been cancelled. A
// failed release is logged at Warn with no content and does not change the
// caller's result, since the lease ends on its own.
func (c *Channel) release(ctx context.Context, leaseID string) {
	rctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), releaseTimeout)
	defer cancel()
	if err := c.fleet.Release(rctx, leaseID); err != nil {
		slog.WarnContext(rctx, "releasing browser lease failed", "network", c.network, "err", err)
	}
}

func toInbound(item fleetclient.ReadItem) channel.Inbound {
	signal := item.Kind
	if signal == "message" {
		signal = ""
	}
	body := item.Text
	if item.FromSelf {
		body = ""
	}
	return channel.Inbound{
		ExternalID: item.ExternalID,
		From:       item.AuthorHandle,
		Body:       body,
		InReplyTo:  item.InReplyTo,
		ReceivedAt: item.At,
		FromOwner:  item.FromSelf,
		Signal:     signal,
	}
}

func stopReason(reason string) string {
	switch reason {
	case "login":
		return "the account was signed out; sign in again from the fleet"
	case "verification":
		return "the site asked for verification; open the environment from the fleet"
	case "warning":
		return "the site showed a warning about unusual activity"
	case "page_changed":
		return "the site's page changed and is no longer recognised"
	case "":
		return "the account is stopped"
	default:
		return "the account is stopped: " + reason
	}
}
