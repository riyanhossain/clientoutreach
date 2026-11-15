package campaign_test

import (
	"strings"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/campaign"
)

func TestSaveValidation(t *testing.T) {
	e := newEnv(t)
	e.campaign(t, validCampaign("Taken"))
	steps := func(offsets ...int) []campaign.Step {
		var s []campaign.Step
		for i, o := range offsets {
			s = append(s, campaign.Step{StepNo: i + 1, OffsetDays: o, Brief: "say hello"})
		}
		return s
	}

	tests := []struct {
		name     string
		edit     func(c *campaign.Campaign)
		steps    []campaign.Step
		variants []campaign.Variant
		wantErr  string
	}{
		{name: "empty name", edit: func(c *campaign.Campaign) { c.Name = " " }, wantErr: "name"},
		{name: "duplicate name", edit: func(c *campaign.Campaign) { c.Name = "Taken" }, wantErr: "name"},
		{name: "unknown segment", edit: func(c *campaign.Campaign) { c.Segment = "D" }, wantErr: "segment"},
		{name: "channel other than email", edit: func(c *campaign.Campaign) { c.Channel = "linkedin" }, wantErr: "channel"},
		{name: "unknown source", edit: func(c *campaign.Campaign) { c.Source = "csv" }, wantErr: "source"},
		{name: "unknown status", edit: func(c *campaign.Campaign) { c.Status = "running" }, wantErr: "status"},
		{name: "unknown country", edit: func(c *campaign.Campaign) { c.Countries = []string{"US", "XX"} }, wantErr: "country"},
		{name: "daily cap below 1", edit: func(c *campaign.Campaign) { c.DailyCap = 0 }, wantErr: "daily cap"},
		{name: "daily cap above 50", edit: func(c *campaign.Campaign) { c.DailyCap = 51 }, wantErr: "daily cap"},
		{name: "min score below 0", edit: func(c *campaign.Campaign) { c.MinScore = -1 }, wantErr: "min score"},
		{name: "min score above 100", edit: func(c *campaign.Campaign) { c.MinScore = 101 }, wantErr: "min score"},
		{name: "more than three steps", steps: steps(0, 2, 4, 6), wantErr: "steps"},
		{name: "step numbers with a gap", steps: []campaign.Step{
			{StepNo: 1, Brief: "a"}, {StepNo: 3, OffsetDays: 4, Brief: "b"}}, wantErr: "numbered"},
		{name: "first step offset not 0", steps: steps(2, 4), wantErr: "offset"},
		{name: "offsets not strictly increasing", steps: steps(0, 4, 4), wantErr: "offset"},
		{name: "empty step brief", steps: []campaign.Step{{StepNo: 1, Brief: "  "}}, wantErr: "brief"},
		{name: "no active variant", variants: []campaign.Variant{{Name: "a"}}, wantErr: "active variant"},
		{name: "duplicate variant name", variants: []campaign.Variant{
			{Name: "a", Active: true}, {Name: "a", Active: true}}, wantErr: "variant name"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := validCampaign("Fresh")
			if tt.edit != nil {
				tt.edit(&c)
			}
			_, err := e.svc.Save(t.Context(), c, tt.steps, tt.variants)
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("Save error = %v, want one mentioning %q", err, tt.wantErr)
			}
			if n := e.count(t, `SELECT COUNT(*) FROM campaigns`); n != 1 {
				t.Fatalf("campaigns stored = %d, want only the earlier one", n)
			}
		})
	}
}

func TestSaveAppliesDefaultStepsAndVariant(t *testing.T) {
	e := newEnv(t)
	saved := e.campaign(t, validCampaign("Dentists"))

	got, steps, variants, err := e.svc.Get(t.Context(), saved.ID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.Name != "Dentists" || got.DailyCap != 50 || !sameStrings(got.Countries, []string{"US", "CA", "GB"}) {
		t.Fatalf("Get campaign = %+v, want the saved one", got)
	}
	if len(steps) != 3 {
		t.Fatalf("steps = %+v, want 3", steps)
	}
	for i, want := range []int{0, 4, 10} {
		if steps[i].StepNo != i+1 || steps[i].OffsetDays != want || steps[i].Brief == "" {
			t.Errorf("step %d = %+v, want step_no %d, offset %d and a brief", i, steps[i], i+1, want)
		}
	}
	if len(variants) != 1 || variants[0].Name != "default" || !variants[0].Active || variants[0].Brief != "" {
		t.Fatalf("variants = %+v, want one active \"default\" with an empty brief", variants)
	}
}

func TestSaveUpdatesCampaignAndDeactivatesDroppedVariants(t *testing.T) {
	e := newEnv(t)
	c := validCampaign("Dentists")
	saved, err := e.svc.Save(t.Context(), c, nil, []campaign.Variant{{Name: "a", Active: true}, {Name: "b", Active: true}})
	if err != nil {
		t.Fatalf("first Save: %v", err)
	}

	saved.DailyCap = 10
	_, err = e.svc.Save(t.Context(), saved, []campaign.Step{{StepNo: 1, Brief: "only one"}},
		[]campaign.Variant{{Name: "a", Brief: "new brief", Active: true}})
	if err != nil {
		t.Fatalf("second Save: %v", err)
	}

	got, steps, variants, err := e.svc.Get(t.Context(), saved.ID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.DailyCap != 10 || len(steps) != 1 || steps[0].Brief != "only one" {
		t.Fatalf("after update: campaign %+v, steps %+v", got, steps)
	}
	if len(variants) != 2 || variants[0].Brief != "new brief" || !variants[0].Active || variants[1].Active {
		t.Fatalf("variants = %+v, want a updated and b inactive", variants)
	}
	list, err := e.svc.List(t.Context())
	if err != nil || len(list) != 1 {
		t.Fatalf("List = %+v, %v; want the one campaign", list, err)
	}
}
