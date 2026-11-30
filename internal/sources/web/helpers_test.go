package web_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/jobs"
	"github.com/riyanhossain/clientoutreach/internal/leads"
	"github.com/riyanhossain/clientoutreach/internal/llm/llmtest"
	"github.com/riyanhossain/clientoutreach/internal/sitecheck"
	websource "github.com/riyanhossain/clientoutreach/internal/sources/web"
	"github.com/riyanhossain/clientoutreach/internal/store/storetest"
)

var t0 = time.Date(2026, time.December, 1, 10, 0, 0, 0, time.UTC)

// fakeSites serves in-process HTTP sites by hostname and records every dial
// and HTTP request, so tests can prove blocked hosts were never contacted.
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

type webEnv struct {
	t     *testing.T
	db    *sql.DB
	clock *clock.Fake
	log   *actionlog.Log
	leads *leads.Service
	queue *jobs.Queue
	model *llmtest.Fake
	sites *fakeSites
	src   *websource.Source
}

func newWebEnv(t *testing.T, hosts map[string]http.Handler, replies ...string) webEnv {
	t.Helper()
	db := storetest.New(t)
	c := clock.NewFake(t0)
	l := actionlog.New(db, c)
	ld := leads.New(db, l, c)
	q := jobs.New(db, c, l)
	sites := newFakeSites(t, hosts)
	ck := sitecheck.New(sites.client)
	model := llmtest.NewFake(replies...)
	src := websource.New(ld, ck, model, q, l, c)
	q.Register("source.web.read", src.HandleRead)
	return webEnv{
		t: t, db: db, clock: c, log: l, leads: ld,
		queue: q, model: model, sites: sites, src: src,
	}
}

func (e webEnv) runRead(campaignID int64, rawURL, as, fit string) error {
	e.t.Helper()
	b, err := json.Marshal(map[string]any{
		"campaign_id": campaignID,
		"url":         rawURL,
		"as":          as,
		"fit":         fit,
	})
	if err != nil {
		e.t.Fatal(err)
	}
	return e.src.HandleRead(e.t.Context(), b)
}

type queuedJob struct {
	kind      string
	payload   string
	dedupeKey sql.NullString
}

func (e webEnv) queuedJobs(kind string) []queuedJob {
	e.t.Helper()
	rows, err := e.db.QueryContext(e.t.Context(),
		`SELECT kind, payload_json, dedupe_key FROM jobs WHERE kind = ? ORDER BY id`, kind)
	if err != nil {
		e.t.Fatalf("listing %s jobs: %v", kind, err)
	}
	defer rows.Close()
	var out []queuedJob
	for rows.Next() {
		var j queuedJob
		if err := rows.Scan(&j.kind, &j.payload, &j.dedupeKey); err != nil {
			e.t.Fatalf("scanning job: %v", err)
		}
		out = append(out, j)
	}
	if err := rows.Err(); err != nil {
		e.t.Fatalf("listing jobs: %v", err)
	}
	return out
}

func (e webEnv) pageReadActions() []actionlog.Entry {
	e.t.Helper()
	entries, err := e.log.List(e.t.Context(), actionlog.Filter{Types: []string{actionlog.SourcePageRead}})
	if err != nil {
		e.t.Fatalf("listing source.page_read actions: %v", err)
	}
	return entries
}

func (e webEnv) publishedEmails(leadID int64) []string {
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
