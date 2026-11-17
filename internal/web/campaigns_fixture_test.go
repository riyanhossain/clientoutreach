package web_test

import (
	"html"
	"io"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/approval"
	"github.com/riyanhossain/clientoutreach/internal/campaign"
	"github.com/riyanhossain/clientoutreach/internal/channel/email"
	"github.com/riyanhossain/clientoutreach/internal/channel/email/emailtest"
	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/jobs"
	"github.com/riyanhossain/clientoutreach/internal/leads"
	"github.com/riyanhossain/clientoutreach/internal/message"
	"github.com/riyanhossain/clientoutreach/internal/notify"
	"github.com/riyanhossain/clientoutreach/internal/safety"
	"github.com/riyanhossain/clientoutreach/internal/settings"
	"github.com/riyanhossain/clientoutreach/internal/sources/osm"
	"github.com/riyanhossain/clientoutreach/internal/store/storetest"
	"github.com/riyanhossain/clientoutreach/internal/web"
)

// austinAreaID is the Overpass area of the relation the fake place search
// returns for "Austin, Texas" in the US.
const austinAreaID = 3600113314

// halfway is a random source whose every draw is the middle of the range, so
// the guard's NextSlot gives the same answer to the handler and the test.
type halfway struct{}

func (halfway) Uint64() uint64 { return 1 << 63 }

// campaignFixture is the dashboard with everything the campaign and channel
// screens use: a fake place search and fake mail servers stand in for the
// network.
type campaignFixture struct {
	fixture
	guard     *safety.Guard
	leads     *leads.Service
	campaigns *campaign.Service
	messages  *message.Store
	mail      *emailtest.Servers
	approvals *approval.Service
}

func newCampaignFixture(t *testing.T) campaignFixture {
	t.Helper()
	db := storetest.New(t)
	clk := clock.NewFake(t0)
	st := settings.New(db)
	if err := st.SeedCountries(t.Context()); err != nil {
		t.Fatalf("seeding countries: %v", err)
	}
	utc := settings.WorkingHours{Timezone: "UTC", StartHour: 9, EndHour: 17, Weekdays: []time.Weekday{1, 2, 3, 4, 5}}
	if err := st.Set(t.Context(), "working_hours", utc); err != nil {
		t.Fatalf("setting working hours: %v", err)
	}
	log := actionlog.New(db, clk)
	q := jobs.New(db, clk, log)
	n := notify.New(db, clk, notify.WithRunner(func(string, ...string) error { return nil }))
	g := safety.New(db, st, log, n, clk, safety.WithRand(rand.New(halfway{})))
	ld := leads.New(db, log, clk)
	campaigns := campaign.New(db, st, ld, g, log, clk)
	approvals := approval.New(db, st, log, clk)

	places := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Query().Get("q") == "Austin, Texas" && r.URL.Query().Get("countrycodes") == "us" {
			_, _ = w.Write([]byte(`[{"osm_type":"node","osm_id":1},{"osm_type":"relation","osm_id":113314}]`))
			return
		}
		_, _ = w.Write([]byte(`[]`))
	}))
	t.Cleanup(places.Close)
	src := osm.New(ld, q, clk, osm.WithNominatimURL(places.URL), osm.WithOverpassURL(places.URL))

	mail := emailtest.NewServers(t)
	cfg := mail.Config
	cfg.Clock = clk
	messages := message.New(db, clk)

	srv := httptest.NewServer(web.New(web.Deps{DB: db, Settings: st, Log: log, Jobs: q, Clock: clk,
		Campaigns: campaigns, OSM: src, Email: email.New(cfg), Guard: g, Messages: messages,
		Approvals: approvals}).Handler())
	t.Cleanup(srv.Close)
	return campaignFixture{
		fixture:   fixture{db: db, clk: clk, settings: st, log: log, jobs: q, srv: srv},
		guard:     g,
		leads:     ld,
		campaigns: campaigns,
		messages:  messages,
		mail:      mail,
		approvals: approvals,
	}
}

// postForm posts form from the page at fromPath, as the browser does, and
// returns the response without following a redirect.
func (f campaignFixture) postForm(t *testing.T, path, fromPath string, form url.Values) *http.Response {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, f.srv.URL+path, strings.NewReader(form.Encode()))
	if err != nil {
		t.Fatalf("building POST %s: %v", path, err)
	}
	req.Header = f.sameOrigin(fromPath)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	client := f.srv.Client()
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("POST %s: %v", path, err)
	}
	t.Cleanup(func() { resp.Body.Close() })
	return resp
}

// okBody returns resp's body, failing unless the status is 200.
func okBody(t *testing.T, resp *http.Response) string {
	t.Helper()
	var b strings.Builder
	if _, err := io.Copy(&b, resp.Body); err != nil {
		t.Fatalf("reading body: %v", err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d, want 200; body:\n%s", resp.StatusCode, b.String())
	}
	return b.String()
}

// redirectTo fails unless resp is a 303 and returns where it points.
func redirectTo(t *testing.T, resp *http.Response) string {
	t.Helper()
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("status %d, want 303 See Other", resp.StatusCode)
	}
	return resp.Header.Get("Location")
}

// campaignForm is a valid new-campaign form with no steps, variants, areas
// or categories, which leaves the defaults to campaign.Save.
func campaignForm(name string) url.Values {
	return url.Values{
		"name":      {name},
		"segment":   {"A"},
		"daily_cap": {"5"},
		"min_score": {"50"},
		"status":    {"draft"},
		"country":   {"US"},
	}
}

// onlyCampaign returns the one saved campaign with its steps and variants.
func (f campaignFixture) onlyCampaign(t *testing.T) (campaign.Campaign, []campaign.Step, []campaign.Variant) {
	t.Helper()
	all, err := f.campaigns.List(t.Context())
	if err != nil {
		t.Fatalf("listing campaigns: %v", err)
	}
	if len(all) != 1 {
		t.Fatalf("%d campaigns saved, want 1", len(all))
	}
	c, steps, variants, err := f.campaigns.Get(t.Context(), all[0].ID)
	if err != nil {
		t.Fatalf("getting campaign: %v", err)
	}
	return c, steps, variants
}

var (
	tags   = regexp.MustCompile(`<[^>]*>`)
	spaces = regexp.MustCompile(`\s+`)
)

// text is page with the tags removed, entities decoded and runs of white space collapsed, so
// tests can look for what the owner reads.
func text(page string) string {
	return strings.TrimSpace(spaces.ReplaceAllString(html.UnescapeString(tags.ReplaceAllString(page, " ")), " "))
}

// element returns the text of the innermost element named tag (such as "tr")
// that contains needle, or fails.
func element(t *testing.T, html, tag, needle string) string {
	t.Helper()
	at := strings.Index(html, needle)
	if at < 0 {
		t.Fatalf("page has no %q", needle)
	}
	start := strings.LastIndex(html[:at], "<"+tag)
	end := strings.Index(html[at:], "</"+tag+">")
	if start < 0 || end < 0 {
		t.Fatalf("%q is not inside a <%s>", needle, tag)
	}
	return text(html[start : at+end])
}
