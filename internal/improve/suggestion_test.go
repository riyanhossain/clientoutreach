package improve_test

import (
	"database/sql"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/campaign"
	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/improve"
	"github.com/riyanhossain/clientoutreach/internal/results"
	"github.com/riyanhossain/clientoutreach/internal/settings"
	"github.com/riyanhossain/clientoutreach/internal/store/storetest"
)

// now is a Monday noon.
var now = time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)

type fixture struct {
	t     *testing.T
	db    *sql.DB
	clock *clock.Fake
	log   *actionlog.Log
	svc   *improve.Service
}

// newFixture builds the register with only what it uses: the register reads
// campaigns and writes suggestions, so it needs no model and no strategy.
func newFixture(t *testing.T) *fixture {
	t.Helper()
	db := storetest.New(t)
	st := settings.New(db)
	c := clock.NewFake(now)
	l := actionlog.New(db, c)
	cs := campaign.New(db, st, nil, nil, l, c)
	svc := improve.New(db, cs, results.New(db, st, c), nil, nil, st, l, c)
	return &fixture{t: t, db: db, clock: c, log: l, svc: svc}
}

func (f *fixture) exec(q string, args ...any) int64 {
	f.t.Helper()
	res, err := f.db.ExecContext(f.t.Context(), q, args...)
	if err != nil {
		f.t.Fatalf("seeding: %v", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		f.t.Fatalf("seeding: %v", err)
	}
	return id
}

// campaign seeds a campaign with three steps and one variant per name, each
// active unless its name is in inactive. It returns the campaign and the
// variant ids in the order given.
func (f *fixture) campaign(names []string, inactive ...string) (int64, []int64) {
	id := f.exec(`INSERT INTO campaigns (name, segment, source, source_config_json, channel, countries_json,
		daily_cap, min_score, status, created_at) VALUES (?, '', 'manual', '{}', 'email', '[]', 10, 0,
		'active', 0)`, strings.Join(names, " and "))
	for i, offset := range []int{0, 3, 10} {
		f.exec(`INSERT INTO campaign_steps (campaign_id, step_no, offset_days, brief) VALUES (?, ?, ?, 'say hello')`,
			id, i+1, offset)
	}
	var variants []int64
	for _, n := range names {
		active := 1
		for _, in := range inactive {
			if in == n {
				active = 0
			}
		}
		variants = append(variants, f.exec(`INSERT INTO variants (campaign_id, name, brief, active)
			VALUES (?, ?, 'a brief', ?)`, id, n, active))
	}
	return id, variants
}

// window is the four weeks of decisions or enrolments the evidence counts.
func window() (time.Time, time.Time) { return now.AddDate(0, 0, -28), now }

func arm(campaignID, variantID int64, name string, counted, positive int) results.Arm {
	return results.Arm{CampaignID: campaignID, VariantID: variantID, Name: name, Contacted: counted,
		Counted: counted, Positive: positive}
}

// retire is a retire_variant whose evidence clearly says B is worse.
func retire(campaignID int64, a, b int64) improve.Suggestion {
	from, to := window()
	return improve.Suggestion{Kind: improve.KindRetireVariant, CampaignID: campaignID, VariantID: b,
		Evidence: improve.Evidence{From: from, To: to,
			Arms: []results.Arm{arm(campaignID, a, "A", 200, 40), arm(campaignID, b, "B", 200, 4)}}}
}

// try is a try_variant for a campaign whose one active angle has enough counted.
func try(campaignID, active int64, newName string) improve.Suggestion {
	from, to := window()
	return improve.Suggestion{Kind: improve.KindTryVariant, CampaignID: campaignID, NewName: newName,
		NewBrief: "lead with the delivery times",
		Evidence: improve.Evidence{From: from, To: to, Arms: []results.Arm{arm(campaignID, active, "A", 120, 6)}}}
}

// rewrite is a rewrite_step for step 2, edited in half of 30 decisions.
func rewrite(campaignID int64) improve.Suggestion {
	from, to := window()
	return improve.Suggestion{Kind: improve.KindRewriteStep, CampaignID: campaignID, StepNo: 2,
		NewBrief: "ask one short question",
		Evidence: improve.Evidence{From: from, To: to,
			Steps: []results.StepEdit{{StepNo: 1, Decided: 30, Edited: 2}, {StepNo: 2, Decided: 30, Edited: 15}}}}
}

func (f *fixture) save(sg improve.Suggestion) (int64, error) {
	f.t.Helper()
	return f.svc.Save(f.t.Context(), sg)
}

func (f *fixture) mustSave(sg improve.Suggestion) int64 {
	f.t.Helper()
	id, err := f.save(sg)
	if err != nil {
		f.t.Fatalf("Save: %v", err)
	}
	return id
}

func (f *fixture) countOpen() int {
	f.t.Helper()
	n, err := f.svc.CountOpen(f.t.Context())
	if err != nil {
		f.t.Fatalf("CountOpen: %v", err)
	}
	return n
}

func (f *fixture) actions(typ string) []actionlog.Entry {
	f.t.Helper()
	entries, err := f.log.List(f.t.Context(), actionlog.Filter{Types: []string{typ}})
	if err != nil {
		f.t.Fatalf("listing actions: %v", err)
	}
	return entries
}

func TestSaveStoresTheSuggestionWithItsBeforeAndEvidence(t *testing.T) {
	f := newFixture(t)
	c, v := f.campaign([]string{"A", "B", "Old"}, "Old")

	id := f.mustSave(retire(c, v[0], v[1]))

	got, err := f.svc.Get(t.Context(), id)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.Status != "open" || got.Kind != improve.KindRetireVariant || got.VariantID != v[1] || !got.CreatedAt.Equal(now) {
		t.Errorf("got %+v, want an open retire_variant of %d made now", got, v[1])
	}
	if len(got.Before.Variants) != 2 || got.Before.Variants[0].Name != "A" || got.Before.Variants[1].Name != "B" {
		t.Errorf("Before.Variants = %+v, want the active angles A and B", got.Before.Variants)
	}
	if len(got.Before.Steps) != 3 {
		t.Errorf("Before.Steps = %+v, want the campaign's three steps", got.Before.Steps)
	}
	if len(got.Evidence.Arms) != 2 || got.Evidence.Verdict.State != "clear" || !got.Evidence.From.Equal(now.AddDate(0, 0, -28)) {
		t.Errorf("Evidence = %+v, want both arms, the clear verdict and the window", got.Evidence)
	}

	made := f.actions(actionlog.SuggestionMade)
	if len(made) != 1 || made[0].CampaignID != c || made[0].VariantID != v[1] ||
		made[0].Detail["kind"] != improve.KindRetireVariant || made[0].Detail["suggestion_id"] != float64(id) {
		t.Errorf("suggestion.made = %+v, want one naming the suggestion and its kind", made)
	}
}

func TestSaveRefusesWithoutEvidence(t *testing.T) {
	f := newFixture(t)
	c, v := f.campaign([]string{"A", "B"})
	cases := map[string]improve.Suggestion{
		"retire_variant": {Kind: improve.KindRetireVariant, CampaignID: c, VariantID: v[1]},
		"try_variant":    {Kind: improve.KindTryVariant, CampaignID: c, NewName: "C", NewBrief: "b"},
		"rewrite_step":   {Kind: improve.KindRewriteStep, CampaignID: c, StepNo: 2, NewBrief: "b"},
	}
	noWindow := retire(c, v[0], v[1])
	noWindow.Evidence.From, noWindow.Evidence.To = time.Time{}, time.Time{}
	cases["retire_variant with no window"] = noWindow

	for name, sg := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := f.save(sg); !errors.Is(err, improve.ErrNoEvidence) {
				t.Errorf("Save = %v, want ErrNoEvidence", err)
			}
		})
	}
	if n := f.countOpen(); n != 0 {
		t.Errorf("%d suggestions stored, want none", n)
	}
	if made := f.actions(actionlog.SuggestionMade); len(made) != 0 {
		t.Errorf("suggestion.made recorded %d times, want none", len(made))
	}
}

