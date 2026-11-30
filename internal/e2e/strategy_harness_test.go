package e2e

import (
	"encoding/json"
	"net/url"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/app"
	"github.com/riyanhossain/clientoutreach/internal/campaign"
	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/config"
	"github.com/riyanhossain/clientoutreach/internal/evidence"
	"github.com/riyanhossain/clientoutreach/internal/leads"
	"github.com/riyanhossain/clientoutreach/internal/notify"
	"github.com/riyanhossain/clientoutreach/internal/settings"
	"github.com/riyanhossain/clientoutreach/internal/sources/osm"
	"github.com/riyanhossain/clientoutreach/internal/strategy"
)

const (
	espressoBrief = "We provide quarterly preventive maintenance and water filtration servicing for commercial " +
		"espresso machines in independent specialty cafes and roasteries in Springfield, US. We work on " +
		"multi-group commercial machines on a fixed schedule. We do not sell machines or do residential repairs."

	websiteBrief = "We rebuild outdated websites for independent dental practices in Springfield, US so patients " +
		"can read services and book appointments from a phone."

	dictatedStrategyText = "Reach independent cafes in Springfield, US through Overture coffee shops and the " +
		"Springfield Roasters Guild member list. Gather quotes from their own sites about commercial espresso " +
		"equipment, send up to 10 emails a day in a two-step sequence, and stop when they reply."

	listingPageURL = "http://roasters-guild.example/members"

	copperKettleHost    = "copperkettle.example"
	pinecrestCoffeeHost = "pinecrestcoffee.example"
	sunriseCafeHost     = "sunrisecafe.example"
	brightSmileHost     = "brightsmile.example"

	copperKettleQuote    = "We pull espresso all day on two three-group commercial machines at 12 Oak Street, Springfield, US."
	pinecrestCoffeeQuote = "Hard water scale has forced us to descale our two-group espresso bar twice this quarter."
	sunriseCafeQuote     = "Our downtown bar runs twin commercial espresso groups from 6am every weekday."
	inventedQuote        = "We plan to replace every espresso boiler next month."
	pinecrestAddress     = "44 Maple Lane, Springfield, IL, United States"
)

var espressoProfile = settings.OwnerProfile{
	Name:            "Example Owner",
	BusinessName:    "Apex Espresso Tech",
	BusinessAddress: "100 Example Avenue, Springfield",
	Services:        []string{"Preventive maintenance for commercial espresso machines", "Water filtration servicing"},
}

// strategyHarness runs a real app instance with only the R4 fakes: model,
// Overture, Overpass/Nominatim, and business sites.
type strategyHarness struct {
	*harness
	overture   *fakeOverture
	mapData    *strategyMap
	sites      *fakeSites
	model      *promptModels
	strategies *strategy.Service
	campaigns  *campaign.Service
}

func newStrategyHarness(t *testing.T, ownerProfile settings.OwnerProfile) *strategyHarness {
	t.Helper()
	dir := t.TempDir()
	overtureSrv := newFakeOverture(t, defaultOvertureRows())
	mapSrv := newStrategyMap(t, defaultMapPlaces())
	sitesSrv := newFakeSites(t, defaultSitePages())
	model := newPromptModels()

	h := &harness{
		t:     t,
		ctx:   t.Context(),
		clock: clock.NewFake(start),
		cfg: config.Config{
			DataDir: dir, DBPath: filepath.Join(dir, "outreach.db"),
			SecretsPath: filepath.Join(dir, "secrets.env"), Addr: "127.0.0.1:7878",
		},
	}
	h.opts = app.Options{
		Clock:              h.clock,
		Model:              model,
		OvertureCatalogURL: overtureSrv.catalogURL(),
		OverpassURL:        mapSrv.srv.URL,
		NominatimURL:       mapSrv.srv.URL,
		SiteClient:         siteClient(sitesSrv.srv),
		Notify:             []notify.Option{notify.WithRunner(noDesktop)},
	}
	h.build()
	t.Cleanup(func() {
		if err := h.app.Close(); err != nil {
			t.Errorf("closing the app: %v", err)
		}
	})
	t.Cleanup(h.requireNoFailedJobs)

	st := h.settings()
	h.check(st.SetProfile(h.ctx, ownerProfile), "setting owner profile")
	h.check(st.Set(h.ctx, "working_hours", workingHours), "setting working hours")

	cs := campaign.New(h.db(), st, h.leads(), h.app.Guard(), h.actions(), h.clock)
	osmSrc := osm.New(h.leads(), h.app.Jobs(), h.clock, osm.WithOverpassURL(mapSrv.srv.URL), osm.WithNominatimURL(mapSrv.srv.URL))
	ss := strategy.New(h.db(), st, model, cs, osmSrc, h.app.Jobs(), h.actions(), h.clock)
	return &strategyHarness{
		harness: h, overture: overtureSrv, mapData: mapSrv, sites: sitesSrv,
		model: model, strategies: ss, campaigns: cs,
	}
}

