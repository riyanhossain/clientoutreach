package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"testing"
	"testing/fstest"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/api/apitest"
	"github.com/riyanhossain/clientoutreach/internal/app"
	"github.com/riyanhossain/clientoutreach/internal/campaign"
	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/config"
	"github.com/riyanhossain/clientoutreach/internal/fleetclient"
)

type campaignTestRegistry struct{}

func (*campaignTestRegistry) Check(context.Context, fleetclient.CheckRequest) (fleetclient.CheckResult, error) {
	return fleetclient.CheckResult{Allowed: true}, nil
}
func (*campaignTestRegistry) Suppress(context.Context, fleetclient.Suppression) (bool, error) {
	return true, nil
}
func (*campaignTestRegistry) Claim(context.Context, fleetclient.Claim) (fleetclient.CheckResult, error) {
	return fleetclient.CheckResult{Allowed: true}, nil
}
func (*campaignTestRegistry) PauseServer(context.Context, fleetclient.ServerPause) error  { return nil }
func (*campaignTestRegistry) ResumeServer(context.Context, fleetclient.ServerPause) error { return nil }

type campaignTestBrowsers struct{}

func (*campaignTestBrowsers) Lease(context.Context, string) (fleetclient.Lease, error) {
	return fleetclient.Lease{}, fleetclient.ErrNoEnvironment
}
func (*campaignTestBrowsers) Release(context.Context, string, string) error { return nil }
func (*campaignTestBrowsers) Act(context.Context, fleetclient.Act) (fleetclient.ActResult, error) {
	return fleetclient.ActResult{}, nil
}
func (*campaignTestBrowsers) Read(context.Context, fleetclient.Read) ([]fleetclient.ReadItem, error) {
	return nil, nil
}
func (*campaignTestBrowsers) Accounts(context.Context, string) ([]fleetclient.Account, error) {
	return nil, nil
}

type campaignTestAuth struct{}

func (campaignTestAuth) Routes(*http.ServeMux) {}

func campaignTestApp(t *testing.T, id string) *app.App {
	t.Helper()
	dir := t.TempDir()
	registry := &campaignTestRegistry{}
	browsers := &campaignTestBrowsers{}
	cfg := config.Config{
		DataDir: dir, DBPath: filepath.Join(dir, "outreach.db"), SecretsPath: filepath.Join(dir, "secrets.env"),
		Registry: fleetclient.Local(fleetclient.LocalDeps{Registry: registry, Browsers: browsers}, id),
	}
	a, err := app.Build(t.Context(), cfg, app.Options{Clock: clock.NewFake(time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC))})
	if err != nil {
		t.Fatalf("building app %s: %v", id, err)
	}
	t.Cleanup(func() { _ = a.Close() })
	return a
}

func campaignTestHandler(t *testing.T, agents apitest.Agents) http.Handler {
	t.Helper()
	return New(Deps{
		Agents: agents,
		Gate:   func(h http.Handler) http.Handler { return h },
		Auth:   campaignTestAuth{},
		UI:     fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte("ok")}},
	})
}

