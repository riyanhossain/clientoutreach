package improve_test

import (
	"cmp"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/campaign"
	"github.com/riyanhossain/clientoutreach/internal/improve"
	"github.com/riyanhossain/clientoutreach/internal/sources/osm"
	"github.com/riyanhossain/clientoutreach/internal/strategy"
)

func TestApplyRetiresAnAngleThroughTheStrategy(t *testing.T) {
	f := newApplyFixture(t)
	c, v := f.strategyCampaign(sectionOf("Open with the hours lost", "Open with a late tax filing"))
	first := f.approved()
	before, steps, _ := f.get(c)
	id := f.mustSave(retire(c, v[0], v[1]))

	f.mustApply(id)

	got := f.approved()
	want := first.Sections[0]
	want.Angles = []string{"Open with the hours lost"}
	if got.Origin != "owner" || got.BasedOn != first.ID || !reflect.DeepEqual(got.Sections, []strategy.Section{want}) {
		t.Errorf("approved = %+v, want the owner's version of %d without the retired angle", got, first.ID)
	}
	if edited := f.actions(actionlog.StrategyEdited); len(edited) != 2 {
		t.Errorf("%d strategy.edited, want the first version's and Apply's", len(edited))
	}
	applied := f.actions(actionlog.SuggestionApplied)
	if len(applied) != 1 || applied[0].VariantID != v[1] || applied[0].Detail["through"] != "strategy" {
		t.Errorf("suggestion.applied = %+v, want one through strategy", applied)
	}

	f.run()
	after, stepsAfter, variants := f.get(c)
	if !slices.Equal(activeNames(variants), want.Angles) {
		t.Errorf("active angles = %q, want %q", activeNames(variants), want.Angles)
	}
	before.StrategyID = got.ID
	if !reflect.DeepEqual(after, before) || !slices.Equal(stepsAfter, steps) {
		t.Errorf("campaign = %+v with steps %+v, want everything but the angles as it was", after, stepsAfter)
	}
}

func TestApplyRefusesWhileAStrategyApprovalIsPending(t *testing.T) {
	cases := map[string]func(f *applyFixture, first strategy.Version){
		"a newer version waits for strategy.apply": func(f *applyFixture, first strategy.Version) {
			newer := first.Sections[0]
			newer.DailyVolume = 30
			if err := f.strategy.Approve(f.t.Context(), f.edit(first.ID, newer)); err != nil {
				f.t.Fatalf("Approve: %v", err)
			}
		},
		"no version is approved": func(f *applyFixture, first strategy.Version) {
			f.exec(`UPDATE strategies SET status = 'superseded' WHERE id = ?`, first.ID)
		},
	}
	for name, pending := range cases {
		t.Run(name, func(t *testing.T) {
			f := newApplyFixture(t)
			c, _ := f.strategyCampaign(sectionOf("Open with the hours lost"))
			id := f.mustSave(rewrite(c))
			pending(f, f.approved())
			versions := f.versions()

			if err := f.apply(id); !errors.Is(err, improve.ErrStale) {
				t.Fatalf("Apply = %v, want ErrStale", err)
			}
			if got := f.status(id); got != "stale" {
				t.Errorf("status = %s, want stale", got)
			}
			if n := f.versions(); n != versions {
				t.Errorf("%d strategy versions, want %d", n, versions)
			}
		})
	}
}

