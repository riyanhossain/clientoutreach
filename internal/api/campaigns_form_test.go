package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/api/apitest"
	"github.com/riyanhossain/clientoutreach/internal/campaign"
)

type campaignFormDetail struct {
	ID           int64           `json:"id"`
	Source       string          `json:"source"`
	SourceConfig json.RawMessage `json:"source_config"`
	Steps        []struct {
		OffsetDays int    `json:"offset_days"`
		Brief      string `json:"brief"`
	} `json:"steps"`
	Trust struct {
		Level string `json:"level"`
	} `json:"trust"`
	Warnings []string `json:"warnings"`
}

func campaignFormGet(t *testing.T, h http.Handler, agent string, id int64) campaignFormDetail {
	t.Helper()
	rec := campaignRequest(t, h, http.MethodGet, "/api/agents/"+agent+"/campaigns/"+strconv.FormatInt(id, 10), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET campaign = %d: %s", rec.Code, rec.Body.String())
	}
	var d campaignFormDetail
	apitest.JSON(t, rec, &d)
	return d
}

func campaignFormCreate(t *testing.T, h http.Handler, agent string, body map[string]any) int64 {
	t.Helper()
	rec := campaignRequest(t, h, http.MethodPost, "/api/agents/"+agent+"/campaigns", body)
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST campaign = %d: %s", rec.Code, rec.Body.String())
	}
	var created struct {
		ID int64 `json:"id"`
	}
	apitest.JSON(t, rec, &created)
	return created.ID
}

func campaignFormFields(t *testing.T, rec *httptest.ResponseRecorder) map[string]string {
	t.Helper()
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("save = %d, want 422: %s", rec.Code, rec.Body.String())
	}
	var body struct {
		Error struct {
			Fields map[string]string `json:"fields"`
		} `json:"error"`
	}
	apitest.JSON(t, rec, &body)
	return body.Error.Fields
}

func emailCampaignBody(name string) map[string]any {
	return map[string]any{
		"name": name, "segment": "A", "channel": "email", "status": "draft",
		"countries": []string{"US"}, "daily_cap": 5, "min_score": 50,
	}
}

func TestSaveCampaignKeepsAreasCategoriesAndPhrases(t *testing.T) {
	a := campaignTestApp(t, "ag_form_a")
	h := campaignTestHandler(t, apitest.Agents{"ag_form_a": a})
	austin := map[string]any{"country": "US", "name": "Austin, Texas", "osm_area_id": 3600113314,
		"bbox": []float64{-98.03, 30.09, -97.56, 30.51}}
	body := emailCampaignBody("Example dentists")
	body["source"] = "osm"
	body["source_config"] = map[string]any{"areas": []any{austin}, "categories": []string{"amenity=dentist"},
		"evidence": "quotes", "fit": "Clinics with an old site"}
	id := campaignFormCreate(t, h, "ag_form_a", body)

	var cfg campaign.SourceConfig
	if err := json.Unmarshal(campaignFormGet(t, h, "ag_form_a", id).SourceConfig, &cfg); err != nil {
		t.Fatal(err)
	}
	if len(cfg.Areas) != 1 || cfg.Areas[0].OSMAreaID != 3600113314 || cfg.Areas[0].BBox[0] != -98.03 ||
		!slices.Equal(cfg.Categories, []string{"amenity=dentist"}) || cfg.Evidence != "quotes" || cfg.Fit == "" {
		t.Fatalf("saved config = %+v", cfg)
	}

	// The screen sends the whole config back with one area removed and a category added.
	rec := campaignRequest(t, h, http.MethodPatch, "/api/agents/ag_form_a/campaigns/"+strconv.FormatInt(id, 10), map[string]any{
		"source": "osm", "source_config": map[string]any{"areas": []any{}, "categories": []string{"amenity=dentist", "craft=plumber"},
			"evidence": "quotes", "fit": "Clinics with an old site"},
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("PATCH = %d: %s", rec.Code, rec.Body.String())
	}
	cfg = campaign.SourceConfig{}
	if err := json.Unmarshal(campaignFormGet(t, h, "ag_form_a", id).SourceConfig, &cfg); err != nil {
		t.Fatal(err)
	}
	if len(cfg.Areas) != 0 || len(cfg.Categories) != 2 || cfg.Evidence != "quotes" {
		t.Errorf("config after edit = %+v", cfg)
	}

	posts := map[string]any{"name": "Example posts", "segment": "B", "channel": "linkedin", "source": "posts",
		"status": "draft", "daily_cap": 10, "min_score": 0,
		"source_config": map[string]any{"phrases": []string{"need a new website", "looking for a developer"}}}
	pid := campaignFormCreate(t, h, "ag_form_a", posts)
	var phrases struct {
		Phrases []string `json:"phrases"`
	}
	if err := json.Unmarshal(campaignFormGet(t, h, "ag_form_a", pid).SourceConfig, &phrases); err != nil {
		t.Fatal(err)
	}
	if len(phrases.Phrases) != 2 {
		t.Errorf("phrases = %v", phrases.Phrases)
	}
}

func TestSaveCampaignRefusesAsToday(t *testing.T) {
	a := campaignTestApp(t, "ag_form_a")
	h := campaignTestHandler(t, apitest.Agents{"ag_form_a": a})
	with := func(key string, value any) map[string]any {
		body := emailCampaignBody("Example " + key)
		body[key] = value
		return body
	}
	cases := []struct {
		name          string
		body          map[string]any
		field, prefix string
	}{
		{"category", map[string]any{"name": "Example category", "source": "osm",
			"source_config": map[string]any{"categories": []string{"dentist"}}},
			"categories", "Write each category as key=value, such as amenity=dentist."},
		{"unnamed angle", with("variants", []map[string]any{{"name": "", "brief": "Lead with the slow site", "active": true}}),
			"variants", "Give each angle a name."},
		{"no active angle", with("variants", []map[string]any{{"name": "default", "active": false}}),
			"variants", "a campaign needs at least one active variant"},
		{"empty name", with("name", " "), "name", "campaign name is empty"},
		{"status", with("status", "live"), "status", "status \"live\" is not draft, active or paused"},
		{"country", with("countries", []string{"ZZ"}), "countries", "unknown country \"ZZ\""},
		{"daily cap", with("daily_cap", 0), "daily_cap", "daily cap 0 is not from 1 to 50"},
		{"phrases", map[string]any{"name": "Example phrases", "segment": "B", "channel": "linkedin", "source": "posts",
			"source_config": map[string]any{"phrases": []string{}}}, "phrases", "posts source config needs 1 to 10 phrases, not 0"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			fields := campaignFormFields(t, campaignRequest(t, h, http.MethodPost, "/api/agents/ag_form_a/campaigns", c.body))
			if fields[c.field] != c.prefix {
				t.Errorf("fields = %v, want %s: %q", fields, c.field, c.prefix)
			}
		})
	}
}

