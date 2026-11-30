package overture_test

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/campaign"
	"github.com/riyanhossain/clientoutreach/internal/leads"
)

type queuedJob struct {
	kind      string
	payload   string
	dedupeKey sql.NullString
}

func queuedJobs(t *testing.T, db *sql.DB, kind string) []queuedJob {
	t.Helper()
	rows, err := db.QueryContext(t.Context(),
		`SELECT kind, payload_json, dedupe_key FROM jobs WHERE kind = ? ORDER BY id`, kind)
	if err != nil {
		t.Fatalf("listing %s jobs: %v", kind, err)
	}
	defer rows.Close()
	var out []queuedJob
	for rows.Next() {
		var j queuedJob
		if err := rows.Scan(&j.kind, &j.payload, &j.dedupeKey); err != nil {
			t.Fatalf("scanning job: %v", err)
		}
		out = append(out, j)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("listing jobs: %v", err)
	}
	return out
}

func TestFetchUpsertsLeadsWithoutIdentities(t *testing.T) {
	area := [4]float64{-98.0, 30.0, -97.5, 30.5}
	data := writeParquetGroups(t, [][]testPlaceRow{{
		{
			ID: "ovr-1001", Confidence: 0.91,
			Websites:        []string{"https://acme.example.com/austin/contact?ref=dir"},
			Emails:          []string{"info@acme.example.com"},
			Addresses:       []testAddrRow{{Locality: "Austin", Country: "us"}},
			Names:           testNamesRow{Primary: "Acme Design"},
			OperatingStatus: "open", BasicCategory: "design_service",
			BBox: makeBBox(-97.74, 30.27),
		},
		{
			ID: "ovr-1002", Confidence: 0.80,
			Websites:        []string{"http://pipes.example.com/services"},
			Emails:          []string{"hello@pipes.example.com"},
			Addresses:       []testAddrRow{{Locality: "Cedar Park", Country: "US"}},
			Names:           testNamesRow{Primary: "Pipes Co"},
			OperatingStatus: "open", BasicCategory: "home_service",
			BBox: makeBBox(-97.82, 30.49),
		},
	}})

	srv := newSTACServer(t, "2026-11-18.0", map[string]stacReleaseSpec{
		"2026-11-18.0": {items: []stacItemSpec{{id: "00000", bbox: area, data: data}}},
	})
	f := newJobFixture(t, srv)

	payload := json.RawMessage(`{"campaign_id":3,"bbox":[-98.0,30.0,-97.5,30.5],"categories":["design_service","home_service"]}`)
	if err := f.src.HandleFetch(t.Context(), payload); err != nil {
		t.Fatalf("HandleFetch: %v", err)
	}

	stored, err := f.leads.List(t.Context(), leads.Filter{})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(stored) != 2 {
		t.Fatalf("stored %d leads, want 2", len(stored))
	}

	byRef := map[string]leads.Lead{}
	for _, l := range stored {
		byRef[l.SourceRef] = l
		ids, err := f.leads.Identities(t.Context(), l.ID)
		if err != nil {
			t.Fatalf("Identities(%d): %v", l.ID, err)
		}
		if len(ids) != 0 {
			t.Errorf("lead %s has %d identities (%+v), want 0", l.SourceRef, len(ids), ids)
		}
	}

	acme := byRef["ovr-1001"]
	if acme.Kind != "business" || acme.Segment != "A" || acme.Source != "overture" ||
		acme.Name != "Acme Design" || acme.City != "Austin" || acme.Country != "US" ||
		acme.Website != "https://acme.example.com" || acme.Domain != "acme.example.com" {
		t.Errorf("unexpected acme lead: %+v", acme)
	}

	checks := queuedJobs(t, f.db, "sitecheck.run")
	if len(checks) != 2 {
		t.Fatalf("enqueued %d sitecheck.run jobs, want 2", len(checks))
	}
	for _, j := range checks {
		var p struct {
			LeadID int64 `json:"lead_id"`
		}
		if err := json.Unmarshal([]byte(j.payload), &p); err != nil {
			t.Fatalf("unmarshaling sitecheck payload %s: %v", j.payload, err)
		}
		wantKey := "sitecheck:" + strconv.FormatInt(p.LeadID, 10)
		if j.dedupeKey.String != wantKey {
			t.Errorf("sitecheck dedupe key = %q, want %q", j.dedupeKey.String, wantKey)
		}
	}
	if ev := queuedJobs(t, f.db, "lead.evidence"); len(ev) != 0 {
		t.Errorf("enqueued %d lead.evidence jobs for non-quotes campaign, want 0", len(ev))
	}
}

