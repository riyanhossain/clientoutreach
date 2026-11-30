package overture_test

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/parquet-go/parquet-go"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/jobs"
	"github.com/riyanhossain/clientoutreach/internal/leads"
	"github.com/riyanhossain/clientoutreach/internal/sources/overture"
	"github.com/riyanhossain/clientoutreach/internal/store/storetest"
)

// testPlaceRow matches Overture Maps Places Schema v2.0.0, including extra
// columns (geometry, emails) that the reader must skip or ignore.
type testPlaceRow struct {
	ID              string        `parquet:"id,optional"`
	Geometry        []byte        `parquet:"geometry,optional"`
	Confidence      float64       `parquet:"confidence,optional"`
	Websites        []string      `parquet:"websites,list,optional" parquet-element:",optional"`
	Emails          []string      `parquet:"emails,list,optional" parquet-element:",optional"`
	Addresses       []testAddrRow `parquet:"addresses,list,optional" parquet-element:",optional"`
	Names           testNamesRow  `parquet:"names,optional"`
	OperatingStatus string        `parquet:"operating_status,optional"`
	BasicCategory   string        `parquet:"basic_category,optional"`
	BBox            *testBBoxRow  `parquet:"bbox,optional"`
}

type testAddrRow struct {
	Freeform string `parquet:"freeform,optional"`
	Locality string `parquet:"locality,optional"`
	Postcode string `parquet:"postcode,optional"`
	Region   string `parquet:"region,optional"`
	Country  string `parquet:"country,optional"`
}

type testNamesRow struct {
	Primary string `parquet:"primary,optional"`
}

type testBBoxRow struct {
	XMin float64 `parquet:"xmin,optional"`
	XMax float64 `parquet:"xmax,optional"`
	YMin float64 `parquet:"ymin,optional"`
	YMax float64 `parquet:"ymax,optional"`
}

func makeBBox(lon, lat float64) *testBBoxRow {
	return &testBBoxRow{XMin: lon, XMax: lon, YMin: lat, YMax: lat}
}

func writeParquetGroups[T any](t *testing.T, groups [][]T) []byte {
	t.Helper()
	var buf bytes.Buffer
	w := parquet.NewGenericWriter[T](&buf)
	for i, rows := range groups {
		if _, err := w.Write(rows); err != nil {
			t.Fatalf("writing row group %d: %v", i, err)
		}
		if err := w.Flush(); err != nil {
			t.Fatalf("flushing row group %d: %v", i, err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatalf("closing parquet writer: %v", err)
	}
	return buf.Bytes()
}

// rowGroupBounds returns [start, end) byte offsets covering every column chunk
// in rowGroupIndex of data.
func rowGroupBounds(t *testing.T, data []byte, rowGroupIndex int) (int64, int64) {
	t.Helper()
	f, err := parquet.OpenFile(bytes.NewReader(data), int64(len(data)), parquet.SkipPageIndex(true))
	if err != nil {
		t.Fatalf("opening test parquet: %v", err)
	}
	rg := f.Metadata().RowGroups[rowGroupIndex]
	var lo, hi int64 = -1, -1
	for _, col := range rg.Columns {
		start := col.MetaData.DataPageOffset
		if col.MetaData.DictionaryPageOffset > 0 && col.MetaData.DictionaryPageOffset < start {
			start = col.MetaData.DictionaryPageOffset
		}
		end := start + col.MetaData.TotalCompressedSize
		if lo == -1 || start < lo {
			lo = start
		}
		if end > hi {
			hi = end
		}
	}
	return lo, hi
}

// columnChunkBounds returns [start, end) byte offsets for one top-level column
// in rowGroupIndex of data.
func columnChunkBounds(t *testing.T, data []byte, rowGroupIndex int, colName string) (int64, int64) {
	t.Helper()
	f, err := parquet.OpenFile(bytes.NewReader(data), int64(len(data)), parquet.SkipPageIndex(true))
	if err != nil {
		t.Fatalf("opening test parquet: %v", err)
	}
	for _, col := range f.Metadata().RowGroups[rowGroupIndex].Columns {
		if len(col.MetaData.PathInSchema) == 1 && col.MetaData.PathInSchema[0] == colName {
			start := col.MetaData.DataPageOffset
			if col.MetaData.DictionaryPageOffset > 0 && col.MetaData.DictionaryPageOffset < start {
				start = col.MetaData.DictionaryPageOffset
			}
			return start, start + col.MetaData.TotalCompressedSize
		}
	}
	t.Fatalf("column %q not found in row group %d", colName, rowGroupIndex)
	return 0, 0
}

type byteRange struct {
	path       string
	start, end int64 // inclusive HTTP Range bounds
}

type stacItemSpec struct {
	id       string
	bbox     [4]float64
	href     string // if empty, defaults to <srv>/<release>/<id>.parquet
	itemHref string // optional override in collection.json
	data     []byte
	omitSize bool
}

type stacReleaseSpec struct {
	items []stacItemSpec
}

type stacServer struct {
	srv *httptest.Server

	mu       sync.Mutex
	latest   string
	releases map[string]stacReleaseSpec
	paths    []string
	ranges   []byteRange
	redirect map[string]string
}

func newSTACServer(t *testing.T, latest string, releases map[string]stacReleaseSpec) *stacServer {
	t.Helper()
	s := &stacServer{
		latest:   latest,
		releases: releases,
		redirect: map[string]string{},
	}
	s.srv = httptest.NewServer(http.HandlerFunc(s.serveHTTP))
	t.Cleanup(s.srv.Close)
	return s
}

func (s *stacServer) catalogURL() string {
	return s.srv.URL + "/catalog.json"
}

func (s *stacServer) setLatest(release string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.latest = release
}

func (s *stacServer) recordedPaths() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]string, len(s.paths))
	copy(out, s.paths)
	return out
}

