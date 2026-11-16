package web_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"math/rand/v2"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/approval"
	"github.com/riyanhossain/clientoutreach/internal/channel/email"
	"github.com/riyanhossain/clientoutreach/internal/channel/email/emailtest"
	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/config"
	"github.com/riyanhossain/clientoutreach/internal/jobs"
	"github.com/riyanhossain/clientoutreach/internal/notify"
	"github.com/riyanhossain/clientoutreach/internal/safety"
	"github.com/riyanhossain/clientoutreach/internal/secrets"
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
	mail       *emailtest.Servers
	provider   *fakeProvider
}

// newConnFixture builds the dashboard over a bot whose version 1 secrets
// file holds file.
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
	g := safety.New(db, st, log, n, clk, safety.WithRand(rand.New(halfway{})))

	mail := emailtest.NewServers(t)
	cfg := mail.Config
	cfg.Address, cfg.Login, cfg.AppPassword = file.EmailAddress, file.EmailLogin, file.EmailAppPassword
	cfg.IMAPAddr, cfg.SMTPAddr = file.IMAPAddr, file.SMTPAddr
	cfg.Clock, cfg.Settings, cfg.Secrets = clk, st, sec
	ch := email.New(cfg)

	srv := httptest.NewServer(web.New(web.Deps{DB: db, Settings: st, Log: log, Jobs: q, Clock: clk,
		Guard: g, Email: ch, Approvals: approval.New(db, st, log, clk),
		FleetToken: fleetToken, BotSlot: 1, Summary: summary.New(db, st, g, clk, file, sec),
		Secrets: sec, SecretsFile: file, Mailbox: ch}).Handler())
	t.Cleanup(srv.Close)
	return connFixture{
		fixture: fixture{db: db, clk: clk, settings: st, log: log, jobs: q, srv: srv},
		secrets: sec, secretsDir: dir, guard: g, mail: mail, provider: newFakeProvider(t),
	}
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

func (f connFixture) mailboxSetting(t *testing.T) settings.Mailbox {
	t.Helper()
	var m settings.Mailbox
	if err := f.settings.Get(t.Context(), "mailbox", &m); err != nil {
		t.Fatalf("reading mailbox: %v", err)
	}
	return m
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

func TestConnectionsPageNeverContainsASecret(t *testing.T) {
	f := newConnFixture(t, fileSecrets("outreach@example.com"))
	f.setSecret(t, "model_key", knownKey)
	f.setSecret(t, "mailbox:outreach@example.com", knownPassword)

	for _, path := range []string{"/settings", "/settings/profile", "/settings/countries", "/settings/connections"} {
		if found := leaks(f.get(t, path)); len(found) > 0 {
			t.Errorf("GET %s shows %v", path, found)
		}
	}
	page := text(f.get(t, "/settings/connections"))
	if !strings.Contains(page, "Set on ") {
		t.Errorf("the key's field does not say it is set:\n%s", page)
	}
	if !strings.Contains(page, "outreach@example.com") {
		t.Errorf("the page does not show the mailbox:\n%s", page)
	}
}

func TestConnectionsPageSaysWhereEachValueComesFrom(t *testing.T) {
	cases := []struct {
		name string
		file config.Secrets
		key  bool // a key is set on screen
		want string
	}{
		{"nothing set", config.Secrets{}, false, "Not set"},
		{"key in the secrets file", config.Secrets{OpenRouterAPIKey: fileKey}, false, "Set in the secrets file"},
		{"key set on screen", config.Secrets{OpenRouterAPIKey: fileKey}, true, "Set on "},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := newConnFixture(t, c.file)
			if c.key {
				f.setSecret(t, "model_key", knownKey)
			}
			if page := text(f.get(t, "/settings/connections")); !strings.Contains(page, c.want) {
				t.Errorf("page does not say %q:\n%s", c.want, page)
			}
		})
	}
}

