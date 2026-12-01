package web_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/campaign"
	"github.com/riyanhossain/clientoutreach/internal/leads"
	"github.com/riyanhossain/clientoutreach/internal/message"
	"github.com/riyanhossain/clientoutreach/internal/sources/osm"
	"github.com/riyanhossain/clientoutreach/internal/store"
)

func TestCreateCampaignWithDefaultsShowsThreeSteps(t *testing.T) {
	f := newCampaignFixture(t)

	where := redirectTo(t, f.postForm(t, "/campaigns", "/campaigns/new", campaignForm("Example clinics")))

	c, steps, _ := f.onlyCampaign(t)
	if want := fmt.Sprintf("/campaigns/%d", c.ID); where != want {
		t.Errorf("redirected to %q, want %q", where, want)
	}
	page := f.get(t, where)
	for _, st := range steps {
		day := fmt.Sprintf(`name="step_offset" value="%d"`, st.OffsetDays)
		if !strings.Contains(page, day) || !strings.Contains(text(page), st.Brief) {
			t.Errorf("page does not show step %d: day %d, %q", st.StepNo, st.OffsetDays, st.Brief)
		}
	}
	if len(steps) != 3 {
		t.Errorf("saved %d steps, want the default 3", len(steps))
	}
	if strip := `aria-label="Planned day 0, Planned day 4, Planned day 10"`; !strings.Contains(page, strip) {
		t.Errorf("page lacks the sequence strip %s", strip)
	}
}

func TestCampaignsListShowsStatusAndEnrolmentCounts(t *testing.T) {
	f := newCampaignFixture(t)
	c := f.saveCampaign(t, "Example clinics", nil)
	v := f.variantID(t, c.ID, "default")
	for i, status := range []string{"active", "active", "stopped"} {
		f.enroll(t, f.addLead(t, i), c.ID, v, status)
	}
	f.clk.Advance(time.Second)

	row := element(t, f.get(t, "/campaigns"), "tr", "Example clinics")

	for _, want := range []string{"Email", "Active", "3", "0 waiting", "0 of 0: too few to say"} {
		if !strings.Contains(row, want) {
			t.Errorf("campaign row %q lacks %q", row, want)
		}
	}
}

func TestCampaignValidationErrorsKeepEnteredValues(t *testing.T) {
	f := newCampaignFixture(t)
	form := campaignForm("Example clinics")
	form.Set("daily_cap", "80")

	page := okBody(t, f.postForm(t, "/campaigns", "/campaigns/new", form))

	if field := element(t, page, "div", `name="daily_cap"`); !strings.Contains(field, "daily cap 80 is not from 1 to 50") {
		t.Errorf("daily cap field %q does not show the error", field)
	}
	for _, kept := range []string{`name="daily_cap" value="80"`, `name="name" value="Example clinics"`} {
		if !strings.Contains(page, kept) {
			t.Errorf("page lost the entered value %s", kept)
		}
	}
	if all, err := f.campaigns.List(t.Context()); err != nil || len(all) != 0 {
		t.Errorf("campaigns after a refused save: %v, %v; want none", all, err)
	}
}

func TestFindAreaStoresResolvedArea(t *testing.T) {
	f := newCampaignFixture(t)
	form := campaignForm("Example clinics")
	form.Set("find", "1")
	form.Set("find_place", "Austin, Texas")
	form.Set("find_country", "US")

	redirectTo(t, f.postForm(t, "/campaigns", "/campaigns/new", form))

	c, _, _ := f.onlyCampaign(t)
	var cfg struct{ Areas []osm.Area }
	if err := json.Unmarshal(c.SourceConfig, &cfg); err != nil {
		t.Fatalf("decoding source config %s: %v", c.SourceConfig, err)
	}
	want := osm.Area{Country: "US", Name: "Austin, Texas", OSMAreaID: austinAreaID}
	if c.Source != "osm" || len(cfg.Areas) != 1 || cfg.Areas[0] != want {
		t.Errorf("source %q with areas %+v, want osm with %+v", c.Source, cfg.Areas, want)
	}
}

