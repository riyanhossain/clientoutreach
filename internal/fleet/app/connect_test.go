package app_test

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/fleet/app"
	"github.com/riyanhossain/clientoutreach/internal/fleet/web"
)

// The secrets every test here types; none may leave the request that carries it.
const (
	knownKey      = "sk-or-v1-known-test-key-7f3a"
	knownPassword = "abcd efgh ijkl mnop"
	refused       = "refused-secret-9c1e"
)

// notAProvider is a model address the bot refuses as invalid input, with a
// 400 and refusalDetail.
const (
	notAProvider  = "https://example.com/not-a-provider"
	refusalDetail = "That address does not answer like a model provider. Check it ends in /v1."
)

// connecting plays a bot's two connection calls in front of an instance. It
// records every body by path and answers ok unless the key or password is
// refused; a kept connection shows in the instance's Summary.Setup.
type connecting struct {
	in    *instance
	mu    sync.Mutex
	calls map[string][]map[string]any
	down  bool          // every connection call answers 503
	slow  time.Duration // every call, of any kind, answers after this long
}

func (c *connecting) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	c.mu.Lock()
	down, slow := c.down, c.slow
	c.mu.Unlock()
	select {
	case <-time.After(slow):
	case <-r.Context().Done():
		return
	}
	which, ok := strings.CutPrefix(r.URL.Path, "/fleet/v1/connections/")
	if ok && down {
		http.Error(w, "starting", http.StatusServiceUnavailable)
		return
	}
	if !ok {
		c.in.ServeHTTP(w, r)
		return
	}
	c.in.mu.Lock()
	own := r.Header.Get("Authorization") == "Bearer "+c.in.token
	if !own {
		c.in.badTokens++
	}
	c.in.mu.Unlock()
	if !own {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	var body map[string]any
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "bad body", http.StatusBadRequest)
		return
	}
	c.mu.Lock()
	c.calls[which] = append(c.calls[which], body)
	c.mu.Unlock()

	if body["base_url"] == notAProvider {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "detail": refusalDetail})
		return
	}
	answer := map[string]any{"ok": true, "detail": "Both models answered."}
	if body["key"] == refused || body["password"] == refused {
		answer = map[string]any{"ok": false, "detail": "That key was refused. Check it was copied whole."}
	} else if body["test"] != true {
		c.in.mu.Lock()
		c.in.summary.Setup.Model = c.in.summary.Setup.Model || which == "model"
		c.in.summary.Setup.Sender = c.in.summary.Setup.Sender || which == "mailbox"
		c.in.mu.Unlock()
	}
	_ = json.NewEncoder(w).Encode(answer)
}

func (c *connecting) received(which string) []map[string]any {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.calls[which]
}

// connectingBot gives slot an instance that also answers the connection calls.
func (w *world) connectingBot(slot int) *connecting {
	c := &connecting{in: &instance{token: tokenOf(slot)}, calls: map[string][]map[string]any{}}
	c.in.summary.Slot, c.in.summary.State = slot, "running"
	addr := w.serve(c)
	w.mu.Lock()
	defer w.mu.Unlock()
	w.bots[slot] = c.in
	w.addrs[fmt.Sprintf("bot-%d:7878", slot)] = addr
	return c
}

func TestConnectModelPassesTheBodyAndReturnsTheBotsAnswer(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t)
	bot := w.connectingBot(1)
	w.engine.set("bot-1", "running")
	a := w.started(1)

	got, err := a.ConnectModel(ctx, 1, app.ModelConnection{BaseURL: "https://openrouter.ai/api/v1", Key: knownKey,
		Models: map[string]string{"score": "example/small", "draft": "example/large"}})

	if err != nil || !got.OK || got.Detail != "Both models answered." {
		t.Fatalf("ConnectModel = %+v, %v; want the bot's ok and detail", got, err)
	}
	calls := bot.received("model")
	if len(calls) != 1 {
		t.Fatalf("the bot received %d model calls, want 1", len(calls))
	}
	body := calls[0]
	models, _ := body["models"].(map[string]any)
	if body["base_url"] != "https://openrouter.ai/api/v1" || body["key"] != knownKey || body["test"] != false ||
		models["score"] != "example/small" || models["draft"] != "example/large" {
		t.Errorf("the bot received %v", body)
	}
	if s := slotOf(t, snapshot(t, a), 1); s.Summary == nil || !s.Summary.Setup.Model {
		t.Error("the snapshot does not show the model as connected straight after it was kept")
	}
}

