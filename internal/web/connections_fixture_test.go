package web_test

import (
	"encoding/json"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/approval"
	"github.com/riyanhossain/clientoutreach/internal/channel/email"
	"github.com/riyanhossain/clientoutreach/internal/channel/email/emailtest"
	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/config"
	"github.com/riyanhossain/clientoutreach/internal/jobs"
	"github.com/riyanhossain/clientoutreach/internal/llm"
	"github.com/riyanhossain/clientoutreach/internal/notify"
	"github.com/riyanhossain/clientoutreach/internal/pool"
	"github.com/riyanhossain/clientoutreach/internal/safety"
	"github.com/riyanhossain/clientoutreach/internal/secrets"
	"github.com/riyanhossain/clientoutreach/internal/sequence"
	"github.com/riyanhossain/clientoutreach/internal/settings"
	"github.com/riyanhossain/clientoutreach/internal/store/storetest"
	"github.com/riyanhossain/clientoutreach/internal/summary"
	"github.com/riyanhossain/clientoutreach/internal/web"
)

// Made-up secrets the tests look for in everything the bot shows or writes.
const (
	knownKey      = "sk-or-known-key-5551234"
	knownPassword = "known-mailbox-password-5559876"
	fileKey       = "sk-or-file-key-5550000"
	filePassword  = "file-mailbox-password-5550001"
)

// fakeProvider stands in for a model provider. When it refuses, it echoes
// the key it was sent, as a careless provider might.
type fakeProvider struct {
	srv    *httptest.Server
	mu     sync.Mutex
	status int
	auth   []string
	models []string
}

func newFakeProvider(t *testing.T) *fakeProvider {
	t.Helper()
	p := &fakeProvider{status: http.StatusOK}
	p.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Model string `json:"model"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		auth := r.Header.Get("Authorization")
		p.mu.Lock()
		p.auth, p.models = append(p.auth, auth), append(p.models, body.Model)
		status := p.status
		p.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		if status != http.StatusOK {
			fmt.Fprintf(w, `{"error":{"code":%d,"message":"refused %s"}}`, status, strings.TrimPrefix(auth, "Bearer "))
			return
		}
		_, _ = io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"OK"}}],"usage":{"prompt_tokens":5,"completion_tokens":1}}`)
	}))
	t.Cleanup(p.srv.Close)
	return p
}

func (p *fakeProvider) url() string { return p.srv.URL + "/v1" }

func (p *fakeProvider) refuse(status int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.status = status
}

func (p *fakeProvider) seen() (auth, models []string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]string(nil), p.auth...), append([]string(nil), p.models...)
}

// connFixture is the dashboard with a secrets store, fake mail servers and a
// fake model provider. Models are chosen for scoring and drafting.
type connFixture struct {
	fixture
	secrets    *secrets.Store
	secretsDir string
	guard      *safety.Guard
	pool       *pool.Service
	mail       *emailtest.Servers
	provider   *fakeProvider
}

// newConnFixture builds the dashboard over a bot whose version 1 secrets
// file holds file. As at a bot's start, the pool adopts the file's mailbox.
func newConnFixture(t *testing.T, file config.Secrets) connFixture {
	t.Helper()
	db := storetest.New(t)
	clk := clock.NewFake(t0)
	st := settings.New(db)
	if err := st.SeedCountries(t.Context()); err != nil {
		t.Fatalf("seeding countries: %v", err)
	}
	for key, value := range map[string]any{
		"working_hours": settings.WorkingHours{Timezone: "UTC", StartHour: 9, EndHour: 17, Weekdays: []time.Weekday{1, 2, 3, 4, 5}},
		"llm_models":    map[string]string{"score": "example/score", "draft": "example/draft"},
	} {
		if err := st.Set(t.Context(), key, value); err != nil {
			t.Fatalf("setting %s: %v", key, err)
		}
	}
	dir := t.TempDir()
	sec, err := secrets.Open(dir)
	if err != nil {
		t.Fatalf("opening secrets store: %v", err)
	}
	log := actionlog.New(db, clk)
	q := jobs.New(db, clk, log)
	n := notify.New(db, clk, notify.WithRunner(func(string, ...string) error { return nil }))
	p := pool.New(db, st, log, n, clk)
	if err := p.Adopt(t.Context(), file); err != nil {
		t.Fatalf("adopting the file's mailbox: %v", err)
	}
	g := safety.New(db, st, log, n, clk, safety.WithRand(rand.New(halfway{})), safety.WithPool(p))

	mail := emailtest.NewServers(t)
	cfg := mail.Config
	cfg.Address, cfg.Login, cfg.AppPassword = file.EmailAddress, file.EmailLogin, file.EmailAppPassword
	cfg.IMAPAddr, cfg.SMTPAddr = file.IMAPAddr, file.SMTPAddr
	cfg.Clock, cfg.Settings, cfg.Secrets, cfg.Pool = clk, st, sec, p
	ch := email.New(cfg)
	// The preflight test needs only the guard, the channel and the pool.
	runner := sequence.New(db, st, nil, nil, nil, g, ch, q, n, log, clk, nil, p)

	srv := httptest.NewServer(web.New(web.Deps{DB: db, Settings: st, Log: log, Jobs: q, Clock: clk,
		Guard: g, Email: ch, Approvals: approval.New(db, st, log, clk),
		Summary: summary.New(db, st, g, clk, file, sec),
		Secrets: sec, SecretsFile: file, Mailbox: ch, Pool: p, Sequences: runner,
		Model: llm.NewOpenRouter(file.OpenRouterAPIKey, db, st, clk, log, llm.WithSecrets(sec))}).Handler())
	t.Cleanup(srv.Close)
	return connFixture{
		fixture: fixture{db: db, clk: clk, settings: st, log: log, jobs: q, srv: srv},
		secrets: sec, secretsDir: dir, guard: g, pool: p, mail: mail, provider: newFakeProvider(t),
	}
}