func TestModelTestReportsEachModelAndHowLongItTook(t *testing.T) {
	f := newConnFixture(t, config.Secrets{OpenRouterAPIKey: fileKey})

	page := text(okBody(t, f.postForm(t, "/settings/connections/model/test", f.modelForm(""))))

	for _, model := range []string{"example/score", "example/draft"} {
		if !strings.Contains(page, model+" answered in 0 ms") {
			t.Errorf("page does not report %s answering:\n%s", model, page)
		}
	}
	auth, models := f.provider.seen()
	if len(models) != 2 || auth[0] != "Bearer "+fileKey {
		t.Errorf("provider saw models %v with %v, want both models with the kept key", models, auth)
	}
	if f.baseURL(t) != "https://openrouter.ai/api/v1" || f.secrets.Has("model_key") {
		t.Error("a test saved something")
	}
}

func TestSaveModelStoresKeyAndAddressThenRedirects(t *testing.T) {
	f := newConnFixture(t, config.Secrets{})

	resp := f.postForm(t, "/settings/connections/model", f.modelForm(knownKey))

	if got := redirectTo(t, resp); got != "/settings/connections" {
		t.Errorf("redirect to %q, want /settings/connections with nothing in the URL", got)
	}
	if v, _ := f.secrets.Get("model_key"); v != knownKey {
		t.Error("the key was not stored")
	}
	if got := f.baseURL(t); got != f.provider.url() {
		t.Errorf("llm_base_url = %q, want %q", got, f.provider.url())
	}
	if auth, _ := f.provider.seen(); len(auth) == 0 || auth[0] != "Bearer "+knownKey {
		t.Errorf("provider saw %v, want the new key tested before saving", auth)
	}
	changed := map[string]bool{}
	for _, a := range f.actions(t) {
		if a.Type == actionlog.SettingsChanged {
			changed[fmt.Sprint(a.Detail["key"])] = true
		}
	}
	if !changed["model_key"] || !changed["llm_base_url"] {
		t.Errorf("settings.changed keys = %v, want model_key and llm_base_url", changed)
	}
	if page := text(f.get(t, "/settings/connections")); !strings.Contains(page, "Set on ") {
		t.Errorf("page after saving does not say the key is set:\n%s", page)
	}
}

func TestLocalProviderIsSavedWithoutAKey(t *testing.T) {
	f := newConnFixture(t, config.Secrets{})

	redirectTo(t, f.postForm(t, "/settings/connections/model", f.modelForm("")))

	if auth, _ := f.provider.seen(); len(auth) != 2 || auth[0] != "" {
		t.Errorf("provider saw %v, want two requests without a key", auth)
	}
	if f.secrets.Has("model_key") || f.baseURL(t) != f.provider.url() {
		t.Error("want the address saved and no key stored")
	}
}

func TestModelFormRefusesAnAddressItCannotUse(t *testing.T) {
	for _, base := range []string{"", "ftp://example.com/v1", "https://user:pass@example.com/v1", "example.com/v1"} {
		f := newConnFixture(t, config.Secrets{})
		form := f.modelForm(knownKey)
		form.Set("base_url", base)

		page := text(okBody(t, f.postForm(t, "/settings/connections/model", form)))

		if !strings.Contains(page, "Enter the provider's address") {
			t.Errorf("base %q: page does not ask for an address:\n%s", base, page)
		}
		if _, models := f.provider.seen(); len(models) != 0 || f.secrets.Has("model_key") {
			t.Errorf("base %q: want no test and nothing stored", base)
		}
	}
}

