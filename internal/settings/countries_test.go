package settings_test

import (
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/settings"
	"github.com/riyanhossain/clientoutreach/internal/store"
	"github.com/riyanhossain/clientoutreach/internal/store/storetest"
)

func seededStore(t *testing.T) *settings.Store {
	t.Helper()
	s := newStore(t)
	if err := s.SeedCountries(t.Context()); err != nil {
		t.Fatalf("SeedCountries: %v", err)
	}
	return s
}

func TestSeedCountriesInsertsThirtyFive(t *testing.T) {
	type tierMode struct {
		tier int
		mode settings.EmailMode
	}
	want := map[string]tierMode{"US": {1, "on"}, "IE": {1, "on"}}
	for _, c := range []string{"CA", "AU", "NZ"} {
		want[c] = tierMode{1, "published_only"}
	}
	for _, c := range []string{"GB", "SE", "NO", "FI"} {
		want[c] = tierMode{1, "companies_only"}
	}
	for _, c := range []string{"NL", "DK", "CH"} {
		want[c] = tierMode{1, "off"}
	}
	want["FR"] = tierMode{2, "companies_only"}
	for _, c := range []string{"DE", "IT", "ES", "BE", "AT", "PL", "PT", "LU"} {
		want[c] = tierMode{2, "off"}
	}
	want["HR"] = tierMode{3, "companies_only"}
	for _, c := range []string{"CZ", "RO", "GR", "HU", "SK", "BG", "SI", "LT", "LV", "EE", "CY", "MT", "IS"} {
		want[c] = tierMode{3, "off"}
	}

	got, err := seededStore(t).Countries(t.Context())
	if err != nil {
		t.Fatalf("Countries: %v", err)
	}
	if len(got) != 35 {
		t.Fatalf("Countries returned %d rows, want 35", len(got))
	}
	for _, c := range got {
		w, ok := want[c.Code]
		if !ok {
			t.Errorf("unexpected country %q", c.Code)
			continue
		}
		if c.Tier != w.tier || c.EmailMode != w.mode {
			t.Errorf("%s: tier %d mode %q, want tier %d mode %q", c.Code, c.Tier, c.EmailMode, w.tier, w.mode)
		}
		if c.Name == "" {
			t.Errorf("%s has no name", c.Code)
		}
		if !c.VerifiedAt.IsZero() {
			t.Errorf("%s: VerifiedAt = %v, want unset", c.Code, c.VerifiedAt)
		}
	}
}

func TestCountriesOrderedByTierThenName(t *testing.T) {
	got, err := seededStore(t).Countries(t.Context())
	if err != nil {
		t.Fatalf("Countries: %v", err)
	}
	for i := 1; i < len(got); i++ {
		a, b := got[i-1], got[i]
		if a.Tier > b.Tier || (a.Tier == b.Tier && a.Name > b.Name) {
			t.Errorf("%s (tier %d) is listed before %s (tier %d)", a.Name, a.Tier, b.Name, b.Tier)
		}
	}
}

func TestCountryReportsUnknownCode(t *testing.T) {
	s := seededStore(t)
	if _, ok, err := s.Country(t.Context(), "ZZ"); err != nil || ok {
		t.Errorf("Country(ZZ) = ok %v, err %v; want not found and no error", ok, err)
	}
	c, ok, err := s.Country(t.Context(), "US")
	if err != nil || !ok {
		t.Fatalf("Country(US) = ok %v, err %v", ok, err)
	}
	if c.Name != "United States" || c.Tier != 1 || c.EmailMode != "on" {
		t.Errorf("Country(US) = %#v", c)
	}
}

func TestSeedCountriesKeepsOwnerChanges(t *testing.T) {
	s := seededStore(t)
	if err := s.SetCountryEmailMode(t.Context(), "IE", "on", "checked"); err != nil {
		t.Fatalf("SetCountryEmailMode: %v", err)
	}
	if err := s.SeedCountries(t.Context()); err != nil {
		t.Fatalf("second SeedCountries: %v", err)
	}
	c, _, err := s.Country(t.Context(), "IE")
	if err != nil {
		t.Fatalf("Country: %v", err)
	}
	if c.EmailMode != "on" || c.Note != "checked" {
		t.Errorf("IE after reseed: mode %q note %q, want on and checked", c.EmailMode, c.Note)
	}
}

