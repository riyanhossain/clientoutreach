package web_test

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/fleet"
	fleetapp "github.com/riyanhossain/clientoutreach/internal/fleet/app"
	"github.com/riyanhossain/clientoutreach/internal/fleet/web"
	"github.com/riyanhossain/clientoutreach/internal/fleetclient"
	"github.com/riyanhossain/clientoutreach/internal/settings"
)

// now is a Monday morning in UTC, so times on the page are predictable.
var now = time.Date(2026, 11, 16, 9, 0, 0, 0, time.UTC)

// fakeApp plays the fleet service: a fixed snapshot, stored samples, and a
// record of every lifecycle call.
type fakeApp struct {
	mu      sync.Mutex
	slots   []fleetapp.Slot
	samples map[string][]fleet.Sample
	calls   []string // "pause 2", "pause-all", in order
	created []createCall
	fail    error      // returned by every lifecycle call when set
	bot     netip.Addr // the one address IsBotAddr reports as a bot's

	models    []fleetapp.ModelConnection
	mailboxes []fleetapp.MailboxConnection
	answer    fleetapp.ConnectResult // what every connection call answers
	connErr   error                  // returned by every connection call when set
}

func (f *fakeApp) ConnectModel(_ context.Context, _ int, c fleetapp.ModelConnection) (fleetapp.ConnectResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.models = append(f.models, c)
	return f.answer, f.connErr
}

func (f *fakeApp) ConnectMailbox(_ context.Context, _ int, c fleetapp.MailboxConnection) (fleetapp.ConnectResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.mailboxes = append(f.mailboxes, c)
	return f.answer, f.connErr
}

type createCall struct {
	Name         string
	Goal         fleetclient.Goal
	Brief, Hint  string
	Identity     settings.OwnerProfile
	BudgetMicros int64
	Countries    []string
}

func (f *fakeApp) Snapshot(context.Context) ([]fleetapp.Slot, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]fleetapp.Slot(nil), f.slots...), nil
}

func (f *fakeApp) Samples(_ context.Context, container string, since time.Time) ([]fleet.Sample, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []fleet.Sample
	for _, s := range f.samples[container] {
		if !s.At.Before(since) {
			out = append(out, s)
		}
	}
	return out, nil
}

func (f *fakeApp) CreateBot(_ context.Context, name string, goal fleetclient.Goal, brief, hint string,
	identity settings.OwnerProfile, budgetMicros int64, countries []string) (fleet.Bot, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.created = append(f.created, createCall{name, goal, brief, hint, identity, budgetMicros, countries})
	if f.fail != nil {
		return fleet.Bot{}, f.fail
	}
	slot := len(f.slots) + 1
	b := fleet.Bot{Slot: slot, Name: name, Goal: goal, Container: fmt.Sprintf("bot-%d", slot), Port: 7800 + slot}
	f.slots = append(f.slots, fleetapp.Slot{Bot: b, ContainerState: "running"})
	return b, nil
}

func (f *fakeApp) record(call string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, call)
	return f.fail
}

func (f *fakeApp) StartBot(_ context.Context, slot int) error {
	return f.record(fmt.Sprint("start ", slot))
}
func (f *fakeApp) StopBot(_ context.Context, slot int) error {
	return f.record(fmt.Sprint("stop ", slot))
}
func (f *fakeApp) PauseBot(_ context.Context, slot int) error {
	return f.record(fmt.Sprint("pause ", slot))
}
func (f *fakeApp) ResumeBot(_ context.Context, slot int) error {
	return f.record(fmt.Sprint("resume ", slot))
}
func (f *fakeApp) IsBotAddr(ip netip.Addr) bool { return ip == f.bot }

func (f *fakeApp) PauseAll(context.Context) error  { return f.record("pause-all") }
func (f *fakeApp) ResumeAll(context.Context) error { return f.record("resume-all") }

func (f *fakeApp) callLog() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.calls...)
}

// live is a running bot heard from 10 seconds ago; edit sets its figures.
func live(slot int, name string, edit func(*fleetclient.Summary)) fleetapp.Slot {
	sum := fleetclient.Summary{Slot: slot, Name: name, Goal: "book_calls", State: "running", StartedAt: now.Add(-time.Hour)}
	if edit != nil {
		edit(&sum)
	}
	container := fmt.Sprintf("bot-%d", slot)
	return fleetapp.Slot{
		Bot: fleet.Bot{Slot: slot, Name: name, Goal: "book_calls", Container: container, Port: 7800 + slot,
			BudgetMicros: sum.BudgetMicros},
		ContainerState: "running",
		Summary:        &sum,
		SummaryAge:     10 * time.Second,
		Resources:      &fleet.Sample{At: now, Container: container, CPUMilli: 21, MemBytes: 48 << 20},
	}
}

type harness struct {
	app *fakeApp
	srv *httptest.Server
}

func newHarness(t *testing.T, slots ...fleetapp.Slot) harness {
	t.Helper()
	app := &fakeApp{slots: slots, samples: map[string][]fleet.Sample{}}
	srv := httptest.NewServer(web.New(app, clock.NewFake(now), web.Keys{}, nil))
	t.Cleanup(srv.Close)
	return harness{app: app, srv: srv}
}

// get fetches path and returns the body, failing unless the status is 200.
func (h harness) get(t *testing.T, path string) string {
	t.Helper()
	resp, err := h.srv.Client().Get(h.srv.URL + path)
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

// post sends form to path from origin and returns the response without
// following a redirect.
func (h harness) post(t *testing.T, path string, form url.Values, origin string) *http.Response {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, h.srv.URL+path, strings.NewReader(form.Encode()))
	if err != nil {
		t.Fatalf("building POST %s: %v", path, err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Origin", origin)
	client := *h.srv.Client()
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("POST %s: %v", path, err)
	}
	t.Cleanup(func() { resp.Body.Close() })
	return resp
}

func readBody(t *testing.T, resp *http.Response) string {
	t.Helper()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("reading the answer: %v", err)
	}
	return string(b)
}

// rowOf returns the table row of the page that contains text.
func rowOf(t *testing.T, page, text string) string {
	t.Helper()
	i := strings.Index(page, text)
	if i < 0 {
		t.Fatalf("the page has no %q", text)
	}
	start := strings.LastIndex(page[:i], "<tr")
	end := strings.Index(page[i:], "</tr>")
	if start < 0 || end < 0 {
		t.Fatalf("%q is not inside a table row", text)
	}
	return page[start : i+end]
}
