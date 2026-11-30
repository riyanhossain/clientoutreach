package overture_test

import (
	"bytes"
	"strings"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/sources/overture"
)

func TestPlacesReadsOnlyOverlappingRowGroups(t *testing.T) {
	bigGeom := bytes.Repeat([]byte("G"), 16<<10)
	rgSF := []testPlaceRow{{
		ID: "sf-1", Geometry: bigGeom, Confidence: 0.9,
		Websites:        []string{"https://sf.example.com"},
		Addresses:       []testAddrRow{{Locality: "San Francisco", Country: "US"}},
		Names:           testNamesRow{Primary: "SF Design"},
		OperatingStatus: "open", BasicCategory: "design_service",
		BBox: makeBBox(-122.42, 37.77),
	}}
	rgAustin := []testPlaceRow{{
		ID: "atx-1", Geometry: bigGeom, Confidence: 0.88,
		Websites:        []string{"https://austin.example.com"},
		Addresses:       []testAddrRow{{Locality: "Austin", Country: "US"}},
		Names:           testNamesRow{Primary: "Austin Design"},
		OperatingStatus: "open", BasicCategory: "design_service",
		BBox: makeBBox(-97.74, 30.27),
	}}
	rgLondon := []testPlaceRow{{
		ID: "lon-1", Geometry: bigGeom, Confidence: 0.95,
		Websites:        []string{"https://london.example.com"},
		Addresses:       []testAddrRow{{Locality: "London", Country: "GB"}},
		Names:           testNamesRow{Primary: "London Design"},
		OperatingStatus: "open", BasicCategory: "design_service",
		BBox: makeBBox(-0.12, 51.51),
	}}
	rgParis := []testPlaceRow{{
		ID: "par-1", Geometry: bigGeom, Confidence: 0.92,
		Websites:        []string{"https://paris.example.com"},
		Addresses:       []testAddrRow{{Locality: "Paris", Country: "FR"}},
		Names:           testNamesRow{Primary: "Paris Design"},
		OperatingStatus: "open", BasicCategory: "design_service",
		BBox: makeBBox(2.35, 48.86),
	}}

	mainData := writeParquetGroups(t, [][]testPlaceRow{rgSF, rgAustin, rgLondon})
	parisData := writeParquetGroups(t, [][]testPlaceRow{rgParis})

	sfStart, sfEnd := rowGroupBounds(t, mainData, 0)
	lonStart, lonEnd := rowGroupBounds(t, mainData, 2)
	geomStart, geomEnd := columnChunkBounds(t, mainData, 1, "geometry")

	srv := newSTACServer(t, "2026-11-18.0", map[string]stacReleaseSpec{
		"2026-11-18.0": {items: []stacItemSpec{
			{id: "00000", bbox: [4]float64{-125, 25, 1, 55}, data: mainData, omitSize: true},
			{id: "00001", bbox: [4]float64{1.5, 48.0, 3.0, 49.5}, data: parisData},
		}},
	})

	rd := overture.NewReader(srv.srv.Client(), srv.catalogURL())
	austinArea := [4]float64{-98.0, 30.0, -97.5, 30.5}
	got, err := rd.Places(t.Context(), austinArea, []string{"design_service"})
	if err != nil {
		t.Fatalf("Places: %v", err)
	}
	if len(got) != 1 || got[0].ID != "atx-1" {
		t.Fatalf("Places = %+v, want single place atx-1", got)
	}

	// Non-overlapping STAC item's Parquet file must never be requested.
	for _, p := range srv.recordedPaths() {
		if strings.HasSuffix(p, "00001.parquet") {
			t.Errorf("non-overlapping item file %s was fetched", p)
		}
	}

	// Far row groups (SF and London) and unselected columns (geometry) inside
	// the overlapping file must never be fetched.
	for _, rng := range srv.recordedRanges("/2026-11-18.0/00000.parquet") {
		if rng.start < sfEnd && rng.end >= sfStart {
			t.Errorf("range [%d, %d] overlapped far SF row group [%d, %d)", rng.start, rng.end, sfStart, sfEnd)
		}
		if rng.start < lonEnd && rng.end >= lonStart {
			t.Errorf("range [%d, %d] overlapped far London row group [%d, %d)", rng.start, rng.end, lonStart, lonEnd)
		}
		if rng.start < geomEnd && rng.end >= geomStart {
			t.Errorf("range [%d, %d] overlapped unselected geometry column [%d, %d)", rng.start, rng.end, geomStart, geomEnd)
		}
	}
}