func TestSaveRefusesBelowTheMinimum(t *testing.T) {
	f := newFixture(t)
	two, tv := f.campaign([]string{"A", "B"})
	one, ov := f.campaign([]string{"A"})

	retireTooEarly := retire(two, tv[0], tv[1])
	retireTooEarly.Evidence.Arms[1].Counted = results.MinCounted - 1

	tryTooFew := try(one, ov[0], "C")
	tryTooFew.Evidence.Arms[0].Counted = results.MinCounted - 1

	rewriteTooFewDecided := rewrite(one)
	rewriteTooFewDecided.Evidence.Steps[1] = results.StepEdit{StepNo: 2, Decided: improve.MinDecided - 1, Edited: 15}

	rewriteTooFewEdited := rewrite(one)
	rewriteTooFewEdited.Evidence.Steps[1] = results.StepEdit{StepNo: 2, Decided: 30, Edited: 9}

	for name, sg := range map[string]improve.Suggestion{
		"retire_variant below MinCounted":            retireTooEarly,
		"try_variant below MinCounted":               tryTooFew,
		"rewrite_step below MinDecided":              rewriteTooFewDecided,
		"rewrite_step edited in under a third":       rewriteTooFewEdited,
		"rewrite_step for a step the campaign lacks": func() improve.Suggestion { s := rewrite(one); s.StepNo = 4; return s }(),
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := f.save(sg); !errors.Is(err, improve.ErrNoEvidence) {
				t.Errorf("Save = %v, want ErrNoEvidence", err)
			}
		})
	}

	// At the minimum, each kind is kept.
	atMin := rewrite(one)
	atMin.Evidence.Steps[1] = results.StepEdit{StepNo: 2, Decided: improve.MinDecided, Edited: 7}
	tryAtMin := try(one, ov[0], "C")
	tryAtMin.Evidence.Arms[0].Counted = results.MinCounted
	for _, sg := range []improve.Suggestion{retire(two, tv[0], tv[1]), tryAtMin, atMin} {
		f.mustSave(sg)
	}
}

