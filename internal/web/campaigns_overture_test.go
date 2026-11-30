package web_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/campaign"
	"github.com/riyanhossain/clientoutreach/internal/sources/osm"
)

func TestCampaignEditKeepsOvertureCategories(t *testing.T) {
	f := newCampaignFixture(t)
	box := [4]float64{-98.04, 30.10, -97.56, 30.52}
	cfg, err := json.Marshal(campaign.SourceConfig{
		Areas:              []osm.Area{{Country: "US", Name: "Austin, Texas", OSMAreaID: austinAreaID, BBox: box}},
		OvertureCategories: []string{"dental_clinic"},
		Evidence:           campaign.EvidenceQuotes,
		Fit:                "Mentions phone booking.",
	})
	if err != nil {
		t.Fatalf("encoding config: %v", err)
	}
	c, err := f.campaigns.Save(t.Context(), campaign.Campaign{
		Name: "Overture clinics", Segment: "A", Source: "osm", SourceConfig: cfg, Channel: "email",
		Countries: []string{"US"}, DailyCap: 20, MinScore: 60, Status: "active",
	}, nil, []campaign.Variant{{Name: "Angle 1", Brief: "Open with booking", Active: true}})
	if err != nil {
		t.Fatalf("saving campaign: %v", err)
	}

	edit := campaignForm("Overture clinics")
	edit.Set("daily_cap", "25")
	edit.Set("area_name", "Austin, Texas")
	edit.Set("area_country", "US")
	edit.Set("area_id", fmt.Sprint(austinAreaID))
	edit.Set("variant_name", "Angle 1")
	edit.Set("variant_brief", "Open with booking")
	edit.Set("variant_active", "0")
	redirectTo(t, f.postForm(t, fmt.Sprintf("/campaigns/%d", c.ID), fmt.Sprintf("/campaigns/%d", c.ID), edit))

	got, _, _, err := f.campaigns.Get(t.Context(), c.ID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	var gotCfg campaign.SourceConfig
	if err := json.Unmarshal(got.SourceConfig, &gotCfg); err != nil {
		t.Fatalf("decoding saved config: %v", err)
	}
	if got.DailyCap != 25 || strings.Join(gotCfg.OvertureCategories, ",") != "dental_clinic" ||
		len(gotCfg.Areas) != 1 || gotCfg.Areas[0].BBox != box {
		t.Errorf("edited campaign cap %d, config %+v; want cap 25 with the Overture categories and Austin's box",
			got.DailyCap, gotCfg)
	}
}
