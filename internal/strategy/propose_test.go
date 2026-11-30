package strategy_test

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/campaign"
	"github.com/riyanhossain/clientoutreach/internal/settings"
	"github.com/riyanhossain/clientoutreach/internal/strategy"
)

const startHint = "A freelancer finding clients: email businesses with a visible need."

// emailOnCountries are the seeded countries whose email rule isn't off, by
// tier, then name.
var emailOnCountries = []string{"AU", "CA", "IE", "NZ", "US"}

func TestProposeUsesOnlyBriefAndIdentity(t *testing.T) {
	missing := []string{"How many staff the clinics have"}
	e := newEnv(t, []string{reply(t, missing, emailSection())})
	ctx := t.Context()
	profile := settings.OwnerProfile{Name: "Sam Example", BusinessName: "Example Books",
		BusinessAddress: "1 Main Street, Austin, TX", Services: []string{"Bookkeeping"}}
	if err := e.settings.SetProfile(ctx, profile); err != nil {
		t.Fatalf("SetProfile: %v", err)
	}
	if err := e.settings.SetBot(ctx, "Dental books", "get_signups"); err != nil {
		t.Fatalf("SetBot: %v", err)
	}
	if err := e.settings.Set(ctx, "bot_start_hint", startHint); err != nil {
		t.Fatalf("setting the start hint: %v", err)
	}
	// A campaign the strategist must not read.
	other := campaign.Campaign{Name: "Acme Plumbing follow-up", Segment: "A", Source: "manual", Channel: "email",
		Countries: []string{"US"}, DailyCap: 10, MinScore: 50, Status: "active"}
	if _, err := e.campaigns.Save(ctx, other, nil, nil); err != nil {
		t.Fatalf("saving another campaign: %v", err)
	}

	v := e.propose(t)

	reqs := e.model.Requests()
	if len(reqs) != 1 {
		t.Fatalf("%d model calls, want 1", len(reqs))
	}
	r := reqs[0]
	if r.Task != "plan" || r.PromptID != "strategy.propose" || r.PromptVersion != 1 || !r.JSON {
		t.Errorf("request = task %q, prompt %s v%d, JSON %v; want plan, strategy.propose v1, JSON",
			r.Task, r.PromptID, r.PromptVersion, r.JSON)
	}
	var got struct {
		Brief         string                `json:"brief"`
		Identity      settings.OwnerProfile `json:"identity"`
		Goal          string                `json:"goal"`
		StartingPoint string                `json:"starting_point"`
		Countries     []string              `json:"countries"`
		WebSearch     bool                  `json:"web_search"`
	}
	if err := json.Unmarshal([]byte(r.User), &got); err != nil {
		t.Fatalf("decoding user message: %v", err)
	}
	if keys := jsonKeys(t, r.User); !slices.Equal(keys,
		[]string{"brief", "countries", "goal", "identity", "starting_point", "web_search"}) {
		t.Errorf("user message holds %v, want only the brief, identity, goal, starting point, countries and web_search", keys)
	}
	if got.Brief != brief || got.Goal != "get_signups" || got.StartingPoint != startHint {
		t.Errorf("brief, goal, starting point = %q, %q, %q", got.Brief, got.Goal, got.StartingPoint)
	}
	if !reflect.DeepEqual(got.Identity, profile) {
		t.Errorf("identity = %+v, want %+v", got.Identity, profile)
	}
	if !slices.Equal(got.Countries, emailOnCountries) {
		t.Errorf("countries = %v, want %v", got.Countries, emailOnCountries)
	}
	if strings.Contains(r.User, "Acme") {
		t.Error("the user message holds a campaign's name")
	}
	if v.Status != "proposed" || v.Origin != "bot" || v.Version != 1 {
		t.Errorf("version = %s, origin %s, number %d; want proposed, bot, 1", v.Status, v.Origin, v.Version)
	}
	if !reflect.DeepEqual(v.Sections, []strategy.Section{emailSection()}) || !slices.Equal(v.Missing, missing) {
		t.Errorf("sections, missing = %+v, %v; want the reply's", v.Sections, v.Missing)
	}
	proposed := e.actions(t, actionlog.StrategyProposed)
	if len(proposed) != 1 || proposed[0].Detail["strategy_id"] != float64(v.ID) || proposed[0].Detail["version"] != 1.0 {
		t.Errorf("strategy.proposed actions = %+v, want one naming version 1", proposed)
	}
}

