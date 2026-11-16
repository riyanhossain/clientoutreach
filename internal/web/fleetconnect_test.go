package web_test

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/config"
	"github.com/riyanhossain/clientoutreach/internal/secrets"
	"github.com/riyanhossain/clientoutreach/internal/settings"
)

type connectAnswer struct {
	OK     bool   `json:"ok"`
	Detail string `json:"detail"`
}

// connect makes a fleet connection call and decodes its answer, failing
// unless the status is want.
func (f connFixture) connect(t *testing.T, path, body string, want int) connectAnswer {
	t.Helper()
	resp := f.fleetCall(t, http.MethodPost, path, "Bearer "+fleetToken, "", body)
	raw := readAll(t, resp)
	if resp.StatusCode != want {
		t.Fatalf("POST %s: status %d, want %d; body %s", path, resp.StatusCode, want, raw)
	}
	var a connectAnswer
	if err := json.Unmarshal([]byte(raw), &a); err != nil {
		t.Fatalf("POST %s: answer %q is not {ok, detail}: %v", path, raw, err)
	}
	return a
}

func (f connFixture) modelBody(key string, test bool) string {
	b, _ := json.Marshal(map[string]any{"base_url": f.provider.url(), "key": key,
		"models": map[string]string{"score": "example/fleet-score"}, "test": test})
	return string(b)
}

func (f connFixture) mailboxBody(password string, test bool) string {
	c := f.mail.Config
	b, _ := json.Marshal(map[string]any{"way": "other", "address": c.Address, "login": c.Login,
		"password": password, "imap_addr": c.IMAPAddr, "smtp_addr": c.SMTPAddr, "test": test})
	return string(b)
}

func TestFleetConnectionCallsStoreAndTest(t *testing.T) {
	f := newConnFixture(t, config.Secrets{})
	c := f.mail.Config

	model := f.connect(t, "/fleet/v1/connections/model", f.modelBody(knownKey, false), http.StatusOK)
	mailbox := f.connect(t, "/fleet/v1/connections/mailbox", f.mailboxBody(c.AppPassword, false), http.StatusOK)

	if !model.OK || !mailbox.OK {
		t.Fatalf("answers = %+v, %+v; want both ok", model, mailbox)
	}
	if v, _ := f.secrets.Get("model_key"); v != knownKey {
		t.Error("the key was not stored")
	}
	if f.baseURL(t) != f.provider.url() {
		t.Error("the provider's address was not saved")
	}
	var models map[string]string
	if err := f.settings.Get(t.Context(), "llm_models", &models); err != nil {
		t.Fatalf("reading models: %v", err)
	}
	if models["score"] != "example/fleet-score" || models["draft"] != "example/draft" {
		t.Errorf("llm_models = %v, want score replaced and draft kept", models)
	}
	auth, tested := f.provider.seen()
	if strings.Join(tested, ",") != "example/draft,example/fleet-score" || auth[0] != "Bearer "+knownKey {
		t.Errorf("provider saw models %v with %v, want every model in use, with the new key", tested, auth)
	}
	if v, _ := f.secrets.Get(secrets.Name("mailbox:" + c.Address)); v != c.AppPassword {
		t.Error("the mailbox password was not stored")
	}
	if got := f.mailboxSetting(t); got.Address != c.Address || got.IMAPAddr != c.IMAPAddr {
		t.Errorf("mailbox = %+v, want the fleet's", got)
	}
	if n := len(f.mail.Sent()); n != 0 {
		t.Errorf("server received %d messages, want 0", n)
	}
}