func TestModelTestNamesWhatWentWrong(t *testing.T) {
	cases := []struct {
		status int
		key    string
		want   string
	}{
		{http.StatusUnauthorized, knownKey, "refused the key"},
		{http.StatusUnauthorized, "", "needs a key"},
		{http.StatusPaymentRequired, knownKey, "no credit"},
		{http.StatusNotFound, knownKey, "does not know this model"},
		{http.StatusBadGateway, knownKey, "HTTP 502"},
	}
	for _, c := range cases {
		t.Run(fmt.Sprint(c.status, c.key != ""), func(t *testing.T) {
			f := newConnFixture(t, config.Secrets{})
			f.provider.refuse(c.status)

			page := text(okBody(t, f.postForm(t, "/settings/connections/model/test", f.modelForm(c.key))))

			if !strings.Contains(page, c.want) {
				t.Errorf("page does not say %q:\n%s", c.want, page)
			}
		})
	}
	t.Run("unreachable", func(t *testing.T) {
		f := newConnFixture(t, config.Secrets{})
		form := f.modelForm(knownKey)
		form.Set("base_url", "http://"+closedAddr(t)+"/v1")

		page := text(okBody(t, f.postForm(t, "/settings/connections/model/test", form)))

		if !strings.Contains(page, "could not reach") {
			t.Errorf("page does not say the provider was unreachable:\n%s", page)
		}
	})
	t.Run("no model chosen", func(t *testing.T) {
		f := newConnFixture(t, config.Secrets{})
		if err := f.settings.Set(t.Context(), "llm_models", map[string]string{}); err != nil {
			t.Fatalf("clearing models: %v", err)
		}

		page := text(okBody(t, f.postForm(t, "/settings/connections/model/test", f.modelForm(knownKey))))

		if !strings.Contains(page, "No model is chosen yet") {
			t.Errorf("page does not ask for a model:\n%s", page)
		}
	})
}

func TestFailedTestSavesNothing(t *testing.T) {
	t.Run("model", func(t *testing.T) {
		f := newConnFixture(t, config.Secrets{})
		f.provider.refuse(http.StatusUnauthorized)

		page := okBody(t, f.postForm(t, "/settings/connections/model", f.modelForm(knownKey)))

		if !strings.Contains(text(page), "refused the key") {
			t.Errorf("page does not say the key was refused:\n%s", text(page))
		}
		if found := leaks(page); len(found) > 0 {
			t.Errorf("page shows %v", found)
		}
		if f.secrets.Has("model_key") || f.baseURL(t) != "https://openrouter.ai/api/v1" || len(f.actions(t)) != 0 {
			t.Error("a failed test saved something")
		}
		if !strings.Contains(page, f.provider.url()) {
			t.Error("the address the owner typed was not kept in the form")
		}
	})
	t.Run("mailbox", func(t *testing.T) {
		f := newConnFixture(t, config.Secrets{})
		f.mail.RejectLogin()

		page := okBody(t, f.postForm(t, "/settings/connections/mailboxes", f.mailboxForm(knownPassword)))

		if !strings.Contains(text(page), "refused the login") {
			t.Errorf("page does not say the login was refused:\n%s", text(page))
		}
		if found := leaks(page); len(found) > 0 {
			t.Errorf("page shows %v", found)
		}
		if f.secrets.Has(secrets.Name("mailbox:"+f.mail.Config.Address)) || f.mailboxSetting(t) != (settings.Mailbox{}) ||
			len(f.actions(t)) != 0 {
			t.Error("a failed test saved something")
		}
		if n := len(f.mail.Sent()); n != 0 {
			t.Errorf("server received %d messages, want 0", n)
		}
	})
}

func TestMailboxTestSendsNoMessage(t *testing.T) {
	f := newConnFixture(t, config.Secrets{})
	form := f.mailboxForm(f.mail.Config.AppPassword)
	form.Set("test", "1")

	page := text(okBody(t, f.postForm(t, "/settings/connections/mailboxes", form)))

	if !strings.Contains(page, "Nothing was sent") {
		t.Errorf("page does not report a passing test:\n%s", page)
	}
	if n := len(f.mail.Sent()); n != 0 {
		t.Errorf("the fake SMTP server received %d messages, want none", n)
	}
	if f.mailboxSetting(t) != (settings.Mailbox{}) || f.secrets.Has(secrets.Name("mailbox:"+f.mail.Config.Address)) {
		t.Error("a test saved something")
	}
}

func TestSaveMailboxStoresPasswordAndMailbox(t *testing.T) {
	f := newConnFixture(t, config.Secrets{})
	c := f.mail.Config

	if got := redirectTo(t, f.postForm(t, "/settings/connections/mailboxes", f.mailboxForm(c.AppPassword))); got != "/settings/connections" {
		t.Errorf("redirect to %q, want /settings/connections", got)
	}

	if v, _ := f.secrets.Get(secrets.Name("mailbox:" + c.Address)); v != c.AppPassword {
		t.Error("the password was not stored under the mailbox's address")
	}
	want := settings.Mailbox{Way: "other", Address: c.Address, Login: c.Login, IMAPAddr: c.IMAPAddr, SMTPAddr: c.SMTPAddr}
	if got := f.mailboxSetting(t); got != want {
		t.Errorf("mailbox = %+v, want %+v", got, want)
	}
	if n := len(f.mail.Sent()); n != 0 {
		t.Errorf("server received %d messages, want 0", n)
	}
	row := text(element(t, f.get(t, "/settings/connections"), "tr", c.Address))
	if !strings.Contains(row, "Another mailbox") {
		t.Errorf("mailbox row = %q, want its way", row)
	}
}

