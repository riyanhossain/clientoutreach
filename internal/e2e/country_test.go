package e2e

import (
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/leads"
	"github.com/riyanhossain/clientoutreach/internal/settings"
	"github.com/riyanhossain/clientoutreach/internal/sources/osm"
)

func TestCountryOffIsNeverEmailed(t *testing.T) {
	t.Parallel()
	berlin := business{id: 301, name: "Zahnarztpraxis Beispiel", host: "zahnarzt.example.net", area: berlinArea}
	h := newHarness(t, brightSmile, berlin)
	de, ok, err := h.settings().Country(h.ctx, "DE")
	h.check(err, "reading Germany")
	if !ok || de.EmailMode != settings.EmailMode("off") {
		t.Fatalf("Germany = %+v, want seeded with email off", de)
	}

	h.createCampaign(map[string]any{
		"name": "Dentists, US and Germany", "segment": "A", "status": "active", "source": "osm",
		"daily_cap": 5, "min_score": 50, "countries": []string{"US", "DE"},
		"source_config": map[string]any{"categories": []string{"amenity=dentist"}, "areas": []osm.Area{
			{Country: "US", Name: "Springfield", OSMAreaID: springfieldArea},
			{Country: "DE", Name: "Berlin", OSMAreaID: berlinArea}}},
	})
	h.runOnce()
	h.advance(time.Hour)
	h.approveAll()
	h.runUntilSent(1)
	h.advanceDays(14)

	lead := h.leadAt(berlin.host)
	if lead.Stage != leads.StageQualified {
		t.Errorf("the German lead's stage = %s, want qualified: it should pass every step before enrolment", lead.Stage)
	}
	var enrollments int
	err = h.db().QueryRowContext(h.ctx, `SELECT COUNT(*) FROM enrollments WHERE lead_id = ?`, lead.ID).Scan(&enrollments)
	h.check(err, "counting enrolments")
	if enrollments != 0 {
		t.Errorf("the German lead has %d enrolments, want none", enrollments)
	}
	msgs, err := h.messages().ListByLead(h.ctx, lead.ID)
	h.check(err, "listing messages")
	if len(msgs) != 0 {
		t.Errorf("the German lead has %d messages, want none", len(msgs))
	}
	for _, raw := range h.mail.Sent() {
		for _, to := range raw.To {
			if to != brightSmile.address() {
				t.Errorf("a message went to %s; only the US lead may be emailed", to)
			}
		}
	}
}
