package web_test

import (
	"encoding/json"
	"net/http"
	"net/url"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/settings"
)

func TestProfileSaveRoundTrip(t *testing.T) {
	f := newFixture(t)
	want := settings.OwnerProfile{
		Name: "Sam Example", BusinessName: "Example Studio", BusinessAddress: "1 Example Street, Springfield",
		BookingURL: "studio.example/call", Availability: "Two projects a month",
		Services:     []string{"Website rebuilds", "Speed fixes"},
		Technologies: []string{"Go", "React Native"},
		Portfolio: []settings.PortfolioItem{
			{Title: "Dental booking rebuild", URL: "studio.example/work/dental", Summary: "Online booking"},
			{Title: "Plumber site", URL: "studio.example/work/plumber", Summary: "New site in 9 days"},
		},
		PriceRanges: []settings.PriceRange{
			{Service: "Website rebuild", From: 1500, To: 4000, Currency: "USD"},
			{Service: "Phone layout fix", From: 400, To: 900, Currency: "USD"},
		},
		ToneExamples: []string{"Hi Ana, I noticed your booking page…", "Thanks for getting back to me."},
	}

	resp := f.postForm(t, "/settings/profile", profileForm(want))

	if resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != "/settings/profile" {
		t.Fatalf("response = %d to %q, want %d back to /settings/profile", resp.StatusCode, resp.Header.Get("Location"), http.StatusSeeOther)
	}
	got, err := f.settings.Profile(t.Context())
	if err != nil {
		t.Fatalf("reading profile: %v", err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("saved profile = %+v\nwant %+v", got, want)
	}
	body := f.get(t, "/settings/profile")
	for _, v := range []string{`value="Speed fixes"`, `value="React Native"`, `value="studio.example/work/plumber"`, `value="900"`, "Thanks for getting back to me."} {
		if !strings.Contains(body, v) {
			t.Errorf("reloaded profile page lacks %q", v)
		}
	}
}

func TestProfileActionDoesNotContainProfileContents(t *testing.T) {
	f := newFixture(t)
	p := settings.OwnerProfile{Name: "Sam Example", BusinessName: "Example Studio", Services: []string{"Speed fixes"}}

	f.postForm(t, "/settings/profile", profileForm(p))

	changed := f.settingsChanged(t)
	if len(changed) != 1 {
		t.Fatalf("got %d settings.changed actions, want 1", len(changed))
	}
	if d := changed[0].Detail; !reflect.DeepEqual(d, map[string]any{"key": "owner_profile"}) {
		t.Errorf("detail = %v, want only the key", d)
	}
	raw, err := json.Marshal(changed[0])
	if err != nil {
		t.Fatalf("encoding action: %v", err)
	}
	for _, secret := range []string{"Sam Example", "Example Studio", "Speed fixes"} {
		if strings.Contains(string(raw), secret) {
			t.Errorf("action %s contains profile text %q", raw, secret)
		}
	}
}

func TestProfileTextIsEscaped(t *testing.T) {
	f := newFixture(t)
	if err := f.settings.SetProfile(t.Context(), settings.OwnerProfile{Services: []string{"<b>x</b>"}}); err != nil {
		t.Fatalf("setting profile: %v", err)
	}

	body := f.get(t, "/settings/profile")

	if strings.Contains(body, "<b>x</b>") {
		t.Error("service name is rendered as HTML")
	}
	if !strings.Contains(body, "&lt;b&gt;x&lt;/b&gt;") {
		t.Error("escaped service name is missing from the page")
	}
}

func TestProfileShowsMissingFieldsChecklist(t *testing.T) {
	f := newFixture(t)
	if err := f.settings.SetProfile(t.Context(), settings.OwnerProfile{Name: "Sam Example", Services: []string{"Speed fixes"}}); err != nil {
		t.Fatalf("setting profile: %v", err)
	}

	body := f.get(t, "/settings/profile")

	for _, want := range []string{"Business name", "Business address"} {
		if !strings.Contains(body, `<li>`+want+`</li>`) {
			t.Errorf("checklist lacks %q", want)
		}
	}
	if strings.Contains(body, "<li>Your name</li>") {
		t.Error("checklist lists the name, which is filled in")
	}
}

func TestProfileWithBadPriceReRendersWithMessage(t *testing.T) {
	f := newFixture(t)
	form := profileForm(settings.OwnerProfile{Name: "Sam Example"})
	form.Set("price_service", "Website rebuild")
	form.Set("price_from", "cheap")
	form.Set("price_to", "4000")
	form.Set("price_currency", "USD")

	resp := f.postForm(t, "/settings/profile", form)
	body := readBody(t, resp)

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want %d", resp.StatusCode, http.StatusOK)
	}
	if !strings.Contains(body, "Enter whole numbers for From and To.") || !strings.Contains(body, `value="cheap"`) {
		t.Error("re-rendered form lacks the message or the entered value")
	}
	if changed := f.settingsChanged(t); len(changed) != 0 {
		t.Errorf("settings.changed actions = %v, want none", changed)
	}
}

// profileForm is the profile form as the browser submits it for p, with the
// blank row the page offers at the end of each repeatable list.
func profileForm(p settings.OwnerProfile) url.Values {
	form := url.Values{
		"name":             {p.Name},
		"business_name":    {p.BusinessName},
		"business_address": {p.BusinessAddress},
		"booking_url":      {p.BookingURL},
		"availability":     {p.Availability},
		"service":          append(append([]string{}, p.Services...), ""),
		"technology":       append(append([]string{}, p.Technologies...), ""),
		"tone":             append(append([]string{}, p.ToneExamples...), ""),
	}
	for _, it := range append(p.Portfolio, settings.PortfolioItem{}) {
		form.Add("portfolio_title", it.Title)
		form.Add("portfolio_url", it.URL)
		form.Add("portfolio_summary", it.Summary)
	}
	for _, pr := range p.PriceRanges {
		form.Add("price_service", pr.Service)
		form.Add("price_from", strconv.Itoa(pr.From))
		form.Add("price_to", strconv.Itoa(pr.To))
		form.Add("price_currency", pr.Currency)
	}
	for _, k := range []string{"price_service", "price_from", "price_to", "price_currency"} {
		form.Add(k, "")
	}
	return form
}
