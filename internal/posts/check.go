package posts

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/riyanhossain/clientoutreach/internal/channel"
	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/notify"
	"github.com/riyanhossain/clientoutreach/internal/safety"
	"github.com/riyanhossain/clientoutreach/internal/settings"
)

const (
	// Stop reasons recorded on channel_state and channel.stopped (architecture-fleet §15.4).
	stopReconnectNeeded = "reconnect_needed"
	stopPublishFailed   = "publish_failed"

	pendingTimeout = 24 * time.Hour
	maxURLBytes    = 2048
	maxErrorBytes  = 1000
)

// Checker polls publishers for the outcome of handed-over post targets and
// stops any network whose post failed or whose account needs attention.
type Checker struct {
	posts    *Service
	guard    *safety.Guard
	pubs     map[string]channel.Publisher
	settings *settings.Store
	notify   *notify.Notifier
	clock    clock.Clock
}

// NewChecker returns a Checker for the posts.check job.
func NewChecker(s *Service, g *safety.Guard, pubs map[string]channel.Publisher, st *settings.Store, n *notify.Notifier, c clock.Clock) *Checker {
	return &Checker{posts: s, guard: g, pubs: pubs, settings: st, notify: n, clock: c}
}

// Check reads the outcome of every outstanding target and checks the health of
// every network in publish_networks. It never hands a post over, retries one,
// or resumes a stopped network.
func (k *Checker) Check(ctx context.Context) error {
	errs := k.checkOutcomes(ctx)
	errs = append(errs, k.checkHealth(ctx)...)
	return errors.Join(errs...)
}

func (k *Checker) checkOutcomes(ctx context.Context) []error {
	targets, err := k.posts.Outstanding(ctx)
	if err != nil {
		return []error{fmt.Errorf("reading outstanding post targets: %w", err)}
	}
	var errs []error
	for _, tg := range targets {
		pub := k.pubs[tg.Network]
		if pub == nil {
			continue
		}
		if err := k.checkTarget(ctx, tg, pub); err != nil {
			errs = append(errs, err)
		}
	}
	return errs
}

func (k *Checker) checkTarget(ctx context.Context, tg Target, pub channel.Publisher) error {
	out, err := pub.Outcome(ctx, tg.ExternalID)
	if err != nil {
		return fmt.Errorf("reading outcome for target %d (%s): %w", tg.ID, tg.Network, err)
	}
	switch out.Status {
	case "published":
		return k.posts.MarkPublished(ctx, tg.ID, safeOutcomeURL(out.URL), out.At)
	case "failed":
		return k.failTarget(ctx, tg, formatOutcomeError(out.Error))
	case "pending":
		if k.clock.Now().Sub(tg.UpdatedAt) > pendingTimeout {
			return k.failTarget(ctx, tg, "Postiz did not confirm the post within 24 hours")
		}
		return nil
	default:
		return fmt.Errorf("reading outcome for target %d (%s): unexpected status %q", tg.ID, tg.Network, out.Status)
	}
}

func (k *Checker) failTarget(ctx context.Context, tg Target, reason string) error {
	if err := k.posts.MarkFailed(ctx, tg.ID, reason); err != nil {
		return err
	}
	return k.stopNetwork(ctx, tg.Network, stopPublishFailed)
}

func (k *Checker) checkHealth(ctx context.Context) []error {
	networks, err := k.settings.PublishNetworks(ctx)
	if err != nil {
		return []error{fmt.Errorf("reading publish networks: %w", err)}
	}
	var errs []error
	for _, network := range networks {
		pub := k.pubs[network]
		if pub == nil {
			continue
		}
		if pub.Health(ctx).Status == "stopped" {
			if err := k.stopNetwork(ctx, network, stopReconnectNeeded); err != nil {
				errs = append(errs, err)
			}
		}
	}
	return errs
}

func (k *Checker) stopNetwork(ctx context.Context, network, reason string) error {
	state, err := k.guard.ChannelState(ctx, network)
	if err != nil {
		return fmt.Errorf("reading channel state for %s: %w", network, err)
	}
	if state.Status == "stopped" {
		return nil
	}
	// Raise the plain-language alert first with the title Guard.StopChannel uses
	// so StopChannel's alert deduplicates rather than adding a second alert.
	if err := k.notify.Alert(ctx, notify.KindChannelStopped, "Channel "+network+" stopped",
		stopAlertBody(network, reason), 0); err != nil {
		return fmt.Errorf("alerting that %s stopped: %w", network, err)
	}
	return k.guard.StopChannel(ctx, network, reason)
}

func stopAlertBody(network, reason string) string {
	name := networkLabel(network)
	switch reason {
	case stopReconnectNeeded:
		return name + " stopped because its account needs attention in Postiz. Sign in again in Postiz, then resume " + name + " on Channels."
	case stopPublishFailed:
		return name + " stopped because a post failed to publish. Check the failed post on Posts and the account in Postiz, then resume " + name + " on Channels."
	default:
		return name + " stopped. Check the account in Postiz, then resume " + name + " on Channels."
	}
}

func networkLabel(network string) string {
	switch network {
	case "bluesky":
		return "Bluesky"
	case "mastodon":
		return "Mastodon"
	case "linkedin":
		return "LinkedIn"
	default:
		return network
	}
}

// safeOutcomeURL keeps only an http or https URL with a host within
// maxURLBytes; anything else is dropped so untrusted text is never stored as a
// link.
func safeOutcomeURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" || len(raw) > maxURLBytes || !utf8.ValidString(raw) {
		return ""
	}
	if strings.ContainsAny(raw, " \t\r\n") {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return ""
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return ""
	}
	return raw
}

// formatOutcomeError bounds untrusted error text from a publisher to valid
// UTF-8 of at most maxErrorBytes bytes.
func formatOutcomeError(raw string) string {
	s := clipUTF8(strings.TrimSpace(raw), maxErrorBytes)
	if s == "" {
		return "Postiz reported the post failed"
	}
	return s
}

// clipUTF8 cuts s to at most n bytes of valid UTF-8 without splitting a rune.
func clipUTF8(s string, n int) string {
	s = strings.ToValidUTF8(s, "")
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}
