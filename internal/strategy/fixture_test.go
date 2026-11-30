package strategy_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/campaign"
	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/jobs"
	"github.com/riyanhossain/clientoutreach/internal/leads"
	"github.com/riyanhossain/clientoutreach/internal/llm/llmtest"
	"github.com/riyanhossain/clientoutreach/internal/notify"
	"github.com/riyanhossain/clientoutreach/internal/safety"
	"github.com/riyanhossain/clientoutreach/internal/settings"
	"github.com/riyanhossain/clientoutreach/internal/sources/osm"
	"github.com/riyanhossain/clientoutreach/internal/store"
	"github.com/riyanhossain/clientoutreach/internal/store/storetest"
	"github.com/riyanhossain/clientoutreach/internal/strategy"
)

// t0 is Monday 16 November 2026 at 10:00 UTC.
var t0 = time.Date(2026, time.November, 16, 10, 0, 0, 0, time.UTC)

const brief = "Bookkeeping for dental clinics in Texas. Proof: 40 clinics served since 2019."

// Overpass area ids the fake place search knows.
const (
	austinAreaID = 3_600_000_001
	dallasAreaID = 3_600_000_002
)

// env is a strategy service over a fresh database, with the packages around
// it and a job queue that runs its jobs.
type env struct {
	db        *sql.DB
	clock     *clock.Fake
	settings  *settings.Store
	log       *actionlog.Log
	model     *llmtest.Fake
	areas     *fakeAreas
	campaigns *campaign.Service
	jobs      *jobs.Queue
	svc       *strategy.Service
}

// newEnv returns an env whose model answers with replies, whose clock starts
// at t0, with the countries seeded and the bot's brief set.
func newEnv(t *testing.T, replies []string, opts ...strategy.Option) env {
	t.Helper()
	ctx := t.Context()
	db := storetest.New(t)
	c := clock.NewFake(t0)
	st := settings.New(db)
	l := actionlog.New(db, c)
	if err := st.SeedCountries(ctx); err != nil {
		t.Fatalf("seeding countries: %v", err)
	}
	if err := st.SetBotBrief(ctx, brief); err != nil {
		t.Fatalf("setting brief: %v", err)
	}
	n := notify.New(db, c, notify.WithRunner(func(string, ...string) error { return nil }))
	cs := campaign.New(db, st, leads.New(db, l, c), safety.New(db, st, l, n, c), l, c)
	e := env{db: db, clock: c, settings: st, log: l, model: llmtest.NewFake(replies...),
		areas:     &fakeAreas{ids: map[string]int64{"Austin": austinAreaID, "Dallas": dallasAreaID}},
		campaigns: cs, jobs: jobs.New(db, c, l)}
	e.svc = strategy.New(db, st, e.model, cs, e.areas, e.jobs, l, c, opts...)
	e.jobs.Register("strategy.write", e.svc.HandleWrite)
	e.jobs.Register("strategy.apply", e.svc.HandleApply)
	e.jobs.Register("campaign.source", func(context.Context, json.RawMessage) error { return nil })
	return e
}

// fakeAreas is the place search: it knows the places in ids, each with the
// bounding box box, and answers with the errors in errs first, one per call,
// where nil means answer.
type fakeAreas struct {
	ids   map[string]int64
	box   [4]float64
	errs  []error
	asked []string
}

func (f *fakeAreas) ResolveArea(_ context.Context, name, country string) (osm.Area, error) {
	f.asked = append(f.asked, name)
	if len(f.errs) > 0 {
		err := f.errs[0]
		f.errs = f.errs[1:]
		if err != nil {
			return osm.Area{}, err
		}
	}
	id, ok := f.ids[name]
	if !ok {
		return osm.Area{}, osm.ErrAreaNotFound
	}
	return osm.Area{Country: country, Name: name, OSMAreaID: id, BBox: f.box}, nil
}

// emailSection is a section Validate accepts: dental clinics in Austin, found
// in map data.
func emailSection() strategy.Section {
	return strategy.Section{
		Channel: "email",
		Who:     "Dental clinics with 2 to 15 staff",
		Where: strategy.Where{Places: []osm.Area{{Country: "US", Name: "Austin"}},
			Categories: []string{"amenity=dentist"}},
		Evidence: campaign.EvidenceQuotes,
		Fit:      "The clinic mentions paper forms or late invoices",
		Angles:   []string{"Open with the hours lost to month-end books"},
		Steps: []campaign.Step{
			{StepNo: 1, OffsetDays: 0, Brief: "Name the month-end problem and offer a short call."},
			{StepNo: 2, OffsetDays: 5, Brief: "One example from a clinic of the same size."},
		},
		DailyVolume: 20,
		StopWhen:    "A reply or a stop request",
		Success:     "Positive replies per 100 contacted",
	}
}

