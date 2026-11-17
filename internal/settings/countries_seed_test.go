package settings_test

import (
	"bufio"
	"os"
	"strings"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/settings"
)

const complianceDoc = "../../docs/compliance/email-rules.md"

var nonEuropean = map[string]bool{"US": true, "CA": true, "AU": true, "NZ": true}

func TestNonOffEuropeanCountriesHaveANote(t *testing.T) {
	for _, c := range seededCountries(t) {
		if !nonEuropean[c.Code] && c.EmailMode != "off" && c.Note == "" {
			t.Errorf("%s is seeded %q with no note", c.Code, c.EmailMode)
		}
	}
}

func TestNonEuropeanCountriesHaveANote(t *testing.T) {
	for _, c := range seededCountries(t) {
		if nonEuropean[c.Code] && c.Note == "" {
			t.Errorf("%s is seeded %q with no note", c.Code, c.EmailMode)
		}
	}
}

// soleTraderCountries maps each country whose law allows email to companies
// but needs consent for sole traders to its section in the compliance
// document.
var soleTraderCountries = map[string]string{"GB": "united-kingdom-gb", "SE": "sweden-se", "NO": "norway-no",
	"FI": "finland-fi", "FR": "france-fr", "HR": "croatia-hr"}

// The guard can tell a company from a sole trader by the legal form in its
// name (CO-048), but switching one of these countries on stays the owner's
// decision.
func TestSeedsKeepEuropeOff(t *testing.T) {
	seen := 0
	for _, c := range seededCountries(t) {
		if _, ok := soleTraderCountries[c.Code]; !ok {
			continue
		}
		seen++
		if c.EmailMode != "off" {
			t.Errorf("%s is seeded %q, want off until the owner switches it", c.Code, c.EmailMode)
		}
	}
	if seen != len(soleTraderCountries) {
		t.Errorf("seed has %d of the %d sole-trader countries", seen, len(soleTraderCountries))
	}
}

func TestSoleTraderCountryNotesExplainTheLegalFormRule(t *testing.T) {
	for _, c := range seededCountries(t) {
		section, ok := soleTraderCountries[c.Code]
		if !ok {
			continue
		}
		for _, want := range []string{"companies_only", "email-rules.md#" + section, "legal form",
			"elsewhere it sends nothing"} {
			if !strings.Contains(c.Note, want) {
				t.Errorf("%s note %q does not contain %q", c.Code, c.Note, want)
			}
		}
	}
}

func TestSeedModesMatchComplianceDocument(t *testing.T) {
	want := summaryTable(t)

	got := seededCountries(t)
	if len(got) != len(want) {
		t.Errorf("seed has %d countries, the document's summary table has %d", len(got), len(want))
	}
	for _, c := range got {
		mode, ok := want[c.Code]
		if !ok {
			t.Errorf("%s is seeded but missing from the summary table", c.Code)
			continue
		}
		if c.EmailMode != mode {
			t.Errorf("%s: seeded %q, document says %q", c.Code, c.EmailMode, mode)
		}
	}
}

func seededCountries(t *testing.T) []settings.Country {
	t.Helper()
	countries, err := seededStore(t).Countries(t.Context())
	if err != nil {
		t.Fatalf("Countries: %v", err)
	}
	return countries
}

// summaryTable reads the rows "| Country | Code | Mode | Source |" under the
// document's "## Summary" heading and returns each code's seeded mode, the
// first backquoted word of the Mode cell.
func summaryTable(t *testing.T) map[string]settings.EmailMode {
	t.Helper()
	f, err := os.Open(complianceDoc)
	if err != nil {
		t.Fatalf("opening the compliance document: %v", err)
	}
	defer f.Close()

	modes := map[string]settings.EmailMode{}
	inSummary := false
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if strings.HasPrefix(line, "## ") {
			inSummary = line == "## Summary"
			continue
		}
		if !inSummary || !strings.HasPrefix(line, "|") {
			continue
		}
		cells := strings.Split(strings.Trim(line, "|"), "|")
		if len(cells) < 3 {
			continue
		}
		code := strings.TrimSpace(cells[1])
		mode, _, _ := strings.Cut(strings.TrimPrefix(strings.TrimSpace(cells[2]), "`"), "`")
		if len(code) != 2 || code != strings.ToUpper(code) {
			continue // header and separator rows
		}
		if _, dup := modes[code]; dup {
			t.Errorf("%s appears twice in the summary table", code)
		}
		modes[code] = settings.EmailMode(mode)
	}
	if err := sc.Err(); err != nil {
		t.Fatalf("reading the compliance document: %v", err)
	}
	if len(modes) == 0 {
		t.Fatal("no summary table found under \"## Summary\"")
	}
	return modes
}

func TestTargetCountriesAreTheSeededCountries(t *testing.T) {
	seeded := map[string]string{}
	for _, c := range seededCountries(t) {
		seeded[c.Code] = c.Name
	}
	targets := settings.TargetCountries()

	if len(targets) != len(seeded) {
		t.Fatalf("TargetCountries has %d countries, the seed %d", len(targets), len(seeded))
	}
	for _, c := range targets {
		if seeded[c.Code] != c.Name {
			t.Errorf("TargetCountries has %s %q; the seed has %q", c.Code, c.Name, seeded[c.Code])
		}
	}
}
