package overture_test

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/sources/overture"
)

func TestSchemaChangeIsAnError(t *testing.T) {
	area := [4]float64{-98.0, 30.0, -97.5, 30.5}

	type missingBasicCategory struct {
		ID              string        `parquet:"id,optional"`
		Confidence      float64       `parquet:"confidence,optional"`
		Websites        []string      `parquet:"websites,list,optional" parquet-element:",optional"`
		Addresses       []testAddrRow `parquet:"addresses,list,optional" parquet-element:",optional"`
		Names           testNamesRow  `parquet:"names,optional"`
		OperatingStatus string        `parquet:"operating_status,optional"`
		BBox            *testBBoxRow  `parquet:"bbox,optional"`
	}
	type confidenceAsString struct {
		ID              string        `parquet:"id,optional"`
		Confidence      string        `parquet:"confidence,optional"`
		Websites        []string      `parquet:"websites,list,optional" parquet-element:",optional"`
		Addresses       []testAddrRow `parquet:"addresses,list,optional" parquet-element:",optional"`
		Names           testNamesRow  `parquet:"names,optional"`
		OperatingStatus string        `parquet:"operating_status,optional"`
		BasicCategory   string        `parquet:"basic_category,optional"`
		BBox            *testBBoxRow  `parquet:"bbox,optional"`
	}
	type websitesAsScalar struct {
		ID              string        `parquet:"id,optional"`
		Confidence      float64       `parquet:"confidence,optional"`
		Websites        string        `parquet:"websites,optional"`
		Addresses       []testAddrRow `parquet:"addresses,list,optional" parquet-element:",optional"`
		Names           testNamesRow  `parquet:"names,optional"`
		OperatingStatus string        `parquet:"operating_status,optional"`
		BasicCategory   string        `parquet:"basic_category,optional"`
		BBox            *testBBoxRow  `parquet:"bbox,optional"`
	}
	type float32BBox struct {
		XMin float32 `parquet:"xmin,optional"`
		XMax float32 `parquet:"xmax,optional"`
		YMin float32 `parquet:"ymin,optional"`
		YMax float32 `parquet:"ymax,optional"`
	}
	type bboxAsFloat32 struct {
		ID              string        `parquet:"id,optional"`
		Confidence      float64       `parquet:"confidence,optional"`
		Websites        []string      `parquet:"websites,list,optional" parquet-element:",optional"`
		Addresses       []testAddrRow `parquet:"addresses,list,optional" parquet-element:",optional"`
		Names           testNamesRow  `parquet:"names,optional"`
		OperatingStatus string        `parquet:"operating_status,optional"`
		BasicCategory   string        `parquet:"basic_category,optional"`
		BBox            *float32BBox  `parquet:"bbox,optional"`
	}

	cases := []struct {
		name string
		data []byte
	}{
		{
			name: "missing_basic_category",
			data: writeParquetGroups(t, [][]missingBasicCategory{{{
				ID: "1", Confidence: 0.9, Websites: []string{"https://a.example.com"},
				Addresses: []testAddrRow{{Locality: "Austin", Country: "US"}},
				Names:     testNamesRow{Primary: "A"}, OperatingStatus: "open",
				BBox: makeBBox(-97.74, 30.27),
			}}}),
		},
		{
			name: "confidence_changed_to_string",
			data: writeParquetGroups(t, [][]confidenceAsString{{{
				ID: "1", Confidence: "0.9", Websites: []string{"https://a.example.com"},
				Addresses: []testAddrRow{{Locality: "Austin", Country: "US"}},
				Names:     testNamesRow{Primary: "A"}, OperatingStatus: "open",
				BasicCategory: "design_service", BBox: makeBBox(-97.74, 30.27),
			}}}),
		},
		{
			name: "websites_changed_to_string",
			data: writeParquetGroups(t, [][]websitesAsScalar{{{
				ID: "1", Confidence: 0.9, Websites: "https://a.example.com",
				Addresses: []testAddrRow{{Locality: "Austin", Country: "US"}},
				Names:     testNamesRow{Primary: "A"}, OperatingStatus: "open",
				BasicCategory: "design_service", BBox: makeBBox(-97.74, 30.27),
			}}}),
		},
		{
			name: "bbox_changed_to_float32",
			data: writeParquetGroups(t, [][]bboxAsFloat32{{{
				ID: "1", Confidence: 0.9, Websites: []string{"https://a.example.com"},
				Addresses: []testAddrRow{{Locality: "Austin", Country: "US"}},
				Names:     testNamesRow{Primary: "A"}, OperatingStatus: "open",
				BasicCategory: "design_service",
				BBox:          &float32BBox{XMin: -97.74, XMax: -97.74, YMin: 30.27, YMax: 30.27},
			}}}),
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := newSTACServer(t, "2026-12-16.0", map[string]stacReleaseSpec{
				"2026-12-16.0": {items: []stacItemSpec{
					{id: "00000", bbox: area, data: tc.data},
				}},
			})
			rd := overture.NewReader(srv.srv.Client(), srv.catalogURL())
			_, err := rd.Places(t.Context(), area, []string{"design_service"})
			if !errors.Is(err, overture.ErrSchemaChanged) {
				t.Fatalf("Places err = %v, want ErrSchemaChanged", err)
			}
		})
	}
}

