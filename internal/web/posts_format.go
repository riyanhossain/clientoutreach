package web

import (
	"database/sql"
	"errors"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/rivo/uniseg"

	"github.com/riyanhossain/clientoutreach/internal/channel"
	"github.com/riyanhossain/clientoutreach/internal/posts"
	"github.com/riyanhossain/clientoutreach/internal/safety"
)

var postHTTPURLRe = regexp.MustCompile(`(?i)\bhttps?://[^\s<>"'()\[\]{}]+`)

func fillLengthBar(card *postCard, body string, networks []string) {
	if len(networks) == 0 {
		return
	}
	shortest, shortestCount := 0, 0
	for _, net := range networks {
		lim := posts.Limit(net)
		if lim == 0 {
			continue
		}
		n := networkCharCount(body, net)
		over := n > lim
		card.Lengths = append(card.Lengths, networkLength{
			Label: networkName(net), Count: n, Limit: lim, Over: over,
		})
		if over {
			card.OverLimit = true
		}
		if shortest == 0 || lim < shortest {
			shortest, shortestCount = lim, n
		}
	}
	if shortest > 0 {
		pct := shortestCount * 100 / shortest
		if pct > 100 {
			pct = 100
		}
		card.WidthPct = pct
	}
}

func networkCharCount(body, network string) int {
	switch network {
	case "linkedin":
		return utf8.RuneCountInString(body)
	case "mastodon":
		placeholder := strings.Repeat("x", 23)
		normalized := postHTTPURLRe.ReplaceAllStringFunc(body, func(raw string) string {
			trimmed := strings.TrimRight(raw, ".,;:!?")
			return placeholder + raw[len(trimmed):]
		})
		return uniseg.GraphemeClusterCount(normalized)
	default:
		return uniseg.GraphemeClusterCount(body)
	}
}

func hasActiveTarget(targets []posts.Target) bool {
	for _, tg := range targets {
		if tg.Status == "waiting" || tg.Status == "handed_over" {
			return true
		}
	}
	return false
}

func anyTargetLeftWaiting(targets []posts.Target) bool {
	for _, tg := range targets {
		if tg.Status != "waiting" {
			return true
		}
	}
	return false
}

func upcomingTargetNote(tg posts.Target, p posts.Post, st safety.State, paused bool, now time.Time) string {
	switch tg.Status {
	case "handed_over":
		return "Handed to the publisher at " + when(tg.UpdatedAt, now) + "; checking for the live link"
	case "waiting":
		if st.Status == "stopped" {
			return "Held until " + networkName(tg.Network) + " is resumed on Channels"
		}
		if st.Status != "ok" {
			return "Held until " + networkName(tg.Network) + " is turned on on Channels"
		}
		if paused {
			return "Held while the bot is paused"
		}
		return "Due " + when(p.ScheduledAt, now)
	default:
		return ""
	}
}

func pastPostReason(p posts.Post, reason string, now time.Time) string {
	switch p.Status {
	case "rejected":
		if reason != "" {
			return "Rejected by you: " + reason
		}
		return "Rejected by you."
	case "cancelled":
		if reason == "week_ended" {
			return "Week of " + formatShortWeek(p.WeekOf) + " ended before this draft went out; nothing is published after its week."
		}
		if !p.DecidedAt.IsZero() {
			return "Cancelled by you at " + when(p.DecidedAt, now) + "."
		}
		return "Cancelled."
	default:
		return ""
	}
}

func postStatusPill(status string) (string, string) {
	switch status {
	case "draft":
		return "Waiting for you", "warn"
	case "approved":
		return "Approved", "pos"
	case "rejected":
		return "Rejected", "neg"
	case "cancelled":
		return "Cancelled", ""
	default:
		return status, ""
	}
}

func targetStatusPill(status string) (string, string) {
	switch status {
	case "waiting":
		return "Waiting", ""
	case "handed_over":
		return "Handed over", "data"
	case "published":
		return "Published", "pos"
	case "failed":
		return "Failed", "neg"
	case "cancelled":
		return "Cancelled", ""
	default:
		return status, ""
	}
}

func formatWeekLabel(weekOf string) string {
	d, err := time.Parse(time.DateOnly, weekOf)
	if err != nil {
		return weekOf
	}
	return d.Format("Mon 2 Jan")
}

func formatShortWeek(weekOf string) string {
	d, err := time.Parse(time.DateOnly, weekOf)
	if err != nil {
		return weekOf
	}
	return d.Format("2 Jan")
}

func formatPostWhen(t, now time.Time) string {
	t = t.In(now.Location())
	if sameDay(t, now) {
		return "Today, " + t.Format("Mon 2 Jan, 15:04")
	}
	return t.Format("Mon 2 Jan, 15:04")
}

// safePublishedURL returns raw only when it is an http or https URL with a
// host. Anything else (javascript:, data:, relative paths) returns "".
func safePublishedURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return ""
	}
	if !strings.EqualFold(u.Scheme, "http") && !strings.EqualFold(u.Scheme, "https") {
		return ""
	}
	return raw
}

func shortURL(raw string) string {
	if strings.HasPrefix(strings.ToLower(raw), "https://") {
		return raw[len("https://"):]
	}
	if strings.HasPrefix(strings.ToLower(raw), "http://") {
		return raw[len("http://"):]
	}
	return raw
}

// stopReasonText turns a channel stop reason code into plain English for the
// Channels screen, never showing internal codes or variable names.
func stopReasonText(network, reason string) string {
	name := networkName(network)
	switch reason {
	case "reconnect_needed":
		return "Account needs signing in again. Sign in to " + name + " again in the publisher, then press Resume."
	case "publish_refused":
		return "The publisher refused a post. Check the " + name + " account in the publisher, then press Resume."
	case "publish_failed":
		return "A post failed on " + name + ". Check the reason on Posts, then press Resume."
	case "":
		return name + " is stopped."
	default:
		return reason
	}
}

// publisherHealthText turns a publisher's Health result into plain words for
// the owner, avoiding internal service names.
func publisherHealthText(network string, h channel.Health) string {
	name := networkName(network)
	r := strings.ToLower(h.Reason)
	switch {
	case h.Status == "ok":
		return ""
	case strings.Contains(r, "no postiz key"):
		return "No publisher key is set. Add it on Publishing settings."
	case strings.Contains(r, "disabled"):
		return "The " + name + " account is disabled in the publisher. Sign in again there."
	case strings.Contains(r, "more than one"):
		return "More than one " + name + " account is connected in the publisher. Keep only one there."
	case strings.Contains(r, "no ") && strings.Contains(r, "account"):
		return "No " + name + " account is connected in the publisher."
	case h.Reason == "":
		return "The publisher is not ready for " + name + "."
	default:
		return "The publisher could not be reached. Check that publishing is on in the fleet."
	}
}

// postExcerpt clips a post body to at most limit runes on a single line.
func postExcerpt(body string, limit int) string {
	clean := strings.Join(strings.Fields(body), " ")
	if utf8.RuneCountInString(clean) <= limit {
		return clean
	}
	var b strings.Builder
	n := 0
	for _, r := range clean {
		if n >= limit-1 {
			b.WriteRune('…')
			break
		}
		b.WriteRune(r)
		n++
	}
	return b.String()
}

func isNotFoundErr(err error) bool {
	return errors.Is(err, sql.ErrNoRows)
}

func ensureSentence(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	last := s[len(s)-1]
	if last == '.' || last == '!' || last == '?' {
		return s
	}
	return s + "."
}
