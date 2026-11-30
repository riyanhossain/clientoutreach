package web_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/approval"
	"github.com/riyanhossain/clientoutreach/internal/channel/postiz/postiztest"
	"github.com/riyanhossain/clientoutreach/internal/config"
	"github.com/riyanhossain/clientoutreach/internal/web"
)

// Made-up Postiz workspace keys: this bot's, and another bot's in the same
// publisher.
const (
	postizKey   = "postiz-bot-key-5554321"
	otherBotKey = "postiz-other-bot-key-5550002"
)

// newPublishingFixture is the connections fixture in a fleet, with
// OUTREACH_POSTIZ_API set to postizAPI ("" when publishing is not set up).
func newPublishingFixture(t *testing.T, postizAPI string) connFixture {
	t.Helper()
	f := newConnFixture(t, config.Secrets{})
	srv := httptest.NewServer(web.New(web.Deps{DB: f.db, Settings: f.settings, Log: f.log, Jobs: f.jobs,
		Clock: f.clk, Guard: f.guard, Approvals: approval.New(f.db, f.settings, f.log, f.clk),
		Secrets: f.secrets, Pool: f.pool, FleetPublicURL: "http://127.0.0.1:7878/", PostizAPI: postizAPI}).Handler())
	t.Cleanup(srv.Close)
	f.srv = srv
	return f
}

// publishingForm is the Publishing panel as the owner sends it.
func publishingForm(key, perWeek string, networks ...string) url.Values {
	return url.Values{"key": {key}, "posts_per_week": {perWeek}, "network": networks}
}

// showsPostizKey reports whether s holds this bot's key, in full or its
// second half.
func showsPostizKey(s string) bool {
	return strings.Contains(s, postizKey) || strings.Contains(s, postizKey[len(postizKey)/2:])
}

func (f connFixture) publishNetworks(t *testing.T) []string {
	t.Helper()
	ns, err := f.settings.PublishNetworks(t.Context())
	if err != nil {
		t.Fatalf("reading publish networks: %v", err)
	}
	return ns
}

func (f connFixture) postsPerWeek(t *testing.T) int {
	t.Helper()
	n, err := f.settings.PostsPerWeek(t.Context())
	if err != nil {
		t.Fatalf("reading posts per week: %v", err)
	}
	return n
}

func TestPostizKeyIsWriteOnly(t *testing.T) {
	p := postiztest.New(t)
	p.AddAccount(postizKey, "bluesky", "Northlane Studio")
	f := newPublishingFixture(t, p.URL)

	if page := readOK(t, f.postForm(t, "/settings/connections/publishing/test", publishingForm(postizKey, "3"))); showsPostizKey(page) {
		t.Error("the test's page shows the key")
	}
	if page := readOK(t, f.postForm(t, "/settings/connections/publishing", publishingForm(postizKey, "15"))); showsPostizKey(page) {
		t.Error("a refused save shows the key")
	}
	resp := f.postForm(t, "/settings/connections/publishing", publishingForm(postizKey, "3"))
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("save: status %d, want 303:\n%s", resp.StatusCode, readAll(t, resp))
	}
	if showsPostizKey(resp.Header.Get("Location")) {
		t.Error("the save's redirect carries the key")
	}
	if !f.secrets.Has("postiz_key") {
		t.Fatal("the key was not kept")
	}

	page := f.get(t, "/settings/connections")
	if showsPostizKey(page) {
		t.Error("the Connections page shows the key")
	}
	want := "Publisher key Set on " + f.secrets.SetAt("postiz_key").In(t0.Location()).Format("2 Jan")
	if !strings.Contains(text(page), want) {
		t.Errorf("the page does not say %q:\n%s", want, text(page))
	}
	for _, e := range f.actions(t) {
		if showsPostizKey(e.Reason) || showsPostizKey(fmt.Sprint(e.Detail)) {
			t.Errorf("action %s carries the key", e.Type)
		}
	}
}

func TestTestListsOnlyThisWorkspacesAccounts(t *testing.T) {
	p := postiztest.New(t)
	p.AddAccount(postizKey, "bluesky", "Northlane Studio")
	p.AddAccount(otherBotKey, "bluesky", "Other Bot Bluesky")
	p.AddAccount(otherBotKey, "mastodon", "Other Bot Mastodon")
	f := newPublishingFixture(t, p.URL)

	page := text(readOK(t, f.postForm(t, "/settings/connections/publishing/test", publishingForm(postizKey, "3"))))
	for _, want := range []string{"Found 1 connected account across 1 network", "Account found: Northlane Studio · up to 300 characters, cap 2 a day.", "No Mastodon account"} {
		if !strings.Contains(page, want) {
			t.Errorf("the test's page does not say %q:\n%s", want, page)
		}
	}
	if strings.Contains(page, "Other Bot") {
		t.Errorf("the test's page shows another workspace's account:\n%s", page)
	}
}

