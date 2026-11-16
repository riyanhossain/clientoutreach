package web_test

import (
	"encoding/json"
	"net/http"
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
