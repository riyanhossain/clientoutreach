package osm_test

import (
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/sources/osm"
)

func TestResolveAreaReturnsIDAndNotFound(t *testing.T) {
	fixtureBody := readFixture(t, "nominatim.json")
	f := newFixture(t, func(w http.ResponseWriter, r *http.Request) {
		checkUserAgent(t, r)
		q := r.URL.Query()
		if r.URL.Path != "/search" || q.Get("countrycodes") != "us" || q.Get("format") != "jsonv2" {
			t.Errorf("request = %s, want /search restricted to us in jsonv2", r.URL)
		}
		if q.Get("q") == "Austin, Texas" {
			respond(fixtureBody)(w, r)
			return
		}
		respond(`[]`)(w, r)
	})

	got, err := f.src.ResolveArea(t.Context(), "Austin, Texas", "us")
	if err != nil {
		t.Fatalf("ResolveArea: %v", err)
	}
	// The first result is the city's node, which is not an area; the
	// boundary relation 113314 is.
	want := austin
	want.BBox = [4]float64{-98.0372399, 30.0985133, -97.5605288, 30.5166255}
	if got != want {
		t.Errorf("ResolveArea = %+v, want %+v", got, want)
	}

	f.clk.Advance(time.Second)
	if _, err := f.src.ResolveArea(t.Context(), "Nowhere", "US"); !errors.Is(err, osm.ErrAreaNotFound) {
		t.Errorf("ResolveArea(Nowhere) error = %v, want ErrAreaNotFound", err)
	}
}

func TestResolveAreaRefusesASecondRequestWithinOneSecond(t *testing.T) {
	calls := 0
	f := newFixture(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		respond(`[]`)(w, r)
	})

	_, _ = f.src.ResolveArea(t.Context(), "Austin, Texas", "US")
	f.clk.Advance(500 * time.Millisecond)
	_, err := f.src.ResolveArea(t.Context(), "Austin, Texas", "US")
	if !errors.Is(err, osm.ErrRateLimited) {
		t.Errorf("second ResolveArea error = %v, want ErrRateLimited", err)
	}
	if calls != 1 {
		t.Errorf("Nominatim received %d requests, want 1", calls)
	}
}

func TestResolveAreaKeepsBoundingBox(t *testing.T) {
	f := newFixture(t, respond(readFixture(t, "nominatim.json")))

	got, err := f.src.ResolveArea(t.Context(), "Austin, Texas", "US")
	if err != nil {
		t.Fatalf("ResolveArea: %v", err)
	}
	// Nominatim gives the boundary's box as [south, north, west, east] strings.
	if want := [4]float64{-98.0372399, 30.0985133, -97.5605288, 30.5166255}; got.BBox != want {
		t.Errorf("BBox = %v, want west, south, east, north %v", got.BBox, want)
	}
}
