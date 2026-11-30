package osm

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// relationAreaOffset turns a relation id into its Overpass area id. Overpass
// no longer derives areas from ways, so only relations are areas.
const relationAreaOffset = 3_600_000_000

// nominatimInterval is the policy's absolute maximum of one request a second.
const nominatimInterval = time.Second

// ErrAreaNotFound means Nominatim found no area by that name in the country.
var ErrAreaNotFound = errors.New("area not found")

// ErrRateLimited means a request came within a second of the last, so it was
// not sent; the caller tries again a second later.
var ErrRateLimited = errors.New("the place search allows one request a second")

// Area is a place leads are fetched from, as stored in a campaign's source
// config. OSMAreaID is the Overpass area id of the place's boundary, and
// BBox its bounding box: west, south, east, north.
type Area struct {
	Country   string     `json:"country"`
	Name      string     `json:"name"`
	OSMAreaID int64      `json:"osm_area_id"`
	BBox      [4]float64 `json:"bbox,omitempty"`
}

// nominatimPlace is the part of a Nominatim jsonv2 search result we use.
// BoundingBox is south, north, west, east, as decimal strings.
type nominatimPlace struct {
	OSMType     string    `json:"osm_type"`
	OSMID       int64     `json:"osm_id"`
	BoundingBox [4]string `json:"boundingbox"`
}

// ResolveArea looks name up through Nominatim, restricted to the ISO
// country code, and returns the first match that has a boundary. It sends
// one request, and refuses one sent within a second of the last, so callers
// store the result instead of resolving again.
func (s *Source) ResolveArea(ctx context.Context, name, country string) (Area, error) {
	name = strings.TrimSpace(name)
	country = strings.ToUpper(strings.TrimSpace(country))
	params := url.Values{
		"q":            {name},
		"countrycodes": {strings.ToLower(country)},
		"format":       {"jsonv2"},
		"layer":        {"address"},
		"limit":        {"10"},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.nominatimURL+"/search?"+params.Encode(), nil)
	if err != nil {
		return Area{}, fmt.Errorf("resolving area %q: %w", name, err)
	}

	s.nominatimMu.Lock()
	defer s.nominatimMu.Unlock()
	now := s.clock.Now()
	if now.Sub(s.lastNominatim) < nominatimInterval {
		return Area{}, fmt.Errorf("resolving area %q: %w; try again", name, ErrRateLimited)
	}
	s.lastNominatim = now
	var places []nominatimPlace
	if err := s.do(req, &places); err != nil {
		return Area{}, fmt.Errorf("resolving area %q: %w", name, err)
	}

	for _, p := range places {
		if p.OSMType == "relation" {
			return Area{Country: country, Name: name, OSMAreaID: relationAreaOffset + p.OSMID, BBox: bbox(p.BoundingBox)}, nil
		}
	}
	return Area{}, fmt.Errorf("resolving area %q in %s: %w", name, country, ErrAreaNotFound)
}

// bbox turns Nominatim's south, north, west, east strings into west, south,
// east, north. A box that doesn't read is zero, which means none: the area
// still serves map data, and Overture skips it.
func bbox(b [4]string) [4]float64 {
	var v [4]float64
	for i, s := range b {
		f, err := strconv.ParseFloat(s, 64)
		if err != nil {
			return [4]float64{}
		}
		v[i] = f
	}
	return [4]float64{v[2], v[0], v[3], v[1]}
}
