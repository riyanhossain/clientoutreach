package safety

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/fleetclient"
	"github.com/riyanhossain/clientoutreach/internal/signals"
)

// WithSignals makes the guard work with browser channels: every channel but
// email. For a send there, it checks the lead's handle on the channel,
// whatever the send's target, against the do-not-contact list and refuses
// it with no_signal when the lead has no handle there or its signals don't
// allow the action (R6-6). In a fleet it asks about that handle, claims it
// once a send is confirmed, and shares handle suppressions. Without it a
// channel other than email is checked as in version 1.
func WithSignals(s *signals.Store) Option {
	return func(g *Guard) { g.signals = s }
}

// browser reports whether a send of action on channel reaches a person on a
// browser network. A post reaches no person.
func (g *Guard) browser(channel, action string) bool {
	return g.signals != nil && channel != "email" && action != actionPost
}

// person returns whom s reaches: the address s.To, or on a browser channel
// lead l's handle there, "" when it has none.
func (g *Guard) person(ctx context.Context, l leadInfo, s Send) (string, error) {
	if !g.browser(s.Channel, s.Action) {
		return s.To, nil
	}
	return g.handle(ctx, l.id, s.Channel)
}

// handle returns lead leadID's first handle on channel in its normal form,
// or "" when it has none.
func (g *Guard) handle(ctx context.Context, leadID int64, channel string) (string, error) {
	var h string
	err := g.db.QueryRowContext(ctx, `SELECT normalized FROM lead_identities
		WHERE lead_id = ? AND channel = ? AND kind = 'handle' ORDER BY id LIMIT 1`, leadID, channel).Scan(&h)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return "", fmt.Errorf("finding the %s handle of lead %d: %w", channel, leadID, err)
	}
	return h, nil
}

// signalReason returns no_signal unless lead l has a handle on s's channel
// and its signals allow s's action toward s.To, its target. Any target but
// a comment's post is the person's handle, and one that is not handle is
// someone the do-not-contact check did not see, so it is refused too.
func (g *Guard) signalReason(ctx context.Context, l leadInfo, handle string, s Send) (string, error) {
	if handle == "" || (s.Action != "comment" && normalizeHandle(s.To) != handle) {
		return reasonNoSignal, nil
	}
	ok, err := g.signals.Allows(ctx, l.id, s.Channel, s.Action, s.To)
	if err != nil || ok {
		return "", err
	}
	return reasonNoSignal, nil
}

// handleClaim returns the claim for lead leadID's handle on channel; ok is
// false when the lead has none there.
func (g *Guard) handleClaim(ctx context.Context, leadID int64, channel string, at time.Time, replied bool) (
	fleetclient.Claim, bool, error) {
	h, err := g.handle(ctx, leadID, channel)
	if err != nil || h == "" {
		return fleetclient.Claim{}, false, err
	}
	return fleetclient.Claim{At: at, Replied: replied, Channel: channel, Handle: h}, true, nil
}