// reply is a model reply holding sections and what the model lacked.
func reply(t *testing.T, missing []string, sections ...strategy.Section) string {
	t.Helper()
	b, err := json.Marshal(map[string]any{"sections": sections, "missing": missing})
	if err != nil {
		t.Fatalf("encoding reply: %v", err)
	}
	return string(b)
}

// run runs every due job and fails the test if one of them failed.
func (e env) run(t *testing.T) {
	t.Helper()
	if _, err := e.jobs.RunOnce(t.Context()); err != nil {
		t.Fatalf("running jobs: %v", err)
	}
	var kind, lastError string
	err := e.db.QueryRowContext(t.Context(), `SELECT kind, last_error FROM jobs WHERE last_error != ''`).
		Scan(&kind, &lastError)
	if err == nil {
		t.Fatalf("job %s failed: %s", kind, lastError)
	}
}

// propose asks the bot for a proposal, runs strategy.write and returns the
// version it wrote.
func (e env) propose(t *testing.T) strategy.Version {
	t.Helper()
	id, err := e.svc.Propose(t.Context())
	if err != nil {
		t.Fatalf("Propose: %v", err)
	}
	e.run(t)
	return e.get(t, id)
}

// edit makes the owner's version of sections, based on basedOn.
func (e env) edit(t *testing.T, basedOn int64, sections ...strategy.Section) strategy.Version {
	t.Helper()
	id, err := e.svc.Edit(t.Context(), basedOn, sections)
	if err != nil {
		t.Fatalf("Edit: %v", err)
	}
	return e.get(t, id)
}

// approve approves version id and runs the jobs that follow.
func (e env) approve(t *testing.T, id int64) {
	t.Helper()
	if err := e.svc.Approve(t.Context(), id); err != nil {
		t.Fatalf("Approve(%d): %v", id, err)
	}
	e.run(t)
}

func (e env) get(t *testing.T, id int64) strategy.Version {
	t.Helper()
	v, err := e.svc.Get(t.Context(), id)
	if err != nil {
		t.Fatalf("Get(%d): %v", id, err)
	}
	return v
}

// strategyCampaigns returns the campaigns a strategy applied.
func (e env) strategyCampaigns(t *testing.T) []campaign.Campaign {
	t.Helper()
	all, err := e.campaigns.List(t.Context())
	if err != nil {
		t.Fatalf("listing campaigns: %v", err)
	}
	var applied []campaign.Campaign
	for _, c := range all {
		if c.StrategyID != 0 {
			applied = append(applied, c)
		}
	}
	return applied
}

// onlyCampaign returns the one campaign a strategy applied, with its steps
// and variants.
func (e env) onlyCampaign(t *testing.T) (campaign.Campaign, []campaign.Step, []campaign.Variant) {
	t.Helper()
	applied := e.strategyCampaigns(t)
	if len(applied) != 1 {
		t.Fatalf("%d campaigns applied from a strategy, want 1", len(applied))
	}
	c, steps, variants, err := e.campaigns.Get(t.Context(), applied[0].ID)
	if err != nil {
		t.Fatalf("getting campaign: %v", err)
	}
	return c, steps, variants
}

// actions returns the recorded actions of type typ, oldest first.
func (e env) actions(t *testing.T, typ string) []actionlog.Entry {
	t.Helper()
	entries, err := e.log.List(t.Context(), actionlog.Filter{Types: []string{typ}})
	if err != nil {
		t.Fatalf("listing %s actions: %v", typ, err)
	}
	for i, j := 0, len(entries)-1; i < j; i, j = i+1, j-1 {
		entries[i], entries[j] = entries[j], entries[i]
	}
	return entries
}

// queuedJob is a job waiting in the queue.
type queuedJob struct {
	payload string
	runAt   time.Time
}

// queued returns kind's queued jobs, oldest first.
func (e env) queued(t *testing.T, kind string) []queuedJob {
	t.Helper()
	rows, err := e.db.QueryContext(t.Context(),
		`SELECT payload_json, run_at FROM jobs WHERE kind = ? AND status = 'queued' ORDER BY id`, kind)
	if err != nil {
		t.Fatalf("listing %s jobs: %v", kind, err)
	}
	defer rows.Close()
	var queued []queuedJob
	for rows.Next() {
		var j queuedJob
		var runAt int64
		if err := rows.Scan(&j.payload, &runAt); err != nil {
			t.Fatalf("reading %s job: %v", kind, err)
		}
		j.runAt = store.FromMs(runAt)
		queued = append(queued, j)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("listing %s jobs: %v", kind, err)
	}
	return queued
}
