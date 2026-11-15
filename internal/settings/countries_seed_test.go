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
// document's "## Summary" heading and returns each code's mode.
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
		mode := strings.Trim(strings.TrimSpace(cells[2]), "`")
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
