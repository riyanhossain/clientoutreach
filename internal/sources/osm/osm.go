// Package osm finds Segment A leads in OpenStreetMap: businesses in an area
// and category that list a website. It resolves place names through
// Nominatim and queries the Overpass API, following both services' usage
// policies: an identifying User-Agent and one request at a time each.
package osm

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/jobs"
	"github.com/riyanhossain/clientoutreach/internal/leads"
)

const (
	defaultOverpassURL  = "https://overpass-api.de/api"
	defaultNominatimURL = "https://nominatim.openstreetmap.org"

	// userAgent names the program without personal details; both policies
	// refuse the stock User-Agent of HTTP libraries.
	userAgent = "outreach-lead-finder/1.0 (small-business lead source using OSM data)"

	// requestTimeout outlasts Overpass's own query timeout, so the server
	// reports a slow query before the client gives up on it.
	requestTimeout = 2 * time.Minute
)

// Source fetches businesses from OpenStreetMap and stores them as leads.
type Source struct {
	leads        *leads.Service
	jobs         *jobs.Queue
	clock        clock.Clock
	http         *http.Client
	overpassURL  string
	nominatimURL string

	// Each service gets one request at a time, as their policies ask.
	overpassMu    sync.Mutex
	nominatimMu   sync.Mutex
	lastNominatim time.Time
}

// Option changes how New builds a Source.
type Option func(*Source)

// WithOverpassURL sends Overpass queries to u + "/interpreter" instead of
// the public instance.
func WithOverpassURL(u string) Option { return func(s *Source) { s.overpassURL = u } }

// WithNominatimURL sends place searches to u + "/search" instead of the
// public instance.
func WithNominatimURL(u string) Option { return func(s *Source) { s.nominatimURL = u } }

// New returns a Source that stores leads in ld, enqueues their site checks
// on q and takes time from c.
func New(ld *leads.Service, q *jobs.Queue, c clock.Clock, opts ...Option) *Source {
	s := &Source{
		leads:        ld,
		jobs:         q,
		clock:        c,
		http:         &http.Client{Timeout: requestTimeout},
		overpassURL:  defaultOverpassURL,
		nominatimURL: defaultNominatimURL,
	}
	for _, opt := range opts {
		opt(s)
	}
	return s
}

// do sends req with the program's User-Agent and decodes a 200 JSON answer
// into dest. Any other status is an ordinary error, so a job retries a 429
// or 504 with backoff.
func (s *Source) do(req *http.Request, dest any) error {
	req.Header.Set("User-Agent", userAgent)
	resp, err := s.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%s answered %s", req.URL.Host, resp.Status)
	}
	if err := json.NewDecoder(resp.Body).Decode(dest); err != nil {
		return fmt.Errorf("decoding answer from %s: %w", req.URL.Host, err)
	}
	return nil
}
