package searxng_test

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/searxng"
	"github.com/riyanhossain/clientoutreach/internal/verify"
)

var t0 = time.Date(2026, 12, 12, 9, 0, 0, 0, time.UTC)

// answer is SearXNG's JSON answer (searx/webutils.py, get_json_response)
// holding results, each shaped as SearXNG writes one.
func answer(results ...string) string {
	return `{"query":"Harbor Dental Springfield","results":[` + strings.Join(results, ",") +
		`],"answers":[],"corrections":[],"infoboxes":[],"suggestions":[],"unresponsive_engines":[]}`
}

func result(url, title, content string) string {
	return fmt.Sprintf(`{"url":%q,"title":%q,"content":%q,"engine":"duckduckgo","engines":["duckduckgo"],`+
		`"parsed_url":["https","clinic.example","/","","",""],"template":"default.html","positions":[1],`+
		`"score":1.0,"category":"general","publishedDate":null,"thumbnail":"","img_src":""}`, url, title, content)
}

// clinics are n results for clinic1.example to clinicN.example.
func clinics(n int) []string {
	var out []string
	for i := 1; i <= n; i++ {
		out = append(out, result(fmt.Sprintf("https://clinic%d.example/", i), fmt.Sprintf("Clinic %d", i),
			fmt.Sprintf("Dental care in Springfield, number %d.", i)))
	}
	return out
}

// newClient is a Client of srv whose wait moves c instead of sleeping.
func newClient(srv *httptest.Server, c *clock.Fake) *searxng.Client {
	client := searxng.New(srv.URL, srv.Client(), c)
	searxng.SetWait(client, func(_ context.Context, d time.Duration) error {
		c.Advance(d)
		return nil
	})
	return client
}

func TestSearchReturnsTitlesAddressesAndSnippets(t *testing.T) {
	var asked *http.Request
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = r
		io.WriteString(w, answer(clinics(12)...))
	}))
	defer srv.Close()

	results, err := newClient(srv, clock.NewFake(t0)).Search(t.Context(), "Harbor Dental Springfield")
	if err != nil {
		t.Fatalf("Search: %v", err)
	}

	if q := asked.URL.Query(); asked.Method != http.MethodGet || asked.URL.Path != "/search" ||
		q.Get("q") != "Harbor Dental Springfield" || q.Get("format") != "json" {
		t.Errorf("asked %s %s, want GET /search?q=Harbor+Dental+Springfield&format=json", asked.Method, asked.URL)
	}
	if len(results) != 10 {
		t.Fatalf("got %d results, want the first 10 of 12", len(results))
	}
	want := verify.Result{Title: "Clinic 1", URL: "https://clinic1.example/", Snippet: "Dental care in Springfield, number 1."}
	if results[0] != want {
		t.Errorf("first result = %+v, want %+v", results[0], want)
	}
	if results[9].URL != "https://clinic10.example/" {
		t.Errorf("last result = %+v, want clinic10.example", results[9])
	}
}

// A result's address becomes a link on the lead's page, so only a web
// address is kept.
func TestSearchKeepsOnlyWebAddresses(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		io.WriteString(w, answer(
			result("javascript:alert(1)", "Click me", ""),
			result("", "No address", ""),
			result("http://clinic.example/about", "About us", "Open Monday to Friday."),
		))
	}))
	defer srv.Close()

	results, err := newClient(srv, clock.NewFake(t0)).Search(t.Context(), "Harbor Dental Springfield")
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(results) != 1 || results[0].URL != "http://clinic.example/about" {
		t.Errorf("results = %+v, want only http://clinic.example/about", results)
	}
}

// Every agent searches through the install's one client, so the pace holds
// across agents (R9-8).
func TestSearchesRunOneAtATimeAtLeastTwoSecondsApart(t *testing.T) {
	c := clock.NewFake(t0)
	var mu sync.Mutex
	var at []time.Time
	inFlight, most := 0, 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		mu.Lock()
		inFlight++
		most = max(most, inFlight)
		at = append(at, c.Now())
		mu.Unlock()
		io.WriteString(w, answer(clinics(1)...))
		mu.Lock()
		inFlight--
		mu.Unlock()
	}))
	defer srv.Close()
	client := newClient(srv, c)

	var agents sync.WaitGroup
	for agent := range 2 {
		agents.Go(func() {
			for i := range 3 {
				if _, err := client.Search(t.Context(), fmt.Sprintf("agent %d query %d", agent, i)); err != nil {
					t.Errorf("agent %d search %d: %v", agent, i, err)
				}
			}
		})
	}
	agents.Wait()

	if most != 1 {
		t.Errorf("%d searches ran at once, want one at a time", most)
	}
	if len(at) != 6 {
		t.Fatalf("SearXNG was asked %d times, want 6", len(at))
	}
	for i := 1; i < len(at); i++ {
		if gap := at[i].Sub(at[i-1]); gap < 2*time.Second {
			t.Errorf("search %d came %v after the one before, want at least 2s", i+1, gap)
		}
	}
}

func TestAnErrorStatusATimeoutAndBadJSONAreErrors(t *testing.T) {
	for _, tc := range []struct {
		name  string
		serve func(w http.ResponseWriter, r *http.Request)
	}{
		{"an error status", func(w http.ResponseWriter, _ *http.Request) {
			// SearXNG answers 403 when JSON output is off.
			w.WriteHeader(http.StatusForbidden)
			io.WriteString(w, answer(clinics(1)...))
		}},
		{"a timeout", func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() }},
		{"an answer that is not JSON", func(w http.ResponseWriter, _ *http.Request) {
			io.WriteString(w, "<html><body>SearXNG</body></html>")
		}},
		{"JSON without results", func(w http.ResponseWriter, _ *http.Request) {
			io.WriteString(w, `{"error":"search engines are down"}`)
		}},
		{"an answer over the size limit", func(w http.ResponseWriter, _ *http.Request) {
			io.WriteString(w, answer(result("https://clinic.example/", "Clinic", strings.Repeat("x", 2<<20))))
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var asked atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				asked.Add(1)
				tc.serve(w, r)
			}))
			defer srv.Close()
			client := newClient(srv, clock.NewFake(t0))
			searxng.SetTimeout(client, 50*time.Millisecond)

			results, err := client.Search(t.Context(), "Harbor Dental Springfield")
			if err == nil {
				t.Errorf("Search = %+v, nil; want an error", results)
			}
			if n := asked.Load(); n != 1 {
				t.Errorf("SearXNG was asked %d times, want once: nothing is retried", n)
			}
		})
	}
}