func TestRetireNeedsAClearVerdictForTheWorseAngle(t *testing.T) {
	f := newFixture(t)
	c, v := f.campaign([]string{"A", "B"})

	noDifference := retire(c, v[0], v[1])
	noDifference.Evidence.Arms[1].Positive = 36

	moreStops := retire(c, v[0], v[1])
	moreStops.Evidence.Arms[0].Stops = 60 // A replies more, but far more people ask it to stop

	betterAngle := retire(c, v[0], v[1])
	betterAngle.VariantID = v[0]

	for name, sg := range map[string]improve.Suggestion{
		"no clear difference": noDifference,
		"mixed":               moreStops,
		"the better angle":    betterAngle,
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := f.save(sg); !errors.Is(err, improve.ErrNoEvidence) {
				t.Errorf("Save = %v, want ErrNoEvidence", err)
			}
		})
	}
	f.mustSave(retire(c, v[0], v[1]))
}

func TestRetireNeverRemovesTheLastAngle(t *testing.T) {
	f := newFixture(t)
	c, v := f.campaign([]string{"A", "B"}, "A")

	// The evidence is clear, but B is the campaign's only active angle.
	if _, err := f.save(retire(c, v[0], v[1])); !errors.Is(err, improve.ErrNoEvidence) {
		t.Errorf("Save = %v, want ErrNoEvidence", err)
	}
}

func TestTryVariantNeedsANewName(t *testing.T) {
	f := newFixture(t)
	c, v := f.campaign([]string{"A", "Retired"}, "Retired")

	for name, newName := range map[string]string{
		"empty":            "  ",
		"the active one":   "A",
		"a retired one":    "Retired",
		"a differing case": "retired",
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := f.save(try(c, v[0], newName)); !errors.Is(err, improve.ErrNoEvidence) {
				t.Errorf("Save = %v, want ErrNoEvidence", err)
			}
		})
	}
	noBrief := try(c, v[0], "C")
	noBrief.NewBrief = ""
	if _, err := f.save(noBrief); !errors.Is(err, improve.ErrNoEvidence) {
		t.Errorf("Save with no brief = %v, want ErrNoEvidence", err)
	}
	f.mustSave(try(c, v[0], "C"))
}

func TestTryVariantNeedsExactlyOneActiveAngle(t *testing.T) {
	f := newFixture(t)
	c, v := f.campaign([]string{"A", "B"})

	if _, err := f.save(try(c, v[0], "C")); !errors.Is(err, improve.ErrNoEvidence) {
		t.Errorf("Save = %v, want ErrNoEvidence", err)
	}
}

