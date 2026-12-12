// Package verify asks, before a scored lead may be drafted, whether it is a
// real business that is still operating. It reads the lead's own public
// site, the registry's public record of its domain, the profiles its site
// links to and, when there is a Searcher, what the web says about it. Code
// sets the best verdict the signals allow, and the review model may only
// lower it: everything read from a page or a search result is data.
package verify

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/leads"
	"github.com/riyanhossain/clientoutreach/internal/llm"
	"github.com/riyanhossain/clientoutreach/internal/sitecheck"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

// Verdicts a lead can get, from best to worst.
const (
	Verified = "verified"
	Unsure   = "unsure"
	Reject   = "reject"
)

// ownerReasons are the reasons stored for the owner's verdicts given
// without a note, and the verdicts the owner may give.
var ownerReasons = map[string]string{
	Verified: "The owner said it is real.",
	Unsure:   "The owner is not sure.",
	Reject:   "The owner skipped it.",
}

// Result is one web search result.
type Result struct {
	Title   string `json:"title"`
	URL     string `json:"url"`
	Snippet string `json:"snippet,omitempty"`
}

// Searcher searches the web. A query holds a business's name, city and
// domain only.
type Searcher interface {
	Search(ctx context.Context, query string) ([]Result, error)
}

// Verdict is one stored verification of a lead. DecidedBy is "agent" or
// "owner"; Sources are the pages, the registry record and the search
// results the verification read.
type Verdict struct {
	Verdict, DecidedBy, Reason, Model string
	Sources                           []Result
	CheckedAt                         time.Time
}

// Option configures a Service.
type Option func(*Service)

// WithSearcher makes verification ask s about each lead. Without one the
// search step is skipped.
func WithSearcher(s Searcher) Option { return func(v *Service) { v.searcher = s } }

// Service runs lead.verify and keeps every lead's verdicts.
type Service struct {
	db       *sql.DB
	hc       *http.Client // paced; reads the registry record
	ck       *sitecheck.Checker
	pacer    *pacer
	model    llm.Client
	leads    *leads.Service
	log      *actionlog.Log
	clock    clock.Clock
	searcher Searcher
	registry bootstrap
}

// New returns a Service that reads through hc, which should come from
// sitecheck.NewSafeClient, at most one request a second per host and never
// from LinkedIn, and asks model on the review task.
func New(db *sql.DB, hc *http.Client, model llm.Client, ld *leads.Service, l *actionlog.Log, c clock.Clock, opts ...Option) *Service {
	p := newPacer(hc.Transport, c)
	paced := *hc
	paced.Transport = p
	s := &Service{db: db, hc: &paced, ck: sitecheck.New(&paced), pacer: p, model: model, leads: ld, log: l, clock: c}
	for _, o := range opts {
		o(s)
	}
	return s
}

// Latest returns the newest verdict of lead leadID, and false when it has
// none.
func (s *Service) Latest(ctx context.Context, leadID int64) (Verdict, bool, error) {
	var v Verdict
	var sources string
	var at int64
	err := s.db.QueryRowContext(ctx, `SELECT verdict, decided_by, reason, model, sources_json, checked_at
		FROM verifications WHERE lead_id = ? ORDER BY checked_at DESC, id DESC LIMIT 1`, leadID).
		Scan(&v.Verdict, &v.DecidedBy, &v.Reason, &v.Model, &sources, &at)
	if errors.Is(err, sql.ErrNoRows) {
		return Verdict{}, false, nil
	}
	if err == nil {
		err = json.Unmarshal([]byte(sources), &v.Sources)
	}
	if err != nil {
		return Verdict{}, false, fmt.Errorf("reading the verdict of lead %d: %w", leadID, err)
	}
	v.CheckedAt = store.FromMs(at)
	return v, true, nil
}

// OwnerVerified reports whether the newest verdict of lead leadID is the
// owner's own "verified".
func (s *Service) OwnerVerified(ctx context.Context, leadID int64) (bool, error) {
	v, ok, err := s.Latest(ctx, leadID)
	return ok && v.Verdict == Verified && v.DecidedBy == "owner", err
}

// Decide stores the owner's own verdict on lead leadID, with note as its
// reason, and moves the lead as the agent's verdict would: verified to
// qualified, also from disqualified, and reject to disqualified. A lead
// already past qualified keeps its stage.
func (s *Service) Decide(ctx context.Context, leadID int64, verdict, note string) error {
	reason, ok := ownerReasons[verdict]
	if !ok {
		return fmt.Errorf("deciding lead %d: unknown verdict %q", leadID, verdict)
	}
	if n := strings.TrimSpace(note); n != "" {
		reason = n
	}
	lead, err := s.leads.Get(ctx, leadID)
	if err != nil {
		return fmt.Errorf("deciding lead %d: %w", leadID, err)
	}
	v := Verdict{Verdict: verdict, DecidedBy: "owner", Reason: reason}
	if err := s.save(ctx, leadID, v, struct{}{}, 0, 0); err != nil {
		return err
	}
	return s.follow(ctx, lead, verdict, "manual: "+reason)
}

// save stores v with its signals sg and records lead.verified, which holds
// the verdict and counts only, in one transaction.
func (s *Service) save(ctx context.Context, leadID int64, v Verdict, sg any, pages, results int) error {
	if v.Sources == nil {
		v.Sources = []Result{}
	}
	signalsJSON, err := json.Marshal(sg)
	if err != nil {
		return fmt.Errorf("encoding the signals of lead %d: %w", leadID, err)
	}
	sourcesJSON, err := json.Marshal(v.Sources)
	if err != nil {
		return fmt.Errorf("encoding the sources of lead %d: %w", leadID, err)
	}
	return store.InTx(ctx, s.db, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `INSERT INTO verifications
			(lead_id, verdict, decided_by, reason, signals_json, sources_json, model, checked_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, leadID, v.Verdict, v.DecidedBy, v.Reason,
			string(signalsJSON), string(sourcesJSON), v.Model, store.Ms(s.clock.Now())); err != nil {
			return fmt.Errorf("storing the verdict of lead %d: %w", leadID, err)
		}
		_, err := s.log.RecordTx(ctx, tx, actionlog.Entry{Type: actionlog.LeadVerified, LeadID: leadID, Model: v.Model,
			Detail: map[string]any{"verdict": v.Verdict, "decided_by": v.DecidedBy, "pages": pages, "results": results}})
		return err
	})
}

// follow moves lead for verdict: verified to qualified from found or
// disqualified, reject to disqualified, unsure nowhere.
func (s *Service) follow(ctx context.Context, lead leads.Lead, verdict, cause string) error {
	to := leads.StageDisqualified
	switch {
	case verdict == Verified && (lead.Stage == leads.StageFound || lead.Stage == leads.StageDisqualified):
		to = leads.StageQualified
	case verdict != Reject:
		return nil
	}
	err := s.leads.SetStage(ctx, lead.ID, to, cause)
	if errors.Is(err, leads.ErrIllegalStage) {
		// The owner moved the lead meanwhile, or it is never to be contacted.
		return nil
	}
	return err
}
