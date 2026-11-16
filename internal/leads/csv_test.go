package leads_test

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/leads"
)

func TestImportCSVSkipsBadRowsAndReportsLines(t *testing.T) {
	e := newEnv(t)
	// Columns in a different order and case from the documented list, plus one
	// the import does not use.
	in := strings.Join([]string{
		"Email,Notes,NAME,website,country,city,segment",
		"info@example.com,,Example Dental,https://example.com,us,Austin,A", // line 2: created
		"hello@bread.example,,,https://bread.example,GB,,A",                // line 3: no name
		"not-an-address,,Bad Email,,,,",                                    // line 4: bad email
		",,Nowhere Ltd,,,,",                                                // line 5: no email or website
		",,Bad Country,https://shop.example,USA,,",                         // line 6: bad country
		`,,"Bare "quote,https://q.example,,,`,                              // line 7: unparsable
		",,Too Few Fields",                                                 // line 8: wrong field count
		",,Example Dental Clinic,http://www.example.com/contact,,,",        // line 9: merged by domain
		",,Jane's Studio,www.studio.example,,,B",                           // line 10: created
		"",
	}, "\n")

	got, err := e.svc.ImportCSV(t.Context(), strings.NewReader(in))
	if err != nil {
		t.Fatalf("ImportCSV: %v", err)
	}

	if got.Created != 2 || got.Merged != 1 || got.Skipped != 6 {
		t.Errorf("created %d merged %d skipped %d, want 2, 1, 6", got.Created, got.Merged, got.Skipped)
	}
	var lines []int
	for _, re := range got.Errors {
		lines = append(lines, re.Line)
		if re.Message == "" {
			t.Errorf("line %d has no message", re.Line)
		}
	}
	if want := []int{3, 4, 5, 6, 7, 8}; !reflect.DeepEqual(lines, want) {
		t.Errorf("error lines = %v, want %v (errors %+v)", lines, want, got.Errors)
	}
	l, ok, err := e.svc.FindByIdentity(t.Context(), "email", "info@example.com")
	if err != nil || !ok {
		t.Fatalf("imported lead not found by its address: %v", err)
	}
	if l.Source != "csv" || l.SourceRef != "info@example.com" || l.Kind != "business" || l.Country != "US" {
		t.Errorf("imported lead = %+v", l)
	}
	studio, err := e.svc.List(t.Context(), leads.Filter{Query: "studio"})
	if err != nil || len(studio) != 1 || studio[0].SourceRef != "studio.example" {
		t.Errorf("lead without email = %+v, %v; want source_ref studio.example", studio, err)
	}
}

func TestImportCSVRejectsMissingNameColumn(t *testing.T) {
	tests := map[string]string{
		"no name column": "email,website\ninfo@example.com,https://example.com\n",
		"empty file":     "",
	}
	for name, in := range tests {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)

			if _, err := e.svc.ImportCSV(t.Context(), strings.NewReader(in)); err == nil {
				t.Error("ImportCSV accepted a file without a name column")
			}
			if n := e.count(t, "leads"); n != 0 {
				t.Errorf("%d leads imported, want 0", n)
			}
		})
	}
}

func TestImportCSVAcceptsByteOrderMark(t *testing.T) {
	e := newEnv(t)

	got, err := e.svc.ImportCSV(t.Context(), strings.NewReader("\ufeffname,website\nExample,https://example.com\n"))

	if err != nil || got.Created != 1 {
		t.Errorf("ImportCSV = %+v, %v; want one created", got, err)
	}
}

func TestImportCSVRejectsMoreThanTenThousandRows(t *testing.T) {
	e := newEnv(t)
	var b strings.Builder
	b.WriteString("name,website\n")
	for i := range 10001 {
		fmt.Fprintf(&b, "Lead %d,https://lead%d.example\n", i, i)
	}

	if _, err := e.svc.ImportCSV(t.Context(), strings.NewReader(b.String())); err == nil {
		t.Error("ImportCSV accepted 10,001 rows")
	}
	if n := e.count(t, "leads"); n != 0 {
		t.Errorf("%d leads imported, want none from a refused file", n)
	}
}

func TestImportCSVSharedPlatformRowsStaySeparate(t *testing.T) {
	e := newEnv(t)
	in := "name,website\n" +
		"Joe's Pizza,https://www.Facebook.com/JoesPizza/?ref=bookmarks\n" +
		"Ann's Bakery,facebook.com/annsbakery\n" +
		"Joe's Pizza Again,http://facebook.com/joespizza#about\n"

	got, err := e.svc.ImportCSV(t.Context(), strings.NewReader(in))
	if err != nil {
		t.Fatalf("ImportCSV: %v", err)
	}

	if got.Created != 2 || got.Merged != 1 || got.Skipped != 0 {
		t.Errorf("created %d merged %d skipped %d, want 2, 1, 0", got.Created, got.Merged, got.Skipped)
	}
	all, err := e.svc.List(t.Context(), leads.Filter{})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	var refs []string
	for _, l := range all {
		refs = append(refs, l.SourceRef)
	}
	if want := []string{"facebook.com/annsbakery", "facebook.com/joespizza"}; !reflect.DeepEqual(refs, want) {
		t.Errorf("source refs = %v, want %v", refs, want)
	}
}

func TestSourceRefPrefersEmailThenWebsite(t *testing.T) {
	cases := []struct{ name, email, website, want string }{
		{"email wins", " Info@Example.COM ", "https://example.com", "info@example.com"},
		{"website domain", "", "https://www.Example.com/contact", "example.com"},
		{"shared platform keeps the path", "", "http://Facebook.com/JoesPizza/#about", "facebook.com/joespizza"},
		{"not a web address", "", "not a site", ""},
		{"nothing", "", "", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := leads.SourceRef(c.email, c.website); got != c.want {
				t.Errorf("SourceRef(%q, %q) = %q, want %q", c.email, c.website, got, c.want)
			}
		})
	}
}
