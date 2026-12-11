// Package scoring gives each checked lead a fit score from 0 to 100 with a
// reason for the owner. A lead that fits is queued for verification, which
// alone qualifies it; one that does not is disqualified. Cheap rules run
// first, so the model is only asked about leads worth asking about.
package scoring

import (
	"database/sql"

	"github.com/riyanhossain/clientoutreach/internal/evidence"
	"github.com/riyanhossain/clientoutreach/internal/jobs"
	"github.com/riyanhossain/clientoutreach/internal/leads"
	"github.com/riyanhossain/clientoutreach/internal/llm"
	"github.com/riyanhossain/clientoutreach/internal/settings"
	"github.com/riyanhossain/clientoutreach/internal/sitecheck"
)

// QualifiedThreshold is the lowest score that sends a lead on to verification.
const QualifiedThreshold = 50

// Scorer runs the lead.score job.
type Scorer struct {
	db       *sql.DB
	model    llm.Client
	leads    *leads.Service
	settings *settings.Store
	queue    *jobs.Queue
}

// New returns a Scorer that reads site checks and evidence from db, checks
// the bot's brief in st, asks model, and queues lead.verify on q.
func New(db *sql.DB, model llm.Client, ld *leads.Service, st *settings.Store, q *jobs.Queue) *Scorer {
	return &Scorer{db: db, model: model, leads: ld, settings: st, queue: q}
}

// ruleCause returns why a lead fails version 1's rules before the model, or ""
// when it passes them. The first matching rule wins.
func ruleCause(ids []leads.Identity, check sitecheck.Result, checked bool) string {
	switch {
	case !hasEmail(ids):
		return "no_contact"
	case !checked, len(check.Findings) == 1 && check.Findings[0].Code == sitecheck.Unreachable:
		return "site_unreachable"
	case len(check.Findings) == 0:
		return "no_findings"
	}
	return ""
}

// briefRuleCause returns why a lead fails the rules when a brief is set, or ""
// when it passes them. The first matching rule wins.
func briefRuleCause(ids []leads.Identity, quotes []evidence.Quote, findings []sitecheck.Finding) string {
	switch {
	case !hasEmail(ids):
		return "no_contact"
	case len(quotes) == 0 && len(findings) == 0:
		return "no_evidence"
	}
	return ""
}

// siteFindings returns findings from a site check other than unreachable.
func siteFindings(check sitecheck.Result, checked bool) []sitecheck.Finding {
	if !checked {
		return nil
	}
	var out []sitecheck.Finding
	for _, f := range check.Findings {
		if f.Code != sitecheck.Unreachable {
			out = append(out, f)
		}
	}
	return out
}

func hasEmail(ids []leads.Identity) bool {
	for _, id := range ids {
		if id.Channel == "email" && id.Kind == "email" {
			return true
		}
	}
	return false
}
