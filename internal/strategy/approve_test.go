package strategy_test

import (
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/campaign"
	"github.com/riyanhossain/clientoutreach/internal/scoring"
	"github.com/riyanhossain/clientoutreach/internal/sources/osm"
	"github.com/riyanhossain/clientoutreach/internal/strategy"
)

func TestNothingRunsUntilApproved(t *testing.T) {
	e := newEnv(t, []string{reply(t, nil, emailSection()), reply(t, nil, emailSection())})
	proposed := e.propose(t)
	discarded := e.propose(t)
	if err := e.svc.Discard(t.Context(), discarded.ID); err != nil {
		t.Fatalf("Discard: %v", err)
	}

	// Even a stray strategy.apply for an unapproved version changes nothing.
	for _, id := range []int64{proposed.ID, discarded.ID} {
		payload := fmt.Sprintf(`{"strategy_id": %d}`, id)
		if err := e.svc.HandleApply(t.Context(), json.RawMessage(payload)); err != nil {
			t.Fatalf("HandleApply(%d): %v", id, err)
		}
	}
	e.run(t)

	if applied := e.strategyCampaigns(t); len(applied) != 0 {
		t.Fatalf("%d campaigns before any approval, want none", len(applied))
	}
	if _, ok, err := e.svc.Approved(t.Context()); ok || err != nil {
		t.Errorf("Approved = %v, %v before any approval; want none", ok, err)
	}
	if len(e.areas.asked) != 0 {
		t.Errorf("the place search was asked %v before any approval", e.areas.asked)
	}

	e.approve(t, proposed.ID)

	if applied := e.strategyCampaigns(t); len(applied) != 1 || applied[0].StrategyID != proposed.ID {
		t.Errorf("campaigns after approval = %+v, want one from version %d", applied, proposed.ID)
	}
}

func TestApproveSupersedesAndAppliesEmailSection(t *testing.T) {
	e := newEnv(t, []string{reply(t, nil, emailSection())})
	first := e.propose(t)
	e.approve(t, first.ID)

	c, steps, variants := e.onlyCampaign(t)
	want := emailSection()
	var cfg campaign.SourceConfig
	if err := json.Unmarshal(c.SourceConfig, &cfg); err != nil {
		t.Fatalf("decoding source config: %v", err)
	}
	wantCfg := campaign.SourceConfig{Areas: []osm.Area{{Country: "US", Name: "Austin", OSMAreaID: austinAreaID}},
		Categories: want.Where.Categories, Evidence: want.Evidence, Fit: want.Fit}
	if !reflect.DeepEqual(cfg, wantCfg) {
		t.Errorf("source config = %+v, want %+v", cfg, wantCfg)
	}
	if c.Source != "osm" || c.Segment != "A" || c.Channel != "email" || c.Status != "active" ||
		!slices.Equal(c.Countries, []string{"US"}) || c.DailyCap != 20 || c.MinScore != scoring.QualifiedThreshold ||
		c.StrategyID != first.ID {
		t.Errorf("campaign = %+v; want an active osm email campaign for segment A in the US, cap 20, "+
			"min score %d, from version %d", c, scoring.QualifiedThreshold, first.ID)
	}
	if len(steps) != 2 || steps[1].OffsetDays != 5 || steps[1].Brief != want.Steps[1].Brief {
		t.Errorf("steps = %+v, want the section's", steps)
	}
	if len(variants) != 1 || variants[0].Brief != want.Angles[0] || !variants[0].Active {
		t.Errorf("variants = %+v, want one active variant for the angle", variants)
	}
	if got := e.get(t, first.ID); got.Sections[0].Where.Places[0].OSMAreaID != austinAreaID {
		t.Errorf("the resolved area id was not written back: %+v", got.Sections[0].Where.Places)
	}
	applied := e.actions(t, actionlog.StrategyApplied)
	if len(applied) != 1 || applied[0].CampaignID != c.ID || applied[0].Detail["places"] != 1.0 ||
		applied[0].Detail["not_found"] != 0.0 {
		t.Errorf("strategy.applied actions = %+v, want one for the campaign with 1 place, none missing", applied)
	}
	var sourced int
	if err := e.db.QueryRowContext(t.Context(), `SELECT COUNT(*) FROM jobs WHERE kind = 'campaign.source'`).
		Scan(&sourced); err != nil || sourced != 1 {
		t.Errorf("campaign.source jobs = %d, %v; want 1", sourced, err)
	}

	moved := emailSection()
	moved.Where.Places = []osm.Area{{Country: "US", Name: "Dallas"}}
	moved.DailyVolume = 30
	second := e.edit(t, first.ID, moved)
	e.clock.Advance(time.Hour)
	e.approve(t, second.ID)

	old, now := e.get(t, first.ID), e.get(t, second.ID)
	if old.Status != "superseded" || !old.DecidedAt.Equal(t0.Add(time.Hour)) {
		t.Errorf("first version = %s, decided %v; want superseded an hour in", old.Status, old.DecidedAt)
	}
	if now.Status != "approved" || !now.DecidedAt.Equal(t0.Add(time.Hour)) {
		t.Errorf("second version = %s, decided %v; want approved an hour in", now.Status, now.DecidedAt)
	}
	updated, _, _ := e.onlyCampaign(t)
	if updated.ID != c.ID || updated.StrategyID != second.ID || updated.DailyCap != 30 {
		t.Errorf("campaign = %+v, want campaign %d updated by version %d with cap 30", updated, c.ID, second.ID)
	}
	if n := len(e.actions(t, actionlog.StrategyApproved)); n != 2 {
		t.Errorf("%d strategy.approved actions, want 2", n)
	}
}

