package strategy_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/campaign"
	"github.com/riyanhossain/clientoutreach/internal/sources/osm"
	"github.com/riyanhossain/clientoutreach/internal/strategy"
)

func TestValidateAcceptsAValidSection(t *testing.T) {
	e := newEnv(t, nil, strategy.WithWebSearch())
	web := emailSection()
	web.Where.Phrases = []string{"dental clinic bookkeeping"}
	web.Where.Pages = []string{"https://directory.example.com/dentists"}

	for _, s := range []strategy.Section{emailSection(), web} {
		problems, err := e.svc.Validate(t.Context(), []strategy.Section{s})
		if err != nil || len(problems) != 0 {
			t.Errorf("Validate = %q, %v; want no problems", problems, err)
		}
	}
}

func TestValidateNamesEachProblem(t *testing.T) {
	many := func(n int, f string) []string {
		out := make([]string, n)
		for i := range out {
			out[i] = fmt.Sprintf(f, i)
		}
		return out
	}
	for _, tc := range []struct {
		name   string
		change func(*strategy.Section)
		want   string
	}{
		{"another channel", func(s *strategy.Section) { s.Channel = "linkedin" }, "only email"},
		{"too many phrases", func(s *strategy.Section) { s.Where.Phrases = many(11, "phrase %d") }, "at most 10 search phrases"},
		{"too many pages", func(s *strategy.Section) { s.Where.Pages = many(21, "https://example.com/%d") }, "at most 20 pages"},
		{"page not on the web", func(s *strategy.Section) { s.Where.Pages = []string{"ftp://example.com/list"} }, "ftp://example.com/list"},
		{"page without a host", func(s *strategy.Section) { s.Where.Pages = []string{"https://"} }, "https://"},
		{"category without value", func(s *strategy.Section) { s.Where.Categories = []string{"dentist"} }, "key=value"},
		{"no steps", func(s *strategy.Section) { s.Steps = nil }, "one to three steps"},
		{"four steps", func(s *strategy.Section) {
			s.Steps = append(s.Steps, campaign.Step{StepNo: 3, OffsetDays: 9, Brief: "c"},
				campaign.Step{StepNo: 4, OffsetDays: 14, Brief: "d"})
		}, "one to three steps"},
		{"first step later", func(s *strategy.Section) { s.Steps[0].OffsetDays = 1 }, "day 0"},
		{"steps out of order", func(s *strategy.Section) { s.Steps[1].OffsetDays = 0 }, "after step 1"},
		{"empty step", func(s *strategy.Section) { s.Steps[1].Brief = " " }, "Step 2 says nothing"},
		{"no daily volume", func(s *strategy.Section) { s.DailyVolume = 0 }, "from 1 to 50"},
		{"daily volume too high", func(s *strategy.Section) { s.DailyVolume = 51 }, "from 1 to 50"},
		{"no angle", func(s *strategy.Section) { s.Angles = nil }, "one or two angles"},
		{"three angles", func(s *strategy.Section) { s.Angles = []string{"a", "b", "c"} }, "one or two angles"},
		{"empty angle", func(s *strategy.Section) { s.Angles = []string{"a", " "} }, "angle is empty"},
		{"same angle twice", func(s *strategy.Section) { s.Angles = []string{"a", "a"} }, "same"},
		{"unknown evidence", func(s *strategy.Section) { s.Evidence = "guess" }, "site_check or quotes"},
		{"site check without places", func(s *strategy.Section) {
			s.Evidence = campaign.EvidenceSiteCheck
			s.Where = strategy.Where{Pages: []string{"https://example.com/list"}}
		}, "needs places"},
		{"places without categories", func(s *strategy.Section) { s.Where.Categories = nil }, "somewhere to find leads"},
		{"nowhere", func(s *strategy.Section) { s.Where = strategy.Where{} }, "somewhere to find leads"},
		{"place where email is off", func(s *strategy.Section) {
			s.Where.Places = []osm.Area{{Country: "GB", Name: "Leeds"}}
		}, "cold email is off in United Kingdom"},
		{"place in an unknown country", func(s *strategy.Section) {
			s.Where.Places = []osm.Area{{Country: "ZZ", Name: "Nowhere"}}
		}, "ZZ"},
		{"place without a name", func(s *strategy.Section) { s.Where.Places[0].Name = "" }, "has no name"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newEnv(t, nil, strategy.WithWebSearch())
			s := emailSection()
			tc.change(&s)

			problems, err := e.svc.Validate(t.Context(), []strategy.Section{s})

			if err != nil {
				t.Fatalf("Validate: %v", err)
			}
			if len(problems) != 1 || !strings.Contains(problems[0], tc.want) {
				t.Errorf("problems = %q, want one mentioning %q", problems, tc.want)
			}
		})
	}
}

func TestValidateRefusesPhrasesWithoutWebSearch(t *testing.T) {
	e := newEnv(t, nil)
	s := emailSection()
	s.Where.Phrases = []string{"dental clinic bookkeeping"}

	problems, err := e.svc.Validate(t.Context(), []strategy.Section{s})

	if err != nil || len(problems) != 1 || !strings.Contains(problems[0], "cannot search the web") {
		t.Errorf("Validate = %q, %v; want one problem saying the bot cannot search the web", problems, err)
	}
}

func TestValidateWantsOneSection(t *testing.T) {
	e := newEnv(t, nil)
	for _, sections := range [][]strategy.Section{nil, {emailSection(), emailSection()}} {
		problems, err := e.svc.Validate(t.Context(), sections)
		if err != nil || len(problems) != 1 || !strings.Contains(problems[0], "one section") {
			t.Errorf("Validate(%d sections) = %q, %v; want one problem about one section", len(sections), problems, err)
		}
	}
}

func TestUnknownOvertureCategoryIsAProblem(t *testing.T) {
	e := newEnv(t, nil)
	s := emailSection()
	s.Where.Categories = nil
	s.Where.OvertureCategories = []string{"dental_clinic", "space_dentist"}

	problems, err := e.svc.Validate(t.Context(), []strategy.Section{s})

	if err != nil || len(problems) != 1 || !strings.Contains(problems[0], `"space_dentist"`) ||
		!strings.Contains(problems[0], "Overture") {
		t.Errorf("Validate = %q, %v; want one problem naming the unknown Overture category", problems, err)
	}
}

func TestOvertureCategoriesNeedPlaces(t *testing.T) {
	e := newEnv(t, nil)
	valid := emailSection()
	valid.Where.Categories = nil
	valid.Where.OvertureCategories = []string{"dental_clinic"}
	noPlaces := valid
	noPlaces.Where = strategy.Where{OvertureCategories: []string{"dental_clinic"},
		Pages: []string{"https://directory.example.com/dentists"}}

	problems, err := e.svc.Validate(t.Context(), []strategy.Section{valid})
	if err != nil || len(problems) != 0 {
		t.Errorf("Validate(places with Overture categories) = %q, %v; want no problems", problems, err)
	}
	problems, err = e.svc.Validate(t.Context(), []strategy.Section{noPlaces})
	if err != nil || len(problems) != 1 || !strings.Contains(problems[0], "Overture categories need places") {
		t.Errorf("Validate(Overture categories without places) = %q, %v; want one problem saying they need places",
			problems, err)
	}
}
