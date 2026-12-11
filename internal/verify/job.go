package verify

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/jobs"
	"github.com/riyanhossain/clientoutreach/internal/leads"
)

// reuseFor is how long a verdict stands before a lead is checked again.
const reuseFor = 90 * 24 * time.Hour

type leadPayload struct {
	LeadID int64 `json:"lead_id"`
}

// signals are what code found about a lead. They are stored with its
// verdict and shown to the model.
type signals struct {
	Website         bool     `json:"website"`
	Reachable       bool     `json:"reachable"`
	Current         bool     `json:"current"` // the site check found no outdated year
	NameOnSite      bool     `json:"name_on_site"`
	CityMatches     bool     `json:"city_matches"`
	Closed          string   `json:"closed,omitempty"` // the sentence on its site that says so
	DomainAgeDays   *int     `json:"domain_age_days,omitempty"`
	NewDomain       bool     `json:"new_domain"` // registered 90 days ago or less: a caution
	Networks        []string `json:"networks"`
	Search          string   `json:"search"` // "off", "ok" or "unavailable"
	DomainInResults bool     `json:"domain_in_results"`
	ResultClosed    string   `json:"result_closed,omitempty"` // the sentence in a result that says so
}

// excerpt is the start of one page's text, for the model.
type excerpt struct {
	URL  string `json:"url"`
	Text string `json:"text"`
}

// reading is everything one verification read about a lead.
type reading struct {
	signals signals
	pages   []excerpt
	results []Result
	sources []Result // every page, record and result read, as the verdict keeps them
}

// HandleVerify runs lead.verify. A lead no longer at found is left alone. A
// verdict younger than 90 days is reused; otherwise the lead's site, record
// and search results are read, the model is asked, one verdict is stored
// and the lead moves for it. A model error other than a missing review
// model or an unreadable answer is returned, so the job retries, or waits
// for the next budget day.
func (s *Service) HandleVerify(ctx context.Context, payload json.RawMessage) error {
	var p leadPayload
	if err := json.Unmarshal(payload, &p); err != nil {
		return jobs.Permanent(fmt.Errorf("decoding lead.verify payload: %w", err))
	}
	lead, err := s.leads.Get(ctx, p.LeadID)
	if errors.Is(err, sql.ErrNoRows) {
		return jobs.Permanent(err)
	}
	if err != nil {
		return err
	}
	if lead.Stage != leads.StageFound {
		return nil
	}
	last, ok, err := s.Latest(ctx, lead.ID)
	if err != nil {
		return err
	}
	if ok && s.clock.Now().Sub(last.CheckedAt) < reuseFor {
		return s.follow(ctx, lead, last.Verdict, agentCause(last.Verdict))
	}

	rd, err := s.read(ctx, lead)
	if err != nil {
		return err
	}
	v, err := s.judge(ctx, lead, rd)
	if err != nil {
		return err
	}
	if err := s.save(ctx, lead.ID, v, rd.signals, len(rd.pages), len(rd.results)); err != nil {
		return err
	}
	return s.follow(ctx, lead, v.Verdict, agentCause(v.Verdict))
}

func agentCause(verdict string) string {
	if verdict == Reject {
		return "verification"
	}
	return "verified"
}

// read gathers the lead's signals. Only a cancelled ctx or a database error
// is an error: a site, record or search that cannot be read is a signal.
func (s *Service) read(ctx context.Context, lead leads.Lead) (reading, error) {
	rd := reading{signals: signals{Website: lead.Website != "", Networks: []string{}, Search: "off"}}
	if lead.Website != "" {
		if err := s.readSite(ctx, lead, &rd); err != nil {
			return reading{}, err
		}
		s.readRecord(ctx, lead.Domain, &rd)
	}
	if s.searcher != nil {
		if err := s.searchLead(ctx, lead, &rd); err != nil {
			return reading{}, err
		}
	}
	return rd, nil
}