func TestChangedAngleReturnsCampaignToReviewAll(t *testing.T) {
	e := newEnv(t, []string{reply(t, nil, emailSection())})
	first := e.propose(t)
	e.approve(t, first.ID)
	c, _, _ := e.onlyCampaign(t)
	e.trustAndPause(t, c.ID)
	changed := emailSection()
	changed.Angles = []string{"Open with the cost of a late tax filing"}

	e.approve(t, e.edit(t, first.ID, changed).ID)

	got, _, variants := e.onlyCampaign(t)
	if trust := e.trust(t, c.ID); trust != "review_all" {
		t.Errorf("trust = %s, want review_all", trust)
	}
	if got.Status != "paused" {
		t.Errorf("status = %s, want the owner's paused kept", got.Status)
	}
	var active []string
	for _, v := range variants {
		if v.Active {
			active = append(active, v.Brief)
		}
	}
	if !slices.Equal(active, changed.Angles) {
		t.Errorf("active variants = %q, want only the new angle", active)
	}
}

func TestSameAnglesAndStepsKeepTheCampaignsTrust(t *testing.T) {
	e := newEnv(t, []string{reply(t, nil, emailSection())})
	first := e.propose(t)
	e.approve(t, first.ID)
	c, _, _ := e.onlyCampaign(t)
	e.trustAndPause(t, c.ID)
	moreVolume := emailSection()
	moreVolume.DailyVolume = 40

	e.approve(t, e.edit(t, first.ID, moreVolume).ID)

	if trust := e.trust(t, c.ID); trust != "trusted" {
		t.Errorf("trust = %s, want trusted kept", trust)
	}
}

func TestApplyOfASupersededVersionDoesNothing(t *testing.T) {
	e := newEnv(t, []string{reply(t, nil, emailSection())})
	first := e.propose(t)
	if err := e.svc.Approve(t.Context(), first.ID); err != nil {
		t.Fatalf("Approve: %v", err)
	}
	second := e.edit(t, first.ID, emailSection())
	e.approve(t, second.ID) // runs both versions' strategy.apply

	if applied := e.strategyCampaigns(t); len(applied) != 1 || applied[0].StrategyID != second.ID {
		t.Errorf("campaigns = %+v, want one, from the second version only", applied)
	}
	if n := len(e.actions(t, actionlog.StrategyApplied)); n != 1 {
		t.Errorf("%d strategy.applied actions, want 1", n)
	}
}

func TestWebSearchStrategyUsesEveryCountryWhoseEmailIsOn(t *testing.T) {
	e := newEnv(t, nil, strategy.WithWebSearch())
	web := emailSection()
	web.Where = strategy.Where{Phrases: []string{"dental clinic bookkeeping"}}

	e.approve(t, e.edit(t, 0, web).ID)

	c, _, _ := e.onlyCampaign(t)
	if c.Source != "web" || !slices.Equal(c.Countries, emailOnCountries) {
		t.Errorf("campaign = source %s, countries %v; want web, %v", c.Source, c.Countries, emailOnCountries)
	}
}

// trustAndPause marks campaign id trusted, as the owner would after
// approving enough of its drafts, and pauses it.
func (e env) trustAndPause(t *testing.T, id int64) {
	t.Helper()
	if _, err := e.db.ExecContext(t.Context(), `UPDATE campaigns SET trust = 'trusted', status = 'paused' WHERE id = ?`,
		id); err != nil {
		t.Fatalf("trusting campaign: %v", err)
	}
}

func (e env) trust(t *testing.T, id int64) string {
	t.Helper()
	var trust string
	if err := e.db.QueryRowContext(t.Context(), `SELECT trust FROM campaigns WHERE id = ?`, id).Scan(&trust); err != nil {
		t.Fatalf("reading trust: %v", err)
	}
	return trust
}
