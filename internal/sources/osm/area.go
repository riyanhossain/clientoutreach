package osm

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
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
// config. OSMAreaID is the Overpass area id of the place's boundary.
type Area struct {
	Country   string `json:"country"`
	Name      string `json:"name"`
	OSMAreaID int64  `json:"osm_area_id"`
}

// nominatimPlace is the part of a Nominatim jsonv2 search result we use.
type nominatimPlace struct {
	OSMType string `json:"osm_type"`
	OSMID   int64  `json:"osm_id"`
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
			return Area{Country: country, Name: name, OSMAreaID: relationAreaOffset + p.OSMID}, nil
		}
	}
	return Area{}, fmt.Errorf("resolving area %q in %s: %w", name, country, ErrAreaNotFound)
}
