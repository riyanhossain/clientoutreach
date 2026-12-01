package campaign_test

import (
	"database/sql"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/campaign"
	"github.com/riyanhossain/clientoutreach/internal/store"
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

func TestStepChangeReturnsToReviewAll(t *testing.T) {
	tests := []struct {
		name     string
		steps    []campaign.Step
		variants []campaign.Variant
		want     string
	}{
		{name: "same steps and variants", want: "trusted"},
		{name: "a step's brief", steps: []campaign.Step{{StepNo: 1, Brief: "A different opening."}},
			want: "review_all"},
		{name: "a variant's brief", variants: []campaign.Variant{{Name: "default", Brief: "Lead with speed.",
			Active: true}}, want: "review_all"},
		{name: "a new variant", variants: []campaign.Variant{{Name: "default", Active: true},
			{Name: "speed", Active: true}}, want: "review_all"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := newEnv(t)
			saved := e.campaign(t, validCampaign("Dentists"))
			e.exec(t, `UPDATE campaigns SET trust = 'trusted' WHERE id = ?`, saved.ID)
			e.clock.Advance(time.Hour)
			saved.DailyCap = 10

			if _, err := e.svc.Save(t.Context(), saved, tt.steps, tt.variants); err != nil {
				t.Fatalf("Save: %v", err)
			}

			var trust string
			var since sql.NullInt64
			if err := e.db.QueryRowContext(t.Context(), `SELECT trust, trust_since_at FROM campaigns WHERE id = ?`,
				saved.ID).Scan(&trust, &since); err != nil {
				t.Fatalf("reading trust: %v", err)
			}
			es, err := e.log.List(t.Context(), actionlog.Filter{Types: []string{actionlog.CampaignTrustChanged}})
			if err != nil {
				t.Fatalf("listing actions: %v", err)
			}
			if trust != tt.want {
				t.Fatalf("trust = %s, want %s", trust, tt.want)
			}
			if tt.want == "trusted" {
				if since.Valid || len(es) != 0 {
					t.Errorf("trust_since_at = %v and %d campaign.trust_changed actions, want neither", since, len(es))
				}
				return
			}
			if want := store.Ms(t0.Add(time.Hour)); since.Int64 != want {
				t.Errorf("trust_since_at = %v, want %d", since, want)
			}
			if len(es) != 1 || es[0].CampaignID != saved.ID || es[0].Detail["from"] != "trusted" ||
				es[0].Detail["to"] != "review_all" || es[0].Detail["cause"] != "steps_changed" {
				t.Errorf("campaign.trust_changed actions = %+v, want one from trusted to review_all for steps_changed", es)
			}
		})
	}
}

// strategy inserts an approved strategy version and returns its id.
func (e env) strategy(t *testing.T) int64 {
	t.Helper()
	return e.exec(t, `INSERT INTO strategies (version, status, origin, dictated_text, sections_json, missing_json,
		fail_reason, created_at) VALUES (1, 'approved', 'bot', '', '[]', '[]', '', 0)`)
}