func TestNetworkWithoutExactlyOneAccountCannotBeChosen(t *testing.T) {
	p := postiztest.New(t)
	p.AddAccount(postizKey, "bluesky", "Northlane Studio")
	p.AddAccount(postizKey, "linkedin", "Sam Rivera")
	p.AddAccount(postizKey, "linkedin", "Northlane Studio Page")
	f := newPublishingFixture(t, p.URL)
	f.setSecret(t, "postiz_key", postizKey)

	tested := readOK(t, f.postForm(t, "/settings/connections/publishing/test", publishingForm("", "3")))
	for network, why := range map[string]string{
		"mastodon": "No Mastodon account is connected in this bot's workspace",
		"linkedin": "Found Sam Rivera and Northlane Studio Page. Cannot be chosen: keep only one LinkedIn account",
	} {
		if !strings.Contains(text(tested), why) {
			t.Errorf("the test does not say why %s cannot be chosen: want %q", network, why)
		}
		if !strings.Contains(tested, `value="`+network+`" disabled`) {
			t.Errorf("the test leaves %s's switch on offer", network)
		}
	}
	if strings.Contains(tested, `value="bluesky" disabled`) {
		t.Error("the test takes away Bluesky, which has one account")
	}

	for _, network := range []string{"mastodon", "linkedin"} {
		page := text(readOK(t, f.postForm(t, "/settings/connections/publishing", publishingForm("", "3", "bluesky", network))))
		if !strings.Contains(page, "Not saved") {
			t.Errorf("saving with %s was not refused:\n%s", network, page)
		}
		if got := f.publishNetworks(t); len(got) != 0 {
			t.Fatalf("saving with %s stored %v", network, got)
		}
	}
	if resp := f.postForm(t, "/settings/connections/publishing", publishingForm("", "3", "bluesky")); resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("saving Bluesky alone: status %d:\n%s", resp.StatusCode, readAll(t, resp))
	}
	if got := f.publishNetworks(t); !slices.Equal(got, []string{"bluesky"}) {
		t.Fatalf("networks = %v, want [bluesky]", got)
	}
}

func TestKeptKeyGoesOnlyToTheSavedAddress(t *testing.T) {
	var elsewhere atomic.Int64
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { elsewhere.Add(1) }))
	t.Cleanup(other.Close)
	p := postiztest.New(t)
	p.AddAccount(postizKey, "bluesky", "Northlane Studio")
	f := newPublishingFixture(t, p.URL)
	f.setSecret(t, "postiz_key", postizKey)

	form := publishingForm("", "3")
	for _, field := range []string{"address", "base_url", "api", "postiz_api", "url"} {
		form.Set(field, other.URL+"/api/public/v1")
	}
	page := text(readOK(t, f.postForm(t, "/settings/connections/publishing/test", form)))
	if !strings.Contains(page, "Account found: Northlane Studio") {
		t.Errorf("the kept key did not open this bot's workspace at the saved address:\n%s", page)
	}
	if n := elsewhere.Load(); n != 0 {
		t.Fatalf("the test called the address in the form %d times", n)
	}
}

func TestPostsPerWeekOutOfRangeRefused(t *testing.T) {
	f := newPublishingFixture(t, postiztest.New(t).URL)
	before := f.postsPerWeek(t)

	for _, n := range []string{"-1", "15", "three", ""} {
		page := text(readOK(t, f.postForm(t, "/settings/connections/publishing", publishingForm("", n))))
		if !strings.Contains(page, "Posts per week is a whole number from 0 to 14.") {
			t.Errorf("posts per week %q was not refused:\n%s", n, page)
		}
		if got := f.postsPerWeek(t); got != before {
			t.Fatalf("posts per week %q stored %d", n, got)
		}
	}
	if resp := f.postForm(t, "/settings/connections/publishing", publishingForm("", "14")); resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("14 a week: status %d:\n%s", resp.StatusCode, readAll(t, resp))
	}
	if got := f.postsPerWeek(t); got != 14 {
		t.Fatalf("posts per week = %d, want 14", got)
	}
}

func TestPanelWithoutPublisherSaysSo(t *testing.T) {
	f := newPublishingFixture(t, "")

	html := f.get(t, "/settings/connections")
	if want := "Social publishing is not set up on this machine yet."; !strings.Contains(text(html), want) {
		t.Errorf("the panel does not say %q:\n%s", want, text(html))
	}
	if !strings.Contains(html, `href="http://127.0.0.1:7878/publishing"`) {
		t.Error("the panel does not point to the fleet's Publishing screen")
	}
	if strings.Contains(html, `action="/settings/connections/publishing`) {
		t.Error("the panel offers a key form with nowhere to send it")
	}
	f.postForm(t, "/settings/connections/publishing", publishingForm(postizKey, "3"))
	if f.secrets.Has("postiz_key") {
		t.Error("a save without a publisher kept the key")
	}
}
