package verify_test

import (
	"context"
	"crypto/tls"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/leads"
	"github.com/riyanhossain/clientoutreach/internal/llm/llmtest"
	"github.com/riyanhossain/clientoutreach/internal/store/storetest"
	"github.com/riyanhossain/clientoutreach/internal/verify"
)

var t0 = time.Date(2026, 12, 12, 9, 0, 0, 0, time.UTC)

const (
	homePage = `<html><body><h1>Harbor Dental</h1>
<p>Family dentistry in Springfield since 1998. Call us to book a check-up.</p></body></html>`
	verifiedReply = `{"verdict":"verified","reason":"Its site shows a practice operating in Springfield.","sources":["http://clinic.example/"]}`
)

// request is one request a fake site received, at the fake clock's time.
type request struct {
	url string
	at  time.Time
}

// sites serves fake hosts over http and https and records every request,
// so a test can prove an address was never asked for.
type sites struct {
	mu       sync.Mutex
	requests []request
	client   *http.Client
}

func newSites(t *testing.T, c *clock.Fake, hosts map[string]http.Handler) *sites {
	t.Helper()
	s := &sites{}
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, _, err := net.SplitHostPort(r.Host)
		if err != nil {
			host = r.Host
		}
		scheme := "http://"
		if r.TLS != nil {
			scheme = "https://"
		}
		s.mu.Lock()
		s.requests = append(s.requests, request{url: scheme + host + r.URL.Path, at: c.Now()})
		s.mu.Unlock()
		if h, ok := hosts[host]; ok {
			h.ServeHTTP(w, r)
			return
		}
		http.NotFound(w, r)
	})
	plain, secure := httptest.NewServer(handler), httptest.NewTLSServer(handler)
	t.Cleanup(plain.Close)
	t.Cleanup(secure.Close)
	roots := secure.Client().Transport.(*http.Transport).TLSClientConfig.RootCAs
	tr := &http.Transport{
		// The fake server's certificate names example.com, not the test hosts.
		TLSClientConfig: &tls.Config{RootCAs: roots, ServerName: "example.com"},
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, err
			}
			if _, ok := hosts[host]; !ok {
				return nil, errors.New("connection refused")
			}
			target := plain.Listener.Addr().String()
			if port == "443" {
				target = secure.Listener.Addr().String()
			}
			var d net.Dialer
			return d.DialContext(ctx, network, target)
		},
	}
	t.Cleanup(tr.CloseIdleConnections)
	s.client = &http.Client{Transport: tr}
	return s
}

// urls returns every address requested, in order.
func (s *sites) urls() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	for _, r := range s.requests {
		out = append(out, r.url)
	}
	return out
}

func (s *sites) all() []request {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.requests)
}

// htmlSite serves pages by path; robots.txt as text, everything else as
// HTML, and unknown paths 404.
func htmlSite(pages map[string]string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, ok := pages[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if r.URL.Path == "/robots.txt" {
			w.Header().Set("Content-Type", "text/plain")
		}
		io.WriteString(w, body)
	})
}

// clinic is the lead's site with home as its home page.
func clinic(home string) map[string]http.Handler {
	return map[string]http.Handler{"clinic.example": htmlSite(map[string]string{"/": home})}
}

// searcher is a fake Searcher that answers every query with results, or
// err, and records the queries.
type searcher struct {
	mu      sync.Mutex
	queries []string
	results []verify.Result
	err     error
}

func (s *searcher) Search(_ context.Context, query string) ([]verify.Result, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.queries = append(s.queries, query)
	return slices.Clone(s.results), s.err
}

func (s *searcher) asked() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.queries)
}

// setup is what one test's world holds: its sites, the model's replies and
// an optional searcher.
type setup struct {
	hosts    map[string]http.Handler
	replies  []string
	searcher verify.Searcher
}

