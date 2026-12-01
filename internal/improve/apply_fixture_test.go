package improve_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/campaign"
	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/improve"
	"github.com/riyanhossain/clientoutreach/internal/jobs"
	"github.com/riyanhossain/clientoutreach/internal/results"
	"github.com/riyanhossain/clientoutreach/internal/settings"
	"github.com/riyanhossain/clientoutreach/internal/sources/osm"
	"github.com/riyanhossain/clientoutreach/internal/store/storetest"
	"github.com/riyanhossain/clientoutreach/internal/strategy"
)

// applyFixture is the register with what Apply changes through: the
// campaigns, and the strategy with a job queue that runs strategy.apply.
type applyFixture struct {
	*fixture
	settings  *settings.Store
	campaigns *campaign.Service
	strategy  *strategy.Service
	jobs      *jobs.Queue
}

func newApplyFixture(t *testing.T) *applyFixture {
	t.Helper()
	db := storetest.New(t)
	st := settings.New(db)
	if err := st.SeedCountries(t.Context()); err != nil {
		t.Fatalf("seeding countries: %v", err)
	}
	c := clock.NewFake(now)
	l := actionlog.New(db, c)
	cs := campaign.New(db, st, nil, nil, l, c)
	q := jobs.New(db, c, l)
	sv := strategy.New(db, st, nil, cs, places{}, q, l, c)
	q.Register("strategy.apply", sv.HandleApply)
	q.Register("campaign.source", func(context.Context, json.RawMessage) error { return nil })
	svc := improve.New(db, cs, results.New(db, st, c), sv, nil, st, l, c)
	return &applyFixture{fixture: &fixture{t: t, db: db, clock: c, log: l, svc: svc},
		settings: st, campaigns: cs, strategy: sv, jobs: q}
}

// places is the place search: it finds every place but "Nowhere", and
// "Boxless" without a bounding box.
type places struct{}

func (places) ResolveArea(_ context.Context, name, country string) (osm.Area, error) {
	switch name {
	case "Nowhere":
		return osm.Area{}, osm.ErrAreaNotFound
	case "Boxless":
		return osm.Area{Country: country, Name: name, OSMAreaID: 3_600_000_002}, nil
	}
	return osm.Area{Country: country, Name: name, OSMAreaID: 3_600_000_001, BBox: [4]float64{30.1, 30.5, -97.9, -97.5}}, nil
}

// newCampaign saves a campaign made on the Campaigns screen, with three steps
// and an active angle per name, and returns it with its variants' ids in the
// order given.
func (f *applyFixture) newCampaign(names ...string) (int64, []int64) {
	f.t.Helper()
	var variants []campaign.Variant
	for _, n := range names {
		variants = append(variants, campaign.Variant{Name: n, Brief: "the " + n + " angle", Active: true})
	}
	c, err := f.campaigns.Save(f.t.Context(), campaign.Campaign{Name: "Dentists in Austin", Segment: "B",
		Source: "manual", Channel: "email", Countries: []string{"US"}, DailyCap: 10, MinScore: 40, Status: "active"},
		[]campaign.Step{{StepNo: 1, OffsetDays: 0, Brief: "Open with their booking page."},
			{StepNo: 2, OffsetDays: 4, Brief: "Share one example."},
			{StepNo: 3, OffsetDays: 10, Brief: "Close politely."}},
		variants)
	if err != nil {
		f.t.Fatalf("saving campaign: %v", err)
	}
	return c.ID, f.variantIDs(c.ID, names)
}

// sectionOf is an email section Validate accepts, with angles.
func sectionOf(angles ...string) strategy.Section {
	return strategy.Section{
		Channel: "email",
		Who:     "Dental clinics with 2 to 15 staff",
		Where: strategy.Where{Places: []osm.Area{{Country: "US", Name: "Austin"}},
			Categories: []string{"amenity=dentist"}},
		Evidence: campaign.EvidenceQuotes,
		Fit:      "The clinic mentions paper forms",
		Angles:   angles,
		Steps: []campaign.Step{{StepNo: 1, OffsetDays: 0, Brief: "Name the month-end problem."},
			{StepNo: 2, OffsetDays: 5, Brief: "One example from a clinic of the same size."}},
		DailyVolume: 20,
		StopWhen:    "A reply or a stop request",
		Success:     "Positive replies per 100 contacted",
	}
}

// strategyCampaign approves sec as the owner's first strategy, runs
// strategy.apply, and returns the campaign it made with its variants' ids in
// the order of sec's angles.
func (f *applyFixture) strategyCampaign(sec strategy.Section) (int64, []int64) {
	f.t.Helper()
	f.approve(f.edit(0, sec))
	all, err := f.campaigns.List(f.t.Context())
	if err != nil {
		f.t.Fatalf("listing campaigns: %v", err)
	}
	for _, c := range all {
		if c.StrategyID != 0 {
			return c.ID, f.variantIDs(c.ID, sec.Angles)
		}
	}
	f.t.Fatal("the strategy made no campaign")
	return 0, nil
}