func TestSaveRefusesARepeat(t *testing.T) {
	f := newFixture(t)
	c, v := f.campaign([]string{"A", "B"})
	one, ov := f.campaign([]string{"A"})

	open := f.mustSave(retire(c, v[0], v[1]))
	if _, err := f.save(retire(c, v[0], v[1])); !errors.Is(err, improve.ErrRepeat) {
		t.Errorf("Save while one is open = %v, want ErrRepeat", err)
	}

	// A stray variant id does not make a try_variant a different target.
	f.mustSave(try(one, ov[0], "C"))
	stray := try(one, ov[0], "D")
	stray.VariantID = ov[0]
	if _, err := f.save(stray); !errors.Is(err, improve.ErrRepeat) {
		t.Errorf("Save of a second try_variant = %v, want ErrRepeat", err)
	}

	if err := f.svc.Dismiss(t.Context(), open); err != nil {
		t.Fatalf("Dismiss: %v", err)
	}
	f.clock.Advance(time.Duration(improve.QuietDays)*24*time.Hour - time.Minute)
	if _, err := f.save(retire(c, v[0], v[1])); !errors.Is(err, improve.ErrRepeat) {
		t.Errorf("Save under QuietDays after a dismissal = %v, want ErrRepeat", err)
	}
	f.clock.Advance(time.Minute)
	f.mustSave(retire(c, v[0], v[1]))
}

func TestDismissIsFinal(t *testing.T) {
	f := newFixture(t)
	c, v := f.campaign([]string{"A", "B"})
	id := f.mustSave(retire(c, v[0], v[1]))

	if err := f.svc.Dismiss(t.Context(), id); err != nil {
		t.Fatalf("Dismiss: %v", err)
	}
	got, err := f.svc.Get(t.Context(), id)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.Status != "dismissed" || !got.DecidedAt.Equal(now) {
		t.Errorf("got status %q decided %v, want dismissed now", got.Status, got.DecidedAt)
	}
	if err := f.svc.Dismiss(t.Context(), id); !errors.Is(err, improve.ErrNotOpen) {
		t.Errorf("second Dismiss = %v, want ErrNotOpen", err)
	}
	dismissed := f.actions(actionlog.SuggestionDismissed)
	if len(dismissed) != 1 || dismissed[0].CampaignID != c || dismissed[0].VariantID != v[1] ||
		dismissed[0].Detail["suggestion_id"] != float64(id) {
		t.Errorf("suggestion.dismissed = %+v, want exactly one for the suggestion", dismissed)
	}
	if _, err := f.svc.Get(t.Context(), id+1); err == nil {
		t.Error("Get of a missing suggestion returned no error")
	}
}

func TestCountOpen(t *testing.T) {
	f := newFixture(t)
	c, v := f.campaign([]string{"A", "B"})
	one, ov := f.campaign([]string{"A"})

	retired := f.mustSave(retire(c, v[0], v[1]))
	f.mustSave(try(one, ov[0], "C"))
	f.mustSave(rewrite(one))
	if n := f.countOpen(); n != 3 {
		t.Errorf("CountOpen = %d, want 3", n)
	}
	if err := f.svc.Dismiss(t.Context(), retired); err != nil {
		t.Fatalf("Dismiss: %v", err)
	}
	if n := f.countOpen(); n != 2 {
		t.Errorf("CountOpen after a dismissal = %d, want 2", n)
	}
}

func TestListFiltersByStatusNewestFirst(t *testing.T) {
	f := newFixture(t)
	c, v := f.campaign([]string{"A", "B"})
	one, ov := f.campaign([]string{"A"})

	first := f.mustSave(retire(c, v[0], v[1]))
	f.clock.Advance(time.Hour)
	second := f.mustSave(try(one, ov[0], "C"))
	if err := f.svc.Dismiss(t.Context(), first); err != nil {
		t.Fatalf("Dismiss: %v", err)
	}

	all, err := f.svc.List(t.Context(), "")
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(all) != 2 || all[0].ID != second || all[1].ID != first {
		t.Errorf("List(\"\") = %+v, want both, newest first", all)
	}
	open, err := f.svc.List(t.Context(), "open")
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(open) != 1 || open[0].ID != second || open[0].NewName != "C" {
		t.Errorf("List(open) = %+v, want only the try_variant", open)
	}
}