func TestApplyToAHandEditedStrategyCampaignUsesSave(t *testing.T) {
	type edit = func(*campaign.Campaign, []campaign.Step, []campaign.Variant) []campaign.Variant
	cases := []struct {
		name string
		sec  strategy.Section
		edit edit
	}{
		{"a lower daily cap", sectionOf("Open with the hours lost"),
			func(c *campaign.Campaign, _ []campaign.Step, vs []campaign.Variant) []campaign.Variant {
				c.DailyCap = 5
				return vs
			}},
		{"another country", sectionOf("Open with the hours lost"),
			func(c *campaign.Campaign, _ []campaign.Step, vs []campaign.Variant) []campaign.Variant {
				c.Countries = []string{"US", "CA"}
				return vs
			}},
		{"a higher minimum score", sectionOf("Open with the hours lost"),
			func(c *campaign.Campaign, _ []campaign.Step, vs []campaign.Variant) []campaign.Variant {
				c.MinScore = 70
				return vs
			}},
		{"another segment", sectionOf("Open with the hours lost"),
			func(c *campaign.Campaign, _ []campaign.Step, vs []campaign.Variant) []campaign.Variant {
				c.Segment = "B"
				return vs
			}},
		{"another category", sectionOf("Open with the hours lost"),
			func(c *campaign.Campaign, _ []campaign.Step, vs []campaign.Variant) []campaign.Variant {
				c.SourceConfig = json.RawMessage(strings.Replace(string(c.SourceConfig), "amenity=dentist", "amenity=clinic", 1))
				return vs
			}},
		{"a later second step", sectionOf("Open with the hours lost"),
			func(_ *campaign.Campaign, steps []campaign.Step, vs []campaign.Variant) []campaign.Variant {
				steps[1].OffsetDays = 6
				return vs
			}},
		{"an angle's brief", sectionOf("Open with the hours lost"),
			func(_ *campaign.Campaign, _ []campaign.Step, vs []campaign.Variant) []campaign.Variant {
				vs[0].Brief = "Open with the hours lost, in one line"
				return vs
			}},
		{"no hand edit, but a place not found", withPlace(sectionOf("Open with the hours lost"), "Nowhere"), noEdit},
		{"no hand edit, but a place found without a box", withPlace(sectionOf("Open with the hours lost"), "Boxless"),
			noEdit},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newApplyFixture(t)
			c, _ := f.strategyCampaign(tc.sec)
			f.handEdit(c, tc.edit)
			edited, steps, variants := f.get(c)
			id := f.mustSave(rewrite(c))

			f.mustApply(id)
			f.run()

			after, stepsAfter, variantsAfter := f.get(c)
			want := slices.Clone(steps)
			want[1].Brief = "ask one short question"
			if !reflect.DeepEqual(after, edited) || !slices.EqualFunc(stepsAfter, want, sameStep) ||
				!slices.Equal(variantsAfter, variants) {
				t.Errorf("campaign = %+v with %+v and %+v, want the hand edit kept and only step 2's brief changed",
					after, stepsAfter, variantsAfter)
			}
			if n := f.versions(); n != 1 {
				t.Errorf("%d strategy versions, want only the first", n)
			}
			if got := f.actions(actionlog.SuggestionApplied); len(got) != 1 || got[0].Detail["through"] != "campaign" {
				t.Errorf("suggestion.applied = %+v, want one through campaign", got)
			}
		})
	}
}

func TestApplyTwiceIsRefused(t *testing.T) {
	t.Run("applied", func(t *testing.T) {
		f := newApplyFixture(t)
		c, v := f.newCampaign("A", "B")
		id := f.mustSave(retire(c, v[0], v[1]))
		f.mustApply(id)

		if err := f.apply(id); !errors.Is(err, improve.ErrNotOpen) {
			t.Fatalf("second Apply = %v, want ErrNotOpen", err)
		}
		if got := f.actions(actionlog.SuggestionApplied); len(got) != 1 {
			t.Errorf("%d suggestion.applied, want 1", len(got))
		}
	})
	t.Run("decided meanwhile", func(t *testing.T) {
		f := newApplyFixture(t)
		c, v := f.newCampaign("A", "B")
		id := f.mustSave(retire(c, v[0], v[1]))
		// The owner dismisses it from another tab while Apply changes the campaign.
		f.exec(`CREATE TRIGGER dismissed_meanwhile AFTER UPDATE ON variants BEGIN
			UPDATE suggestions SET status = 'dismissed', decided_at = 0 WHERE status = 'open' AND id = ` + strconv.FormatInt(id, 10) + `; END`)

		if err := f.apply(id); !errors.Is(err, improve.ErrNotOpen) {
			t.Fatalf("Apply = %v, want ErrNotOpen", err)
		}
		if got := f.status(id); got != "dismissed" {
			t.Errorf("status = %s, want the owner's dismissal kept", got)
		}
		if got := f.actions(actionlog.SuggestionApplied); len(got) != 0 {
			t.Errorf("suggestion.applied = %+v, want none", got)
		}
	})
	t.Run("after a stop, through the campaign", func(t *testing.T) {
		f := newApplyFixture(t)
		c, v := f.newCampaign("A")
		id := f.mustSave(try(c, v[0], "Delivery"))
		resume := f.stopBeforeTheMark()
		if err := f.apply(id); err == nil {
			t.Fatal("Apply with the bot stopping before the mark = nil, want its error")
		}
		resume()

		f.wantStaleAfterOneChange(id)
		if _, _, variants := f.get(c); !slices.Equal(activeNames(variants), []string{"A", "Delivery"}) || len(variants) != 2 {
			t.Errorf("variants = %+v, want A and Delivery once", variants)
		}
	})
	for _, jobRan := range []bool{false, true} {
		name := "after a stop, through the strategy, before strategy.apply runs"
		if jobRan {
			name = "after a stop, through the strategy, once strategy.apply ran"
		}
		t.Run(name, func(t *testing.T) {
			f := newApplyFixture(t)
			c, v := f.strategyCampaign(sectionOf("Open with the hours lost"))
			id := f.mustSave(try(c, v[0], "Delivery"))
			resume := f.stopBeforeTheMark()
			if err := f.apply(id); err == nil {
				t.Fatal("Apply with the bot stopping before the mark = nil, want its error")
			}
			resume()
			if jobRan {
				f.run()
			}

			f.wantStaleAfterOneChange(id)
			f.run()
			want := []string{"Open with the hours lost", "lead with the delivery times"}
			if n, angles := f.versions(), f.approved().Sections[0].Angles; n != 2 || !slices.Equal(angles, want) {
				t.Errorf("%d versions, approved angles %q, want one more version with %q", n, angles, want)
			}
		})
	}
}