func TestUnknownAreaShowsMessage(t *testing.T) {
	f := newCampaignFixture(t)
	form := campaignForm("Example clinics")
	form.Set("find", "1")
	form.Set("find_place", "Nowhere")
	form.Set("find_country", "US")

	page := text(okBody(t, f.postForm(t, "/campaigns", "/campaigns/new", form)))

	if !strings.Contains(page, "No place called Nowhere was found in United States.") {
		t.Errorf("page does not say the place was not found:\n%s", page)
	}
	if all, err := f.campaigns.List(t.Context()); err != nil || len(all) != 0 {
		t.Errorf("campaigns after an unknown place: %v, %v; want none", all, err)
	}
}

func TestCountryWithEmailOffIsMarked(t *testing.T) {
	f := newCampaignFixture(t)

	page := f.get(t, "/campaigns/new")

	const mark = "No email will be sent here"
	if gb := element(t, page, "label", `name="country" value="GB"`); !strings.Contains(gb, "United Kingdom "+mark) {
		t.Errorf("United Kingdom, whose email mode is off, reads %q", gb)
	}
	us := element(t, page, "label", `name="country" value="US"`)
	if !strings.Contains(us, "United States Email on") || strings.Contains(us, mark) {
		t.Errorf("United States, whose email mode is on, reads %q", us)
	}
}

func TestActivationWarningsAreShownButDoNotBlock(t *testing.T) {
	f := newCampaignFixture(t)
	form := campaignForm("Example clinics")
	form.Set("status", "active")
	form.Set("country", "GB") // email is off there

	where := redirectTo(t, f.postForm(t, "/campaigns", "/campaigns/new", form))

	if c, _, _ := f.onlyCampaign(t); c.Status != "active" {
		t.Errorf("status %q, want active despite the warnings", c.Status)
	}
	page := text(f.get(t, where))
	for _, warning := range []string{
		"Your profile is missing details drafting needs.",
		"No model is set for scoring or drafting.",
		"The email channel is not working.",
		"None of this campaign's countries allows email.",
	} {
		if !strings.Contains(page, warning) {
			t.Errorf("page lacks the warning %q", warning)
		}
	}
}

func TestCampaignDetailShowsVariantCountsWithoutPercentages(t *testing.T) {
	f := newCampaignFixture(t)
	c := f.saveCampaign(t, "Example clinics", []campaign.Variant{
		{Name: "Lead with page speed", Brief: "Open with how long the page takes to load.", Active: true},
		{Name: "Lead with the phone layout", Brief: "Open with the site on a phone.", Active: true},
	})
	speed := f.variantID(t, c.ID, "Lead with page speed")
	for i, stage := range []leads.Stage{"positive", "replied", "found"} {
		lead := f.addLead(t, i)
		e := f.enroll(t, lead, c.ID, speed, "active")
		if stage != "found" {
			f.sent(t, lead, e)
			f.setStage(t, lead, stage)
		}
	}

	page := f.get(t, fmt.Sprintf("/campaigns/%d", c.ID))

	for name, want := range map[string]string{
		"Lead with page speed":       "3 2 2 1",
		"Lead with the phone layout": "0 0 0 0",
	} {
		row := element(t, page, "tr", name)
		if !strings.Contains(row, want) {
			t.Errorf("row %q lacks enrolled, sent, replied and positive %q", row, want)
		}
		if strings.Contains(row, "%") {
			t.Errorf("row %q shows a percentage", row)
		}
	}
}

func TestCampaignNameBriefAndPlaceAreEscaped(t *testing.T) {
	f := newCampaignFixture(t)
	const evil = `<script>alert(1)</script>`
	c, err := f.campaigns.Save(t.Context(), campaign.Campaign{Name: evil, Segment: "A", Source: "osm", Channel: "email",
		SourceConfig: []byte(`{"areas":[{"country":"US","name":"<script>alert(1)</script>","osm_area_id":1}],"categories":[]}`),
		DailyCap:     5, MinScore: 50, Status: "draft"}, nil, []campaign.Variant{{Name: "default", Brief: evil, Active: true}})
	if err != nil {
		t.Fatalf("saving campaign: %v", err)
	}

	for _, path := range []string{"/campaigns", fmt.Sprintf("/campaigns/%d", c.ID)} {
		if page := f.get(t, path); strings.Contains(page, evil) {
			t.Errorf("%s contains the unescaped text %s", path, evil)
		}
	}
}

