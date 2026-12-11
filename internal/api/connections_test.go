package api

import (
	"net/http"
	"slices"
	"strings"
	"testing"
)

// modelBody is the model form with the "Other" provider at p.
func modelBody(p *fakeProvider, key string) map[string]any {
	return map[string]any{"provider": "other", "base_url": p.url(), "key": key}
}

func TestEmptyKeyTestUsesKeptKeyOnlyForSavedProvider(t *testing.T) {
	f := newChannelsFixture(t)
	saved, other := f.provider, newFakeProvider(t)
	if res := f.post(f.a, "/connections/model", modelBody(saved, knownKey)); !res.OK {
		t.Fatalf("saving the model: %+v", res)
	}

	other.refuse(http.StatusUnauthorized)
	res := f.post(f.a, "/connections/model/test", modelBody(other, ""))
	if res.OK || !strings.Contains(strings.Join(res.Lines, " "), "needs a key, or refused the kept one") {
		t.Errorf("a test at another address with no key typed = %+v, want it to ask for the key", res)
	}
	for _, auth := range other.seen() {
		if strings.Contains(auth, knownKey) {
			t.Errorf("the kept key went to an address it was not saved for: %q", auth)
		}
	}

	before := len(saved.seen())
	if res := f.post(f.a, "/connections/model/test", modelBody(saved, "")); !res.OK {
		t.Errorf("a test at the saved address with no key typed = %+v, want it to pass", res)
	}
	for _, auth := range saved.seen()[before:] {
		if auth != "Bearer "+knownKey {
			t.Errorf("the saved address got %q, want the kept key", auth)
		}
	}
}

func TestModelTestSaysWhatEachModelAnswered(t *testing.T) {
	f := newChannelsFixture(t)
	res := f.post(f.a, "/connections/model/test", modelBody(f.provider, knownKey))
	if !res.OK || len(res.Lines) != 2 || !strings.HasPrefix(res.Lines[0], "example/draft answered in") {
		t.Errorf("test = %+v, want a line per model in use", res)
	}
	f.provider.refuse(http.StatusPaymentRequired)
	res = f.post(f.a, "/connections/model/test", modelBody(f.provider, knownKey))
	if res.OK || !strings.Contains(res.Lines[0], "no credit left") {
		t.Errorf("test against an account with no credit = %+v", res)
	}
}

func TestFailedModelTestSavesNothing(t *testing.T) {
	f := newChannelsFixture(t)
	f.provider.refuse(http.StatusUnauthorized)
	if res := f.post(f.a, "/connections/model", modelBody(f.provider, knownKey)); res.OK {
		t.Errorf("saving against a refusing provider = %+v, want refused", res)
	}
	var v connectionsView
	f.get(f.a, "/connections", &v)
	if v.Model.Key.Set || v.Model.Provider != "openrouter" {
		t.Errorf("model after a failed save = %+v, want nothing kept", v.Model)
	}
}

func TestSavedModelShowsOnlyWhetherAKeyIsSet(t *testing.T) {
	f := newChannelsFixture(t)
	if res := f.post(f.a, "/connections/model", modelBody(f.provider, knownKey)); !res.OK {
		t.Fatalf("saving the model: %+v", res)
	}
	var v connectionsView
	f.get(f.a, "/connections", &v)
	m := v.Model
	if m.Provider != "other" || m.BaseURL != f.provider.url() || !m.Key.Set || m.Key.UpdatedAt == nil {
		t.Errorf("model = %+v, want the address and a set key", m)
	}
	if v.Summary != "The model is connected. No mailbox yet." {
		t.Errorf("summary = %q", v.Summary)
	}
	if !strings.Contains(m.Note, "$0.00 spent today of") {
		t.Errorf("note = %q, want today's spend", m.Note)
	}
}

func TestNewAddressWithoutAKeyDropsTheKeptKey(t *testing.T) {
	f := newChannelsFixture(t)
	if res := f.post(f.a, "/connections/model", modelBody(f.provider, knownKey)); !res.OK {
		t.Fatalf("saving the model: %+v", res)
	}
	if res := f.post(f.a, "/connections/model", modelBody(newFakeProvider(t), "")); !res.OK {
		t.Fatalf("saving a keyless local provider: %+v", res)
	}
	var v connectionsView
	f.get(f.a, "/connections", &v)
	if v.Model.Key.Set {
		t.Error("the kept key stayed for an address it was not saved for")
	}
}

func TestModelFormRefusesAnAddressItCannotUse(t *testing.T) {
	f := newChannelsFixture(t)
	for _, addr := range []string{"", "ftp://example.com/v1", "https://user:secret@example.com/v1"} {
		res := f.post(f.a, "/connections/model/test", map[string]any{"provider": "other", "base_url": addr})
		if res.OK || !strings.HasPrefix(res.Lines[0], "Enter the provider's address") {
			t.Errorf("address %q = %+v, want refused", addr, res)
		}
	}
	if seen := f.provider.seen(); len(seen) != 0 {
		t.Errorf("the provider was called %d times", len(seen))
	}
}

func TestConnectionsRefuseABodyTheyDoNotTake(t *testing.T) {
	f := newChannelsFixture(t)
	for _, path := range []string{"/connections/model", "/connections/mailboxes", "/connections/server",
		"/connections/publishing"} {
		rec := f.do(http.MethodPost, f.a, path, map[string]any{"no_such_field": 1})
		if rec.Code != http.StatusBadRequest {
			t.Errorf("POST %s with an unknown field = %d, want 400", path, rec.Code)
		}
	}
}

func TestConnectionsListEachNetworkUntested(t *testing.T) {
	f := newChannelsFixture(t)
	var v connectionsView
	f.get(f.a, "/connections", &v)
	var names []string
	for _, n := range v.Publishing.Networks {
		names = append(names, n.Network)
	}
	if !v.Publishing.On || v.Publishing.Key.Set || !slices.Equal(names, []string{"bluesky", "mastodon", "linkedin"}) {
		t.Errorf("publishing = %+v, want on, no key and the three networks", v.Publishing)
	}
}

// The company domain is fixed at install, so the screen only shows it.
func TestConnectionsShowTheCompanyDomain(t *testing.T) {
	f := newChannelsFixture(t)
	var v connectionsView
	f.get(f.a, "/connections", &v)
	if v.CompanyDomain != "company.example" {
		t.Errorf("company_domain = %q, want the install's", v.CompanyDomain)
	}
}
