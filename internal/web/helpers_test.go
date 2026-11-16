package web_test

import (
	"database/sql"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/approval"
	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/jobs"
	"github.com/riyanhossain/clientoutreach/internal/settings"
	"github.com/riyanhossain/clientoutreach/internal/store"
	"github.com/riyanhossain/clientoutreach/internal/store/storetest"
	"github.com/riyanhossain/clientoutreach/internal/web"
)

// t0 is a Monday morning; the fixture's owner works in UTC so times on the
// page are predictable.
var t0 = time.Date(2026, 11, 16, 11, 42, 0, 0, time.UTC)

type fixture struct {
	db       *sql.DB
	clk      *clock.Fake
	settings *settings.Store
	log      *actionlog.Log
	jobs     *jobs.Queue
	srv      *httptest.Server
}

func newFixture(t *testing.T) fixture {
	t.Helper()
	db := storetest.New(t)
	clk := clock.NewFake(t0)
	st := settings.New(db)
	utc := settings.WorkingHours{Timezone: "UTC", StartHour: 9, EndHour: 17, Weekdays: []time.Weekday{1, 2, 3, 4, 5}}
	if err := st.Set(t.Context(), "working_hours", utc); err != nil {
		t.Fatalf("setting working hours: %v", err)
	}
	log := actionlog.New(db, clk)
	q := jobs.New(db, clk, log)
	srv := httptest.NewServer(web.New(web.Deps{DB: db, Settings: st, Log: log, Jobs: q, Clock: clk,
		Approvals: approval.New(db, st, log, clk)}).Handler())
	t.Cleanup(srv.Close)
	return fixture{db: db, clk: clk, settings: st, log: log, jobs: q, srv: srv}
}

// get fetches path and returns the body, failing unless the status is 200.
func (f fixture) get(t *testing.T, path string) string {
	t.Helper()
	resp, err := f.srv.Client().Get(f.srv.URL + path)
	if err != nil {
		t.Fatalf("GET %s: %v", path, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("reading GET %s: %v", path, err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET %s: status %d, body:\n%s", path, resp.StatusCode, body)
	}
	return string(body)
}

// post sends an empty POST with header and returns the response without
// following a redirect. A non-empty host replaces the request's Host header.
func (f fixture) post(t *testing.T, path string, header http.Header, host string) *http.Response {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, f.srv.URL+path, nil)
	if err != nil {
		t.Fatalf("building POST %s: %v", path, err)
	}
	req.Header = header
	if host != "" {
		req.Host = host
	}
	client := f.srv.Client()
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("POST %s: %v", path, err)
	}
	t.Cleanup(func() { resp.Body.Close() })
	return resp
}

// sameOrigin is what a browser sends when a form on fromPath posts back.
func (f fixture) sameOrigin(fromPath string) http.Header {
	return http.Header{"Origin": {f.srv.URL}, "Referer": {f.srv.URL + fromPath}}
}

func (f fixture) paused(t *testing.T) bool {
	t.Helper()
	p, err := f.settings.Paused(t.Context())
	if err != nil {
		t.Fatalf("reading paused: %v", err)
	}
	return p
}

func (f fixture) addSpan(t *testing.T, start, lastSeen time.Time) {
	t.Helper()
	_, err := f.db.ExecContext(t.Context(), `INSERT INTO uptime_spans (started_at, last_seen_at) VALUES (?, ?)`,
		store.Ms(start), store.Ms(lastSeen))
	if err != nil {
		t.Fatalf("inserting uptime span: %v", err)
	}
}

func (f fixture) addCall(t *testing.T, at time.Time, task, model string, costMicros int64) {
	t.Helper()
	_, err := f.db.ExecContext(t.Context(), `INSERT INTO llm_calls
		(at, task, model, prompt_id, prompt_version, input_tokens, output_tokens, cost_micros, duration_ms, status, error)
		VALUES (?, ?, ?, 'test', 1, 100, 50, ?, 900, 'ok', '')`,
		store.Ms(at), task, model, costMicros)
	if err != nil {
		t.Fatalf("inserting llm call: %v", err)
	}
}

func (f fixture) addStageChange(t *testing.T, at time.Time, to string) {
	t.Helper()
	_, err := f.log.Record(t.Context(), actionlog.Entry{At: at, Type: actionlog.LeadStageChanged,
		Detail: map[string]any{"from": "found", "to": to, "cause": "test"}})
	if err != nil {
		t.Fatalf("recording stage change: %v", err)
	}
}