func TestFetchRoutesQuotesCampaignsToEvidence(t *testing.T) {
	area := [4]float64{-98.0, 30.0, -97.5, 30.5}
	data := writeParquetGroups(t, [][]testPlaceRow{{
		{
			ID: "ovr-new", Confidence: 0.90,
			Websites:        []string{"https://new.example.com/work"},
			Addresses:       []testAddrRow{{Locality: "Austin", Country: "US"}},
			Names:           testNamesRow{Primary: "New Agency"},
			OperatingStatus: "open", BasicCategory: "design_service",
			BBox: makeBBox(-97.74, 30.27),
		},
		{
			ID: "ovr-found", Confidence: 0.85,
			Websites:        []string{"https://found.example.com"},
			Addresses:       []testAddrRow{{Locality: "Austin", Country: "US"}},
			Names:           testNamesRow{Primary: "Existing Found"},
			OperatingStatus: "open", BasicCategory: "design_service",
			BBox: makeBBox(-97.75, 30.28),
		},
		{
			ID: "ovr-qualified", Confidence: 0.80,
			Websites:        []string{"https://qualified.example.com"},
			Addresses:       []testAddrRow{{Locality: "Austin", Country: "US"}},
			Names:           testNamesRow{Primary: "Already Qualified"},
			OperatingStatus: "open", BasicCategory: "design_service",
			BBox: makeBBox(-97.76, 30.29),
		},
	}})

	srv := newSTACServer(t, "2026-11-18.0", map[string]stacReleaseSpec{
		"2026-11-18.0": {items: []stacItemSpec{{id: "00000", bbox: area, data: data}}},
	})
	f := newJobFixture(t, srv)

	// Pre-create one lead still at found (no job queued) and one already qualified.
	foundLead, _, err := f.leads.Upsert(t.Context(), leads.NewLead{
		Kind: "business", Name: "Existing Found", Website: "https://found.example.com",
		Country: "US", City: "Austin", Segment: "A", Source: "overture", SourceRef: "ovr-found",
	})
	if err != nil {
		t.Fatalf("Upsert found: %v", err)
	}
	qualLead, _, err := f.leads.Upsert(t.Context(), leads.NewLead{
		Kind: "business", Name: "Already Qualified", Website: "https://qualified.example.com",
		Country: "US", City: "Austin", Segment: "A", Source: "overture", SourceRef: "ovr-qualified",
	})
	if err != nil {
		t.Fatalf("Upsert qualified: %v", err)
	}
	if err := f.leads.SetStage(t.Context(), qualLead.ID, leads.StageQualified, "scored"); err != nil {
		t.Fatalf("SetStage: %v", err)
	}

	payload, err := json.Marshal(map[string]any{
		"campaign_id": 9,
		"bbox":        area,
		"categories":  []string{"design_service"},
		"evidence":    campaign.EvidenceQuotes,
		"fit":         "small agency with 2 to 30 staff",
	})
	if err != nil {
		t.Fatalf("marshal payload: %v", err)
	}
	if err := f.src.HandleFetch(t.Context(), payload); err != nil {
		t.Fatalf("HandleFetch: %v", err)
	}

	if checks := queuedJobs(t, f.db, "sitecheck.run"); len(checks) != 0 {
		t.Errorf("enqueued %d sitecheck.run jobs, want 0", len(checks))
	}
	evJobs := queuedJobs(t, f.db, "lead.evidence")
	if len(evJobs) != 2 {
		t.Fatalf("enqueued %d lead.evidence jobs, want 2 (new + existing found)", len(evJobs))
	}

	seenFound := false
	for _, j := range evJobs {
		var p struct {
			LeadID int64  `json:"lead_id"`
			Fit    string `json:"fit"`
		}
		if err := json.Unmarshal([]byte(j.payload), &p); err != nil {
			t.Fatalf("unmarshaling evidence payload %s: %v", j.payload, err)
		}
		if p.LeadID == qualLead.ID {
			t.Errorf("enqueued lead.evidence for already-qualified lead %d", qualLead.ID)
		}
		if p.LeadID == foundLead.ID {
			seenFound = true
		}
		if p.Fit != "small agency with 2 to 30 staff" {
			t.Errorf("fit = %q, want %q", p.Fit, "small agency with 2 to 30 staff")
		}
		wantKey := "evidence:" + strconv.FormatInt(p.LeadID, 10)
		if j.dedupeKey.String != wantKey {
			t.Errorf("evidence dedupe key = %q, want %q", j.dedupeKey.String, wantKey)
		}
	}
	if !seenFound {
		t.Errorf("existing found lead %d did not receive lead.evidence job", foundLead.ID)
	}
}