func readAll(t *testing.T, resp *http.Response) string {
	t.Helper()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("reading the answer: %v", err)
	}
	return string(b)
}

// postForm posts form as a browser on the connections page does.
func (f connFixture) postForm(t *testing.T, path string, form url.Values) *http.Response {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, f.srv.URL+path, strings.NewReader(form.Encode()))
	if err != nil {
		t.Fatalf("building POST %s: %v", path, err)
	}
	req.Header = f.sameOrigin("/settings/connections")
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	client := f.srv.Client()
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("POST %s: %v", path, err)
	}
	t.Cleanup(func() { resp.Body.Close() })
	return resp
}

// modelForm is the model panel with the "Other" provider at the fake.
func (f connFixture) modelForm(key string) url.Values {
	return url.Values{"provider": {"other"}, "base_url": {f.provider.url()}, "key": {key}}
}

// mailboxForm is "another mailbox" pointing at the fake servers.
func (f connFixture) mailboxForm(password string) url.Values {
	c := f.mail.Config
	return url.Values{"way": {"other"}, "address": {c.Address}, "login": {c.Login}, "password": {password},
		"imap_addr": {c.IMAPAddr}, "smtp_addr": {c.SMTPAddr}}
}

// mailboxes lists the pool.
func (f connFixture) mailboxes(t *testing.T) []pool.Mailbox {
	t.Helper()
	list, err := f.pool.List(t.Context())
	if err != nil {
		t.Fatalf("listing the pool: %v", err)
	}
	return list
}

// addForm is the add-a-mailbox form for m, a mailbox on the fake servers.
func addForm(way string, m email.Config) url.Values {
	return url.Values{"way": {way}, "address": {m.Address}, "login": {m.Login}, "password": {m.AppPassword},
		"imap_addr": {m.IMAPAddr}, "smtp_addr": {m.SMTPAddr}}
}

// setMailServer saves the owner's mail server, which own_server mailboxes need.
func (f connFixture) setMailServer(t *testing.T) {
	t.Helper()
	if err := f.settings.Set(t.Context(), "mail_server", settings.MailServer{Host: "mail.example.net", IPv4: "203.0.113.25"}); err != nil {
		t.Fatalf("setting the mail server: %v", err)
	}
}

func (f connFixture) baseURL(t *testing.T) string {
	t.Helper()
	var base string
	if err := f.settings.Get(t.Context(), "llm_base_url", &base); err != nil {
		t.Fatalf("reading llm_base_url: %v", err)
	}
	return base
}

func (f connFixture) actions(t *testing.T) []actionlog.Entry {
	t.Helper()
	entries, err := f.log.List(t.Context(), actionlog.Filter{})
	if err != nil {
		t.Fatalf("listing actions: %v", err)
	}
	return entries
}

func (f connFixture) setSecret(t *testing.T, name secrets.Name, value string) {
	t.Helper()
	if err := f.secrets.Set(name, value); err != nil {
		t.Fatalf("setting %s: %v", name, err)
	}
}

// leaks returns which of the known secrets, in full or by their second half,
// appear in s.
func leaks(s string) []string {
	var found []string
	for _, secret := range []string{knownKey, knownPassword, fileKey, filePassword} {
		if strings.Contains(s, secret) || strings.Contains(s, secret[len(secret)/2:]) {
			found = append(found, secret)
		}
	}
	return found
}

// fileSecrets is a version 1 secrets file for mailAddress.
func fileSecrets(mailAddress string) config.Secrets {
	return config.Secrets{OpenRouterAPIKey: fileKey, EmailAddress: mailAddress, EmailLogin: mailAddress,
		EmailAppPassword: filePassword, IMAPAddr: "imap.example.com:993", SMTPAddr: "smtp.example.com:587"}
}

// hangUp listens on loopback, closes every connection at once and counts
// them, to prove nothing connected.
func hangUp(t *testing.T) (addr string, connections func() int64) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	var n atomic.Int64
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			n.Add(1)
			_ = conn.Close()
		}
	}()
	return ln.Addr().String(), n.Load
}

// closedAddr returns a loopback address nothing listens on.
func closedAddr(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	addr := ln.Addr().String()
	if err := ln.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	return addr
}

// keepKeyFor saves the provider at the fake's address with knownKey, as a
// passing save would.
func (f connFixture) keepKeyFor(t *testing.T) {
	t.Helper()
	f.setSecret(t, "model_key", knownKey)
	if err := f.settings.Set(t.Context(), "llm_base_url", f.provider.url()); err != nil {
		t.Fatalf("setting llm_base_url: %v", err)
	}
}
