package web_test

import (
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/fleetclient"
	"github.com/riyanhossain/clientoutreach/internal/settings"
)

func newBotForm() url.Values {
	return url.Values{
		"name":             {"Clients for the pet clinic"},
		"goal":             {"get_signups"},
		"offer":            {"A mobile vet visit for cats and dogs, same week, from $85."},
		"audience":         {"Pet owners within 20 miles of Austin, Texas."},
		"proof":            {""},
		"never":            {"Never promise emergency care."},
		"identity_name":    {"Sam Rivera"},
		"business_name":    {"Northlane Vets"},
		"business_address": {"1 Example Street, Austin"},
		"booking_url":      {"https://vets.example/book"},
		"budget":           {"$1.50"},
		"country":          {"US", "CA"},
	}
}

func TestNewBotValidationKeepsValues(t *testing.T) {
	h := newHarness(t)
	form := newBotForm()
	form.Set("name", "Pet <clinic>")
	form.Set("budget", "a lot")
	form.Del("country")

	resp := h.post(t, "/bots", form, h.srv.URL)

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200 with the form shown again", resp.StatusCode)
	}
	page := readBody(t, resp)
	for _, want := range []string{
		`value="Pet &lt;clinic&gt;"`,
		`value="a lot"`,
		"A mobile vet visit for cats and dogs, same week, from $85.",
		`value="Northlane Vets"`,
		`value="get_signups" checked`,
		"Choose at least one country.",
		"Write the budget in dollars, such as $1.00.",
	} {
		if !strings.Contains(page, want) {
			t.Errorf("the refused form lacks %q", want)
		}
	}
	if len(h.app.created) != 0 {
		t.Errorf("an invalid form created a bot: %+v", h.app.created)
	}
}

func TestNewBotRefusesAnUnknownCountry(t *testing.T) {
	h := newHarness(t)
	form := newBotForm()
	form["country"] = []string{"US", "XX"}

	page := readBody(t, h.post(t, "/bots", form, h.srv.URL))

	if !strings.Contains(page, "Choose countries from the list.") || len(h.app.created) != 0 {
		t.Errorf("an unknown country was not refused before saving; created %+v", h.app.created)
	}
}

func TestCreateBotRedirectsToItsPage(t *testing.T) {
	h := newHarness(t, live(1, "Accounting firm leads", nil))

	resp := h.post(t, "/bots", newBotForm(), h.srv.URL)

	if resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != "/bots/2?done=create&slot=2" {
		t.Fatalf("answer = %d to %q, want 303 to /bots/2?done=create&slot=2", resp.StatusCode, resp.Header.Get("Location"))
	}
	if len(h.app.created) != 1 {
		t.Fatalf("CreateBot calls = %d, want 1", len(h.app.created))
	}
	got := h.app.created[0]
	wantIdentity := settings.OwnerProfile{Name: "Sam Rivera", BusinessName: "Northlane Vets",
		BusinessAddress: "1 Example Street, Austin", BookingURL: "https://vets.example/book"}
	if got.Name != "Clients for the pet clinic" || got.Goal != fleetclient.Goal("get_signups") ||
		got.BudgetMicros != 1_500_000 || !slices.Equal(got.Countries, []string{"US", "CA"}) ||
		got.Identity.Name != wantIdentity.Name || got.Identity.BusinessName != wantIdentity.BusinessName ||
		got.Identity.BusinessAddress != wantIdentity.BusinessAddress || got.Identity.BookingURL != wantIdentity.BookingURL {
		t.Errorf("CreateBot got %+v", got)
	}
	for _, part := range []string{"What is being offered: A mobile vet visit", "Never say: Never promise emergency care."} {
		if !strings.Contains(got.Brief, part) {
			t.Errorf("the brief lacks %q:\n%s", part, got.Brief)
		}
	}
	if strings.Contains(got.Brief, "Proof you can point to") {
		t.Errorf("the brief has a heading for an empty answer:\n%s", got.Brief)
	}

	if page := h.get(t, "/bots/2?done=create&slot=2"); !strings.Contains(page, "Clients for the pet clinic is created and starting.") {
		t.Error("the new bot's page does not show the result")
	}
}
