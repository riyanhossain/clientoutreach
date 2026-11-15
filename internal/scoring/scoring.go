// Package scoring gives each checked lead a fit score from 0 to 100 with a
// reason for the owner, and moves it to qualified or disqualified. Cheap rules
// run first, so the model is only asked about leads worth asking about.
package scoring

import (
	"database/sql"

	"github.com/riyanhossain/clientoutreach/internal/leads"
	"github.com/riyanhossain/clientoutreach/internal/llm"
	"github.com/riyanhossain/clientoutreach/internal/sitecheck"
)

// QualifiedThreshold is the lowest score that qualifies a lead.
const QualifiedThreshold = 50

// Scorer runs the lead.score job.
type Scorer struct {
	db    *sql.DB
	model llm.Client
	leads *leads.Service
}

// New returns a Scorer that reads site checks from db and asks model.
func New(db *sql.DB, model llm.Client, ld *leads.Service) *Scorer {
	return &Scorer{db: db, model: model, leads: ld}
}

// ruleCause returns why a lead fails the rules before the model, or "" when
// it passes them. The first matching rule wins.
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

func hasEmail(ids []leads.Identity) bool {
	for _, id := range ids {
		if id.Channel == "email" && id.Kind == "email" {
			return true
		}
	}
	return false
}
