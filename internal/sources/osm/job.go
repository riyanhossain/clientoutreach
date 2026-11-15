package osm

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"

	"github.com/riyanhossain/clientoutreach/internal/jobs"
)

// fetchPayload is the part of a source.osm.fetch payload the handler uses;
// the area carries the country.
type fetchPayload struct {
	Area       Area     `json:"area"`
	Categories []string `json:"categories"`
}

// HandleFetch is the source.osm.fetch job handler. It fetches the payload's
// area and categories, upserts every lead, and enqueues sitecheck.run for
// each lead it created. Re-running it creates nothing new, so it enqueues
// nothing again.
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
		l, created, err := s.leads.Upsert(ctx, n)
		if err != nil {
			return err
		}
		if !created {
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
