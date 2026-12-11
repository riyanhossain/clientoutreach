package leads_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/leads"
)

func TestIsUnattendedKeepsCompanyAddressesAndDropsMachinesDesksAndPlaceholders(t *testing.T) {
	tests := []struct {
		address string
		want    bool
	}{
		{"info@shop.example", false},
		{"contact@shop.example", false},
		{"hello@shop.example", false},
		{"office@shop.example", false},
		{"sales@shop.example", false},
		{"admin@shop.example", false},
		{"support@shop.example", false},
		{"enquiries@shop.example", false},
		{"team@shop.example", false},
		{"jobson@shop.example", false},
		{"jane@example.com", false},
		{"", false},

		{"noreply@shop.example", true},
		{"no-reply@shop.example", true},
		{"Do-Not-Reply@Shop.Example", true},
		{"mailer-daemon@shop.example", true},
		{"postmaster@shop.example", true},
		{"abuse@shop.example", true},
		{"jobs@shop.example", true},
		{"jobs+2026@shop.example", true},
		{"privacy@shop.example", true},
		{"hr@shop.example", true},
		{"webmaster@shop.example", true},
		{"yourname@gmail.com", true},
		{"john.doe@gmail.com", true},
	}
	for _, tt := range tests {
		if got := leads.IsUnattended(tt.address); got != tt.want {
			t.Errorf("IsUnattended(%q) = %v, want %v", tt.address, got, tt.want)
		}
	}
}

func TestUpsertKeepsTheLeadWithoutItsUnattendedAddress(t *testing.T) {
	e := newEnv(t)
	noreply, info := email("noreply@shop.example"), email("info@shop.example")
	noreply.Published, info.Published = true, true

	l, created := e.upsert(t, business("Example Shop", "https://shop.example", "osm:node/1", noreply, info))

	if !created {
		t.Fatal("Upsert did not create the lead")
	}
	ids := e.identities(t, l.ID)
	if len(ids) != 1 || ids[0].Normalized != "info@shop.example" {
		t.Errorf("identities = %+v, want only info@shop.example", ids)
	}
}

func TestUpsertRefusesAnUnattendedAddressTheOwnerTyped(t *testing.T) {
	e := newEnv(t)

	_, _, err := e.svc.Upsert(t.Context(), business("Example Shop", "https://shop.example", "jobs@shop.example",
		email("jobs@shop.example")))

	if inner := errors.Unwrap(err); inner == nil || !strings.HasPrefix(inner.Error(), "email") {
		t.Errorf("Upsert error = %v, want one whose cause starts with \"email\"", err)
	}
	if n := e.count(t, "leads"); n != 0 {
		t.Errorf("%d leads stored, want none", n)
	}
}

func TestUpsertStillAcceptsExampleDotComAddresses(t *testing.T) {
	e := newEnv(t)

	l, _ := e.upsert(t, business("Example Dental", "https://example.com", "info@example.com", email("info@example.com")))

	if ids := e.identities(t, l.ID); len(ids) != 1 || ids[0].Normalized != "info@example.com" {
		t.Errorf("identities = %+v, want info@example.com", ids)
	}
}

func TestAddIdentityIgnoresAPublishedUnattendedAddress(t *testing.T) {
	e := newEnv(t)
	l, _ := e.upsert(t, business("Example Shop", "https://shop.example", "osm:node/1"))
	privacy := email("privacy@shop.example")
	privacy.LeadID, privacy.Published = l.ID, true

	if err := e.svc.AddIdentity(t.Context(), privacy); err != nil {
		t.Fatalf("AddIdentity: %v", err)
	}
	if ids := e.identities(t, l.ID); len(ids) != 0 {
		t.Errorf("identities = %+v, want none", ids)
	}
}

func TestImportCSVSaysWhichAddressItDropped(t *testing.T) {
	e := newEnv(t)
	in := "name,website,email\n" +
		"Example Shop,https://shop.example,info@shop.example\n" + // line 2: kept
		"Example Bakery,https://bakery.example,NoReply@Bakery.example\n" + // line 3: imported without its address
		"Example Studio,,jobs@studio.example\n" // line 4: nothing left to import

	got, err := e.svc.ImportCSV(t.Context(), strings.NewReader(in))
	if err != nil {
		t.Fatalf("ImportCSV: %v", err)
	}

	if got.Created != 2 || got.Skipped != 1 || len(got.Errors) != 2 {
		t.Fatalf("ImportCSV = %+v, want 2 created, 1 skipped, 2 row messages", got)
	}
	dropped := got.Errors[0]
	if dropped.Line != 3 || !strings.Contains(dropped.Message, "noreply@bakery.example") {
		t.Errorf("row message = %+v, want line 3 naming noreply@bakery.example", dropped)
	}
	if skipped := got.Errors[1]; skipped.Line != 4 || !strings.Contains(skipped.Message, "jobs@studio.example") {
		t.Errorf("row message = %+v, want line 4 naming jobs@studio.example", skipped)
	}
	bakery, err := e.svc.List(t.Context(), leads.Filter{Query: "bakery"})
	if err != nil || len(bakery) != 1 || bakery[0].SourceRef != "bakery.example" {
		t.Fatalf("bakery = %+v, %v; want one lead known by its website", bakery, err)
	}
	if ids := e.identities(t, bakery[0].ID); len(ids) != 0 {
		t.Errorf("bakery identities = %+v, want none", ids)
	}
}

func TestNormalizeEmailRefusesWhatAMailServerWould(t *testing.T) {
	tests := []struct{ name, in string }{
		{"local part over 64 characters", strings.Repeat("a", 65) + "@shop.example"},
		{"two dots in a row", "jane..doe@shop.example"},
		{"leading dot", ".jane@shop.example"},
		{"trailing dot", "jane.@shop.example"},
		{"comma", "jane,doe@shop.example"},
		{"quote", `"jane"@shop.example`},
		{"bracket", "jane(doe)@shop.example"},
		{"backslash", `jane\doe@shop.example`},
		{"non-ASCII", "jäne@shop.example"},
	}
	for _, tt := range tests {
		if got := leads.NormalizeEmail(tt.in); got != "" {
			t.Errorf("%s: NormalizeEmail(%q) = %q, want \"\"", tt.name, tt.in, got)
		}
	}
	for _, ok := range []string{strings.Repeat("a", 64) + "@shop.example", "o'brien+news@shop.example",
		"a.b!#$%&*/=?^_{|}~-@shop.example"} {
		if got := leads.NormalizeEmail(ok); got != ok {
			t.Errorf("NormalizeEmail(%q) = %q, want it kept", ok, got)
		}
	}
}