func TestFileOnAnotherHostIsRefused(t *testing.T) {
	area := [4]float64{-98.0, 30.0, -97.5, 30.5}
	data := writeParquetGroups(t, [][]testPlaceRow{{{
		ID: "p1", Confidence: 0.9,
		Websites:        []string{"https://a.example.com"},
		Names:           testNamesRow{Primary: "A"},
		OperatingStatus: "open", BasicCategory: "design_service",
		BBox: makeBBox(-97.74, 30.27),
	}}})

	var otherHits atomic.Int32
	otherSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		otherHits.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(otherSrv.Close)

	cases := []struct {
		name     string
		item     stacItemSpec
		redirect map[string]string
	}{
		{
			name: "other_local_host",
			item: stacItemSpec{id: "00000", bbox: area, href: otherSrv.URL + "/00000.parquet", data: data},
		},
		{
			name: "http_on_s3_host",
			item: stacItemSpec{id: "00000", bbox: area, href: "http://overturemaps-us-west-2.s3.us-west-2.amazonaws.com/part.parquet", data: data},
		},
		{
			name: "untrusted_https_host",
			item: stacItemSpec{id: "00000", bbox: area, href: "https://untrusted.example.com/part.parquet", data: data},
		},
		{
			name: "item_link_on_other_host",
			item: stacItemSpec{id: "00000", bbox: area, itemHref: otherSrv.URL + "/item.json", data: data},
		},
		{
			name:     "redirect_to_other_host",
			item:     stacItemSpec{id: "00000", bbox: area, data: data},
			redirect: map[string]string{"/2026-11-18.0/00000.parquet": otherSrv.URL + "/00000.parquet"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			otherHits.Store(0)
			srv := newSTACServer(t, "2026-11-18.0", map[string]stacReleaseSpec{
				"2026-11-18.0": {items: []stacItemSpec{tc.item}},
			})
			for k, v := range tc.redirect {
				srv.redirect[k] = v
			}

			rd := overture.NewReader(srv.srv.Client(), srv.catalogURL())
			_, err := rd.Places(t.Context(), area, []string{"design_service"})
			if err == nil {
				t.Fatalf("Places succeeded for disallowed host (%s), want error", tc.name)
			}
			if n := otherHits.Load(); n != 0 {
				t.Errorf("disallowed host received %d requests, want 0", n)
			}
		})
	}

	// Verify Overture's official S3 HTTPS endpoint is allowed (via in-process transport).
	t.Run("official_s3_https_allowed", func(t *testing.T) {
		const s3URL = "https://overturemaps-us-west-2.s3.us-west-2.amazonaws.com/release/2026-11-18.0/part-00000.parquet"
		srv := newSTACServer(t, "2026-11-18.0", map[string]stacReleaseSpec{
			"2026-11-18.0": {items: []stacItemSpec{{id: "00000", bbox: area, href: s3URL, data: data}}},
		})
		hc := &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			clone := req.Clone(req.Context())
			if req.URL.Host == "overturemaps-us-west-2.s3.us-west-2.amazonaws.com" {
				clone.URL.Scheme = "http"
				clone.URL.Host = strings.TrimPrefix(srv.srv.URL, "http://")
				clone.URL.Path = "/2026-11-18.0/00000.parquet"
			}
			return srv.srv.Client().Transport.RoundTrip(clone)
		})}
		rd := overture.NewReader(hc, srv.catalogURL())
		got, err := rd.Places(t.Context(), area, []string{"design_service"})
		if err != nil {
			t.Fatalf("Places on official S3 HTTPS host: %v", err)
		}
		if len(got) != 1 || got[0].ID != "p1" {
			t.Fatalf("Places = %+v, want p1", got)
		}
	})
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
