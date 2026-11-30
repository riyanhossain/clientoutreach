package strategy_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/campaign"
	"github.com/riyanhossain/clientoutreach/internal/sources/osm"
)

// twoPlaces is the email section with places in Austin, then name.
func twoPlaces(name string) []osm.Area {
	return []osm.Area{{Country: "US", Name: "Austin"}, {Country: "US", Name: name}}
}

func TestApplyWaitsASecondWhenThePlaceSearchRefusesForItsPace(t *testing.T) {
	e := newEnv(t, nil)
	section := emailSection()
	section.Where.Places = twoPlaces("Dallas")
	v := e.edit(t, 0, section)
	e.areas.errs = []error{nil, fmt.Errorf("resolving area: %w", osm.ErrRateLimited)}

	e.approve(t, v.ID)

	queued := e.queued(t, "strategy.apply")
	want := fmt.Sprintf(`{"strategy_id":%d,"next_place":1}`, v.ID)
	if len(queued) != 1 || queued[0].payload != want || !queued[0].runAt.Equal(t0.Add(time.Second)) {
		t.Fatalf("queued strategy.apply = %+v, want %s a second later", queued, want)
	}
	if places := e.get(t, v.ID).Sections[0].Where.Places; places[0].OSMAreaID != austinAreaID {
		t.Errorf("places = %+v, want Austin's area id kept before waiting", places)
	}
	if n := len(e.strategyCampaigns(t)); n != 0 {
		t.Errorf("%d campaigns before every place was looked up, want none", n)
	}

	e.clock.Advance(time.Second)
	e.run(t)

	if !slices.Equal(e.areas.asked, []string{"Austin", "Dallas", "Dallas"}) {
		t.Errorf("place search asked for %v, want Austin, Dallas, then Dallas again", e.areas.asked)
	}
	c, _, _ := e.onlyCampaign(t)
	var cfg campaign.SourceConfig
	if err := json.Unmarshal(c.SourceConfig, &cfg); err != nil {
		t.Fatalf("decoding source config: %v", err)
	}
	if len(cfg.Areas) != 2 || cfg.Areas[1].OSMAreaID != dallasAreaID {
		t.Errorf("areas = %+v, want Austin and Dallas", cfg.Areas)
	}
}

func TestApplyLeavesOutAPlaceNotFound(t *testing.T) {
	e := newEnv(t, nil)
	section := emailSection()
	section.Where.Places = append(twoPlaces("Nowhere"), osm.Area{Country: "US", Name: "Dallas"})
	v := e.edit(t, 0, section)
	// The search is paced after the place it can't find, which must not be
	// looked up again.
	e.areas.errs = []error{nil, nil, osm.ErrRateLimited}

	e.approve(t, v.ID)
	e.clock.Advance(time.Second)
	e.run(t)

	if !slices.Equal(e.areas.asked, []string{"Austin", "Nowhere", "Dallas", "Dallas"}) {
		t.Errorf("place search asked for %v, want Nowhere only once", e.areas.asked)
	}
	c, _, _ := e.onlyCampaign(t)
	var cfg campaign.SourceConfig
	if err := json.Unmarshal(c.SourceConfig, &cfg); err != nil {
		t.Fatalf("decoding source config: %v", err)
	}
	if len(cfg.Areas) != 2 || cfg.Areas[0].Name != "Austin" || cfg.Areas[1].Name != "Dallas" {
		t.Errorf("areas = %+v, want Austin and Dallas without Nowhere", cfg.Areas)
	}
	applied := e.actions(t, actionlog.StrategyApplied)
	if len(applied) != 1 || applied[0].Detail["places"] != 3.0 || applied[0].Detail["not_found"] != 1.0 {
		t.Errorf("strategy.applied actions = %+v, want 3 places with 1 not found", applied)
	}
}

func TestApplyReturnsOtherPlaceSearchErrors(t *testing.T) {
	e := newEnv(t, nil)
	v := e.edit(t, 0, emailSection())
	if err := e.svc.Approve(t.Context(), v.ID); err != nil {
		t.Fatalf("Approve: %v", err)
	}
	down := errors.New("nominatim answered 503")
	e.areas.errs = []error{down}

	err := e.svc.HandleApply(t.Context(), json.RawMessage(fmt.Sprintf(`{"strategy_id": %d}`, v.ID)))

	if !errors.Is(err, down) {
		t.Errorf("HandleApply error = %v, want the place search's", err)
	}
	if n := len(e.strategyCampaigns(t)); n != 0 {
		t.Errorf("%d campaigns, want none", n)
	}
}

func TestApplyCopiesOvertureCategories(t *testing.T) {
	e := newEnv(t, nil)
	e.areas.box = [4]float64{-98.04, 30.10, -97.56, 30.52}
	section := emailSection()
	section.Where.Categories = nil
	section.Where.OvertureCategories = []string{"dental_clinic"}
	v := e.edit(t, 0, section)

	e.approve(t, v.ID)

	c, _, _ := e.onlyCampaign(t)
	var cfg campaign.SourceConfig
	if err := json.Unmarshal(c.SourceConfig, &cfg); err != nil {
		t.Fatalf("decoding source config: %v", err)
	}
	if c.Source != "osm" || !slices.Equal(cfg.OvertureCategories, []string{"dental_clinic"}) || len(cfg.Categories) != 0 {
		t.Errorf("campaign source %s, config %+v; want osm with the Overture categories and no map categories", c.Source, cfg)
	}
	if len(cfg.Areas) != 1 || cfg.Areas[0].BBox != e.areas.box {
		t.Errorf("areas = %+v, want Austin with its box", cfg.Areas)
	}
}

func TestApplyResolvesPlacesWithoutABox(t *testing.T) {
	e := newEnv(t, nil)
	e.areas.box = [4]float64{-98.04, 30.10, -97.56, 30.52}
	dallasBox := [4]float64{-97.0, 32.6, -96.5, 33.0}
	section := emailSection()
	// Austin was resolved before places had boxes; Dallas already has one.
	section.Where.Places = []osm.Area{{Country: "US", Name: "Austin", OSMAreaID: austinAreaID},
		{Country: "US", Name: "Dallas", OSMAreaID: dallasAreaID, BBox: dallasBox}}
	v := e.edit(t, 0, section)

	e.approve(t, v.ID)

	if !slices.Equal(e.areas.asked, []string{"Austin"}) {
		t.Errorf("place search asked for %v, want only Austin, which has no box", e.areas.asked)
	}
	places := e.get(t, v.ID).Sections[0].Where.Places
	if places[0].BBox != e.areas.box || places[1].BBox != dallasBox {
		t.Errorf("places = %+v, want Austin's new box written back and Dallas's kept", places)
	}
	c, _, _ := e.onlyCampaign(t)
	var cfg campaign.SourceConfig
	if err := json.Unmarshal(c.SourceConfig, &cfg); err != nil {
		t.Fatalf("decoding source config: %v", err)
	}
	if len(cfg.Areas) != 2 || cfg.Areas[0].BBox != e.areas.box || cfg.Areas[1].BBox != dallasBox {
		t.Errorf("areas = %+v, want both places with their boxes", cfg.Areas)
	}
}