func (f *applyFixture) variantIDs(campaignID int64, names []string) []int64 {
	f.t.Helper()
	_, _, variants := f.get(campaignID)
	var ids []int64
	for _, n := range names {
		for _, v := range variants {
			if v.Name == n {
				ids = append(ids, v.ID)
			}
		}
	}
	return ids
}

// edit stores sec as the owner's version based on basedOn.
func (f *applyFixture) edit(basedOn int64, sec strategy.Section) int64 {
	f.t.Helper()
	id, err := f.strategy.Edit(f.t.Context(), basedOn, []strategy.Section{sec})
	if err != nil {
		f.t.Fatalf("Edit: %v", err)
	}
	return id
}

// approve approves version id and runs strategy.apply.
func (f *applyFixture) approve(id int64) {
	f.t.Helper()
	if err := f.strategy.Approve(f.t.Context(), id); err != nil {
		f.t.Fatalf("Approve(%d): %v", id, err)
	}
	f.run()
}

// run runs every due job and fails the test if one of them failed.
func (f *applyFixture) run() {
	f.t.Helper()
	if _, err := f.jobs.RunOnce(f.t.Context()); err != nil {
		f.t.Fatalf("running jobs: %v", err)
	}
	if failed := f.dump(`SELECT kind, last_error FROM jobs WHERE last_error != ''`); failed != "" {
		f.t.Fatalf("a job failed: %s", failed)
	}
}

func (f *applyFixture) approved() strategy.Version {
	f.t.Helper()
	v, ok, err := f.strategy.Approved(f.t.Context())
	if err != nil || !ok {
		f.t.Fatalf("Approved: %v, %v", ok, err)
	}
	return v
}

func (f *applyFixture) versions() int {
	f.t.Helper()
	all, err := f.strategy.List(f.t.Context())
	if err != nil {
		f.t.Fatalf("listing strategy versions: %v", err)
	}
	return len(all)
}

func (f *applyFixture) get(id int64) (campaign.Campaign, []campaign.Step, []campaign.Variant) {
	f.t.Helper()
	c, steps, variants, err := f.campaigns.Get(f.t.Context(), id)
	if err != nil {
		f.t.Fatalf("getting campaign %d: %v", id, err)
	}
	return c, steps, variants
}

// handEdit changes campaign id as the owner would on the campaign form.
func (f *applyFixture) handEdit(id int64, edit func(*campaign.Campaign, []campaign.Step, []campaign.Variant) []campaign.Variant) {
	f.t.Helper()
	c, steps, variants := f.get(id)
	variants = edit(&c, steps, variants)
	if _, err := f.campaigns.Save(f.t.Context(), c, steps, variants); err != nil {
		f.t.Fatalf("editing campaign %d by hand: %v", id, err)
	}
}

func (f *applyFixture) apply(id int64) error {
	f.t.Helper()
	return f.svc.Apply(f.t.Context(), id)
}

func (f *applyFixture) mustApply(id int64) {
	f.t.Helper()
	if err := f.apply(id); err != nil {
		f.t.Fatalf("Apply(%d): %v", id, err)
	}
}

func (f *applyFixture) status(id int64) string {
	f.t.Helper()
	sg, err := f.svc.Get(f.t.Context(), id)
	if err != nil {
		f.t.Fatalf("Get(%d): %v", id, err)
	}
	return sg.Status
}

// stopBeforeTheMark makes the bot stop between Apply's change and its mark,
// until the returned func is called.
func (f *applyFixture) stopBeforeTheMark() func() {
	f.t.Helper()
	f.exec(`CREATE TRIGGER stop_before_the_mark BEFORE UPDATE OF status ON suggestions
		WHEN NEW.status = 'applied' BEGIN SELECT RAISE(ABORT, 'the bot stopped'); END`)
	return func() { f.exec(`DROP TRIGGER stop_before_the_mark`) }
}

// dump returns every row query selects, to compare before and after.
func (f *applyFixture) dump(query string, args ...any) string {
	f.t.Helper()
	rows, err := f.db.QueryContext(f.t.Context(), query, args...)
	if err != nil {
		f.t.Fatalf("dumping %q: %v", query, err)
	}
	defer rows.Close()
	cols, err := rows.Columns()
	if err != nil {
		f.t.Fatalf("dumping %q: %v", query, err)
	}
	var b strings.Builder
	for rows.Next() {
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			f.t.Fatalf("dumping %q: %v", query, err)
		}
		fmt.Fprintln(&b, vals...)
	}
	if err := rows.Err(); err != nil {
		f.t.Fatalf("dumping %q: %v", query, err)
	}
	return b.String()
}

func activeNames(variants []campaign.Variant) []string {
	var names []string
	for _, v := range variants {
		if v.Active {
			names = append(names, v.Name)
		}
	}
	return names
}