func TestProposeSaysWhetherSearchPhrasesAreAvailable(t *testing.T) {
	for _, tc := range []struct {
		name string
		opts []strategy.Option
		want bool
	}{
		{"standalone", nil, false},
		{"in a fleet", []strategy.Option{strategy.WithWebSearch()}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newEnv(t, []string{reply(t, nil, emailSection())}, tc.opts...)

			e.propose(t)

			var got struct {
				WebSearch bool `json:"web_search"`
			}
			if err := json.Unmarshal([]byte(e.model.Requests()[0].User), &got); err != nil {
				t.Fatalf("decoding user message: %v", err)
			}
			if got.WebSearch != tc.want {
				t.Errorf("web_search = %v, want %v", got.WebSearch, tc.want)
			}
		})
	}
}

func TestProposeAndDictateRefuseWithoutBrief(t *testing.T) {
	e := newEnv(t, nil)
	ctx := t.Context()
	if err := e.settings.SetBotBrief(ctx, " "); err != nil {
		t.Fatalf("SetBotBrief: %v", err)
	}

	if _, err := e.svc.Propose(ctx); err == nil {
		t.Error("Propose without a brief succeeded")
	}
	if _, err := e.svc.Dictate(ctx, "Email dentists in Austin."); err == nil {
		t.Error("Dictate without a brief succeeded")
	}

	if versions, err := e.svc.List(ctx); err != nil || len(versions) != 0 {
		t.Errorf("List = %d versions, %v; want none", len(versions), err)
	}
	if jobs := e.queued(t, "strategy.write"); len(jobs) != 0 {
		t.Errorf("%d strategy.write jobs queued, want none", len(jobs))
	}
}

func TestDictatedTextIsFiledIntoSections(t *testing.T) {
	text := "Email dentists in Austin, two emails five days apart, about month-end books."
	e := newEnv(t, []string{reply(t, nil, emailSection())})

	id, err := e.svc.Dictate(t.Context(), text)
	if err != nil {
		t.Fatalf("Dictate: %v", err)
	}
	e.run(t)

	r := e.model.Requests()[0]
	if r.Task != "plan" || r.PromptID != "strategy.file" || r.PromptVersion != 1 || !r.JSON {
		t.Errorf("request = task %q, prompt %s v%d, JSON %v; want plan, strategy.file v1, JSON",
			r.Task, r.PromptID, r.PromptVersion, r.JSON)
	}
	if keys := jsonKeys(t, r.User); !slices.Equal(keys, []string{"countries", "dictated_text", "web_search"}) {
		t.Errorf("user message holds %v, want only the dictated text, countries and web_search", keys)
	}
	if !strings.Contains(r.User, "two emails five days apart") || strings.Contains(r.User, "40 clinics") {
		t.Error("the user message should hold the dictated text and not the brief")
	}
	v := e.get(t, id)
	if v.Status != "proposed" || v.Origin != "dictated" || v.DictatedText != text {
		t.Errorf("version = %s, origin %s, text %q; want proposed, dictated, the text", v.Status, v.Origin, v.DictatedText)
	}
	if !reflect.DeepEqual(v.Sections, []strategy.Section{emailSection()}) {
		t.Errorf("sections = %+v, want the reply's", v.Sections)
	}
}

// jsonKeys returns the top-level keys of the JSON object s, sorted.
func jsonKeys(t *testing.T, s string) []string {
	t.Helper()
	var m map[string]json.RawMessage
	if err := json.Unmarshal([]byte(s), &m); err != nil {
		t.Fatalf("decoding %q: %v", s, err)
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}
