package posts

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/channel"
	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/safety"
	"github.com/riyanhossain/clientoutreach/internal/settings"
)

// goneReason is why a due target fails when the bot no longer publishes to
// its network.
const goneReason = "This bot no longer posts there"

// Runner hands due post targets to their networks (posts.tick). It is the
// only caller of Publisher.Publish, and every hand-off takes the guard's path
// (invariant R5-3).
type Runner struct {
	posts    *Service
	guard    *safety.Guard
	pubs     map[string]channel.Publisher
	settings *settings.Store
}

// NewRunner returns a Runner publishing through pubs, one per network. The
// guard and s record every action and read the time themselves, so the log
// and the clock are not kept.
func NewRunner(s *Service, g *safety.Guard, pubs map[string]channel.Publisher, st *settings.Store,
	_ *actionlog.Log, _ clock.Clock) *Runner {
	return &Runner{posts: s, guard: g, pubs: pubs, settings: st}
}

// Tick hands each due target to its network, oldest first and at most one
// per network. A guard refusal also ends that network's turn, so a paused bot
// or a stopped network is refused once per network.
func (r *Runner) Tick(ctx context.Context) error {
	due, err := r.posts.Due(ctx)
	if err != nil {
		return err
	}
	tried := map[string]bool{}
	for _, tg := range due {
		if tried[tg.Network] {
			continue
		}
		took, err := r.handOver(ctx, tg)
		if err != nil {
			return fmt.Errorf("handing over post target %d: %w", tg.ID, err)
		}
		tried[tg.Network] = took
	}
	return nil
}

// handOver takes due target tg through the checks and the guard to its
// publisher, and reports whether that took its network's turn.
func (r *Runner) handOver(ctx context.Context, tg Target) (bool, error) {
	nets, err := r.settings.PublishNetworks(ctx)
	if err != nil {
		return false, fmt.Errorf("reading publish networks: %w", err)
	}
	pub := r.pubs[tg.Network]
	if pub == nil || !slices.Contains(nets, tg.Network) {
		return false, r.posts.MarkFailed(ctx, tg.ID, goneReason)
	}
	p, targets, err := r.posts.Get(ctx, tg.PostID)
	if err != nil {
		return false, err
	}
	// The owner may have edited, rejected or cancelled the post since Due.
	if p.Status != statusApproved {
		return false, nil
	}
	profile, err := r.settings.Profile(ctx)
	if err != nil {
		return false, fmt.Errorf("reading the owner profile: %w", err)
	}
	if problems := Validate(p.Body, p.Networks, profile); len(problems) > 0 {
		return false, r.withdraw(ctx, p.ID, targets, tg.ID, strings.Join(problems, " "))
	}
	s := safety.Send{Channel: tg.Network, Action: "post", PostTargetID: tg.ID, To: tg.Network}
	d, err := r.guard.Authorize(ctx, s)
	if err != nil {
		return false, err
	}
	if !d.Allowed {
		return true, nil
	}
	ledgerID, err := r.guard.Begin(ctx, s)
	switch {
	case errors.Is(err, safety.ErrAlreadySent), errors.Is(err, safety.ErrNotNow):
		return false, nil
	case err != nil:
		return false, err
	}
	return true, r.publish(ctx, pub, ledgerID, tg, p.Body)
}

// withdraw keeps post postID, which now breaks a rule for reason, from going
// out: it cancels the post or, once one of its targets has left waiting and
// the post can no longer be cancelled, fails targetID alone.
func (r *Runner) withdraw(ctx context.Context, postID int64, targets []Target, targetID int64, reason string) error {
	handedOver := slices.ContainsFunc(targets, func(t Target) bool {
		return t.Status == targetHandedOver || t.Status == targetPublished || t.Status == targetFailed
	})
	if handedOver {
		return r.posts.MarkFailed(ctx, targetID, reason)
	}
	return r.posts.Cancel(ctx, postID)
}

// publish hands body to pub for tg, whose intent is ledger row ledgerID, and
// records the outcome.
func (r *Runner) publish(ctx context.Context, pub channel.Publisher, ledgerID int64, tg Target, body string) error {
	externalID, err := pub.Publish(ctx, channel.Post{PostTargetID: tg.ID, Body: body})
	switch {
	case err == nil:
		if err := r.guard.Confirm(ctx, ledgerID, externalID); err != nil {
			return err
		}
		return r.posts.MarkHandedOver(ctx, tg.ID, externalID)
	case errors.Is(err, channel.ErrNotSent):
		if err := r.guard.Fail(ctx, ledgerID, err.Error()); err != nil {
			return err
		}
		if err := r.posts.MarkFailed(ctx, tg.ID, err.Error()); err != nil {
			return err
		}
		// Stop on trouble (R5-5); StopChannel raises the channel_stopped alert.
		return r.guard.StopChannel(ctx, tg.Network, "publish_refused")
	}
	// Postiz may have taken the post. The ledger row stays open, Channels
	// shows it to the owner, and Begin never lets the target go again.
	slog.WarnContext(ctx, "post hand-off outcome unknown", "post_target_id", tg.ID, "network", tg.Network, "err", err)
	return nil
}
