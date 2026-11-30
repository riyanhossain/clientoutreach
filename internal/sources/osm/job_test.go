package osm_test

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/leads"
)

// fetchPayload is a source.osm.fetch payload as campaign.source enqueues it,
// with the area stored in the campaign (architecture §4).
var fetchPayload = json.RawMessage(`{"campaign_id":7,"country":"US",
	"area":{"country":"US","name":"Austin, Texas","osm_area_id":3600113314},
	"categories":["amenity=dentist","shop=bakery"]}`)

type siteCheckJob struct {
	payload   string
	dedupeKey sql.NullString
}

func siteCheckJobs(t *testing.T, db *sql.DB) []siteCheckJob {
	t.Helper()
	rows, err := db.QueryContext(t.Context(),
		`SELECT payload_json, dedupe_key FROM jobs WHERE kind = 'sitecheck.run' ORDER BY id`)
	if err != nil {
		t.Fatalf("listing jobs: %v", err)
	}
	defer rows.Close()
	var jobs []siteCheckJob
	for rows.Next() {
		var j siteCheckJob
		if err := rows.Scan(&j.payload, &j.dedupeKey); err != nil {
			t.Fatalf("scanning job: %v", err)
		}
		jobs = append(jobs, j)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("listing jobs: %v", err)
	}
	return jobs
}

// dentist is the node in testdata/overpass.json as a lead an earlier fetch
// stored.
var dentist = leads.NewLead{
	Kind: "business", Name: "Example Dental", Website: "https://dental.example.com/",
	Country: "US", Segment: "A", Source: "osm", SourceRef: "osm:node/1001",
}

func hasSiteCheck(t *testing.T, db *sql.DB, leadID int64) bool {
	t.Helper()
	for _, j := range siteCheckJobs(t, db) {
		if j.payload == fmt.Sprintf(`{"lead_id":%d}`, leadID) {
			return true
		}
	}
	return false
}

func evidenceJobs(t *testing.T, db *sql.DB) []siteCheckJob {
	t.Helper()
	rows, err := db.QueryContext(t.Context(),
		`SELECT payload_json, dedupe_key FROM jobs WHERE kind = 'lead.evidence' ORDER BY id`)
	if err != nil {
		t.Fatalf("listing evidence jobs: %v", err)
	}
	defer rows.Close()
	var jobs []siteCheckJob
	for rows.Next() {
		var j siteCheckJob
		if err := rows.Scan(&j.payload, &j.dedupeKey); err != nil {
			t.Fatalf("scanning evidence job: %v", err)
		}
		jobs = append(jobs, j)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("listing evidence jobs: %v", err)
	}
	return jobs
}

func TestQuotesCampaignRoutesToEvidence(t *testing.T) {
	f := newFixture(t, respond(readFixture(t, "overpass.json")))
	// Existing lead already qualified: must be skipped even for quotes campaigns.
	qualified, _, err := f.leads.Upsert(t.Context(), dentist)
	if err != nil {
		t.Fatalf("Upsert: %v", err)
	}
	if err := f.leads.SetStage(t.Context(), qualified.ID, leads.StageQualified, "scored"); err != nil {
		t.Fatalf("SetStage: %v", err)
	}

	quotesPayload := json.RawMessage(`{"campaign_id":9,"country":"US",
		"area":{"country":"US","name":"Austin, Texas","osm_area_id":3600113314},
		"categories":["amenity=dentist","shop=bakery"],
		"evidence":"quotes","fit":"independent bakeries"}`)

	for range 2 {
		if err := f.src.HandleFetch(t.Context(), quotesPayload); err != nil {
			t.Fatalf("HandleFetch(quotes): %v", err)
		}
	}

	if got := siteCheckJobs(t, f.db); len(got) != 0 {
		t.Fatalf("enqueued %d sitecheck.run jobs for quotes campaign, want 0", len(got))
	}
	stored, err := f.leads.List(t.Context(), leads.Filter{Stages: []leads.Stage{leads.StageFound}})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(stored) != 1 {
		t.Fatalf("found leads = %d, want 1 (bakery)", len(stored))
	}
	bakery := stored[0]
	got := evidenceJobs(t, f.db)
	if len(got) != 1 {
		t.Fatalf("enqueued %d lead.evidence jobs, want 1", len(got))
	}
	wantKey := "evidence:" + strconv.FormatInt(bakery.ID, 10)
	if got[0].dedupeKey.String != wantKey {
		t.Errorf("dedupe key = %q, want %q", got[0].dedupeKey.String, wantKey)
	}
	var p struct {
		LeadID int64  `json:"lead_id"`
		Fit    string `json:"fit"`
	}
	if err := json.Unmarshal([]byte(got[0].payload), &p); err != nil {
		t.Fatalf("decoding evidence payload %s: %v", got[0].payload, err)
	}
	if p.LeadID != bakery.ID || p.Fit != "independent bakeries" {
		t.Errorf("evidence payload = %+v, want lead_id=%d fit=%q", p, bakery.ID, "independent bakeries")
	}
}

