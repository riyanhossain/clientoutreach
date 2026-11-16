package web_test

import (
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
)

func TestControlsPostAndRedirect(t *testing.T) {
	cases := []struct {
		path, back, call, location, result string
	}{
		{"/bots/2/pause", "/bots/2", "pause 2", "/bots/2?done=pause&slot=2", "Invoicing app launch is paused."},
		{"/bots/2/resume", "/", "resume 2", "/?done=resume&slot=2", "Invoicing app launch is sending again."},
		{"/bots/2/start", "/bots/2", "start 2", "/bots/2?done=start&slot=2", "Invoicing app launch is starting."},
		{"/bots/2/stop", "/", "stop 2", "/?done=stop&slot=2", "Invoicing app launch is stopped."},
		{"/pause-all", "/", "pause-all", "/?done=pause-all", "Every running bot is paused."},
		{"/resume-all", "https://evil.example/", "resume-all", "/?done=resume-all", "Every running bot is sending again."},
	}
	for _, c := range cases {
		t.Run(c.path, func(t *testing.T) {
			h := newHarness(t, live(1, "Accounting firm leads", accounting), live(2, "Invoicing app launch", invoicing))

			resp := h.post(t, c.path, url.Values{"back": {c.back}}, h.srv.URL)

			if resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != c.location {
				t.Fatalf("answer = %d to %q, want 303 to %q", resp.StatusCode, resp.Header.Get("Location"), c.location)
			}
			if calls := h.app.callLog(); !slices.Equal(calls, []string{c.call}) {
				t.Errorf("calls = %v, want [%s]", calls, c.call)
			}
			if page := h.get(t, c.location); !strings.Contains(page, c.result) {
				t.Errorf("the page after the redirect does not say %q", c.result)
			}
		})
	}
}

func TestFailedControlSaysSoAfterTheRedirect(t *testing.T) {
	h := newHarness(t, live(2, "Invoicing app launch", invoicing))
	h.app.fail = errors.New("bot-2 /fleet/v1/pause answered 500")

	resp := h.post(t, "/bots/2/pause", url.Values{"back": {"/bots/2"}}, h.srv.URL)

	if loc := resp.Header.Get("Location"); loc != "/bots/2?failed=pause&slot=2" {
		t.Fatalf("Location = %q, want /bots/2?failed=pause&slot=2", loc)
	}
	page := h.get(t, "/bots/2?failed=pause&slot=2")
	if !strings.Contains(page, "Pausing Invoicing app launch did not work. The details are in the log.") ||
		strings.Contains(page, "answered 500") {
		t.Error("the failure is not shown plainly, or its detail leaked into the page")
	}
}

func TestPostsRequireMatchingOrigin(t *testing.T) {
	h := newHarness(t, live(2, "Invoicing app launch", invoicing))
	for _, path := range []string{"/bots/2/pause", "/bots/2/stop", "/pause-all", "/resume-all", "/bots"} {
		for _, origin := range []string{"http://evil.example", ""} {
			resp := h.post(t, path, newBotForm(), origin)
			if resp.StatusCode != http.StatusForbidden {
				t.Errorf("POST %s from %q = %d, want 403", path, origin, resp.StatusCode)
			}
		}
	}
	if calls := h.app.callLog(); len(calls) != 0 || len(h.app.created) != 0 {
		t.Errorf("a forbidden POST acted: calls %v, created %v", calls, h.app.created)
	}
}

func TestUnknownControlOrSlotIsNotFound(t *testing.T) {
	h := newHarness(t, live(2, "Invoicing app launch", invoicing))
	for _, path := range []string{"/bots/2/archive", "/bots/x/pause"} {
		if resp := h.post(t, path, nil, h.srv.URL); resp.StatusCode != http.StatusNotFound {
			t.Errorf("POST %s = %d, want 404", path, resp.StatusCode)
		}
	}
	if resp, err := h.srv.Client().Get(h.srv.URL + "/bots/4"); err != nil || resp.StatusCode != http.StatusNotFound {
		t.Errorf("GET /bots/4 for an empty slot = %v, %v; want 404", resp, err)
	}
}
