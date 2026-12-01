package web_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"slices"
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

	envs          []fleetapp.EnvironmentState
	networks      []string
	checkSignedIn bool
	envErr        error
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

func (f *fakeApp) Environments(context.Context) ([]fleetapp.EnvironmentState, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]fleetapp.EnvironmentState, len(f.envs))
	for i, e := range f.envs {
		e.Accounts = slices.Clone(e.Accounts)
		e.Bots = nil
		for _, sl := range f.slots {
			if sl.Bot.EnvSlot == e.Slot {
				e.Bots = append(e.Bots, sl.Bot.Slot)
			}
		}
		out[i] = e
	}
	return out, nil
}

func (f *fakeApp) CreateEnvironment(_ context.Context, name string) (fleet.Environment, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, "create-env "+name)
	if f.envErr != nil {
		return fleet.Environment{}, f.envErr
	}
	if name == "" {
		return fleet.Environment{}, fleet.ErrInvalid
	}
	taken := map[int]bool{}
	for _, e := range f.envs {
		taken[e.Slot] = true
		if e.Name == name {
			return fleet.Environment{}, fleet.ErrInvalid
		}
	}
	slot := 0
	for s := 1; s <= 5; s++ {
		if !taken[s] {
			slot = s
			break
		}
	}
	if slot == 0 {
		return fleet.Environment{}, errors.New("every environment slot is taken")
	}
	e := fleet.Environment{Slot: slot, Name: name, Container: fmt.Sprintf("browser-%d", slot), CreatedAt: now}
	f.envs = append(f.envs, fleetapp.EnvironmentState{Environment: e, Container: "running"})
	return e, nil
}

func (f *fakeApp) ArchiveEnvironment(_ context.Context, env int) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, fmt.Sprint("archive-env ", env))
	if f.envErr != nil {
		return f.envErr
	}
	for _, sl := range f.slots {
		if sl.Bot.EnvSlot == env {
			return fleet.ErrInUse
		}
	}
	for i, e := range f.envs {
		if e.Slot == env {
			f.envs = slices.Delete(f.envs, i, i+1)
			return nil
		}
	}
	return fleet.ErrInvalid
}

func (f *fakeApp) UseEnvironment(_ context.Context, botSlot, env int) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, fmt.Sprintf("use-env %d %d", botSlot, env))
	if f.envErr != nil {
		return f.envErr
	}
	if env != 0 && !slices.ContainsFunc(f.envs, func(e fleetapp.EnvironmentState) bool { return e.Slot == env }) {
		return fleet.ErrInvalid
	}
	for i := range f.slots {
		if f.slots[i].Bot.Slot == botSlot {
			f.slots[i].Bot.EnvSlot = env
			return nil
		}
	}
	return fleet.ErrInvalid
}

func (f *fakeApp) AddAccount(_ context.Context, env int, network string, termsAccepted bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, fmt.Sprintf("add-account %d %s %v", env, network, termsAccepted))
	if f.envErr != nil {
		return f.envErr
	}
	if !termsAccepted || !slices.Contains(f.Networks(), network) {
		return fleet.ErrInvalid
	}
	for i := range f.envs {
		if f.envs[i].Slot == env {
			f.envs[i].Accounts = append(f.envs[i].Accounts, fleet.Account{
				Env: env, Network: network, State: "signed_out", TermsAcceptedAt: now,
			})
			return nil
		}
	}
	return fleet.ErrInvalid
}

func (f *fakeApp) CheckSignIn(_ context.Context, env int, network string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, fmt.Sprintf("check-signin %d %s", env, network))
	if f.envErr != nil {
		return false, f.envErr
	}
	if !f.checkSignedIn {
		return false, nil
	}
	for i := range f.envs {
		if f.envs[i].Slot == env {
			for j := range f.envs[i].Accounts {
				if f.envs[i].Accounts[j].Network == network {
					if f.envs[i].Accounts[j].State == "signed_out" || f.envs[i].Accounts[j].State == "stopped" {
						f.envs[i].Accounts[j].State = "read_only"
						f.envs[i].Accounts[j].SignedInAt = now
					}
					return true, nil
				}
			}
		}
	}
	return false, fleet.ErrInvalid
}

func (f *fakeApp) GoLive(_ context.Context, env int, network string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, fmt.Sprintf("go-live %d %s", env, network))
	if f.envErr != nil {
		return f.envErr
	}
	for i := range f.envs {
		if f.envs[i].Slot == env {
			for j := range f.envs[i].Accounts {
				if f.envs[i].Accounts[j].Network == network {
					if f.envs[i].Accounts[j].State != "read_only" {
						return fleet.ErrInvalid
					}
					f.envs[i].Accounts[j].State = "live"
					f.envs[i].Accounts[j].LiveAt = now
					return nil
				}
			}
		}
	}
	return fleet.ErrInvalid
}

func (f *fakeApp) Networks() []string {
	if len(f.networks) > 0 {
		return slices.Clone(f.networks)
	}
	return []string{"linkedin"}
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
