package web_test

import (
	"net/http"
	"net/url"
	"testing"
)

func TestPostWithoutMatchingOriginIsForbidden(t *testing.T) {
	f := newFixture(t)
	port := mustURL(t, f.srv.URL).Port()
	cases := []struct {
		name   string
		header http.Header
		host   string
	}{
		{name: "no Origin or Referer", header: http.Header{}},
		{name: "another site's Origin", header: http.Header{"Origin": {"http://evil.example"}}},
		{name: "same host, other port", header: http.Header{"Origin": {"http://127.0.0.1:1"}}},
		{name: "opaque Origin", header: http.Header{"Origin": {"null"}}},
		{name: "another site's Referer", header: http.Header{"Referer": {"http://evil.example/system"}}},
		{name: "Origin wins over a matching Referer", header: http.Header{"Origin": {"http://evil.example"}, "Referer": {f.srv.URL + "/system"}}},
		{
			name:   "a non-loopback Host, as after DNS rebinding",
			header: http.Header{"Origin": {"http://rebind.example:" + port}},
			host:   "rebind.example:" + port,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			resp := f.post(t, "/pause", c.header, c.host)
			if resp.StatusCode != http.StatusForbidden {
				t.Errorf("status = %d, want %d", resp.StatusCode, http.StatusForbidden)
			}
			if f.paused(t) {
				t.Error("a forbidden POST paused the bot")
			}
		})
	}
}

func TestPostWithMatchingOriginOrRefererIsAllowed(t *testing.T) {
	f := newFixture(t)
	for name, header := range map[string]http.Header{
		"Origin":  {"Origin": {f.srv.URL}},
		"Referer": {"Referer": {f.srv.URL + "/system"}},
	} {
		t.Run(name, func(t *testing.T) {
			resp := f.post(t, "/resume", header, "")
			if resp.StatusCode != http.StatusSeeOther {
				t.Errorf("status = %d, want %d", resp.StatusCode, http.StatusSeeOther)
			}
		})
	}
}

func mustURL(t *testing.T, raw string) *url.URL {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatalf("parsing %q: %v", raw, err)
	}
	return u
}
