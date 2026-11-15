package osm_test

import (
	"database/sql"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/jobs"
	"github.com/riyanhossain/clientoutreach/internal/leads"
	"github.com/riyanhossain/clientoutreach/internal/sources/osm"
	"github.com/riyanhossain/clientoutreach/internal/store/storetest"
)

var t0 = time.Date(2026, 11, 16, 9, 0, 0, 0, time.UTC)

var austin = osm.Area{Country: "US", Name: "Austin, Texas", OSMAreaID: 3600113314}

type fixture struct {
	src   *osm.Source
	db    *sql.DB
	clk   *clock.Fake
	queue *jobs.Queue
	leads *leads.Service
}

// newFixture returns a Source whose Overpass and Nominatim requests both go
// to one test server running h.
func newFixture(t *testing.T, h http.HandlerFunc) fixture {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	db := storetest.New(t)
	clk := clock.NewFake(t0)
	log := actionlog.New(db, clk)
	ld := leads.New(db, log, clk)
	q := jobs.New(db, clk, log)
	src := osm.New(ld, q, clk, osm.WithOverpassURL(srv.URL), osm.WithNominatimURL(srv.URL))
	return fixture{src: src, db: db, clk: clk, queue: q, leads: ld}
}

// respond returns a handler that answers every request with body.
func respond(body string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(body))
	}
}

func readFixture(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatalf("reading fixture: %v", err)
	}
	return string(b)
}

// checkUserAgent fails the test when r carries Go's stock User-Agent, which
// both usage policies refuse.
func checkUserAgent(t *testing.T, r *http.Request) {
	t.Helper()
	ua := r.Header.Get("User-Agent")
	if ua == "" || ua == "Go-http-client/1.1" {
		t.Errorf("User-Agent = %q, want one naming the program", ua)
	}
}