func TestConnectMailboxTestOnlyKeepsNothing(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t)
	bot := w.connectingBot(1)
	w.engine.set("bot-1", "running")
	a := w.started(1)

	got, err := a.ConnectMailbox(ctx, 1, app.MailboxConnection{Way: "gmail", Address: "owner@example.com",
		Password: knownPassword, Test: true})

	if err != nil || !got.OK {
		t.Fatalf("ConnectMailbox = %+v, %v; want ok", got, err)
	}
	if calls := bot.received("mailbox"); len(calls) != 1 || calls[0]["test"] != true || calls[0]["way"] != "gmail" {
		t.Errorf("the bot received %v, want one test call", calls)
	}
	if s := slotOf(t, snapshot(t, a), 1); s.Summary != nil && s.Summary.Setup.Sender {
		t.Error("a test alone shows the mailbox as connected")
	}
}

func TestConnectErrorsNeverCarryTheBody(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t)
	a := w.started(2) // bot 2 is registered but nothing answers it

	_, errModel := a.ConnectModel(ctx, 2, app.ModelConnection{BaseURL: "https://openrouter.ai/api/v1", Key: knownKey})
	_, errMail := a.ConnectMailbox(ctx, 2, app.MailboxConnection{Way: "gmail", Address: "owner@example.com", Password: knownPassword})
	_, errNone := a.ConnectModel(ctx, 4, app.ModelConnection{Key: knownKey})

	for _, err := range []error{errModel, errMail, errNone} {
		if err == nil {
			t.Fatal("a call to a bot that does not answer, or does not exist, did not fail")
		}
		if strings.Contains(err.Error(), knownKey) || strings.Contains(err.Error(), knownPassword) {
			t.Errorf("the error carries a secret: %v", err)
		}
	}
}

// screen serves the fleet's screens over a and posts to them as the owner's
// browser, keeping every answer so a test can scan them.
type screen struct {
	t       *testing.T
	srv     *httptest.Server
	answers []string
}

func newScreen(t *testing.T, w *world, a *app.App) *screen {
	srv := httptest.NewServer(web.New(a, w.clk, web.Keys{}, nil))
	t.Cleanup(srv.Close)
	return &screen{t: t, srv: srv}
}