func TestTwoAppliesAtOnceChangeOnce(t *testing.T) {
	for _, through := range []string{"campaign", "strategy"} {
		t.Run(through, func(t *testing.T) {
			f := newApplyFixture(t)
			c, v := f.newCampaign("A")
			if through == "strategy" {
				c, v = f.strategyCampaign(sectionOf("Open with the hours lost"))
			}
			id := f.mustSave(try(c, v[0], "Delivery"))
			versions := f.versions()

			// Two tabs press Apply at the same moment.
			errs := make(chan error, 2)
			for range 2 {
				go func() { errs <- f.svc.Apply(t.Context(), id) }()
			}
			first, second := <-errs, <-errs

			if first != nil && second != nil || !errors.Is(cmp.Or(first, second), improve.ErrNotOpen) {
				t.Errorf("Applies = %v and %v, want one nil and one ErrNotOpen", first, second)
			}
			f.run()
			if _, _, variants := f.get(c); len(variants) != 2 {
				t.Errorf("variants = %+v, want one new angle beside the first", variants)
			}
			if through == "strategy" && f.versions() != versions+1 {
				t.Errorf("%d strategy versions, want %d", f.versions(), versions+1)
			}
			applied, stale := f.actions(actionlog.SuggestionApplied), f.actions(actionlog.SuggestionStale)
			if len(applied) != 1 || applied[0].Detail["through"] != through || len(stale) != 0 {
				t.Errorf("suggestion.applied = %+v and suggestion.stale = %+v, want one applied through %s and none stale",
					applied, stale, through)
			}
		})
	}
}

// wantStaleAfterOneChange checks that applying suggestion id again, after a
// stop between its change and its mark, is refused as stale.
func (f *applyFixture) wantStaleAfterOneChange(id int64) {
	f.t.Helper()
	if err := f.apply(id); !errors.Is(err, improve.ErrStale) {
		f.t.Fatalf("Apply after the stop = %v, want ErrStale", err)
	}
	if got := f.status(id); got != "stale" {
		f.t.Errorf("status = %s, want stale", got)
	}
	if got := f.actions(actionlog.SuggestionApplied); len(got) != 0 {
		f.t.Errorf("suggestion.applied = %+v, want none", got)
	}
}

func noEdit(_ *campaign.Campaign, _ []campaign.Step, vs []campaign.Variant) []campaign.Variant {
	return vs
}

// withPlace adds a place in the US named name to sec's places.
func withPlace(sec strategy.Section, name string) strategy.Section {
	sec.Where.Places = append(sec.Where.Places, osm.Area{Country: "US", Name: name})
	return sec
}
