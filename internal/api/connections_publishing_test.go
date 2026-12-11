package api

import (
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/api/apitest"
)

// publish posts the Publishing form and returns the whole answer.
func (f *channelsFixture) publish(id, path string, body map[string]any) publishingAnswer {
	f.t.Helper()
	rec := f.do(http.MethodPost, id, path, body)
	if rec.Code != http.StatusOK {
		f.t.Fatalf("POST %s = %d %s, want 200", path, rec.Code, rec.Body)
	}
	var a publishingAnswer
	apitest.JSON(f.t, rec, &a)
	return a
}

func networkByName(rows []networkRow, network string) networkRow {
	i := slices.IndexFunc(rows, func(r networkRow) bool { return r.Network == network })
	if i < 0 {
		return networkRow{}
	}
	return rows[i]
}

func TestPublishingTestListsOnlyThisWorkspacesAccounts(t *testing.T) {
	f := newChannelsFixture(t)
	f.postiz.AddAccount(knownToken, "bluesky", "@studio.example.com")
	f.postiz.AddAccount("postiz-other-workspace-token", "mastodon", "@other@social.example.com")

	a := f.publish(f.a, "/connections/publishing/test", map[string]any{"key": knownToken})
	p := a.Publishing
	if !a.OK || p.Found != "Found 1 connected account across 1 network in this agent's workspace." || p.TestedAt != "11:44" {
		t.Errorf("test = %+v", a)
	}
	if b := networkByName(p.Networks, "bluesky"); b.Pill != "1 account" || b.Tone != "positive" || b.Unavailable {
		t.Errorf("Bluesky = %+v", b)
	}
	if m := networkByName(p.Networks, "mastodon"); m.Pill != "No account" || !m.Unavailable {
		t.Errorf("Mastodon, whose account is in another workspace = %+v", m)
	}
	if p.Key.Set {
		t.Error("a test kept the key")
	}
}

func TestNetworkWithoutExactlyOneAccountCannotBeChosen(t *testing.T) {
	f := newChannelsFixture(t)
	f.postiz.AddAccount(knownToken, "bluesky", "@studio.example.com")
	f.postiz.AddAccount(knownToken, "mastodon", "@one@social.example.com")
	f.postiz.AddAccount(knownToken, "mastodon", "@two@social.example.com")

	a := f.publish(f.a, "/connections/publishing", map[string]any{"key": knownToken, "posts_per_week": 5,
		"networks": []string{"bluesky", "mastodon", "linkedin"}})
	if a.OK || !strings.HasPrefix(a.Lines[0], "Not saved: Mastodon and LinkedIn cannot be chosen.") {
		t.Errorf("saving networks without exactly one account = %+v, want refused", a.testResult)
	}
	var v connectionsView
	f.get(f.a, "/connections", &v)
	if v.Publishing.Key.Set || v.Publishing.PostsPerWeek == 5 {
		t.Errorf("publishing after a refused save = %+v, want nothing kept", v.Publishing)
	}

	a = f.publish(f.a, "/connections/publishing", map[string]any{"key": knownToken, "posts_per_week": 5,
		"networks": []string{"bluesky"}})
	if !a.OK {
		t.Fatalf("saving Bluesky = %+v", a.testResult)
	}
	f.get(f.a, "/connections", &v)
	chosen := networkByName(v.Publishing.Networks, "bluesky").Chosen
	if !v.Publishing.Key.Set || v.Publishing.PostsPerWeek != 5 || !chosen {
		t.Errorf("publishing after saving = %+v", v.Publishing)
	}
	// The kept key tests the same workspace with the key box left empty.
	if a := f.publish(f.a, "/connections/publishing/test", map[string]any{}); !a.OK || a.Publishing.Found == "" {
		t.Errorf("a test with the kept key = %+v", a)
	}
}

func TestPublishingRefusesWhatItCannotKeep(t *testing.T) {
	f := newChannelsFixture(t)
	for _, n := range []int{-1, 15} {
		a := f.publish(f.a, "/connections/publishing", map[string]any{"posts_per_week": n})
		if a.OK || a.Lines[0] != "Posts per week is a whole number from 0 to 14." {
			t.Errorf("%d posts a week = %+v, want refused", n, a.testResult)
		}
	}
	if a := f.publish(f.a, "/connections/publishing/test", map[string]any{}); a.OK ||
		a.Lines[0] != "Paste this agent's workspace key from the publisher first." {
		t.Errorf("a test with no key typed or kept = %+v", a.testResult)
	}
	if a := f.publish(f.a, "/connections/publishing/test", map[string]any{"key": "not-a-workspace-key"}); a.OK ||
		!strings.HasPrefix(a.Lines[0], "The publisher did not accept the key") {
		t.Errorf("a test with a wrong key = %+v", a.testResult)
	}
}