func TestSaveAcceptsWebSourceAndStrategyID(t *testing.T) {
	e := newEnv(t)
	strategyID := e.strategy(t)
	c := validCampaign("Dentists")
	c.Source, c.StrategyID = "web", strategyID
	c.SourceConfig = json.RawMessage(`{"phrases":["dentist in Austin"],"evidence":"quotes"}`)

	saved, err := e.svc.Save(t.Context(), c, nil, nil)
	if err != nil {
		t.Fatalf("Save: %v", err)
	}

	got, _, _, err := e.svc.Get(t.Context(), saved.ID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.Source != "web" || got.StrategyID != strategyID {
		t.Errorf("Get = source %q, strategy %d; want web, %d", got.Source, got.StrategyID, strategyID)
	}
	list, err := e.svc.List(t.Context())
	if err != nil || len(list) != 1 || list[0].StrategyID != strategyID {
		t.Errorf("List = %+v, %v; want the campaign with strategy %d", list, err, strategyID)
	}
}

func TestSaveStoresNoStrategyAsNull(t *testing.T) {
	e := newEnv(t)
	c := validCampaign("Dentists")
	c.StrategyID = e.strategy(t)
	updated := e.campaign(t, c)
	updated.StrategyID = 0
	if _, err := e.svc.Save(t.Context(), updated, nil, nil); err != nil {
		t.Fatalf("updating: %v", err)
	}
	e.campaign(t, validCampaign("Plumbers"))

	if n := e.count(t, `SELECT COUNT(*) FROM campaigns WHERE strategy_id IS NULL`); n != 2 {
		t.Errorf("campaigns without a strategy stored as NULL = %d, want 2", n)
	}
	if got, _, _, err := e.svc.Get(t.Context(), updated.ID); err != nil || got.StrategyID != 0 {
		t.Errorf("Get = strategy %d, %v; want 0", got.StrategyID, err)
	}
}

func TestSaveRefusesAnUnusableSourceConfig(t *testing.T) {
	e := newEnv(t)
	tests := []struct{ name, source, config string }{
		{"osm config that is not JSON", "osm", `{"areas":`},
		{"osm areas of the wrong shape", "osm", `{"areas":"Austin"}`},
		{"web config that is not JSON", "web", `phrases`},
		{"osm naming another evidence", "osm", `{"evidence":"guess"}`},
		{"web naming empty evidence", "web", `{"evidence":""}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := validCampaign("Dentists")
			c.Source, c.SourceConfig = tt.source, json.RawMessage(tt.config)
			if _, err := e.svc.Save(t.Context(), c, nil, nil); err == nil || !strings.Contains(err.Error(), "source config") {
				t.Errorf("Save error = %v, want one about the source config", err)
			}
		})
	}
	if n := e.count(t, `SELECT COUNT(*) FROM campaigns`); n != 0 {
		t.Errorf("campaigns stored = %d, want 0", n)
	}
}

func TestPostsCampaignNeedsABrowserChannelAndPhrases(t *testing.T) {
	e := newEnv(t)
	phrase100 := strings.Repeat("a", 100)
	phrase101 := strings.Repeat("é", 101)
	tenPhrases := make([]string, 10)
	for i := range tenPhrases {
		tenPhrases[i] = "looking for help " + string(rune('a'+i))
	}
	elevenPhrases := append(append([]string{}, tenPhrases...), "one too many")
	marshalPhrases := func(ps []string) json.RawMessage {
		b, err := json.Marshal(map[string][]string{"phrases": ps})
		if err != nil {
			t.Fatalf("marshalling phrases: %v", err)
		}
		return b
	}

	postsCampaign := func(name, ch string, cfg json.RawMessage) campaign.Campaign {
		return campaign.Campaign{
			Name: name, Segment: "A", Source: "posts", Channel: ch,
			SourceConfig: cfg, DailyCap: 10, MinScore: 0, Status: "active",
		}
	}

	invalid := []struct {
		name    string
		c       campaign.Campaign
		wantErr string
	}{
		{"email channel with posts source", postsCampaign("BadEmail", "email", marshalPhrases([]string{"need a site"})), "channel"},
		{"unknown browser channel", postsCampaign("BadChan", "mastodon", marshalPhrases([]string{"need a site"})), "channel"},
		{"linkedin channel with manual source", campaign.Campaign{
			Name: "BadManual", Segment: "A", Source: "manual", Channel: "linkedin",
			DailyCap: 10, Status: "active",
		}, "channel"},
		{"malformed json config", postsCampaign("BadJSON", "linkedin", json.RawMessage(`{"phrases":`)), "source config"},
		{"no phrases", postsCampaign("NoPhrases", "linkedin", json.RawMessage(`{}`)), "phrases"},
		{"empty phrases list", postsCampaign("EmptyList", "linkedin", marshalPhrases([]string{})), "phrases"},
		{"eleven phrases", postsCampaign("TooMany", "linkedin", marshalPhrases(elevenPhrases)), "phrases"},
		{"blank phrase", postsCampaign("Blank", "linkedin", marshalPhrases([]string{"valid", "   "})), "phrase"},
		{"phrase over 100 runes", postsCampaign("TooLong", "linkedin", marshalPhrases([]string{phrase101})), "100"},
	}
	for _, tt := range invalid {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := e.svc.Save(t.Context(), tt.c, nil, nil); err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("Save error = %v, want one mentioning %q", err, tt.wantErr)
			}
		})
	}
	if n := e.count(t, `SELECT COUNT(*) FROM campaigns`); n != 0 {
		t.Fatalf("invalid campaigns stored = %d, want 0", n)
	}

	one := postsCampaign("OnePhrase", "linkedin", marshalPhrases([]string{phrase100}))
	savedOne, err := e.svc.Save(t.Context(), one, nil, nil)
	if err != nil {
		t.Fatalf("Save valid 1-phrase posts campaign: %v", err)
	}
	ten := postsCampaign("TenPhrases", "linkedin", marshalPhrases(tenPhrases))
	if _, err := e.svc.Save(t.Context(), ten, nil, nil); err != nil {
		t.Fatalf("Save valid 10-phrase posts campaign: %v", err)
	}
	got, _, _, err := e.svc.Get(t.Context(), savedOne.ID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.Source != "posts" || got.Channel != "linkedin" {
		t.Errorf("Get = source %q channel %q, want posts linkedin", got.Source, got.Channel)
	}
}