func (s *stacServer) recordedRanges(path string) []byteRange {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []byteRange
	for _, r := range s.ranges {
		if r.path == path {
			out = append(out, r)
		}
	}
	return out
}

func (s *stacServer) serveHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	s.paths = append(s.paths, r.URL.Path)
	if rng := r.Header.Get("Range"); strings.HasPrefix(rng, "bytes=") {
		if lo, hi, ok := parseSingleRange(strings.TrimPrefix(rng, "bytes=")); ok {
			s.ranges = append(s.ranges, byteRange{path: r.URL.Path, start: lo, end: hi})
		}
	}
	if target, ok := s.redirect[r.URL.Path]; ok {
		s.mu.Unlock()
		http.Redirect(w, r, target, http.StatusFound)
		return
	}
	latest := s.latest
	releases := s.releases
	s.mu.Unlock()

	if r.URL.Path == "/catalog.json" {
		var links []map[string]any
		for rel := range releases {
			links = append(links, map[string]any{
				"rel":  "child",
				"href": fmt.Sprintf("%s/%s/catalog.json", s.srv.URL, rel),
			})
		}
		writeJSON(w, map[string]any{
			"type":   "Catalog",
			"latest": latest,
			"links":  links,
		})
		return
	}

	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/"), "/")
	if len(parts) < 2 {
		http.NotFound(w, r)
		return
	}
	rel, ok := releases[parts[0]]
	if !ok {
		http.NotFound(w, r)
		return
	}

	// /<release>/places/place/collection.json
	if len(parts) == 4 && parts[1] == "places" && parts[2] == "place" && parts[3] == "collection.json" {
		links := make([]map[string]any, 0, len(rel.items))
		for _, it := range rel.items {
			href := it.itemHref
			if href == "" {
				href = fmt.Sprintf("%s/%s/places/place/%s/%s.json", s.srv.URL, parts[0], it.id, it.id)
			}
			links = append(links, map[string]any{"rel": "item", "href": href})
		}
		writeJSON(w, map[string]any{"type": "Collection", "links": links})
		return
	}

	// /<release>/places/place/<id>/<id>.json
	if len(parts) == 5 && parts[1] == "places" && parts[2] == "place" {
		for _, it := range rel.items {
			if parts[3] == it.id && parts[4] == it.id+".json" {
				href := it.href
				if href == "" {
					href = fmt.Sprintf("%s/%s/%s.parquet", s.srv.URL, parts[0], it.id)
				}
				awsAsset := map[string]any{"href": href}
				if !it.omitSize {
					awsAsset["file:size"] = len(it.data)
				}
				writeJSON(w, map[string]any{
					"type":   "Feature",
					"id":     it.id,
					"bbox":   it.bbox,
					"assets": map[string]any{"aws": awsAsset},
				})
				return
			}
		}
	}

	// /<release>/<id>.parquet
	if len(parts) == 2 && strings.HasSuffix(parts[1], ".parquet") {
		id := strings.TrimSuffix(parts[1], ".parquet")
		for _, it := range rel.items {
			if it.id == id {
				http.ServeContent(w, r, parts[1], time.Time{}, bytes.NewReader(it.data))
				return
			}
		}
	}

	http.NotFound(w, r)
}

func parseSingleRange(spec string) (int64, int64, bool) {
	a, b, ok := strings.Cut(spec, "-")
	if !ok || a == "" || b == "" {
		return 0, 0, false
	}
	lo, err1 := strconv.ParseInt(a, 10, 64)
	hi, err2 := strconv.ParseInt(b, 10, 64)
	return lo, hi, err1 == nil && err2 == nil
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

type jobFixture struct {
	db    *sql.DB
	clock *clock.Fake
	leads *leads.Service
	queue *jobs.Queue
	src   *overture.Source
}

func newJobFixture(t *testing.T, srv *stacServer) *jobFixture {
	t.Helper()
	db := storetest.New(t)
	clk := clock.NewFake(time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC))
	log := actionlog.New(db, clk)
	ld := leads.New(db, log, clk)
	q := jobs.New(db, clk, log)
	rd := overture.NewReader(srv.srv.Client(), srv.catalogURL())
	return &jobFixture{
		db:    db,
		clock: clk,
		leads: ld,
		queue: q,
		src:   overture.New(rd, ld, q, clk),
	}
}
