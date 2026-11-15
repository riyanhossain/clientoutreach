package osm_test

import (
	"context"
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

func TestJobUpsertsAndEnqueuesSiteCheckForNewLeadsOnly(t *testing.T) {
	f := newFixture(t, respond(readFixture(t, "overpass.json")))
	f.queue.Register("sitecheck.run", func(context.Context, json.RawMessage) error { return nil })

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

	// Finishing the site checks frees their dedupe keys, so only the
	// created flag can stop the second fetch from enqueueing them again.
	if _, err := f.queue.RunOnce(t.Context()); err != nil {
		t.Fatalf("RunOnce: %v", err)
	}
	if err := f.src.HandleFetch(t.Context(), fetchPayload); err != nil {
		t.Fatalf("second HandleFetch: %v", err)
	}
	if n := len(siteCheckJobs(t, f.db)); n != 2 {
		t.Errorf("after the second fetch there are %d site check jobs, want 2", n)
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
