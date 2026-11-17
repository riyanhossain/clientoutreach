package web_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/config"
	"github.com/riyanhossain/clientoutreach/internal/secrets"
)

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
	f.keepKeyFor(t)

	page := text(okBody(t, f.postForm(t, "/settings/connections/model/test", f.modelForm(""))))

	for _, model := range []string{"example/score", "example/draft"} {
		if !strings.Contains(page, model+" answered in 0 ms") {
			t.Errorf("page does not report %s answering:\n%s", model, page)
		}
	}
	auth, models := f.provider.seen()
	if len(models) != 2 || auth[0] != "Bearer "+knownKey {
		t.Errorf("provider saw models %v with %v, want both models with the kept key", models, auth)
	}
	if len(f.actions(t)) != 0 {
		t.Error("a test saved something")
	}
}

func TestKeptKeyIsNeverSentToANewAddress(t *testing.T) {
	f := newConnFixture(t, config.Secrets{OpenRouterAPIKey: fileKey})
	f.setSecret(t, "model_key", knownKey) // kept for OpenRouter, the saved address

	okBody(t, f.postForm(t, "/settings/connections/model/test", f.modelForm("")))
	f.connect(t, "/fleet/v1/connections/model", `{"base_url":"`+f.provider.url()+`","test":true}`, http.StatusOK)

	if auth, _ := f.provider.seen(); len(auth) != 4 || strings.Join(auth, "") != "" {
		t.Errorf("the new address was sent %q, want no key at all", auth)
	}
}

func TestSavingANewAddressWithoutAKeyDropsTheKeptKey(t *testing.T) {
	f := newConnFixture(t, config.Secrets{})
	f.setSecret(t, "model_key", knownKey) // kept for OpenRouter

	redirectTo(t, f.postForm(t, "/settings/connections/model", f.modelForm("")))

	if f.secrets.Has("model_key") {
		t.Error("the key kept for OpenRouter would now be sent to the new address")
	}
	if page := text(f.get(t, "/settings/connections")); !strings.Contains(page, "Not set") {
		t.Errorf("the page does not say the key is gone:\n%s", page)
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
		if f.secrets.Has(secrets.Name("mailbox:"+f.mail.Config.Address)) || len(f.mailboxes(t)) != 0 ||
			len(f.actions(t)) != 0 {
			t.Error("a failed test saved something")
		}
		if n := len(f.mail.Sent()); n != 0 {
			t.Errorf("server received %d messages, want 0", n)
		}
	})
}

func TestConnectionPostsNeedTheDashboardsOrigin(t *testing.T) {
	f := newConnFixture(t, config.Secrets{})
	for _, path := range []string{"/settings/connections/model", "/settings/connections/model/test",
		"/settings/connections/mailboxes", "/settings/connections/mailboxes/1/test",
		"/settings/connections/mailboxes/1/remove", "/settings/connections/mailboxes/1/resume",
		"/settings/connections/server", "/settings/connections/domains/example.net/check",
		"/settings/connections/domains/example.net/test", "/settings/connections/domains/example.net/arrived"} {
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

func TestModelTestWithoutAKeyTypedUsesTheKeyKeptOnScreen(t *testing.T) {
	f := newConnFixture(t, config.Secrets{OpenRouterAPIKey: fileKey})
	f.keepKeyFor(t)

	okBody(t, f.postForm(t, "/settings/connections/model/test", f.modelForm("")))

	if auth, _ := f.provider.seen(); len(auth) == 0 || auth[0] != "Bearer "+knownKey {
		t.Errorf("provider saw %v, want the key kept on screen over the file's", auth)
	}
}

func TestModelPanelSaysWhenTheModelLastAnsweredAndTodaysSpend(t *testing.T) {
	f := newConnFixture(t, config.Secrets{})
	f.addCall(t, t0.Add(-time.Hour), "draft", "example/draft", 140_000)

	page := text(f.get(t, "/settings/connections"))

	if !strings.Contains(page, "Last answered today at 10:42. $0.14 spent today of $1.00.") {
		t.Errorf("model panel does not say when it last answered and what today cost:\n%s", page)
	}
}