func TestFetchCapsNewLeads(t *testing.T) {
	area := [4]float64{-98.0, 30.0, -97.5, 30.5}
	const total = 230
	rows := make([]testPlaceRow, 0, total)
	// Insert in ascending confidence order so sorting highest-first is exercised.
	for i := 1; i <= total; i++ {
		rows = append(rows, testPlaceRow{
			ID:              fmt.Sprintf("ovr-%03d", i),
			Confidence:      float64(i) / 1000.0,
			Websites:        []string{fmt.Sprintf("https://biz-%03d.example.com", i)},
			Addresses:       []testAddrRow{{Locality: "Austin", Country: "US"}},
			Names:           testNamesRow{Primary: fmt.Sprintf("Business %03d", i)},
			OperatingStatus: "open",
			BasicCategory:   "design_service",
			BBox:            makeBBox(-97.74, 30.27),
		})
	}

	data := writeParquetGroups(t, [][]testPlaceRow{rows})
	srv := newSTACServer(t, "2026-11-18.0", map[string]stacReleaseSpec{
		"2026-11-18.0": {items: []stacItemSpec{{id: "00000", bbox: area, data: data}}},
	})
	f := newJobFixture(t, srv)

	payload := json.RawMessage(`{"campaign_id":5,"bbox":[-98.0,30.0,-97.5,30.5],"categories":["design_service"]}`)
	if err := f.src.HandleFetch(t.Context(), payload); err != nil {
		t.Fatalf("first HandleFetch: %v", err)
	}

	stored, err := f.leads.List(t.Context(), leads.Filter{Limit: 500})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(stored) != 200 {
		t.Fatalf("first fetch stored %d leads, want 200", len(stored))
	}
	// Verify the 200 stored leads are ovr-031 .. ovr-230 (the 200 highest confidences).
	for _, l := range stored {
		n, err := strconv.Atoi(l.SourceRef[4:])
		if err != nil {
			t.Fatalf("bad source_ref %q", l.SourceRef)
		}
		if n <= 30 {
			t.Errorf("low-confidence lead %s was stored ahead of higher-confidence leads", l.SourceRef)
		}
	}

	// A second fetch skips the 200 existing leads and creates the remaining 30 new leads.
	if err := f.src.HandleFetch(t.Context(), payload); err != nil {
		t.Fatalf("second HandleFetch: %v", err)
	}
	stored, err = f.leads.List(t.Context(), leads.Filter{Limit: 500})
	if err != nil {
		t.Fatalf("List after second fetch: %v", err)
	}
	if len(stored) != total {
		t.Fatalf("after second fetch stored %d leads, want %d", len(stored), total)
	}
}

func TestFetchSchemaChangeIsPermanentAndNetworkRetries(t *testing.T) {
	area := [4]float64{-98.0, 30.0, -97.5, 30.5}
	type brokenSchema struct {
		ID string `parquet:"id,optional"`
	}
	brokenData := writeParquetGroups(t, [][]brokenSchema{{{ID: "1"}}})

	t.Run("schema_change_is_permanent", func(t *testing.T) {
		srv := newSTACServer(t, "2026-12-16.0", map[string]stacReleaseSpec{
			"2026-12-16.0": {items: []stacItemSpec{{id: "00000", bbox: area, data: brokenData}}},
		})
		f := newJobFixture(t, srv)
		f.queue.Register("source.overture.fetch", f.src.HandleFetch)
		if _, err := f.queue.Enqueue(t.Context(), "source.overture.fetch", map[string]any{
			"campaign_id": 1, "bbox": area, "categories": []string{"design_service"},
		}); err != nil {
			t.Fatalf("Enqueue: %v", err)
		}
		if _, err := f.queue.RunOnce(t.Context()); err != nil {
			t.Fatalf("RunOnce: %v", err)
		}
		var status string
		var attempts int
		if err := f.db.QueryRowContext(t.Context(),
			`SELECT status, attempts FROM jobs WHERE kind = 'source.overture.fetch'`).Scan(&status, &attempts); err != nil {
			t.Fatalf("reading job: %v", err)
		}
		if status != "dead" || attempts != 1 {
			t.Errorf("job = (%s, %d attempts), want (dead, 1)", status, attempts)
		}
	})

	t.Run("network_error_retries", func(t *testing.T) {
		failSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusServiceUnavailable)
		}))
		t.Cleanup(failSrv.Close)

		srv := &stacServer{srv: failSrv}
		f := newJobFixture(t, srv)
		f.queue.Register("source.overture.fetch", f.src.HandleFetch)
		if _, err := f.queue.Enqueue(t.Context(), "source.overture.fetch", map[string]any{
			"campaign_id": 1, "bbox": area, "categories": []string{"design_service"},
		}); err != nil {
			t.Fatalf("Enqueue: %v", err)
		}
		if _, err := f.queue.RunOnce(t.Context()); err != nil {
			t.Fatalf("RunOnce: %v", err)
		}
		var status string
		var attempts int
		if err := f.db.QueryRowContext(t.Context(),
			`SELECT status, attempts FROM jobs WHERE kind = 'source.overture.fetch'`).Scan(&status, &attempts); err != nil {
			t.Fatalf("reading job: %v", err)
		}
		if status != "queued" || attempts != 1 {
			t.Errorf("job = (%s, %d attempts), want (queued, 1)", status, attempts)
		}
	})
}
