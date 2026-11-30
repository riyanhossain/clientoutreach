package evidence_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/evidence"
	"github.com/riyanhossain/clientoutreach/internal/jobs"
	"github.com/riyanhossain/clientoutreach/internal/leads"
	"github.com/riyanhossain/clientoutreach/internal/llm/llmtest"
	"github.com/riyanhossain/clientoutreach/internal/sitecheck"
	"github.com/riyanhossain/clientoutreach/internal/store/storetest"
)

// fakeSites serves in-process HTTP sites by hostname and records every dial
// and HTTP request, so tests can prove another domain was never contacted.
type fakeSites struct {
	mu       sync.Mutex
	dialled  []string
	requests []string
	client   *http.Client
}

func newFakeSites(t *testing.T, hosts map[string]http.Handler) *fakeSites {
	t.Helper()
	fs := &fakeSites{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host := r.Host
		if h, _, err := net.SplitHostPort(host); err == nil {
			host = h
		}
		fs.mu.Lock()
		fs.requests = append(fs.requests, host+r.URL.Path)
		fs.mu.Unlock()
		if h, ok := hosts[host]; ok {
			h.ServeHTTP(w, r)
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(srv.Close)

	addr := srv.Listener.Addr().String()
	tr := &http.Transport{
		DialContext: func(ctx context.Context, network, target string) (net.Conn, error) {
			h, port, err := net.SplitHostPort(target)
			if err != nil {
				return nil, err
			}
			fs.mu.Lock()
			fs.dialled = append(fs.dialled, h)
			fs.mu.Unlock()
			if _, ok := hosts[h]; !ok || port != "80" {
				return nil, errors.New("connection refused")
			}
			var d net.Dialer
			return d.DialContext(ctx, network, addr)
		},
	}
	t.Cleanup(tr.CloseIdleConnections)
	fs.client = &http.Client{Transport: tr}
	return fs
}

func (f *fakeSites) dialledHosts() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.dialled)
}

func (f *fakeSites) requestedPaths() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.requests)
}

// htmlSite returns a handler serving HTML pages by path; unknown paths 404.
func htmlSite(pages map[string]string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, ok := pages[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		if r.URL.Path == "/robots.txt" {
			w.Header().Set("Content-Type", "text/plain")
		} else {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
		}
		io.WriteString(w, body)
	})
}

type gatherEnv struct {
	t        *testing.T
	db       *sql.DB
	clock    *clock.Fake
	log      *actionlog.Log
	leads    *leads.Service
	queue    *jobs.Queue
	model    *llmtest.Fake
	sites    *fakeSites
	gatherer *evidence.Gatherer
}

func newGatherEnv(t *testing.T, hosts map[string]http.Handler, replies ...string) gatherEnv {
	t.Helper()
	db := storetest.New(t)
	c := clock.NewFake(found)
	l := actionlog.New(db, c)
	ld := leads.New(db, l, c)
	q := jobs.New(db, c, l)
	sites := newFakeSites(t, hosts)
	ck := sitecheck.New(sites.client)
	model := llmtest.NewFake(replies...)
	g := evidence.NewGatherer(db, ck, model, ld, q, l, c)
	q.Register("lead.evidence", g.HandleGather)
	return gatherEnv{
		t: t, db: db, clock: c, log: l, leads: ld, queue: q,
		model: model, sites: sites, gatherer: g,
	}
}

func (e gatherEnv) addLead(ref, website string, ids ...leads.Identity) leads.Lead {
	e.t.Helper()
	l, _, err := e.leads.Upsert(e.t.Context(), leads.NewLead{
		Kind: "business", Name: "Dental " + ref, Website: website, Country: "US",
		City: "Austin", Segment: "A", Source: "test", SourceRef: ref, Identities: ids,
	})
	if err != nil {
		e.t.Fatalf("adding lead: %v", err)
	}
	return l
}

func (e gatherEnv) run(leadID int64, fit string) error {
	e.t.Helper()
	b, err := json.Marshal(map[string]any{"lead_id": leadID, "fit": fit})
	if err != nil {
		e.t.Fatal(err)
	}
	return e.gatherer.HandleGather(e.t.Context(), b)
}

func (e gatherEnv) publishedEmails(leadID int64) []string {
	e.t.Helper()
	ids, err := e.leads.Identities(e.t.Context(), leadID)
	if err != nil {
		e.t.Fatalf("listing identities: %v", err)
	}
	out := []string{}
	for _, i := range ids {
		if i.Channel == "email" && i.Kind == "email" && i.Published {
			out = append(out, i.Normalized)
		}
	}
	return out
}

func (e gatherEnv) scoreJobsCount(leadID int64) int {
	e.t.Helper()
	var n int
	if err := e.db.QueryRowContext(e.t.Context(),
		`SELECT count(*) FROM jobs WHERE kind = 'lead.score' AND dedupe_key = ?`,
		fmt.Sprintf("score:%d", leadID)).Scan(&n); err != nil {
		e.t.Fatalf("counting score jobs: %v", err)
	}
	return n
}

func (e gatherEnv) gatheredActions(leadID int64) []actionlog.Entry {
	e.t.Helper()
	entries, err := e.log.List(e.t.Context(), actionlog.Filter{
		Types: []string{actionlog.EvidenceGathered}, LeadID: leadID,
	})
	if err != nil {
		e.t.Fatalf("listing actions: %v", err)
	}
	return entries
}