func (s *strategyHarness) saveBrief(brief string) {
	s.t.Helper()
	s.postOK("/brief", url.Values{"brief": {brief}})
}

func (s *strategyHarness) propose() strategy.Version {
	s.t.Helper()
	s.postOK("/strategy/propose", nil)
	s.runOnce()
	return s.latestStrategy()
}

func (s *strategyHarness) dictate(text string) strategy.Version {
	s.t.Helper()
	s.postOK("/strategy/dictate", url.Values{"text": {text}})
	s.runOnce()
	return s.latestStrategy()
}

func (s *strategyHarness) approve(id int64) {
	s.t.Helper()
	s.postOK("/strategy/"+strconv.FormatInt(id, 10)+"/approve", nil)
}

func (s *strategyHarness) latestStrategy() strategy.Version {
	s.t.Helper()
	v, ok, err := s.strategies.Latest(s.ctx)
	s.check(err, "reading latest strategy")
	if !ok {
		s.t.Fatal("expected a strategy version, found none")
	}
	return v
}

func (s *strategyHarness) listCampaigns() []campaign.Campaign {
	s.t.Helper()
	all, err := s.campaigns.List(s.ctx)
	s.check(err, "listing campaigns")
	return all
}

func (s *strategyHarness) listLeads() []leads.Lead {
	s.t.Helper()
	all, err := s.leads().List(s.ctx, leads.Filter{Limit: 100})
	s.check(err, "listing leads")
	return all
}

func (s *strategyHarness) quotesFor(leadID int64) []evidence.Quote {
	s.t.Helper()
	qs, err := evidence.ForLead(s.ctx, s.db(), leadID)
	s.check(err, "reading evidence quotes")
	return qs
}

func (s *strategyHarness) identitiesFor(leadID int64) []leads.Identity {
	s.t.Helper()
	ids, err := s.leads().Identities(s.ctx, leadID)
	s.check(err, "reading lead identities")
	return ids
}

func defaultOvertureRows() []overtureRow {
	return []overtureRow{{
		ID:              "overture-copper-kettle",
		Confidence:      0.95,
		Websites:        []string{"http://" + copperKettleHost + "/"},
		Addresses:       []overtureAdr{{Locality: "Springfield", Country: "US"}},
		Names:           overtureName{Primary: "Copper Kettle Roasters"},
		OperatingStatus: "open",
		BasicCategory:   "coffee_shop",
		BBox:            &overtureBox{XMin: -89.65, XMax: -89.65, YMin: 39.80, YMax: 39.80},
	}}
}

func defaultMapPlaces() []mapPlace {
	return []mapPlace{
		{id: 301, name: "Sunrise Espresso Bar", host: sunriseCafeHost, tagKey: "amenity", tagValue: "cafe", city: "Springfield"},
		{id: 302, name: "Bright Smile Dental", host: brightSmileHost, tagKey: "amenity", tagValue: "dentist", city: "Springfield"},
	}
}

