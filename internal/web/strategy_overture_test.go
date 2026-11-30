package web_test

import (
	"fmt"
	"net/url"
	"strings"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/campaign"
	"github.com/riyanhossain/clientoutreach/internal/strategy"
)

func TestStrategyScreenShowsOvertureCategories(t *testing.T) {
	f := newStrategyFixture(t, false, "")
	if err := f.settings.SetBotBrief(t.Context(), "Bookkeeping for Austin dentists."); err != nil {
		t.Fatalf("SetBotBrief: %v", err)
	}
	sec := sampleSection()
	sec.Where.OvertureCategories = []string{"dental_clinic"}
	box := [4]float64{-98.04, 30.10, -97.56, 30.52}
	sec.Where.Places[0].OSMAreaID, sec.Where.Places[0].BBox = austinAreaID, box
	baseID, err := f.strategy.Edit(t.Context(), 0, []strategy.Section{sec})
	if err != nil {
		t.Fatalf("seed Edit: %v", err)
	}

	for _, path := range []string{"/strategy", fmt.Sprintf("/strategy/%d", baseID)} {
		if page := text(f.get(t, path)); !strings.Contains(page, "Overture categories") ||
			!strings.Contains(page, "dental_clinic") {
			t.Errorf("GET %s lacks the Overture categories:\n%s", path, page)
		}
	}
	editPath := fmt.Sprintf("/strategy/%d?edit=1", baseID)
	if div := element(t, f.get(t, editPath), "div", `name="overture_categories"`); !strings.Contains(div, "dental_clinic") {
		t.Errorf("edit form's Overture categories = %q, want dental_clinic", div)
	}

	form := url.Values{
		"who":                 {"Austin dental clinics"},
		"places":              {"Austin, Texas, US"},
		"overture_categories": {"dental_clinic\nspace_dentist"},
		"evidence":            {campaign.EvidenceQuotes},
		"fit":                 {"Mentions phone booking."},
		"angle_1":             {"Open with their booking hours."},
		"step_1_day":          {"0"},
		"step_1_brief":        {"First email."},
		"daily_volume":        {"20"},
	}
	badPage := okBody(t, f.postFrom(t, fmt.Sprintf("/strategy/%d/edit", baseID), editPath, form))
	if div := element(t, badPage, "div", `name="overture_categories"`); !strings.Contains(div, "space_dentist") {
		t.Errorf("Overture categories field = %q, lacks the problem with space_dentist", div)
	}

	form.Set("overture_categories", "dental_clinic\nwalk_in_clinic")
	redirectTo(t, f.postFrom(t, fmt.Sprintf("/strategy/%d/edit", baseID), editPath, form))
	latest, _, err := f.strategy.Latest(t.Context())
	if err != nil {
		t.Fatalf("Latest: %v", err)
	}
	w := latest.Sections[0].Where
	if strings.Join(w.OvertureCategories, ",") != "dental_clinic,walk_in_clinic" || len(w.Categories) != 0 ||
		w.Places[0].BBox != box {
		t.Errorf("saved where = %+v, want both Overture categories, no map categories, and Austin's box kept", w)
	}
}
