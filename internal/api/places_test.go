package api

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/api/apitest"
	"github.com/riyanhossain/clientoutreach/internal/app"
	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/config"
	"github.com/riyanhossain/clientoutreach/internal/fleetclient"
)

// placesNominatim is a Nominatim fixture that knows only Austin, Texas, and
// counts the searches it answers.
func placesNominatim(t *testing.T) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	body, err := os.ReadFile("../sources/osm/testdata/nominatim.json")
	if err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Query().Get("q") == "Austin, Texas" {
			_, _ = w.Write(body)
			return
		}
		_, _ = w.Write([]byte(`[]`))
	}))
	t.Cleanup(srv.Close)
	return srv, &calls
}

func placesTestApp(t *testing.T, id, nominatimURL string) (*app.App, *clock.Fake) {
	t.Helper()
	dir := t.TempDir()
	clk := clock.NewFake(time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC))
	cfg := config.Config{
		DataDir: dir, DBPath: filepath.Join(dir, "outreach.db"), SecretsPath: filepath.Join(dir, "secrets.env"),
		Registry: fleetclient.Local(fleetclient.LocalDeps{Registry: &campaignTestRegistry{}, Browsers: &campaignTestBrowsers{}}, id),
	}
	a, err := app.Build(t.Context(), cfg, app.Options{Clock: clk, NominatimURL: nominatimURL, OverpassURL: nominatimURL})
	if err != nil {
		t.Fatalf("building app %s: %v", id, err)
	}
	t.Cleanup(func() { _ = a.Close() })
	return a, clk
}

func TestPlaceFindAsToday(t *testing.T) {
	nominatim, _ := placesNominatim(t)
	a, clk := placesTestApp(t, "ag_places_a", nominatim.URL)
	h := campaignTestHandler(t, apitest.Agents{"ag_places_a": a})
	cases := []struct {
		name, place, country string
		code                 int
		field, message       string
	}{
		{"found", "Austin, Texas", "US", http.StatusOK, "", ""},
		{"not found", "Nowhere", "US", http.StatusUnprocessableEntity, "place", "No place called Nowhere was found in United States."},
		{"empty place", "  ", "US", http.StatusUnprocessableEntity, "place", "Enter a town or city to find."},
		{"unknown country", "Austin, Texas", "ZZ", http.StatusUnprocessableEntity, "country", "Choose the country the place is in."},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			clk.Advance(2 * time.Second) // Nominatim allows one search a second
			rec := campaignRequest(t, h, http.MethodPost, "/api/agents/ag_places_a/places/find",
				map[string]string{"place": c.place, "country": c.country})
			if rec.Code != c.code {
				t.Fatalf("find = %d, want %d: %s", rec.Code, c.code, rec.Body.String())
			}
			if c.code == http.StatusOK {
				var area struct {
					Country   string     `json:"country"`
					Name      string     `json:"name"`
					OSMAreaID int64      `json:"osm_area_id"`
					BBox      [4]float64 `json:"bbox"`
				}
				apitest.JSON(t, rec, &area)
				if area.Name != "Austin, Texas" || area.Country != "US" || area.OSMAreaID != 3600113314 || area.BBox == [4]float64{} {
					t.Errorf("area = %+v, want Austin, Texas in US with its id and box", area)
				}
				return
			}
			var body struct {
				Error struct {
					Fields map[string]string `json:"fields"`
				} `json:"error"`
			}
			apitest.JSON(t, rec, &body)
			if got := body.Error.Fields[c.field]; got != c.message {
				t.Errorf("fields = %v, want %s: %q", body.Error.Fields, c.field, c.message)
			}
		})
	}
}

func TestPlaceFindSaysWhenTheSearchDoesNotAnswer(t *testing.T) {
	nominatim, _ := placesNominatim(t)
	a, _ := placesTestApp(t, "ag_places_a", nominatim.URL)
	h := campaignTestHandler(t, apitest.Agents{"ag_places_a": a})
	find := func() *httptest.ResponseRecorder {
		return campaignRequest(t, h, http.MethodPost, "/api/agents/ag_places_a/places/find",
			map[string]string{"place": "Austin, Texas", "country": "US"})
	}
	if rec := find(); rec.Code != http.StatusOK {
		t.Fatalf("first find = %d: %s", rec.Code, rec.Body.String())
	}
	rec := find() // within the same second: refused by the rate limit
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("second find = %d: %s", rec.Code, rec.Body.String())
	}
	var body struct {
		Error struct {
			Fields map[string]string `json:"fields"`
		} `json:"error"`
	}
	apitest.JSON(t, rec, &body)
	if want := "The place search did not answer. Try again in a moment."; body.Error.Fields["place"] != want {
		t.Errorf("fields = %v, want place: %q", body.Error.Fields, want)
	}
}

func TestPlaceFindDoesNotCrossAgents(t *testing.T) {
	nominatimA, callsA := placesNominatim(t)
	nominatimB, callsB := placesNominatim(t)
	a, _ := placesTestApp(t, "ag_places_a", nominatimA.URL)
	b, _ := placesTestApp(t, "ag_places_b", nominatimB.URL)
	h := campaignTestHandler(t, apitest.Agents{"ag_places_a": a, "ag_places_b": b})

	rec := campaignRequest(t, h, http.MethodPost, "/api/agents/ag_places_b/places/find",
		map[string]string{"place": "Austin, Texas", "country": "US"})
	if rec.Code != http.StatusOK {
		t.Fatalf("find as B = %d: %s", rec.Code, rec.Body.String())
	}
	if callsA.Load() != 0 || callsB.Load() != 1 {
		t.Errorf("searches: A %d, B %d; want only B's own search", callsA.Load(), callsB.Load())
	}
	rec = campaignRequest(t, h, http.MethodPost, "/api/agents/ag_places_c/places/find",
		map[string]string{"place": "Austin, Texas", "country": "US"})
	if rec.Code != http.StatusNotFound || callsA.Load() != 0 {
		t.Errorf("find as an unknown agent = %d with %d searches by A, want 404 and none", rec.Code, callsA.Load())
	}
}