func TestSavedMailboxTestUsesTheKeptPassword(t *testing.T) {
	f := newConnFixture(t, config.Secrets{})
	redirectTo(t, f.postForm(t, "/settings/connections/mailboxes", f.mailboxForm(f.mail.Config.AppPassword)))

	page := text(okBody(t, f.postForm(t, "/settings/connections/mailboxes/1/test", nil)))

	if !strings.Contains(page, "Nothing was sent") {
		t.Errorf("page does not report a passing test:\n%s", page)
	}
	if resp := f.postForm(t, "/settings/connections/mailboxes/2/test", nil); resp.StatusCode != http.StatusNotFound {
		t.Errorf("mailbox 2: status %d, want 404 while a bot has one mailbox", resp.StatusCode)
	}
}

func TestMailboxFormNeedsAPasswordWhenNoneIsKept(t *testing.T) {
	f := newConnFixture(t, config.Secrets{})

	page := text(okBody(t, f.postForm(t, "/settings/connections/mailboxes", f.mailboxForm(""))))

	if !strings.Contains(page, "Enter the password") {
		t.Errorf("page does not ask for the password:\n%s", page)
	}
}

func TestGmailRefusalExplainsAppPasswords(t *testing.T) {
	f := newConnFixture(t, config.Secrets{})
	form := f.mailboxForm(knownPassword)
	form.Set("way", "gmail")
	form.Del("login") // Gmail signs in with the address itself

	page := text(okBody(t, f.postForm(t, "/settings/connections/mailboxes", form)))

	if !strings.Contains(page, "app password") || !strings.Contains(page, "2-Step Verification") {
		t.Errorf("page does not explain app passwords:\n%s", page)
	}
}

func TestOwnMailServerOptionIsShownButNotSelectable(t *testing.T) {
	f := newConnFixture(t, config.Secrets{})
	page := f.get(t, "/settings/connections")

	if !strings.Contains(page, "Your own mail server") {
		t.Fatal("the page does not show the own mail server option")
	}
	at := strings.Index(page, `value="own_server"`)
	if at < 0 {
		t.Fatal("the own mail server option has no input")
	}
	input := page[strings.LastIndex(page[:at], "<input"):]
	input = input[:strings.Index(input, ">")]
	if !strings.Contains(input, "disabled") {
		t.Errorf("the own mail server option is selectable: %s>", input)
	}

	form := f.mailboxForm(f.mail.Config.AppPassword)
	form.Set("way", "own_server")
	body := text(okBody(t, f.postForm(t, "/settings/connections/mailboxes", form)))

	if !strings.Contains(body, "later release") {
		t.Errorf("posting own_server was not refused in plain words:\n%s", body)
	}
	if f.mailboxSetting(t) != (settings.Mailbox{}) {
		t.Error("own_server was saved")
	}
}

func TestConnectionPostsNeedTheDashboardsOrigin(t *testing.T) {
	f := newConnFixture(t, config.Secrets{})
	for _, path := range []string{"/settings/connections/model", "/settings/connections/model/test",
		"/settings/connections/mailboxes", "/settings/connections/mailboxes/1/test"} {
		if resp := f.post(t, path, http.Header{}, ""); resp.StatusCode != http.StatusForbidden {
			t.Errorf("POST %s without the dashboard's origin: status %d, want 403", path, resp.StatusCode)
		}
	}
}

func TestSettingsTabsIncludeConnections(t *testing.T) {
	f := newConnFixture(t, config.Secrets{})
	for _, path := range []string{"/settings", "/settings/profile", "/settings/countries", "/settings/connections"} {
		tabs := element(t, f.get(t, path), "nav", "Settings areas")
		if !strings.Contains(tabs, "Connections") {
			t.Errorf("GET %s: tabs %q lack Connections", path, tabs)
		}
	}
}