func TestCampaignStepsEditableAsToday(t *testing.T) {
	a := campaignTestApp(t, "ag_steps_a")
	h := campaignTestHandler(t, apitest.Agents{"ag_steps_a": a})
	body := emailCampaignBody("Example steps")
	body["steps"] = []map[string]any{{"offset_days": 0, "brief": "Open"}, {"offset_days": 3, "brief": "Follow up"},
		{"offset_days": 8, "brief": "Close"}}
	id := campaignFormCreate(t, h, "ag_steps_a", body)
	if got := campaignFormGet(t, h, "ag_steps_a", id).Steps; len(got) != 3 || got[2].OffsetDays != 8 {
		t.Fatalf("steps on create = %+v", got)
	}
	if err := a.Services().Approvals.SetTrust(t.Context(), id, "trusted", "owner"); err != nil {
		t.Fatal(err)
	}
	path := "/api/agents/ag_steps_a/campaigns/" + strconv.FormatInt(id, 10)

	// Edit one brief and remove the last step: the campaign goes back to review all.
	rec := campaignRequest(t, h, http.MethodPatch, path, map[string]any{"steps": []map[string]any{
		{"offset_days": 0, "brief": "Open, shorter"}, {"offset_days": 4, "brief": "Follow up"}}})
	if rec.Code != http.StatusOK {
		t.Fatalf("PATCH steps = %d: %s", rec.Code, rec.Body.String())
	}
	got := campaignFormGet(t, h, "ag_steps_a", id)
	if len(got.Steps) != 2 || got.Steps[0].Brief != "Open, shorter" || got.Steps[1].OffsetDays != 4 {
		t.Errorf("steps after edit = %+v", got.Steps)
	}
	if got.Trust.Level != "review_all" {
		t.Errorf("trust after a step change = %q, want review_all", got.Trust.Level)
	}

	// No steps at all means the standard three emails over ten days.
	rec = campaignRequest(t, h, http.MethodPatch, path, map[string]any{"steps": []map[string]any{}})
	if rec.Code != http.StatusOK {
		t.Fatalf("PATCH no steps = %d: %s", rec.Code, rec.Body.String())
	}
	if got := campaignFormGet(t, h, "ag_steps_a", id).Steps; len(got) != 3 || got[2].OffsetDays != 10 {
		t.Errorf("steps after clearing = %+v, want the standard three", got)
	}

	refused := []struct {
		steps []map[string]any
		want  string
	}{
		{[]map[string]any{{"offset_days": 2, "brief": "Open"}}, "step 1 must have offset 0, not 2"},
		{[]map[string]any{{"offset_days": 0, "brief": "Open"}, {"offset_days": 0, "brief": "Again"}}, "step 2 offset must be later than step 1's"},
		{[]map[string]any{{"offset_days": 0, "brief": " "}}, "step 1 brief is empty"},
		{[]map[string]any{{"offset_days": 0, "brief": "a"}, {"offset_days": 1, "brief": "b"}, {"offset_days": 2, "brief": "c"},
			{"offset_days": 3, "brief": "d"}}, "a campaign has one to three steps, not 4"},
	}
	for _, c := range refused {
		fields := campaignFormFields(t, campaignRequest(t, h, http.MethodPatch, path, map[string]any{"steps": c.steps}))
		if fields["steps"] != c.want {
			t.Errorf("fields = %v, want steps: %q", fields, c.want)
		}
	}
}

func TestActiveCampaignWarnsAsToday(t *testing.T) {
	a := campaignTestApp(t, "ag_warn_a")
	h := campaignTestHandler(t, apitest.Agents{"ag_warn_a": a})
	draft := campaignFormCreate(t, h, "ag_warn_a", emailCampaignBody("Example draft"))
	if got := campaignFormGet(t, h, "ag_warn_a", draft).Warnings; len(got) != 0 {
		t.Errorf("draft warnings = %v, want none", got)
	}
	body := emailCampaignBody("Example active")
	body["status"] = "active"
	body["countries"] = []string{}
	got := campaignFormGet(t, h, "ag_warn_a", campaignFormCreate(t, h, "ag_warn_a", body)).Warnings
	for _, want := range []string{
		"Your profile is missing details drafting needs.",
		"No model is set for scoring or drafting.",
		"None of this campaign's countries allows email.",
	} {
		if !slices.Contains(got, want) {
			t.Errorf("warnings = %v, want %q", got, want)
		}
	}
}