func TestCampaignEditKeepsStrategyAndSource(t *testing.T) {
	f := newCampaignFixture(t)
	var strategyID int64
	err := f.db.QueryRowContext(t.Context(), `INSERT INTO strategies
		(version, status, origin, dictated_text, sections_json, missing_json, fail_reason, created_at, decided_at)
		VALUES (1, 'approved', 'bot', '', '[]', '[]', '', ?, ?) RETURNING id`,
		store.Ms(t0), store.Ms(t0)).Scan(&strategyID)
	if err != nil {
		t.Fatalf("inserting strategy: %v", err)
	}

	// 1. Editing a strategy-created web campaign keeps StrategyID, Source "web", and its SourceConfig.
	webCfg, err := json.Marshal(campaign.SourceConfig{
		Phrases:  []string{"dental clinic austin tx"},
		Pages:    []string{"https://austinclinics.example/directory"},
		Evidence: campaign.EvidenceQuotes,
		Fit:      "Mentions phone-only booking.",
	})
	if err != nil {
		t.Fatalf("encoding web config: %v", err)
	}
	webCamp, err := f.campaigns.Save(t.Context(), campaign.Campaign{
		Name: "Web clinics", Segment: "A", Source: "web", SourceConfig: webCfg, Channel: "email",
		Countries: []string{"US"}, DailyCap: 20, MinScore: 60, Status: "active", StrategyID: strategyID,
	}, nil, []campaign.Variant{{Name: "Angle 1", Brief: "Open with booking quote", Active: true}})
	if err != nil {
		t.Fatalf("saving web campaign: %v", err)
	}

	editWeb := campaignForm("Web clinics renamed")
	editWeb.Set("status", "paused")
	editWeb.Set("daily_cap", "15")
	editWeb.Set("variant_name", "Angle 1")
	editWeb.Set("variant_brief", "Open with booking quote")
	editWeb.Set("variant_active", "0")
	redirectTo(t, f.postForm(t, fmt.Sprintf("/campaigns/%d", webCamp.ID), fmt.Sprintf("/campaigns/%d", webCamp.ID), editWeb))

	gotWeb, _, _, err := f.campaigns.Get(t.Context(), webCamp.ID)
	if err != nil {
		t.Fatalf("Get web campaign: %v", err)
	}
	var gotWebCfg campaign.SourceConfig
	if err := json.Unmarshal(gotWeb.SourceConfig, &gotWebCfg); err != nil {
		t.Fatalf("decoding saved web config: %v", err)
	}
	if gotWeb.StrategyID != strategyID || gotWeb.Source != "web" || gotWeb.Status != "paused" || gotWeb.DailyCap != 15 {
		t.Errorf("edited web campaign = %+v, want StrategyID %d, Source web, paused, cap 15", gotWeb, strategyID)
	}
	if gotWebCfg.Evidence != campaign.EvidenceQuotes || gotWebCfg.Fit != "Mentions phone-only booking." ||
		len(gotWebCfg.Phrases) != 1 || len(gotWebCfg.Pages) != 1 {
		t.Errorf("edited web SourceConfig = %+v", gotWebCfg)
	}

	// 2. Editing a strategy-created osm quotes campaign keeps StrategyID, Evidence "quotes" and Fit.
	osmQuotesCfg, err := json.Marshal(campaign.SourceConfig{
		Areas:      []osm.Area{{Country: "US", Name: "Austin, Texas", OSMAreaID: austinAreaID}},
		Categories: []string{"amenity=dentist"},
		Evidence:   campaign.EvidenceQuotes,
		Fit:        "Mentions manual appointment requests.",
	})
	if err != nil {
		t.Fatalf("encoding osm quotes config: %v", err)
	}
	osmCamp, err := f.campaigns.Save(t.Context(), campaign.Campaign{
		Name: "OSM quotes clinics", Segment: "A", Source: "osm", SourceConfig: osmQuotesCfg, Channel: "email",
		Countries: []string{"US"}, DailyCap: 20, MinScore: 60, Status: "active", StrategyID: strategyID,
	}, nil, []campaign.Variant{{Name: "Angle 1", Brief: "Open with quote", Active: true}})
	if err != nil {
		t.Fatalf("saving osm quotes campaign: %v", err)
	}

	editOSM := campaignForm("OSM quotes clinics")
	editOSM.Set("daily_cap", "25")
	editOSM.Set("area_name", "Austin, Texas")
	editOSM.Set("area_country", "US")
	editOSM.Set("area_id", fmt.Sprint(austinAreaID))
	editOSM.Set("category", "amenity=dentist")
	editOSM.Set("variant_name", "Angle 1")
	editOSM.Set("variant_brief", "Open with quote")
	editOSM.Set("variant_active", "0")
	redirectTo(t, f.postForm(t, fmt.Sprintf("/campaigns/%d", osmCamp.ID), fmt.Sprintf("/campaigns/%d", osmCamp.ID), editOSM))

	gotOSM, _, _, err := f.campaigns.Get(t.Context(), osmCamp.ID)
	if err != nil {
		t.Fatalf("Get osm quotes campaign: %v", err)
	}
	var gotOSMCfg campaign.SourceConfig
	if err := json.Unmarshal(gotOSM.SourceConfig, &gotOSMCfg); err != nil {
		t.Fatalf("decoding saved osm config: %v", err)
	}
	if gotOSM.StrategyID != strategyID || gotOSM.Source != "osm" || gotOSM.DailyCap != 25 {
		t.Errorf("edited osm campaign = %+v, want StrategyID %d, Source osm, cap 25", gotOSM, strategyID)
	}
	if gotOSMCfg.Evidence != campaign.EvidenceQuotes || gotOSMCfg.Fit != "Mentions manual appointment requests." {
		t.Errorf("edited osm SourceConfig lost quotes evidence or fit: %+v", gotOSMCfg)
	}
}