func TestPlacesKeepsOpenPlacesWithWebsitesInCategories(t *testing.T) {
	area := [4]float64{-98.0, 30.0, -97.5, 30.5}
	rows := []testPlaceRow{
		{
			ID: "open-lower", Confidence: 0.70,
			Websites: []string{"https://lower.example.com/about"},
			Addresses: []testAddrRow{
				{Locality: "Austin", Country: "us"},
				{Locality: "Dallas", Country: "GB"},
			},
			Names:           testNamesRow{Primary: "Lower Studio"},
			OperatingStatus: "open", BasicCategory: "design_service",
			BBox: makeBBox(-97.74, 30.27),
		},
		{
			ID: "empty-status-highest", Confidence: 0.95,
			Websites:        []string{"http://highest.example.com"},
			Addresses:       []testAddrRow{{Locality: "Round Rock", Country: "US"}},
			Names:           testNamesRow{Primary: "Highest Plumbing"},
			OperatingStatus: "", BasicCategory: "home_service",
			BBox: makeBBox(-97.68, 30.45),
		},
		{
			ID: "second-website-valid", Confidence: 0.85,
			Websites:        []string{"ftp://files.example.com", "https://second.example.com/team"},
			Addresses:       []testAddrRow{{Locality: "Austin", Country: "US"}},
			Names:           testNamesRow{Primary: "Second Agency"},
			OperatingStatus: "open", BasicCategory: "design_service",
			BBox: makeBBox(-97.75, 30.26),
		},
		{
			ID: "temp-closed", Confidence: 0.99,
			Websites:        []string{"https://temp.example.com"},
			Names:           testNamesRow{Primary: "Temp Closed"},
			OperatingStatus: "temporarily_closed", BasicCategory: "design_service",
			BBox: makeBBox(-97.74, 30.27),
		},
		{
			ID: "perm-closed", Confidence: 0.99,
			Websites:        []string{"https://perm.example.com"},
			Names:           testNamesRow{Primary: "Perm Closed"},
			OperatingStatus: "permanently_closed", BasicCategory: "design_service",
			BBox: makeBBox(-97.74, 30.27),
		},
		{
			ID: "wrong-category", Confidence: 0.99,
			Websites:        []string{"https://food.example.com"},
			Names:           testNamesRow{Primary: "Taco Shop"},
			OperatingStatus: "open", BasicCategory: "restaurant",
			BBox: makeBBox(-97.74, 30.27),
		},
		{
			ID: "no-website", Confidence: 0.99,
			Names:           testNamesRow{Primary: "No Site"},
			OperatingStatus: "open", BasicCategory: "design_service",
			BBox: makeBBox(-97.74, 30.27),
		},
		{
			ID: "non-http-website", Confidence: 0.99,
			Websites:        []string{"mailto:hi@example.com", "ftp://ftp.example.com"},
			Names:           testNamesRow{Primary: "FTP Only"},
			OperatingStatus: "open", BasicCategory: "design_service",
			BBox: makeBBox(-97.74, 30.27),
		},
		{
			ID: "outside-area", Confidence: 0.99,
			Websites:        []string{"https://outside.example.com"},
			Names:           testNamesRow{Primary: "San Antonio Studio"},
			OperatingStatus: "open", BasicCategory: "design_service",
			BBox: makeBBox(-98.49, 29.42),
		},
	}

	data := writeParquetGroups(t, [][]testPlaceRow{rows})
	srv := newSTACServer(t, "2026-11-18.0", map[string]stacReleaseSpec{
		"2026-11-18.0": {items: []stacItemSpec{
			{id: "00000", bbox: [4]float64{-99, 29, -97, 31}, data: data},
		}},
	})

	rd := overture.NewReader(srv.srv.Client(), srv.catalogURL())
	got, err := rd.Places(t.Context(), area, []string{"design_service", "home_service"})
	if err != nil {
		t.Fatalf("Places: %v", err)
	}

	want := []overture.Place{
		{
			ID: "empty-status-highest", Name: "Highest Plumbing", Category: "home_service",
			Website: "http://highest.example.com", Locality: "Round Rock", Country: "US", Confidence: 0.95,
		},
		{
			ID: "second-website-valid", Name: "Second Agency", Category: "design_service",
			Website: "https://second.example.com/team", Locality: "Austin", Country: "US", Confidence: 0.85,
		},
		{
			ID: "open-lower", Name: "Lower Studio", Category: "design_service",
			Website: "https://lower.example.com/about", Locality: "Austin", Country: "US", Confidence: 0.70,
		},
	}
	if len(got) != len(want) {
		t.Fatalf("got %d places (%+v), want %d (%+v)", len(got), got, len(want), want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("got[%d] = %+v, want %+v", i, got[i], want[i])
		}
	}
}

func TestPlacesUsesTheLatestRelease(t *testing.T) {
	area := [4]float64{-98.0, 30.0, -97.5, 30.5}
	makeData := func(id, name string) []byte {
		return writeParquetGroups(t, [][]testPlaceRow{{{
			ID: id, Confidence: 0.9,
			Websites:        []string{"https://" + id + ".example.com"},
			Names:           testNamesRow{Primary: name},
			OperatingStatus: "open", BasicCategory: "design_service",
			BBox: makeBBox(-97.74, 30.27),
		}}})
	}

	srv := newSTACServer(t, "2026-11-18.0", map[string]stacReleaseSpec{
		"2026-10-21.0": {items: []stacItemSpec{
			{id: "00000", bbox: area, data: makeData("oct-place", "October Place")},
		}},
		"2026-11-18.0": {items: []stacItemSpec{
			{id: "00000", bbox: area, data: makeData("nov-place", "November Place")},
		}},
		"2026-12-16.0": {items: []stacItemSpec{
			{id: "00000", bbox: area, data: makeData("dec-place", "December Place")},
		}},
	})

	rd := overture.NewReader(srv.srv.Client(), srv.catalogURL())

	got, err := rd.Places(t.Context(), area, []string{"design_service"})
	if err != nil {
		t.Fatalf("first Places: %v", err)
	}
	if len(got) != 1 || got[0].ID != "nov-place" {
		t.Fatalf("first Places = %+v, want nov-place", got)
	}
	for _, p := range srv.recordedPaths() {
		if strings.HasPrefix(p, "/2026-10-21.0/") {
			t.Errorf("older release path %s was fetched", p)
		}
	}

	// When the catalog advances latest, the same Reader follows the new release.
	srv.setLatest("2026-12-16.0")
	got, err = rd.Places(t.Context(), area, []string{"design_service"})
	if err != nil {
		t.Fatalf("second Places: %v", err)
	}
	if len(got) != 1 || got[0].ID != "dec-place" {
		t.Fatalf("second Places = %+v, want dec-place", got)
	}
}
