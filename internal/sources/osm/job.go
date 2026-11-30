package osm

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"

	"github.com/riyanhossain/clientoutreach/internal/jobs"
	"github.com/riyanhossain/clientoutreach/internal/leads"
)

const evidenceQuotes = "quotes"

// fetchPayload is the part of a source.osm.fetch payload the handler uses;
// the area carries the country.
type fetchPayload struct {
	Area       Area     `json:"area"`
	Categories []string `json:"categories"`
	Evidence   string   `json:"evidence"`
	Fit        string   `json:"fit"`
}

type evidencePayload struct {
	LeadID int64  `json:"lead_id"`
	Fit    string `json:"fit"`
}

// HandleFetch is the source.osm.fetch job handler. It fetches the payload's
// area and categories, upserts every lead, and for each lead still at found
// enqueues lead.evidence when the campaign asks for quotes or sitecheck.run
// otherwise. A job lost to a crash between Upsert and Enqueue is repaired by
// the next fetch; the dedupe key keeps it to one while unfinished, and
// scoring moves the lead on from found.
func (s *Source) HandleFetch(ctx context.Context, payload json.RawMessage) error {
	var p fetchPayload
	if err := json.Unmarshal(payload, &p); err != nil {
		return jobs.Permanent(fmt.Errorf("decoding source.osm.fetch payload: %w", err))
	}
	found, err := s.Fetch(ctx, Query{Area: p.Area, Categories: p.Categories})
	if err != nil {
		return err
	}
	for _, n := range found {
		l, _, err := s.leads.Upsert(ctx, n)
		if err != nil {
			return err
		}
		if l.Stage != leads.StageFound {
			continue
		}
		if p.Evidence == evidenceQuotes {
			_, err = s.jobs.Enqueue(ctx, "lead.evidence", evidencePayload{LeadID: l.ID, Fit: p.Fit},
				jobs.DedupeKey("evidence:"+strconv.FormatInt(l.ID, 10)))
		} else {
			_, err = s.jobs.Enqueue(ctx, "sitecheck.run", map[string]int64{"lead_id": l.ID},
				jobs.DedupeKey("sitecheck:"+strconv.FormatInt(l.ID, 10)))
		}
		if err != nil {
			return err
		}
	}
	return nil
}