func TestSecretsNeverAppearInLogsActionsOrErrors(t *testing.T) {
	var logs bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(prev) })
	f := newConnFixture(t, fileSecrets("outreach@example.com"))
	f.provider.refuse(http.StatusUnauthorized) // and echoes the key it was sent
	f.mail.RejectLogin()

	var answers []string
	keep := func(resp *http.Response) {
		answers = append(answers, readAll(t, resp), resp.Header.Get("Location"))
	}
	keep(f.postForm(t, "/settings/connections/model", f.modelForm(knownKey)))
	keep(f.postForm(t, "/settings/connections/model/test", f.modelForm(knownKey)))
	keep(f.postForm(t, "/settings/connections/model/test", f.modelForm(""))) // the file's key
	keep(f.postForm(t, "/settings/connections/mailboxes", f.mailboxForm(knownPassword)))
	keep(f.postForm(t, "/settings/connections/mailboxes/1/test", nil)) // the file's password
	keep(f.fleetCall(t, http.MethodPost, "/fleet/v1/connections/model", "Bearer "+fleetToken, "",
		`{"base_url":"`+f.provider.url()+`","key":"`+knownKey+`"}`))
	keep(f.fleetCall(t, http.MethodPost, "/fleet/v1/connections/mailbox", "Bearer "+fleetToken, "",
		`{"way":"other","address":"outreach@example.com","login":"owner@example.com","password":"`+knownPassword+
			`","imap_addr":"`+f.mail.Config.IMAPAddr+`","smtp_addr":"`+f.mail.Config.SMTPAddr+`"}`))

	for i, a := range answers {
		if found := leaks(a); len(found) > 0 {
			t.Errorf("answer %d carries %v: %s", i, found, a)
		}
	}
	if found := leaks(logs.String()); len(found) > 0 {
		t.Errorf("logs carry %v:\n%s", found, logs.String())
	}
	for _, a := range f.actions(t) {
		raw, _ := json.Marshal(a)
		if found := leaks(string(raw)); len(found) > 0 {
			t.Errorf("action %s carries %v", raw, found)
		}
	}
	if auth, _ := f.provider.seen(); len(auth) < 3 {
		t.Errorf("provider saw %d calls; the model tests did not run, so the test proves nothing", len(auth))
	}
}

func TestModelTestWithoutAKeyTypedUsesTheKeyKeptOnScreen(t *testing.T) {
	f := newConnFixture(t, config.Secrets{OpenRouterAPIKey: fileKey})
	f.setSecret(t, "model_key", knownKey)

	okBody(t, f.postForm(t, "/settings/connections/model/test", f.modelForm("")))

	if auth, _ := f.provider.seen(); len(auth) == 0 || auth[0] != "Bearer "+knownKey {
		t.Errorf("provider saw %v, want the key kept on screen over the file's", auth)
	}
}

func TestUnreachableMailboxSaysSoWithoutThePassword(t *testing.T) {
	f := newConnFixture(t, config.Secrets{})
	form := f.mailboxForm(knownPassword)
	form.Set("smtp_addr", closedAddr(t))
	form.Set("password", f.mail.Config.AppPassword) // IMAP signs in; SMTP cannot be reached

	page := okBody(t, f.postForm(t, "/settings/connections/mailboxes", form))

	if !strings.Contains(text(page), "Could not connect") || !strings.Contains(text(page), "SMTP") {
		t.Errorf("page does not say the SMTP server could not be reached:\n%s", text(page))
	}
	if strings.Contains(page, f.mail.Config.AppPassword) {
		t.Error("the page carries the password")
	}
}