func TestJobUpsertsAndEnqueuesSiteCheckForNewLeadsOnly(t *testing.T) {
	f := newFixture(t, respond(readFixture(t, "overpass.json")))

	if err := f.src.HandleFetch(t.Context(), fetchPayload); err != nil {
		t.Fatalf("first HandleFetch: %v", err)
	}
	stored, err := f.leads.List(t.Context(), leads.Filter{})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(stored) != 2 {
		t.Fatalf("stored %d leads, want 2", len(stored))
	}
	want := map[string]string{}
	for _, l := range stored {
		want[fmt.Sprintf(`{"lead_id":%d}`, l.ID)] = "sitecheck:" + strconv.FormatInt(l.ID, 10)
	}
	got := siteCheckJobs(t, f.db)
	if len(got) != 2 {
		t.Fatalf("enqueued %d site checks, want 2", len(got))
	}
	for _, j := range got {
		if key, ok := want[j.payload]; !ok || j.dedupeKey.String != key {
			t.Errorf("site check job %s with key %q, want one of %v", j.payload, j.dedupeKey.String, want)
		}
	}

	// The leads are still found, so the second fetch asks again; the queued
	// checks' dedupe keys keep it to one each.
	if err := f.src.HandleFetch(t.Context(), fetchPayload); err != nil {
		t.Fatalf("second HandleFetch: %v", err)
	}
	if n := len(siteCheckJobs(t, f.db)); n != 2 {
		t.Errorf("after the second fetch there are %d site check jobs, want 2", n)
	}
}

func TestJobEnqueuesSiteCheckForExistingLeadStillFound(t *testing.T) {
	f := newFixture(t, respond(readFixture(t, "overpass.json")))
	// Stored with no site check queued, as when a crash fell between an
	// earlier fetch's Upsert and Enqueue.
	l, _, err := f.leads.Upsert(t.Context(), dentist)
	if err != nil {
		t.Fatalf("Upsert: %v", err)
	}

	if err := f.src.HandleFetch(t.Context(), fetchPayload); err != nil {
		t.Fatalf("HandleFetch: %v", err)
	}
	if !hasSiteCheck(t, f.db, l.ID) {
		t.Errorf("no site check enqueued for found lead %d", l.ID)
	}
}

func TestJobSkipsSiteCheckForScoredLead(t *testing.T) {
	f := newFixture(t, respond(readFixture(t, "overpass.json")))
	l, _, err := f.leads.Upsert(t.Context(), dentist)
	if err != nil {
		t.Fatalf("Upsert: %v", err)
	}
	if err := f.leads.SetStage(t.Context(), l.ID, leads.StageQualified, "scored"); err != nil {
		t.Fatalf("SetStage: %v", err)
	}

	if err := f.src.HandleFetch(t.Context(), fetchPayload); err != nil {
		t.Fatalf("HandleFetch: %v", err)
	}
	if hasSiteCheck(t, f.db, l.ID) {
		t.Errorf("site check enqueued for qualified lead %d", l.ID)
	}
	if n := len(siteCheckJobs(t, f.db)); n != 1 {
		t.Errorf("enqueued %d site checks, want 1 for the new bakery lead", n)
	}
}

func TestJobReturnsErrorOnRateLimit(t *testing.T) {
	for _, status := range []int{http.StatusTooManyRequests, http.StatusGatewayTimeout} {
		t.Run(strconv.Itoa(status), func(t *testing.T) {
			f := newFixture(t, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(status) })
			f.queue.Register("source.osm.fetch", f.src.HandleFetch)
			if _, err := f.queue.Enqueue(t.Context(), "source.osm.fetch", fetchPayload); err != nil {
				t.Fatalf("Enqueue: %v", err)
			}
			if _, err := f.queue.RunOnce(t.Context()); err != nil {
				t.Fatalf("RunOnce: %v", err)
			}

			var jobStatus, lastErr string
			var attempts int
			err := f.db.QueryRowContext(t.Context(),
				`SELECT status, attempts, last_error FROM jobs WHERE kind = 'source.osm.fetch'`).
				Scan(&jobStatus, &attempts, &lastErr)
			if err != nil {
				t.Fatalf("reading job: %v", err)
			}
			// queued with one attempt is a retry with backoff; a permanent
			// error would have made the job dead.
			if jobStatus != "queued" || attempts != 1 || !strings.Contains(lastErr, strconv.Itoa(status)) {
				t.Errorf("job = %s, %d attempts, %q; want queued for retry after %d", jobStatus, attempts, lastErr, status)
			}
		})
	}
}