type env struct {
	t     *testing.T
	db    *sql.DB
	clock *clock.Fake
	log   *actionlog.Log
	leads *leads.Service
	model *llmtest.Fake
	sites *sites
	svc   *verify.Service
	refs  int
}

func newEnv(t *testing.T, s setup) *env {
	t.Helper()
	db := storetest.New(t)
	c := clock.NewFake(t0)
	l := actionlog.New(db, c)
	ld := leads.New(db, l, c)
	model := llmtest.NewFake(s.replies...)
	e := &env{t: t, db: db, clock: c, log: l, leads: ld, model: model, sites: newSites(t, c, s.hosts)}
	var opts []verify.Option
	if s.searcher != nil {
		opts = append(opts, verify.WithSearcher(s.searcher))
	}
	e.svc = verify.New(db, e.sites.client, model, ld, l, c, opts...)
	verify.SetWait(e.svc, func(_ context.Context, d time.Duration) error {
		c.Advance(d)
		return nil
	})
	return e
}

// addLead adds a found lead in Springfield.
func (e *env) addLead(name, website string) leads.Lead {
	e.t.Helper()
	e.refs++
	l, _, err := e.leads.Upsert(e.t.Context(), leads.NewLead{
		Kind: "business", Name: name, Website: website, Country: "US", City: "Springfield",
		Segment: "A", Source: "test", SourceRef: fmt.Sprint(e.refs),
	})
	if err != nil {
		e.t.Fatalf("adding lead: %v", err)
	}
	return l
}

func (e *env) run(leadID int64) error {
	return e.svc.HandleVerify(e.t.Context(), json.RawMessage(fmt.Sprintf(`{"lead_id":%d}`, leadID)))
}

func (e *env) mustRun(leadID int64) {
	e.t.Helper()
	if err := e.run(leadID); err != nil {
		e.t.Fatalf("verifying lead %d: %v", leadID, err)
	}
}

func (e *env) latest(leadID int64) verify.Verdict {
	e.t.Helper()
	v, ok, err := e.svc.Latest(e.t.Context(), leadID)
	if err != nil || !ok {
		e.t.Fatalf("Latest(%d) = %v, %v; want a verdict", leadID, ok, err)
	}
	return v
}

func (e *env) stage(leadID int64) leads.Stage {
	e.t.Helper()
	l, err := e.leads.Get(e.t.Context(), leadID)
	if err != nil {
		e.t.Fatalf("reading lead %d: %v", leadID, err)
	}
	return l.Stage
}

// signals returns the newest verification's signals of the lead.
func (e *env) signals(leadID int64) map[string]any {
	e.t.Helper()
	var body string
	if err := e.db.QueryRowContext(e.t.Context(), `SELECT signals_json FROM verifications
		WHERE lead_id = ? ORDER BY checked_at DESC, id DESC LIMIT 1`, leadID).Scan(&body); err != nil {
		e.t.Fatalf("reading signals: %v", err)
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(body), &m); err != nil {
		e.t.Fatalf("decoding signals: %v", err)
	}
	return m
}

func (e *env) rows(leadID int64) int {
	e.t.Helper()
	var n int
	if err := e.db.QueryRowContext(e.t.Context(), `SELECT count(*) FROM verifications WHERE lead_id = ?`,
		leadID).Scan(&n); err != nil {
		e.t.Fatalf("counting verifications: %v", err)
	}
	return n
}

// actions returns the lead's actions of type typ, oldest first.
func (e *env) actions(leadID int64, typ string) []actionlog.Entry {
	e.t.Helper()
	got, err := e.log.List(e.t.Context(), actionlog.Filter{Types: []string{typ}, LeadID: leadID})
	if err != nil {
		e.t.Fatalf("listing %s: %v", typ, err)
	}
	slices.Reverse(got)
	return got
}

func requested(urls []string, prefix string) bool {
	return slices.ContainsFunc(urls, func(u string) bool { return strings.HasPrefix(u, prefix) })
}