// saveCampaign stores a valid draft campaign through the service.
func (f campaignFixture) saveCampaign(t *testing.T, name string, variants []campaign.Variant) campaign.Campaign {
	t.Helper()
	c, err := f.campaigns.Save(t.Context(), campaign.Campaign{Name: name, Segment: "A", Source: "manual",
		Channel: "email", Countries: []string{"US"}, DailyCap: 5, MinScore: 50, Status: "active"}, nil, variants)
	if err != nil {
		t.Fatalf("saving campaign: %v", err)
	}
	return c
}

func (f campaignFixture) variantID(t *testing.T, campaignID int64, name string) int64 {
	t.Helper()
	_, _, variants, err := f.campaigns.Get(t.Context(), campaignID)
	if err != nil {
		t.Fatalf("getting campaign: %v", err)
	}
	for _, v := range variants {
		if v.Name == name {
			return v.ID
		}
	}
	t.Fatalf("campaign %d has no variant %q", campaignID, name)
	return 0
}

// addLead stores the i-th example business.
func (f campaignFixture) addLead(t *testing.T, i int) int64 {
	t.Helper()
	l, _, err := f.leads.Upsert(t.Context(), leads.NewLead{Kind: "business", Name: fmt.Sprintf("Example Dental %d", i),
		Website: fmt.Sprintf("https://dental%d.example.com", i), Country: "US", Segment: "A", Source: "manual",
		SourceRef: fmt.Sprintf("dental%d.example.com", i)})
	if err != nil {
		t.Fatalf("adding lead: %v", err)
	}
	return l.ID
}

// enroll stores an enrolment directly, so the test picks its variant.
func (f campaignFixture) enroll(t *testing.T, leadID, campaignID, variantID int64, status string) int64 {
	t.Helper()
	res, err := f.db.ExecContext(t.Context(), `INSERT INTO enrollments
		(lead_id, campaign_id, variant_id, status, stop_reason, created_at, updated_at) VALUES (?, ?, ?, ?, '', ?, ?)`,
		leadID, campaignID, variantID, status, store.Ms(t0), store.Ms(t0))
	if err != nil {
		t.Fatalf("enrolling lead %d: %v", leadID, err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		t.Fatalf("enrolling lead %d: %v", leadID, err)
	}
	return id
}

// sent stores a sent first email of enrolment e.
func (f campaignFixture) sent(t *testing.T, leadID, e int64) {
	t.Helper()
	_, err := f.messages.Insert(t.Context(), message.Message{LeadID: leadID, EnrollmentID: e, Channel: "email",
		Direction: "out", StepNo: 1, To: "owner@dental.example.com", From: "outreach@example.com", Subject: "Your site",
		Body: "Hello", Status: message.StatusSent, SentAt: t0})
	if err != nil {
		t.Fatalf("storing a sent message: %v", err)
	}
}

func (f campaignFixture) setStage(t *testing.T, leadID int64, stage leads.Stage) {
	t.Helper()
	if _, err := f.db.ExecContext(t.Context(), `UPDATE leads SET stage = ? WHERE id = ?`, stage, leadID); err != nil {
		t.Fatalf("setting stage of lead %d: %v", leadID, err)
	}
}
