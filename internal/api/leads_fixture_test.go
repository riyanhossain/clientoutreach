package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/app"
	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/fleet"
	fleetapp "github.com/riyanhossain/clientoutreach/internal/fleet/app"
	"github.com/riyanhossain/clientoutreach/internal/fleetclient"
	"github.com/riyanhossain/clientoutreach/internal/host"
	"github.com/riyanhossain/clientoutreach/internal/leads"
	"github.com/riyanhossain/clientoutreach/internal/llm/llmtest"
	"github.com/riyanhossain/clientoutreach/internal/message"
	"github.com/riyanhossain/clientoutreach/internal/notify"
)

// leadsT0 is the sample data's "now": Thu 10 Dec 2026, 11:44 UTC.
var leadsT0 = time.Date(2026, 12, 10, 11, 44, 0, 0, time.UTC)

// leadsFixture is the API over a host with two agents, A and B, on a fake
// clock, each with its own database and no network.
type leadsFixture struct {
	t    *testing.T
	clk  *clock.Fake
	host *host.Host
	h    http.Handler
	a, b string
}

func newLeadsFixture(t *testing.T) *leadsFixture {
	t.Helper()
	dir, clk := t.TempDir(), clock.NewFake(leadsT0)
	reg, err := fleet.Open(t.Context(), filepath.Join(dir, "outreach.db"), clk)
	if err != nil {
		t.Fatalf("opening the registry: %v", err)
	}
	t.Cleanup(func() { reg.Close() })
	h := host.New(host.Config{DataDir: dir}, reg, host.Deps{
		Local: fleetclient.LocalDeps{Registry: reg, Browsers: fleetapp.New(fleetapp.Config{}, reg, clk, &http.Client{})},
		Options: func(string) app.Options {
			return app.Options{Model: llmtest.NewFake(),
				Notify: []notify.Option{notify.WithRunner(func(string, ...string) error { return nil })}}
		},
	}, clk)
	f := &leadsFixture{t: t, clk: clk, host: h,
		h: New(Deps{Agents: h, Registry: reg, Gate: pass, Auth: fakeAuth{}, UI: testUI, Clock: clk})}
	for _, id := range []*string{&f.a, &f.b} {
		ag, err := h.Create(t.Context(), "Web clients, Austin", "book_calls")
		if err != nil {
			t.Fatalf("creating an agent: %v", err)
		}
		*id = ag.ID
	}
	t.Cleanup(func() {
		for _, id := range []string{f.a, f.b} {
			if a, ok := h.Agent(id); ok {
				a.Close()
			}
		}
	})
	return f
}

// svc is agent id's services.
func (f *leadsFixture) svc(id string) app.Services {
	f.t.Helper()
	a, ok := f.host.Agent(id)
	if !ok {
		f.t.Fatalf("no agent %s", id)
	}
	return a.Services()
}

// addLead stores a business lead in agent id, found by a test source.
func (f *leadsFixture) addLead(id string, n leads.NewLead) leads.Lead {
	f.t.Helper()
	n.Kind = "business"
	if n.Source == "" {
		n.Source, n.SourceRef = "test", strings.ToLower(n.Name)
	}
	l, _, err := f.svc(id).Leads.Upsert(f.t.Context(), n)
	if err != nil {
		f.t.Fatalf("adding lead %q: %v", n.Name, err)
	}
	return l
}

func (f *leadsFixture) addMessage(id string, m message.Message) int64 {
	f.t.Helper()
	if m.Channel == "" {
		m.Channel = "email"
	}
	mid, err := f.svc(id).Messages.Insert(f.t.Context(), m)
	if err != nil {
		f.t.Fatalf("inserting a message: %v", err)
	}
	return mid
}

func (f *leadsFixture) record(id string, e actionlog.Entry) {
	f.t.Helper()
	if _, err := f.svc(id).Log.Record(f.t.Context(), e); err != nil {
		f.t.Fatalf("recording %s: %v", e.Type, err)
	}
}

func (f *leadsFixture) exec(id, query string, args ...any) {
	f.t.Helper()
	if _, err := f.svc(id).DB.ExecContext(f.t.Context(), query, args...); err != nil {
		f.t.Fatalf("exec %q: %v", query, err)
	}
}

// get answers GET path, decoding a 200's body into v.
func (f *leadsFixture) get(path string, v any) *httptest.ResponseRecorder {
	f.t.Helper()
	rec := get(f.h, path)
	if rec.Code == http.StatusOK && v != nil {
		if err := json.Unmarshal(rec.Body.Bytes(), v); err != nil {
			f.t.Fatalf("decoding GET %s: %v\n%s", path, err, rec.Body)
		}
	}
	return rec
}

func (f *leadsFixture) post(path, contentType, body string) *httptest.ResponseRecorder {
	f.t.Helper()
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	req.Header.Set("Content-Type", contentType)
	rec := httptest.NewRecorder()
	f.h.ServeHTTP(rec, req)
	return rec
}

// leadsURL is agent id's API path for rest.
func leadsURL(id, rest string) string { return "/api/agents/" + id + rest }