func campaignRequest(t *testing.T, h http.Handler, method, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var raw []byte
	if body != nil {
		var err error
		raw, err = json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
	}
	req := httptest.NewRequest(method, path, bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestCampaignsCompareShowsRangesAsToday(t *testing.T) {
	a := campaignTestApp(t, "ag_campaigns_a")
	svc := a.Services().Campaigns
	if _, err := svc.Save(t.Context(), campaign.Campaign{
		Name: "Example clinics", Segment: "A", Source: "osm", Channel: "email",
		Countries: []string{"US"}, DailyCap: 5, MinScore: 50, Status: "active",
	}, nil, nil); err != nil {
		t.Fatalf("saving campaign: %v", err)
	}
	h := campaignTestHandler(t, apitest.Agents{"ag_campaigns_a": a})
	rec := campaignRequest(t, h, http.MethodGet, "/api/agents/ag_campaigns_a/campaigns", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET campaigns = %d: %s", rec.Code, rec.Body.String())
	}
	var body struct {
		Campaigns []struct {
			Name     string `json:"name"`
			Positive struct {
				Words string `json:"words"`
			} `json:"positive"`
		} `json:"campaigns"`
	}
	apitest.JSON(t, rec, &body)
	if len(body.Campaigns) != 1 || body.Campaigns[0].Name != "Example clinics" {
		t.Fatalf("campaigns = %+v", body.Campaigns)
	}
	if body.Campaigns[0].Positive.Words != "0 of 0: too few to say" {
		t.Errorf("positive words = %q", body.Campaigns[0].Positive.Words)
	}
}

func TestSaveCampaignAsToday(t *testing.T) {
	a := campaignTestApp(t, "ag_save_a")
	h := campaignTestHandler(t, apitest.Agents{"ag_save_a": a})
	rec := campaignRequest(t, h, http.MethodPost, "/api/agents/ag_save_a/campaigns", map[string]any{
		"name": "Example clinics", "segment": "A", "source": "osm", "channel": "email",
		"countries": []string{"US"}, "daily_cap": 5, "min_score": 50, "status": "draft",
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST campaign = %d: %s", rec.Code, rec.Body.String())
	}
	all, err := a.Services().Campaigns.List(t.Context())
	if err != nil || len(all) != 1 || all[0].Name != "Example clinics" {
		t.Fatalf("saved campaigns = %+v, %v", all, err)
	}
}

func TestTrustOnlyAsToday(t *testing.T) {
	a := campaignTestApp(t, "ag_trust_a")
	svc := a.Services().Campaigns
	c, err := svc.Save(t.Context(), campaign.Campaign{
		Name: "Example clinics", Segment: "A", Source: "manual", Channel: "email",
		Countries: []string{"US"}, DailyCap: 5, MinScore: 50, Status: "draft",
	}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.Services().Approvals.SetTrust(t.Context(), c.ID, "trusted", "owner"); err != nil {
		t.Fatal(err)
	}
	h := campaignTestHandler(t, apitest.Agents{"ag_trust_a": a})

	rec := campaignRequest(t, h, http.MethodPatch, "/api/agents/ag_trust_a/campaigns/"+strconv.FormatInt(c.ID, 10),
		map[string]any{"trust": "trusted"})
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("raising trust = %d: %s", rec.Code, rec.Body.String())
	}
	level, _, err := a.Services().Approvals.Trust(t.Context(), c.ID)
	if err != nil || level != "trusted" {
		t.Fatalf("trust after rejected raise = %q, %v", level, err)
	}

	rec = campaignRequest(t, h, http.MethodPatch, "/api/agents/ag_trust_a/campaigns/"+strconv.FormatInt(c.ID, 10),
		map[string]any{"trust": "review_all"})
	if rec.Code != http.StatusOK {
		t.Fatalf("returning to review all = %d: %s", rec.Code, rec.Body.String())
	}
	level, _, err = a.Services().Approvals.Trust(t.Context(), c.ID)
	if err != nil || level != "review_all" {
		t.Fatalf("trust after review all = %q, %v", level, err)
	}
}

func TestCampaignSaysWhetherTrustSendsAlone(t *testing.T) {
	a := campaignTestApp(t, "ag_trust_b")
	c, err := a.Services().Campaigns.Save(t.Context(), campaign.Campaign{
		Name: "Example clinics", Segment: "A", Source: "manual", Channel: "email",
		Countries: []string{"US"}, DailyCap: 5, MinScore: 50, Status: "active",
	}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.Services().Approvals.SetTrust(t.Context(), c.ID, "trusted", "owner"); err != nil {
		t.Fatal(err)
	}
	h := campaignTestHandler(t, apitest.Agents{"ag_trust_b": a})
	for _, on := range []bool{false, true} {
		if err := a.Services().Settings.Set(t.Context(), "send_without_review", on); err != nil {
			t.Fatal(err)
		}
		rec := campaignRequest(t, h, http.MethodGet, "/api/agents/ag_trust_b/campaigns/"+strconv.FormatInt(c.ID, 10), nil)
		var got struct {
			Trust struct {
				Level             string `json:"level"`
				SendWithoutReview bool   `json:"send_without_review"`
			} `json:"trust"`
		}
		apitest.JSON(t, rec, &got)
		if got.Trust.Level != "trusted" || got.Trust.SendWithoutReview != on {
			t.Errorf("trust with the setting %v = %+v, want trusted and send_without_review %v", on, got.Trust, on)
		}
	}
}

func TestCampaignRoutesDoNotCrossAgents(t *testing.T) {
	a := campaignTestApp(t, "ag_campaign_a")
	b := campaignTestApp(t, "ag_campaign_b")
	if _, err := a.Services().Campaigns.Save(t.Context(), campaign.Campaign{
		Name: "Agent A marker", Segment: "A", Source: "manual", Channel: "email",
		Countries: []string{"US"}, DailyCap: 5, MinScore: 50, Status: "draft",
	}, nil, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Services().Campaigns.Save(t.Context(), campaign.Campaign{
		Name: "Agent B marker", Segment: "A", Source: "manual", Channel: "email",
		Countries: []string{"US"}, DailyCap: 5, MinScore: 50, Status: "draft",
	}, nil, nil); err != nil {
		t.Fatal(err)
	}
	h := campaignTestHandler(t, apitest.Agents{"ag_campaign_a": a, "ag_campaign_b": b})
	apitest.CrossAgent(t, h, "/api/agents/{id}/campaigns", "ag_campaign_a", "ag_campaign_b", "Agent A marker")
}