func TestFleetConnectionWithTestTrueStoresNothing(t *testing.T) {
	f := newConnFixture(t, config.Secrets{})

	model := f.connect(t, "/fleet/v1/connections/model", f.modelBody(knownKey, true), http.StatusOK)
	mailbox := f.connect(t, "/fleet/v1/connections/mailbox", f.mailboxBody(f.mail.Config.AppPassword, true), http.StatusOK)

	if !model.OK || !mailbox.OK {
		t.Fatalf("answers = %+v, %+v; want both tests to pass", model, mailbox)
	}
	if !strings.Contains(model.Detail, "answered") || !strings.Contains(mailbox.Detail, "Nothing was sent") {
		t.Errorf("details = %q, %q; want what the tests found", model.Detail, mailbox.Detail)
	}
	if f.secrets.Has("model_key") || f.secrets.Has(secrets.Name("mailbox:"+f.mail.Config.Address)) {
		t.Error("a test stored a secret")
	}
	if f.baseURL(t) != "https://openrouter.ai/api/v1" || f.mailboxSetting(t) != (settings.Mailbox{}) {
		t.Error("a test saved a setting")
	}
	if len(f.actions(t)) != 0 {
		t.Error("a test recorded a change")
	}
}

func TestFleetConnectionFailedTestStoresNothing(t *testing.T) {
	f := newConnFixture(t, config.Secrets{})
	f.provider.refuse(http.StatusUnauthorized)
	f.mail.RejectLogin()

	model := f.connect(t, "/fleet/v1/connections/model", f.modelBody(knownKey, false), http.StatusOK)
	mailbox := f.connect(t, "/fleet/v1/connections/mailbox", f.mailboxBody(knownPassword, false), http.StatusOK)

	if model.OK || !strings.Contains(model.Detail, "refused the key") {
		t.Errorf("model answer = %+v, want not ok, saying the key was refused", model)
	}
	if mailbox.OK || !strings.Contains(mailbox.Detail, "refused the login") {
		t.Errorf("mailbox answer = %+v, want not ok, saying the login was refused", mailbox)
	}
	if f.secrets.Has("model_key") || f.secrets.Has(secrets.Name("mailbox:"+f.mail.Config.Address)) ||
		f.mailboxSetting(t) != (settings.Mailbox{}) {
		t.Error("a failed test stored something")
	}
}

func TestFleetConnectionRefusesInvalidInput(t *testing.T) {
	f := newConnFixture(t, config.Secrets{})
	c := f.mail.Config
	cases := []struct{ name, path, body string }{
		{"not JSON", "/fleet/v1/connections/model", `{"key":`},
		{"unknown field", "/fleet/v1/connections/model", `{"key":"` + knownKey + `","api_key":"x"}`},
		{"bad address", "/fleet/v1/connections/model", `{"base_url":"ftp://example.com","key":"` + knownKey + `"}`},
		{"unknown task", "/fleet/v1/connections/model", `{"models":{"dance":"example/m"}}`},
		{"blank model", "/fleet/v1/connections/model", `{"models":{"draft":" "}}`},
		{"own mail server", "/fleet/v1/connections/mailbox", `{"way":"own_server","address":"` + c.Address +
			`","password":"` + knownPassword + `","imap_addr":"` + c.IMAPAddr + `","smtp_addr":"` + c.SMTPAddr + `"}`},
		{"no password", "/fleet/v1/connections/mailbox", f.mailboxBody("", false)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			a := f.connect(t, tc.path, tc.body, http.StatusBadRequest)
			if a.OK || a.Detail == "" {
				t.Errorf("answer = %+v, want not ok with a reason", a)
			}
			if found := leaks(a.Detail); len(found) > 0 {
				t.Errorf("detail carries %v", found)
			}
		})
	}
	if _, models := f.provider.seen(); len(models) != 0 {
		t.Errorf("provider saw %v, want no test for invalid input", models)
	}
}

func TestFleetConnectionRoutesNeedToken(t *testing.T) {
	f := newConnFixture(t, config.Secrets{})
	for _, path := range []string{"/fleet/v1/connections/model", "/fleet/v1/connections/mailbox"} {
		resp := f.fleetCall(t, http.MethodPost, path, "Bearer not-the-token", "", f.modelBody(knownKey, true))
		if resp.StatusCode != http.StatusUnauthorized {
			t.Errorf("POST %s with a wrong token: status %d, want 401", path, resp.StatusCode)
		}
	}
	if _, models := f.provider.seen(); len(models) != 0 {
		t.Error("a refused call still ran a test")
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
	keep(f.postForm(t, "/settings/connections/model/test", f.modelForm(""))) // no key goes to a new address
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
