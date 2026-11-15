package settings_test

import (
	"reflect"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/settings"
)

func TestProfileMissing(t *testing.T) {
	empty := settings.OwnerProfile{}
	want := []string{"Name", "BusinessName", "BusinessAddress", "Services"}
	if got := empty.Missing(); !reflect.DeepEqual(got, want) {
		t.Errorf("empty profile Missing() = %v, want %v", got, want)
	}

	complete := settings.OwnerProfile{
		Name:            "Example Owner",
		BusinessName:    "Example Studio",
		BusinessAddress: "1 Example Street, Example City",
		Services:        []string{"Websites"},
	}
	if got := complete.Missing(); len(got) != 0 {
		t.Errorf("complete profile Missing() = %v, want none", got)
	}
}

func TestSetProfileThenProfileRoundTrips(t *testing.T) {
	s := newStore(t)
	want := settings.OwnerProfile{
		Name:            "Example Owner",
		BusinessName:    "Example Studio",
		BusinessAddress: "1 Example Street, Example City",
		BookingURL:      "https://example.com/book",
		Services:        []string{"Websites", "Mobile apps"},
		Technologies:    []string{"Go"},
		Portfolio:       []settings.PortfolioItem{{Title: "Shop", URL: "https://example.com/shop", Summary: "A shop."}},
		PriceRanges:     []settings.PriceRange{{Service: "Websites", From: 1000, To: 5000, Currency: "USD"}},
		Availability:    "From next month",
		ToneExamples:    []string{"Hi, I noticed your site."},
	}
	if err := s.SetProfile(t.Context(), want); err != nil {
		t.Fatalf("SetProfile: %v", err)
	}
	got, err := s.Profile(t.Context())
	if err != nil {
		t.Fatalf("Profile: %v", err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Profile = %#v, want %#v", got, want)
	}
}
