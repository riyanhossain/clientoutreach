// Package posts finds people by the public posts in which they ask for what
// the bot offers, recording each author as a person lead with a handle
// identity and each post as an intent_post signal (architecture-fleet §16.7
// and §16.8). Contact addresses never come from here.
package posts

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/campaign"
	"github.com/riyanhossain/clientoutreach/internal/channel/browser"
	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/fleetclient"
	"github.com/riyanhossain/clientoutreach/internal/jobs"
	"github.com/riyanhossain/clientoutreach/internal/leads"
	"github.com/riyanhossain/clientoutreach/internal/signals"
)

const (
	searchJobKind    = "source.posts.search"
	maxPostTextChars = 1000
	defaultLeaseWait = time.Minute
)

// Searcher searches one browser network for public posts matching a phrase.
// *browser.Channel satisfies it.
type Searcher interface {
	Name() string
	Search(ctx context.Context, phrase string) ([]fleetclient.ReadItem, error)
}

var _ Searcher = (*browser.Channel)(nil)

// Source handles source.posts.search jobs, turning matching posts into person
// leads and intent_post signals.
type Source struct {
	leads     *leads.Service
	signals   *signals.Store
	campaigns *campaign.Service
	jobs      *jobs.Queue
	log       *actionlog.Log
	clock     clock.Clock
	searchers map[string]Searcher
}

// New returns a posts Source storing leads in ld, intent_post signals in sg,
// reading campaigns from cs, re-enqueueing waiting searches on q, logging to
// l, taking time from c and searching each network through s.
func New(ld *leads.Service, sg *signals.Store, cs *campaign.Service, q *jobs.Queue, l *actionlog.Log, c clock.Clock, s ...Searcher) *Source {
	searchers := make(map[string]Searcher, len(s))
	for _, sr := range s {
		if sr != nil {
			searchers[sr.Name()] = sr
		}
	}
	return &Source{
		leads:     ld,
		signals:   sg,
		campaigns: cs,
		jobs:      q,
		log:       l,
		clock:     c,
		searchers: searchers,
	}
}

type searchPayload struct {
	CampaignID int64  `json:"campaign_id"`
	Phrase     string `json:"phrase"`
}

// HandleSearch is the source.posts.search job handler. It searches the
// campaign's browser channel for the payload's phrase, upserts each post's
// author as a person lead with a published handle identity, and records an
// intent_post signal. Busy environments, lease refusals and daily read limits
// wait by re-enqueueing the job rather than failing it; a missing environment
// or an unreadable account ends quietly.
func (s *Source) HandleSearch(ctx context.Context, payload json.RawMessage) error {
	var p searchPayload
	if err := json.Unmarshal(payload, &p); err != nil {
		return jobs.Permanent(fmt.Errorf("decoding %s payload: %w", searchJobKind, err))
	}
	p.Phrase = strings.TrimSpace(p.Phrase)
	if p.CampaignID == 0 || p.Phrase == "" {
		return jobs.Permanent(fmt.Errorf("%s payload needs campaign_id and phrase", searchJobKind))
	}
	camp, _, _, err := s.campaigns.Get(ctx, p.CampaignID)
	if errors.Is(err, sql.ErrNoRows) {
		return jobs.Permanent(err)
	}
	if err != nil {
		return err
	}
	if camp.Status != "active" || camp.Source != "posts" {
		return nil
	}
	sr, ok := s.searchers[camp.Channel]
	if !ok {
		return nil
	}
	items, err := sr.Search(ctx, p.Phrase)
	if err != nil {
		return s.handleSearchError(ctx, camp.Channel, p, err)
	}
	for _, item := range items {
		if err := s.recordPost(ctx, camp, item); err != nil {
			return err
		}
	}
	return nil
}

// handleSearchError turns expected browser waits and unavailable accounts into
// quiet waits or clean exits instead of job failures.
func (s *Source) handleSearchError(ctx context.Context, ch string, p searchPayload, err error) error {
	if errors.Is(err, fleetclient.ErrNoEnvironment) {
		return nil
	}
	var ref *fleetclient.Refusal
	isRefusal := errors.As(err, &ref)

	if errors.Is(err, browser.ErrBusy) || (isRefusal && (ref.Reason == "lease_held" || ref.Reason == "lease_lost")) {
		at := s.clock.Now().Add(defaultLeaseWait)
		if isRefusal && !ref.RetryAt.IsZero() {
			at = ref.RetryAt
		}
		return s.retryAt(ctx, p, at)
	}
	if isRefusal && ref.Reason == "read_limit" {
		at := nextDay(s.clock.Now())
		if !ref.RetryAt.IsZero() {
			at = ref.RetryAt
		}
		return s.retryAt(ctx, p, at)
	}
	if isRefusal && unreadableAccount(ref.Reason) {
		return nil
	}
	return fmt.Errorf("searching %s posts: %w", ch, err)
}

// retryAt queues p to run at at without a dedupe key, because the running job
// still holds its own dedupe key until HandleSearch returns nil.
func (s *Source) retryAt(ctx context.Context, p searchPayload, at time.Time) error {
	_, err := s.jobs.Enqueue(ctx, searchJobKind, p, jobs.RunAt(at))
	return err
}

func (s *Source) recordPost(ctx context.Context, camp campaign.Campaign, item fleetclient.ReadItem) error {
	if item.FromSelf || (item.Kind != "" && item.Kind != "post") {
		return nil
	}
	handle := normalizeHandle(item.AuthorHandle)
	extID := strings.TrimSpace(item.ExternalID)
	if handle == "" || extID == "" {
		return nil
	}
	name := strings.TrimSpace(item.AuthorName)
	if name == "" {
		name = handle
	}
	lead, _, err := s.leads.Upsert(ctx, leads.NewLead{
		Kind:      "person",
		Name:      name,
		Segment:   camp.Segment,
		Source:    "posts",
		SourceRef: camp.Channel + ":" + handle,
		Identities: []leads.Identity{{
			Channel:   camp.Channel,
			Kind:      "handle",
			Value:     handle,
			Published: true,
		}},
	})
	if err != nil {
		return fmt.Errorf("upserting author from %s post: %w", camp.Channel, err)
	}
	at := item.At
	if at.IsZero() {
		at = s.clock.Now()
	}
	_, _, err = s.signals.Record(ctx, signals.Signal{
		LeadID:     lead.ID,
		CampaignID: camp.ID,
		Channel:    camp.Channel,
		Kind:       "intent_post",
		URL:        strings.TrimSpace(item.URL),
		Text:       truncateRunes(item.Text, maxPostTextChars),
		ExternalID: extID,
		At:         at,
	})
	if err != nil {
		return fmt.Errorf("recording intent_post signal: %w", err)
	}
	return nil
}

func unreadableAccount(reason string) bool {
	switch reason {
	case "account_stopped", "account_not_live", "challenge", "page_changed":
		return true
	}
	return false
}

func nextDay(now time.Time) time.Time {
	y, m, d := now.Date()
	return time.Date(y, m, d+1, 0, 0, 0, 0, now.Location())
}

func normalizeHandle(s string) string {
	h := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(s)), "@")
	if h == "" || strings.ContainsFunc(h, unicode.IsSpace) {
		return ""
	}
	return h
}

func truncateRunes(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max])
}