func TestSetCountryEmailModeRequiresNoteWhenLeavingOff(t *testing.T) {
	s := seededStore(t)
	if err := s.SetCountryEmailMode(t.Context(), "DE", "companies_only", ""); err == nil {
		t.Fatal("leaving off without a note returned no error")
	}
	c, _, err := s.Country(t.Context(), "DE")
	if err != nil {
		t.Fatalf("Country: %v", err)
	}
	if c.EmailMode != "off" {
		t.Errorf("DE mode = %q after a rejected change, want off", c.EmailMode)
	}
}

func TestSetCountryEmailModeRecordsNoteAndVerifiedAt(t *testing.T) {
	s := seededStore(t)
	before := time.Now().Add(-time.Second)
	if err := s.SetCountryEmailMode(t.Context(), "DE", "off", ""); err != nil {
		t.Fatalf("setting off without a note: %v", err)
	}
	if err := s.SetCountryEmailMode(t.Context(), "NL", "companies_only", "checked the regulator's guidance"); err != nil {
		t.Fatalf("SetCountryEmailMode: %v", err)
	}
	c, _, err := s.Country(t.Context(), "NL")
	if err != nil {
		t.Fatalf("Country: %v", err)
	}
	if c.EmailMode != "companies_only" || c.Note != "checked the regulator's guidance" {
		t.Errorf("NL = mode %q note %q", c.EmailMode, c.Note)
	}
	if c.VerifiedAt.Before(before) || c.VerifiedAt.After(time.Now().Add(time.Second)) {
		t.Errorf("NL VerifiedAt = %v, want about now", c.VerifiedAt)
	}
}

func TestSetCountryEmailModeRejectsUnknownCodeOrMode(t *testing.T) {
	s := seededStore(t)
	if err := s.SetCountryEmailMode(t.Context(), "ZZ", "off", ""); err == nil {
		t.Error("unknown code returned no error")
	}
	if err := s.SetCountryEmailMode(t.Context(), "US", "sometimes", "note"); err == nil {
		t.Error("unknown mode returned no error")
	}
}

func TestWithTxSetCountryEmailModeRollsBackWithTransaction(t *testing.T) {
	db := storetest.New(t)
	s := settings.New(db)
	if err := s.SeedCountries(t.Context()); err != nil {
		t.Fatalf("SeedCountries: %v", err)
	}

	err := store.InTx(t.Context(), db, func(tx *sql.Tx) error {
		if err := s.WithTx(tx).SetCountryEmailMode(t.Context(), "DE", "on", "checked"); err != nil {
			return err
		}
		return errRollback
	})

	if !errors.Is(err, errRollback) {
		t.Fatalf("InTx = %v, want errRollback", err)
	}
	c, _, err := s.Country(t.Context(), "DE")
	if err != nil {
		t.Fatalf("Country: %v", err)
	}
	if c.EmailMode != "off" || c.Note != "" || !c.VerifiedAt.IsZero() {
		t.Errorf("DE after rollback = mode %q note %q verified %v, want off, no note, unset", c.EmailMode, c.Note, c.VerifiedAt)
	}
}

// SeedCountries opens its own transaction on a Store from New, so on a Store
// from WithTx it must join the caller's instead of waiting for the pool's one
// connection, which the caller's transaction holds.
func TestWithTxSeedCountriesRollsBackWithTransaction(t *testing.T) {
	db := storetest.New(t)
	s := settings.New(db)

	err := store.InTx(t.Context(), db, func(tx *sql.Tx) error {
		if err := s.WithTx(tx).SeedCountries(t.Context()); err != nil {
			return err
		}
		return errRollback
	})

	if !errors.Is(err, errRollback) {
		t.Fatalf("InTx = %v, want errRollback", err)
	}
	got, err := s.Countries(t.Context())
	if err != nil {
		t.Fatalf("Countries: %v", err)
	}
	if len(got) != 0 {
		t.Errorf("Countries returned %d rows after rollback, want 0", len(got))
	}
}
