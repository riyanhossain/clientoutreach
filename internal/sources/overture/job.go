package overture

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/jobs"
	"github.com/riyanhossain/clientoutreach/internal/leads"
)

// shortcut: a fixed cap per area per run; make it follow the campaign's daily volume if owners need more.
const maxNewLeadsPerFetch = 200

// evidenceQuotes matches campaign.EvidenceQuotes without importing campaign
// (architecture §3 keeps sources/overture above campaign).
const evidenceQuotes = "quotes"

// Source fetches places from Overture Maps and stores them as leads.
type Source struct {
	reader *Reader
	leads  *leads.Service
	jobs   *jobs.Queue
	clock  clock.Clock
}

// New returns a Source that reads places from rd, stores leads in ld, enqueues
// follow-up jobs on q and takes time from c.
func New(rd *Reader, ld *leads.Service, q *jobs.Queue, c clock.Clock) *Source {
	return &Source{
		reader: rd,
		leads:  ld,
		jobs:   q,
		clock:  c,
	}
}

type fetchPayload struct {
	CampaignID int64      `json:"campaign_id"`
	BBox       [4]float64 `json:"bbox"`
	Categories []string   `json:"categories"`
	Evidence   string     `json:"evidence"`
	Fit        string     `json:"fit"`
}

type evidenceJobPayload struct {
	LeadID int64  `json:"lead_id"`
	Fit    string `json:"fit"`
}

// HandleFetch is the source.overture.fetch job handler. It reads matching
// places highest confidence first, upserts at most 200 new leads without
// identities, and routes leads still at found to lead.evidence or sitecheck.run.
func (s *Source) HandleFetch(ctx context.Context, payload json.RawMessage) error {
	var p fetchPayload
	if err := json.Unmarshal(payload, &p); err != nil {
		return jobs.Permanent(fmt.Errorf("decoding source.overture.fetch payload: %w", err))
	}
	if p.BBox[0] > p.BBox[2] || p.BBox[1] > p.BBox[3] {
		return jobs.Permanent(fmt.Errorf("decoding source.overture.fetch payload: invalid bbox %v", p.BBox))
	}

	places, err := s.reader.Places(ctx, p.BBox, p.Categories)
	if err != nil {
		if errors.Is(err, ErrSchemaChanged) {
			return jobs.Permanent(err)
		}
		return err
	}

	newLeads := 0
	for _, pl := range places {
		if newLeads >= maxNewLeadsPerFetch {
			break
		}
		n, ok := placeToLead(pl)
		if !ok {
			continue
		}
		l, created, err := s.leads.Upsert(ctx, n)
		if err != nil {
			return err
		}
		if created {
			newLeads++
		}
		if l.Stage != leads.StageFound {
			continue
		}
		if err := s.enqueueNext(ctx, l.ID, p.Evidence, p.Fit); err != nil {
			return err
		}
	}
	return nil
}

func (s *Source) enqueueNext(ctx context.Context, leadID int64, evidence, fit string) error {
	idStr := strconv.FormatInt(leadID, 10)
	if evidence == evidenceQuotes {
		_, err := s.jobs.Enqueue(ctx, "lead.evidence", evidenceJobPayload{LeadID: leadID, Fit: fit},
			jobs.DedupeKey("evidence:"+idStr))
		return err
	}
	_, err := s.jobs.Enqueue(ctx, "sitecheck.run", map[string]int64{"lead_id": leadID},
		jobs.DedupeKey("sitecheck:"+idStr))
	return err
}

func placeToLead(pl Place) (leads.NewLead, bool) {
	origin := websiteOrigin(pl.Website)
	if pl.ID == "" || pl.Name == "" || leads.NormalizeDomain(origin) == "" {
		return leads.NewLead{}, false
	}
	country := strings.ToUpper(strings.TrimSpace(pl.Country))
	if !isISO2(country) {
		country = ""
	}
	return leads.NewLead{
		Kind:      "business",
		Name:      pl.Name,
		Website:   origin,
		Country:   country,
		City:      pl.Locality,
		Segment:   "A",
		Source:    "overture",
		SourceRef: pl.ID,
	}, true
}

func websiteOrigin(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" {
		return ""
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return ""
	}
	return scheme + "://" + strings.ToLower(u.Host)
}

func isISO2(s string) bool {
	return len(s) == 2 && s[0] >= 'A' && s[0] <= 'Z' && s[1] >= 'A' && s[1] <= 'Z'
}
