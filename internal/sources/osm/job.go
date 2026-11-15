package osm

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"

	"github.com/riyanhossain/clientoutreach/internal/jobs"
	"github.com/riyanhossain/clientoutreach/internal/leads"
)

// fetchPayload is the part of a source.osm.fetch payload the handler uses;
// the area carries the country.
type fetchPayload struct {
	Area       Area     `json:"area"`
	Categories []string `json:"categories"`
}

// HandleFetch is the source.osm.fetch job handler. It fetches the payload's
// area and categories, upserts every lead, and enqueues sitecheck.run for
// each lead still at found, not only new ones: a check lost to a crash
// between Upsert and Enqueue is then repaired by the next fetch. The dedupe
// key keeps it to one while a check is queued, and scoring moves the lead
// on from found.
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
		_, err = s.jobs.Enqueue(ctx, "sitecheck.run", map[string]int64{"lead_id": l.ID},
			jobs.DedupeKey("sitecheck:"+strconv.FormatInt(l.ID, 10)))
		if err != nil {
			return err
		}
	}
	return nil
}