// post sends form to path and returns the status and where it redirects.
func (s *screen) post(path string, form url.Values) (int, string) {
	s.t.Helper()
	req, err := http.NewRequest(http.MethodPost, s.srv.URL+path, strings.NewReader(form.Encode()))
	if err != nil {
		s.t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Origin", s.srv.URL)
	return s.do(req)
}

func (s *screen) get(path string) string {
	s.t.Helper()
	req, err := http.NewRequest(http.MethodGet, s.srv.URL+path, nil)
	if err != nil {
		s.t.Fatal(err)
	}
	if status, _ := s.do(req); status != http.StatusOK {
		s.t.Fatalf("GET %s: status %d", path, status)
	}
	return s.answers[len(s.answers)-1]
}

func (s *screen) do(req *http.Request) (int, string) {
	s.t.Helper()
	client := *s.srv.Client()
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := client.Do(req)
	if err != nil {
		s.t.Fatalf("%s %s: %v", req.Method, req.URL.Path, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		s.t.Fatal(err)
	}
	var head bytes.Buffer
	_ = resp.Header.Write(&head)
	s.answers = append(s.answers, head.String()+string(body))
	return resp.StatusCode, resp.Header.Get("Location")
}

func jobForm() url.Values {
	return url.Values{
		"start": {"freelancer"}, "name": {"Clients for the studio"}, "goal": {"book_calls"},
		"answer":        {"Brand identities for small clinics.", "Clinic owners.", "Austin, Texas.", "", ""},
		"identity_name": {"Sam Example"}, "business_name": {"Example Studio"},
		"budget": {"$1.00"}, "country": {"US"},
	}
}

func modelForm(key string) url.Values {
	return url.Values{"slot": {"1"}, "provider": {"openrouter"}, "key": {key},
		"model_sort": {"example/small"}, "model_write": {"example/large"}}
}

func mailboxForm(password string) url.Values {
	return url.Values{"slot": {"1"}, "way": {"gmail"}, "address": {"owner@example.com"}, "password": {password}}
}

func TestWelcomeCreatesBotThenConnectsModelAndMailbox(t *testing.T) {
	w := newWorld(t)
	bot := w.connectingBot(1)
	a := w.started()
	s := newScreen(t, w, a)

	if status, to := s.post("/welcome/2", jobForm()); status != http.StatusSeeOther || to != "/welcome?slot=1&step=3" {
		t.Fatalf("describing the job answered %d to %q, want 303 to step 3", status, to)
	}
	if status, to := s.post("/welcome/3", modelForm(knownKey)); status != http.StatusSeeOther || to != "/welcome?slot=1&step=4" {
		t.Fatalf("connecting the model answered %d to %q, want 303 to step 4", status, to)
	}
	if status, to := s.post("/welcome/4", mailboxForm(knownPassword)); status != http.StatusSeeOther || to != "/welcome?slot=1&step=5" {
		t.Fatalf("connecting the mailbox answered %d to %q, want 303 to step 5", status, to)
	}

	model, mailbox := bot.received("model"), bot.received("mailbox")
	if len(model) != 1 || len(mailbox) != 1 {
		t.Fatalf("the bot received %d model and %d mailbox calls, want one of each", len(model), len(mailbox))
	}
	if model[0]["key"] != knownKey || model[0]["base_url"] != "https://openrouter.ai/api/v1" {
		t.Errorf("the model call was %v", model[0])
	}
	if mailbox[0]["password"] != knownPassword || mailbox[0]["address"] != "owner@example.com" {
		t.Errorf("the mailbox call was %v", mailbox[0])
	}
	if len(w.bots[1].configured) != 1 || w.bots[1].configured[0].Name != "Clients for the studio" {
		t.Errorf("the bot was configured %+v, want once with its name", w.bots[1].configured)
	}
	done := s.get("/welcome?slot=1&step=5")
	if !strings.Contains(done, `href="http://127.0.0.1:7801/strategy"`) {
		t.Error("the last step does not link to the bot's Strategy screen")
	}
}

func TestFleetNeverStoresOrLogsSecrets(t *testing.T) {
	var logs bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(prev) })

	w := newWorld(t)
	bot := w.connectingBot(1)
	a := w.started()
	s := newScreen(t, w, a)

	s.post("/welcome/2", jobForm())
	test := modelForm(knownKey)
	test.Set("test", "1")
	s.post("/welcome/3", test)
	s.post("/welcome/3", modelForm(refused))
	s.post("/welcome/3", modelForm(knownKey))
	testMail := mailboxForm(knownPassword)
	testMail.Set("test", "1")
	s.post("/welcome/4", testMail)
	s.post("/welcome/4", mailboxForm(refused))
	s.post("/welcome/4", mailboxForm(knownPassword))
	bot.mu.Lock()
	bot.down = true // the failed calls are logged
	bot.mu.Unlock()
	s.post("/welcome/3", modelForm(knownKey))
	s.post("/welcome/4", mailboxForm(knownPassword))
	for _, path := range []string{"/", "/bots/1", "/welcome?slot=1&step=3", "/welcome?slot=1&step=4", "/welcome?slot=1&step=5"} {
		s.get(path)
	}
	if err := a.Close(); err != nil {
		t.Fatalf("closing the fleet: %v", err)
	}

	secrets := []string{knownKey, knownPassword, strings.ReplaceAll(knownPassword, " ", ""), refused,
		url.QueryEscape(knownKey), url.QueryEscape(knownPassword)}
	scan := func(what, text string) {
		t.Helper()
		for _, secret := range secrets {
			if strings.Contains(text, secret) {
				t.Errorf("%s holds the secret %q", what, secret)
			}
		}
	}
	if logs.Len() == 0 {
		t.Fatal("nothing was logged; the test cannot show what the log would hold")
	}
	scan("the log", logs.String())
	for i, answer := range s.answers {
		scan(fmt.Sprintf("answer %d", i+1), answer)
	}
	files, err := filepath.Glob(filepath.Join(w.dir, "fleet.db*"))
	if err != nil || len(files) == 0 {
		t.Fatalf("finding fleet.db: %v, %v", files, err)
	}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		scan(filepath.Base(f), string(b))
	}
	scan("the events", eventDetails(t, w.dir))
}

// eventDetails is every event's kind and detail, one per line.
func eventDetails(t *testing.T, dir string) string {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(dir, "fleet.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	rows, err := db.Query(`SELECT kind, COALESCE(detail_json, '') FROM events ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out strings.Builder
	n := 0
	for rows.Next() {
		var kind, detail string
		if err := rows.Scan(&kind, &detail); err != nil {
			t.Fatal(err)
		}
		fmt.Fprintln(&out, kind, detail)
		n++
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if n == 0 {
		t.Fatal("no events were recorded; the test cannot show what they would hold")
	}
	return out.String()
}