func defaultSitePages() map[string]string {
	return map[string]string{
		"roasters-guild.example/members": `<!doctype html><html><head><title>Springfield Roasters Guild</title></head><body>` +
			`<h1>Member Cafes</h1><p>Guild desk: <a href="mailto:directory@roasters-guild.example">directory@roasters-guild.example</a></p>` +
			`<ul><li><a href="http://` + pinecrestCoffeeHost + `/">Pinecrest Coffee Co</a></li></ul></body></html>`,
		copperKettleHost + "/": `<!doctype html><html><head><meta name="viewport" content="width=device-width,initial-scale=1">` +
			`<title>Copper Kettle Roasters</title></head><body><h1>Copper Kettle Roasters</h1>` +
			`<p>` + copperKettleQuote + `</p>` +
			`<p>Contact <a href="mailto:hello@` + copperKettleHost + `">hello@` + copperKettleHost + `</a>.</p></body></html>`,
		pinecrestCoffeeHost + "/": `<!doctype html><html><head><meta name="viewport" content="width=device-width,initial-scale=1">` +
			`<title>Pinecrest Coffee Co</title></head><body><h1>Pinecrest Coffee Co</h1>` +
			`<p>` + pinecrestCoffeeQuote + `</p><p>` + pinecrestAddress + `</p>` +
			`<p>Contact <a href="mailto:hello@` + pinecrestCoffeeHost + `">hello@` + pinecrestCoffeeHost + `</a>.</p></body></html>`,
		sunriseCafeHost + "/": `<!doctype html><html><head><meta name="viewport" content="width=device-width,initial-scale=1">` +
			`<title>Sunrise Espresso Bar</title></head><body><h1>Sunrise Espresso Bar</h1>` +
			`<p>` + sunriseCafeQuote + `</p>` +
			`<p>Contact <a href="mailto:hello@` + sunriseCafeHost + `">hello@` + sunriseCafeHost + `</a>.</p></body></html>`,
		// Bright Smile Dental has no viewport meta tag so sitecheck finds not_mobile.
		brightSmileHost + "/": `<!doctype html><html><head><title>Bright Smile Dental</title></head><body>` +
			`<h1>Bright Smile Dental</h1><p>Book a check-up: <a href="mailto:hello@` + brightSmileHost + `">hello@` + brightSmileHost + `</a>.</p></body></html>`,
	}
}

func defaultEspressoProposal() string {
	return mustJSON(map[string]any{
		"sections": []map[string]any{{
			"channel": "email",
			"who":     "Independent specialty cafes and roasteries in Springfield running commercial espresso machines",
			"where": map[string]any{
				"places":              []map[string]string{{"country": "US", "name": "Springfield"}},
				"categories":          []string{"amenity=cafe"},
				"overture_categories": []string{"coffee_shop"},
				"phrases":             []string{},
				"pages":               []string{listingPageURL},
			},
			"evidence":     campaign.EvidenceQuotes,
			"fit":          "Mentions commercial espresso machines, grinders or water filtration scale issues",
			"angles":       []string{"Preventing espresso downtime with quarterly filter and gasket service"},
			"steps":        []map[string]any{{"StepNo": 1, "OffsetDays": 0, "Brief": "Reference one quote from their site and offer quarterly maintenance."}, {"StepNo": 2, "OffsetDays": 4, "Brief": "Short follow-up on preventive servicing."}},
			"daily_volume": 10,
			"stop_when":    "They reply or ask to stop",
			"success":      "Booked maintenance call",
		}},
		"missing": []string{"pricing ranges for quarterly maintenance plans", "examples of cafes already serviced"},
	})
}

func defaultDictatedProposal() string {
	return mustJSON(map[string]any{
		"sections": []map[string]any{{
			"channel": "email",
			"who":     "Independent cafes in Springfield, US",
			"where": map[string]any{
				"places":              []map[string]string{{"country": "US", "name": "Springfield"}},
				"categories":          []string{},
				"overture_categories": []string{"coffee_shop"},
				"phrases":             []string{},
				"pages":               []string{listingPageURL},
			},
			"evidence":     campaign.EvidenceQuotes,
			"fit":          "Commercial espresso equipment mentioned on their own site",
			"angles":       []string{"Quarterly commercial espresso maintenance"},
			"steps":        []map[string]any{{"StepNo": 1, "OffsetDays": 0, "Brief": "Open with one site quote and offer preventive maintenance."}, {"StepNo": 2, "OffsetDays": 5, "Brief": "Brief follow-up."}},
			"daily_volume": 10,
			"stop_when":    "They reply",
			"success":      "Call booked",
		}},
		"missing": []string{},
	})
}

func websiteSiteCheckProposal() string {
	return mustJSON(map[string]any{
		"sections": []map[string]any{{
			"channel": "email",
			"who":     "Independent dental practices in Springfield, US",
			"where": map[string]any{
				"places":              []map[string]string{{"country": "US", "name": "Springfield"}},
				"categories":          []string{"amenity=dentist"},
				"overture_categories": []string{},
				"phrases":             []string{},
				"pages":               []string{},
			},
			"evidence":     campaign.EvidenceSiteCheck,
			"fit":          "Dental practice whose website does not fit a phone screen",
			"angles":       []string{"Fixing mobile usability for dental patients"},
			"steps":        []map[string]any{{"StepNo": 1, "OffsetDays": 0, "Brief": "Point to one mobile finding and offer a rebuild."}},
			"daily_volume": 5,
			"stop_when":    "They reply",
			"success":      "Call booked",
		}},
		"missing": []string{},
	})
}

func mustJSON(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return string(b)
}
