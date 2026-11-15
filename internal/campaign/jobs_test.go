package campaign_test

import (
	"encoding/json"
	"fmt"
	"testing"
)

// fetchPayload is the part of a source.osm.fetch payload the tests check.
type fetchPayload struct {
	CampaignID int64  `json:"campaign_id"`
	Country    string `json:"country"`
	Area       struct {
		Country   string `json:"country"`
		OSMAreaID int64  `json:"osm_area_id"`
	} `json:"area"`
	Categories []string `json:"categories"`
}

func TestSourceJobEnqueuesOneFetchPerArea(t *testing.T) {
	e := newEnv(t)
	config := json.RawMessage(`{"areas":[
		{"country":"US","name":"Austin, Texas","osm_area_id":3600113314},
		{"country":"CA","name":"Halifax","osm_area_id":3600000001}],
		"categories":["amenity=dentist"]}`)
	osm := validCampaign("Dentists")
	osm.Source, osm.SourceConfig = "osm", config
	c := e.campaign(t, osm)
	paused := validCampaign("Paused")
	paused.Source, paused.SourceConfig, paused.Status = "osm", config, "paused"
	e.campaign(t, paused)
	// Switched from osm to manual, keeping its old areas.
	manual := validCampaign("Manual")
	manual.SourceConfig = config
	e.campaign(t, manual)

	for range 2 {
		if err := e.svc.HandleSource(t.Context(), json.RawMessage("null")); err != nil {
			t.Fatalf("campaign.source: %v", err)
		}
	}

	rows, err := e.db.QueryContext(t.Context(),
		`SELECT dedupe_key, payload_json FROM jobs WHERE kind = 'source.osm.fetch' ORDER BY id`)
	if err != nil {
		t.Fatalf("listing jobs: %v", err)
	}
	defer rows.Close()
	var keys []string
	for rows.Next() {
		var key, body string
		if err := rows.Scan(&key, &body); err != nil {
			t.Fatalf("scanning job: %v", err)
		}
		var p fetchPayload
		if err := json.Unmarshal([]byte(body), &p); err != nil {
			t.Fatalf("decoding payload %s: %v", body, err)
		}
		if p.CampaignID != c.ID || p.Country != p.Area.Country || p.Area.OSMAreaID == 0 ||
			!sameStrings(p.Categories, []string{"amenity=dentist"}) {
			t.Errorf("payload = %s, want the campaign, area, its country and the categories", body)
		}
		keys = append(keys, key)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("listing jobs: %v", err)
	}
	want := []string{fmt.Sprintf("osm:%d:3600113314", c.ID), fmt.Sprintf("osm:%d:3600000001", c.ID)}
	if !sameStrings(keys, want) {
		t.Fatalf("source.osm.fetch dedupe keys = %v, want %v", keys, want)
	}
}

func TestEnrollJobWithCampaignIDEnrolsOnlyForThatCampaign(t *testing.T) {
	e := newEnv(t)
	first := e.campaign(t, validCampaign("First"))
	segmentB := validCampaign("Second")
	segmentB.Segment = "B"
	second := e.campaign(t, segmentB)
	e.lead(t, leadSpec{name: "a"})
	e.lead(t, leadSpec{name: "b", segment: "B"})

	payload := json.RawMessage(fmt.Sprintf(`{"campaign_id":%d}`, second.ID))
	if err := e.svc.HandleEnroll(t.Context(), payload); err != nil {
		t.Fatalf("campaign.enroll: %v", err)
	}

	if got := e.enrolledNames(t, first.ID); len(got) != 0 {
		t.Fatalf("enrolled in the other campaign = %v, want none", got)
	}
	if got := e.enrolledNames(t, second.ID); !sameStrings(got, []string{"b"}) {
		t.Fatalf("enrolled = %v, want [b]", got)
	}
}
