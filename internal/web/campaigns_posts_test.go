package web_test

import (
	"encoding/json"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"testing"
)

func TestCampaignFormSavesPhrases(t *testing.T) {
	f := newCampaignFixture(t)

	// New campaign form offers LinkedIn and phrase inputs.
	newPage := f.get(t, "/campaigns/new?channel=linkedin")
	if !strings.Contains(newPage, `name="channel"`) || !strings.Contains(newPage, `value="linkedin"`) || !strings.Contains(newPage, `name="phrase"`) {
		t.Fatalf("GET /campaigns/new?channel=linkedin lacks channel=linkedin or phrase inputs:\n%s", newPage)
	}

	// Refuses a LinkedIn campaign with no phrases and keeps what was entered.
	emptyPhrases := url.Values{
		"name":      {"Austin clinic owners on LinkedIn"},
		"segment":   {"B"},
		"channel":   {"linkedin"},
		"daily_cap": {"10"},
		"min_score": {"0"},
		"status":    {"active"},
	}
	refusedEmpty := okBody(t, f.postForm(t, "/campaigns", "/campaigns/new?channel=linkedin", emptyPhrases))
	if !strings.Contains(text(refusedEmpty), "phrases") {
		t.Errorf("empty-phrases form did not explain the phrase error:\n%s", text(refusedEmpty))
	}
	if !strings.Contains(refusedEmpty, `value="Austin clinic owners on LinkedIn"`) {
		t.Errorf("refused form lost the entered campaign name:\n%s", refusedEmpty)
	}

	// Refuses a phrase over 100 characters.
	overlong := url.Values{
		"name":      {"Austin clinic owners on LinkedIn"},
		"segment":   {"B"},
		"channel":   {"linkedin"},
		"daily_cap": {"10"},
		"min_score": {"0"},
		"status":    {"active"},
		"phrase":    {strings.Repeat("p", 101)},
	}
	refusedLong := okBody(t, f.postForm(t, "/campaigns", "/campaigns/new?channel=linkedin", overlong))
	if !strings.Contains(text(refusedLong), "100 characters") {
		t.Errorf("overlong-phrase form did not report the 100-character limit:\n%s", text(refusedLong))
	}
	if all, err := f.campaigns.List(t.Context()); err != nil || len(all) != 0 {
		t.Fatalf("campaigns saved after validation errors = %v, %v; want none", all, err)
	}

	// Saves a valid LinkedIn campaign with source "posts" and its phrases through campaign.Save.
	const evilPhrase = `clinic form <script>alert(1)</script>`
	create := url.Values{
		"name":           {"Austin clinic owners on LinkedIn"},
		"segment":        {"B"},
		"channel":        {"linkedin"},
		"daily_cap":      {"10"},
		"min_score":      {"0"},
		"status":         {"active"},
		"phrase":         {"  patients calling to book  ", evilPhrase, ""},
		"variant_name":   {"Helpful clinic note"},
		"variant_brief":  {"Answer the specific booking pain from their post."},
		"variant_active": {"0"},
	}
	where := redirectTo(t, f.postForm(t, "/campaigns", "/campaigns/new?channel=linkedin", create))

	saved, _, variants := f.onlyCampaign(t)
	if want := fmt.Sprintf("/campaigns/%d", saved.ID); where != want {
		t.Fatalf("redirect = %q, want %q", where, want)
	}
	if saved.Channel != "linkedin" || saved.Source != "posts" || saved.Segment != "B" || saved.DailyCap != 10 {
		t.Fatalf("saved campaign = %+v, want Channel=linkedin Source=posts Segment=B DailyCap=10", saved)
	}
	var cfg struct {
		Phrases []string `json:"phrases"`
	}
	if err := json.Unmarshal(saved.SourceConfig, &cfg); err != nil {
		t.Fatalf("decoding saved SourceConfig %s: %v", saved.SourceConfig, err)
	}
	wantPhrases := []string{"patients calling to book", evilPhrase}
	if !slices.Equal(cfg.Phrases, wantPhrases) {
		t.Errorf("saved phrases = %q, want %q", cfg.Phrases, wantPhrases)
	}
	if len(variants) != 1 || variants[0].Name != "Helpful clinic note" {
		t.Errorf("saved variants = %+v, want Helpful clinic note", variants)
	}

	// Saved campaign page escapes phrases, omits email trust/country warnings, and edits cleanly.
	detailRaw := f.get(t, where)
	if strings.Contains(detailRaw, `<script>alert(1)</script>`) {
		t.Fatalf("saved phrase was not escaped on campaign page:\n%s", detailRaw)
	}
	detailPage := text(detailRaw)
	for _, want := range []string{"Austin clinic owners on LinkedIn", "LinkedIn", "patients calling to book", evilPhrase} {
		if !strings.Contains(detailPage, want) {
			t.Errorf("campaign detail lacks %q:\n%s", want, detailPage)
		}
	}
	for _, unwanted := range []string{"Review all", "sends without waiting", "spot check", "None of this campaign's countries allows email."} {
		if strings.Contains(detailPage, unwanted) {
			t.Errorf("LinkedIn campaign detail contains email-only text %q:\n%s", unwanted, detailPage)
		}
	}

	// Updating phrases on POST /campaigns/{id} saves through campaign.Save.
	update := url.Values{
		"name":           {"Austin clinic owners on LinkedIn"},
		"segment":        {"B"},
		"channel":        {"linkedin"},
		"daily_cap":      {"8"},
		"min_score":      {"0"},
		"status":         {"active"},
		"phrase":         {"mobile booking form broken", "appointment request on phone", "patients calling front desk"},
		"variant_name":   {"Helpful clinic note"},
		"variant_brief":  {"Answer the specific booking pain from their post."},
		"variant_active": {"0"},
	}
	redirectTo(t, f.postForm(t, where, where, update))

	updated, _, _, err := f.campaigns.Get(t.Context(), saved.ID)
	if err != nil {
		t.Fatalf("Get updated campaign: %v", err)
	}
	var updatedCfg struct {
		Phrases []string `json:"phrases"`
	}
	if err := json.Unmarshal(updated.SourceConfig, &updatedCfg); err != nil {
		t.Fatalf("decoding updated SourceConfig: %v", err)
	}
	wantUpdated := []string{"mobile booking form broken", "appointment request on phone", "patients calling front desk"}
	if updated.Source != "posts" || updated.Channel != "linkedin" || updated.DailyCap != 8 || !slices.Equal(updatedCfg.Phrases, wantUpdated) {
		t.Errorf("updated campaign = %+v, phrases = %q; want %q", updated, updatedCfg.Phrases, wantUpdated)
	}
}
