package web_test

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
)

func TestCountriesPageListsEveryCountryByTier(t *testing.T) {
	f := newCountriesFixture(t)

	body := f.get(t, "/settings/countries")

	for _, want := range []string{"Tier 1, start here", "Tier 2, large and non-English", "Tier 3, smaller markets",
		"United States", "Luxembourg", "Iceland", "Cold email is on in 11 of 35 countries.", "official source"} {
		if !strings.Contains(body, want) {
			t.Errorf("countries page lacks %q", want)
		}
	}
	if strings.Index(body, "Luxembourg") > strings.Index(body, "Tier 3, smaller markets") {
		t.Error("a tier 2 country is listed under tier 3")
	}
}

func TestCountryModeChangeRequiresNote(t *testing.T) {
	f := newCountriesFixture(t)

	resp := f.postForm(t, "/settings/countries/DE", url.Values{"mode": {"on"}, "note": {""}})
	body := readBody(t, resp)

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want %d", resp.StatusCode, http.StatusOK)
	}
	if !strings.Contains(body, "needs a note") {
		t.Error("re-rendered page lacks the message asking for a note")
	}
	if !strings.Contains(body, `<option value="on" selected>On</option>`) {
		t.Error("re-rendered page lost the entered mode")
	}
	de, _, err := f.settings.Country(t.Context(), "DE")
	if err != nil {
		t.Fatalf("reading DE: %v", err)
	}
	if de.EmailMode != "off" || !de.VerifiedAt.IsZero() {
		t.Errorf("DE = %s verified %v, want off and never verified", de.EmailMode, de.VerifiedAt)
	}
	if changed := f.settingsChanged(t); len(changed) != 0 {
		t.Errorf("settings.changed actions = %v, want none", changed)
	}
}

func TestCountryModeChangeSetsVerifiedAt(t *testing.T) {
	f := newCountriesFixture(t)

	resp := f.postForm(t, "/settings/countries/GB", url.Values{"mode": {"published_only"}, "note": {"ico.example guidance on business email"}})

	if resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != "/settings/countries" {
		t.Errorf("response = %d to %q, want %d back to /settings/countries", resp.StatusCode, resp.Header.Get("Location"), http.StatusSeeOther)
	}
	gb, _, err := f.settings.Country(t.Context(), "GB")
	if err != nil {
		t.Fatalf("reading GB: %v", err)
	}
	if gb.EmailMode != "published_only" || gb.Note != "ico.example guidance on business email" || gb.VerifiedAt.IsZero() {
		t.Errorf("GB = %+v, want published_only with the note and a verified time", gb)
	}
	changed := f.settingsChanged(t)
	if len(changed) != 1 || changed[0].Detail["key"] != "countries" || changed[0].Detail["code"] != "GB" {
		t.Errorf("settings.changed actions = %v, want one for countries/GB", changed)
	}
}

func TestUnknownCountryIsNotFound(t *testing.T) {
	f := newCountriesFixture(t)

	resp := f.postForm(t, "/settings/countries/ZZ", url.Values{"mode": {"off"}})

	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("status = %d, want %d", resp.StatusCode, http.StatusNotFound)
	}
}

func newCountriesFixture(t *testing.T) fixture {
	t.Helper()
	f := newFixture(t)
	if err := f.settings.SeedCountries(t.Context()); err != nil {
		t.Fatalf("seeding countries: %v", err)
	}
	return f
}