func TestUnwritableSecretsStoreSavesNothingAndLeaksNothing(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root ignores directory permissions")
	}
	var logs bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })
	f := newConnFixture(t, config.Secrets{})
	if err := os.Chmod(f.secretsDir, 0o500); err != nil {
		t.Fatalf("making the data dir read-only: %v", err)
	}
	t.Cleanup(func() { _ = os.Chmod(f.secretsDir, 0o700) })

	model := f.postForm(t, "/settings/connections/model", f.modelForm(knownKey))
	mailbox := f.postForm(t, "/settings/connections/mailboxes", f.mailboxForm(f.mail.Config.AppPassword))

	for _, resp := range []*http.Response{model, mailbox} {
		if body := readAll(t, resp); resp.StatusCode != http.StatusInternalServerError || len(leaks(body)) > 0 {
			t.Errorf("status %d, body %q; want 500 without a secret", resp.StatusCode, body)
		}
	}
	if found := leaks(logs.String()); len(found) > 0 || strings.Contains(logs.String(), f.mail.Config.AppPassword) {
		t.Errorf("logs carry a secret:\n%s", logs.String())
	}
	if f.baseURL(t) != "https://openrouter.ai/api/v1" || f.mailboxSetting(t) != (settings.Mailbox{}) || len(f.actions(t)) != 0 {
		t.Error("settings changed although the secret could not be stored")
	}
}

func TestMailboxRowShowsItsState(t *testing.T) {
	t.Run("from the secrets file, Gmail", func(t *testing.T) {
		file := fileSecrets("outreach@example.com")
		file.IMAPAddr = "imap.gmail.com:993"
		f := newConnFixture(t, file)

		row := text(element(t, f.get(t, "/settings/connections"), "tr", "outreach@example.com"))

		if !strings.Contains(row, "Gmail") || !strings.Contains(row, "Off") {
			t.Errorf("row = %q, want Gmail, off until turned on under Channels", row)
		}
	})
	t.Run("without its password", func(t *testing.T) {
		f := newConnFixture(t, config.Secrets{})
		m := settings.Mailbox{Way: "other", Address: "outreach@example.com", Login: "outreach@example.com",
			IMAPAddr: "imap.example.com:993", SMTPAddr: "smtp.example.com:587"}
		if err := f.settings.Set(t.Context(), "mailbox", m); err != nil {
			t.Fatalf("setting mailbox: %v", err)
		}

		page := f.get(t, "/settings/connections")

		if row := text(element(t, page, "tr", m.Address)); !strings.Contains(row, "Needs its password") {
			t.Errorf("row = %q, want it to need its password", row)
		}
		if !strings.Contains(text(page), "Nothing is connected yet") {
			t.Errorf("summary counts a mailbox without a password:\n%s", text(page))
		}
	})
	t.Run("stopped", func(t *testing.T) {
		f := newConnFixture(t, fileSecrets("outreach@example.com"))
		if err := f.guard.StopChannel(t.Context(), "email", "bounces"); err != nil {
			t.Fatalf("stopping email: %v", err)
		}

		if row := text(element(t, f.get(t, "/settings/connections"), "tr", "outreach@example.com")); !strings.Contains(row, "Stopped") {
			t.Errorf("row = %q, want stopped", row)
		}
	})
	t.Run("sending", func(t *testing.T) {
		f := newConnFixture(t, fileSecrets("outreach@example.com"))
		if err := f.guard.ResumeChannel(t.Context(), "email"); err != nil {
			t.Fatalf("turning email on: %v", err)
		}

		page := text(f.get(t, "/settings/connections"))

		if row := text(element(t, f.get(t, "/settings/connections"), "tr", "outreach@example.com")); !strings.Contains(row, "Ramping up") &&
			!strings.Contains(row, "Sending") {
			t.Errorf("row = %q, want sending or ramping up", row)
		}
		if !strings.Contains(page, "The model and 1 mailbox are connected") || !strings.Contains(page, "new emails today") {
			t.Errorf("summary = %q, want both connected and today's cap", page)
		}
	})
}

func TestModelPanelSaysWhenTheModelLastAnsweredAndTodaysSpend(t *testing.T) {
	f := newConnFixture(t, config.Secrets{})
	f.addCall(t, t0.Add(-time.Hour), "draft", "example/draft", 140_000)

	page := text(f.get(t, "/settings/connections"))

	if !strings.Contains(page, "Last answered today at 10:42. $0.14 spent today of $1.00.") {
		t.Errorf("model panel does not say when it last answered and what today cost:\n%s", page)
	}
}
