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
	Evidence   string   `json:"evidence"`
	Fit        string   `json:"fit"`
}

// readPayload is the source.web.read payload the tests check.
type readPayload struct {
	CampaignID int64  `json:"campaign_id"`
	URL        string `json:"url"`
	As         string `json:"as"`
	Fit        string `json:"fit"`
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

func TestSourceJobForwardsEvidenceAndFitToOSM(t *testing.T) {
	e := newEnv(t)
	config := json.RawMessage(`{"areas":[{"country":"US","name":"Austin, Texas","osm_area_id":3600113314}],
		"categories":["craft=plumber"],"evidence":"quotes","fit":"small Texas plumbers"}`)
	osm := validCampaign("Texas Plumbers")
	osm.Source, osm.SourceConfig = "osm", config
	c := e.campaign(t, osm)

	if err := e.svc.HandleSource(t.Context(), json.RawMessage("null")); err != nil {
		t.Fatalf("campaign.source: %v", err)
	}

	var body string
	if err := e.db.QueryRowContext(t.Context(),
		`SELECT payload_json FROM jobs WHERE kind = 'source.osm.fetch'`).Scan(&body); err != nil {
		t.Fatalf("reading source.osm.fetch job: %v", err)
	}
	var p fetchPayload
	if err := json.Unmarshal([]byte(body), &p); err != nil {
		t.Fatalf("decoding payload %s: %v", body, err)
	}
	if p.CampaignID != c.ID || p.Evidence != "quotes" || p.Fit != "small Texas plumbers" {
		t.Fatalf("payload = %+v, want campaign_id=%d evidence=quotes fit=%q", p, c.ID, "small Texas plumbers")
	}
}

func TestListingReadOnlyFromApprovedPages(t *testing.T) {
	e := newEnv(t)
	activeCfg := json.RawMessage(`{"pages":["https://assoc.example/members","https://guild.example/list"],
		"evidence":"quotes","fit":"independent design studios"}`)
	active := validCampaign("Design Studios")
	active.Source, active.SourceConfig = "web", activeCfg
	c := e.campaign(t, active)

	otherCfg := json.RawMessage(`{"pages":["https://other.example/members"],"evidence":"quotes","fit":"other"}`)
	paused := validCampaign("Paused Web")
	paused.Source, paused.SourceConfig, paused.Status = "web", otherCfg, "paused"
	e.campaign(t, paused)
	draft := validCampaign("Draft Web")
	draft.Source, draft.SourceConfig, draft.Status = "web", otherCfg, "draft"
	e.campaign(t, draft)
	manual := validCampaign("Manual With Old Pages")
	manual.SourceConfig = otherCfg
	e.campaign(t, manual)

	for range 2 {
		if err := e.svc.HandleSource(t.Context(), json.RawMessage("null")); err != nil {
			t.Fatalf("campaign.source: %v", err)
		}
	}

	rows, err := e.db.QueryContext(t.Context(),
		`SELECT dedupe_key, payload_json FROM jobs WHERE kind = 'source.web.read' ORDER BY id`)
	if err != nil {
		t.Fatalf("listing source.web.read jobs: %v", err)
	}
	defer rows.Close()
	var urls, keys []string
	for rows.Next() {
		var key, body string
		if err := rows.Scan(&key, &body); err != nil {
			t.Fatalf("scanning job: %v", err)
		}
		var p readPayload
		if err := json.Unmarshal([]byte(body), &p); err != nil {
			t.Fatalf("decoding payload %s: %v", body, err)
		}
		if p.CampaignID != c.ID || p.As != "listing" || p.Fit != "independent design studios" {
			t.Errorf("payload = %+v, want campaign_id=%d as=listing fit=%q", p, c.ID, "independent design studios")
		}
		if key == "" {
			t.Errorf("empty dedupe key for %s", p.URL)
		}
		urls = append(urls, p.URL)
		keys = append(keys, key)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("listing jobs: %v", err)
	}
	wantURLs := []string{"https://assoc.example/members", "https://guild.example/list"}
	if !sameStrings(urls, wantURLs) {
		t.Fatalf("queued listing URLs = %v, want %v", urls, wantURLs)
	}
	if len(keys) != 2 || keys[0] == keys[1] {
		t.Fatalf("dedupe keys = %v, want 2 distinct keys", keys)
	}
}

func TestPhrasesQueueNoSearch(t *testing.T) {
	e := newEnv(t)
	phrasesOnly := validCampaign("Phrases Only")
	phrasesOnly.Source = "web"
	phrasesOnly.SourceConfig = json.RawMessage(`{"phrases":["design studio austin","branding agency texas"],
		"evidence":"quotes","fit":"design studios"}`)
	e.campaign(t, phrasesOnly)

	mixed := validCampaign("Phrases And Pages")
	mixed.Source = "web"
	mixed.SourceConfig = json.RawMessage(`{"phrases":["electrical contractors"],"pages":["https://assoc.example/members"],
		"evidence":"quotes","fit":"electrical contractors"}`)
	e.campaign(t, mixed)

	if err := e.svc.HandleSource(t.Context(), json.RawMessage("null")); err != nil {
		t.Fatalf("campaign.source: %v", err)
	}

	if n := e.count(t, `SELECT COUNT(*) FROM jobs WHERE kind = 'source.web.search'`); n != 0 {
		t.Fatalf("queued %d source.web.search jobs, want 0 (no web search in R4)", n)
	}
	if n := e.count(t, `SELECT COUNT(*) FROM jobs`); n != 1 {
		t.Fatalf("queued %d total jobs, want only the 1 source.web.read for the page", n)
	}
	if n := e.count(t, `SELECT COUNT(*) FROM jobs WHERE kind = 'source.web.read'`); n != 1 {
		t.Fatalf("queued %d source.web.read jobs, want 1", n)
	}
}

func TestEnrollSkipsLeadWithoutCountry(t *testing.T) {
	e := newEnv(t)
	c := e.campaign(t, validCampaign("Web Agencies"))
	// Insert a qualified web lead whose country is empty (no postal address on page).
	id := e.lead(t, leadSpec{name: "nocountry", stage: "qualified", score: 95})
	e.exec(t, `UPDATE leads SET country = '' WHERE id = ?`, id)
	e.lead(t, leadSpec{name: "usagency", stage: "qualified", country: "US", score: 80})

	e.runEnroll(t)

	if got := e.enrolledNames(t, c.ID); !sameStrings(got, []string{"usagency"}) {
		t.Fatalf("enrolled = %v, want only [usagency] (empty-country lead must never be enrolled)", got)
	}
}

// overtureFetch is the source.overture.fetch payload the tests check.
type overtureFetch struct {
	CampaignID int64      `json:"campaign_id"`
	BBox       [4]float64 `json:"bbox"`
	Categories []string   `json:"categories"`
	Evidence   string     `json:"evidence"`
	Fit        string     `json:"fit"`
}

func TestSourceQueuesOneOvertureFetchPerArea(t *testing.T) {
	e := newEnv(t)
	// Halifax has no box, so it can't be read from Overture.
	config := json.RawMessage(`{"areas":[
		{"country":"US","name":"Austin, Texas","osm_area_id":3600113314,"bbox":[-98.04,30.1,-97.56,30.52]},
		{"country":"CA","name":"Halifax","osm_area_id":3600000001},
		{"country":"US","name":"Dallas","osm_area_id":3600000002,"bbox":[-97,32.6,-96.5,33]}],
		"overture_categories":["dental_clinic"],"evidence":"quotes","fit":"small clinics"}`)
	withOverture := validCampaign("Clinics")
	withOverture.Source, withOverture.SourceConfig = "osm", config
	c := e.campaign(t, withOverture)
	// A config stored before Overture categories existed.
	old := validCampaign("Dentists")
	old.Source = "osm"
	old.SourceConfig = json.RawMessage(`{"areas":[{"country":"US","name":"Austin, Texas","osm_area_id":3600113314,
		"bbox":[-98.04,30.1,-97.56,30.52]}],"categories":["amenity=dentist"]}`)
	e.campaign(t, old)
	paused := validCampaign("Paused")
	paused.Source, paused.SourceConfig, paused.Status = "osm", config, "paused"
	e.campaign(t, paused)

	for range 2 {
		if err := e.svc.HandleSource(t.Context(), json.RawMessage("null")); err != nil {
			t.Fatalf("campaign.source: %v", err)
		}
	}

	rows, err := e.db.QueryContext(t.Context(),
		`SELECT dedupe_key, payload_json FROM jobs WHERE kind = 'source.overture.fetch' ORDER BY id`)
	if err != nil {
		t.Fatalf("listing jobs: %v", err)
	}
	defer rows.Close()
	var keys []string
	var boxes [][4]float64
	for rows.Next() {
		var key, body string
		if err := rows.Scan(&key, &body); err != nil {
			t.Fatalf("scanning job: %v", err)
		}
		var p overtureFetch
		if err := json.Unmarshal([]byte(body), &p); err != nil {
			t.Fatalf("decoding payload %s: %v", body, err)
		}
		if p.CampaignID != c.ID || !sameStrings(p.Categories, []string{"dental_clinic"}) ||
			p.Evidence != "quotes" || p.Fit != "small clinics" {
			t.Errorf("payload = %s, want the campaign's Overture categories, evidence and fit", body)
		}
		keys = append(keys, key)
		boxes = append(boxes, p.BBox)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("listing jobs: %v", err)
	}
	want := []string{fmt.Sprintf("overture:%d:0", c.ID), fmt.Sprintf("overture:%d:2", c.ID)}
	if !sameStrings(keys, want) {
		t.Fatalf("source.overture.fetch dedupe keys = %v, want %v", keys, want)
	}
	if boxes[0] != [4]float64{-98.04, 30.1, -97.56, 30.52} || boxes[1] != [4]float64{-97, 32.6, -96.5, 33} {
		t.Errorf("boxes = %v, want Austin's then Dallas's", boxes)
	}
	var osmFetches int
	if err := e.db.QueryRowContext(t.Context(), `SELECT COUNT(*) FROM jobs WHERE kind = 'source.osm.fetch'`).
		Scan(&osmFetches); err != nil || osmFetches != 1 {
		t.Errorf("source.osm.fetch jobs = %d, %v; want 1, only for the campaign with map categories", osmFetches, err)
	}
}
