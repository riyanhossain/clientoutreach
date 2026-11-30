package overture

import (
	"cmp"
	"context"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
)

const defaultHTTPTimeout = 2 * time.Minute

// Place is one open business from Overture Maps Places with a website.
type Place struct {
	ID, Name, Category, Website, Locality, Country string
	Confidence                                     float64
}

// Reader reads Overture Maps Places from a STAC catalog and its GeoParquet files.
type Reader struct {
	http       *http.Client
	catalogURL string
}

// NewReader returns a Reader that uses hc and reads the STAC catalog at
// catalogURL (defaulting to CatalogURL when empty).
func NewReader(hc *http.Client, catalogURL string) *Reader {
	if hc == nil {
		hc = &http.Client{Timeout: defaultHTTPTimeout}
	}
	if strings.TrimSpace(catalogURL) == "" {
		catalogURL = CatalogURL
	}
	return &Reader{http: hc, catalogURL: catalogURL}
}

// Places returns every open place in bbox (west, south, east, north) whose
// basic_category is in categories and that lists an http or https website,
// ordered highest confidence first.
func (r *Reader) Places(ctx context.Context, bbox [4]float64, categories []string) ([]Place, error) {
	if bbox[0] > bbox[2] || bbox[1] > bbox[3] {
		return nil, fmt.Errorf("invalid bbox %v: min exceeds max", bbox)
	}
	catSet := make(map[string]struct{}, len(categories))
	for _, c := range categories {
		if c != "" {
			catSet[c] = struct{}{}
		}
	}
	if len(catSet) == 0 {
		return nil, nil
	}

	items, catURL, err := r.overlappingItems(ctx, bbox)
	if err != nil {
		return nil, err
	}
	fileClient := clientWithCheck(r.http, func(u *url.URL) error {
		return checkFileURL(u, catURL)
	})

	var places []Place
	for _, item := range items {
		matched, err := readFilePlaces(ctx, fileClient, item, bbox, catSet)
		if err != nil {
			return nil, err
		}
		places = append(places, matched...)
	}

	slices.SortStableFunc(places, func(a, b Place) int {
		if c := cmp.Compare(b.Confidence, a.Confidence); c != 0 {
			return c
		}
		return cmp.Compare(a.ID, b.ID)
	})
	return places, nil
}

func rowToPlace(row placeRow, area [4]float64, catSet map[string]struct{}) (Place, bool) {
	if !bboxInside(row.BBox, area) {
		return Place{}, false
	}
	if _, ok := catSet[row.BasicCategory]; !ok {
		return Place{}, false
	}
	if row.OperatingStatus != "" && row.OperatingStatus != "open" {
		return Place{}, false
	}
	website := firstHTTPWebsite(row.Websites)
	if website == "" {
		return Place{}, false
	}
	var locality, country string
	if len(row.Addresses) > 0 {
		locality = strings.TrimSpace(row.Addresses[0].Locality)
		country = strings.ToUpper(strings.TrimSpace(row.Addresses[0].Country))
	}
	return Place{
		ID:         strings.TrimSpace(row.ID),
		Name:       strings.TrimSpace(row.Names.Primary),
		Category:   row.BasicCategory,
		Website:    website,
		Locality:   locality,
		Country:    country,
		Confidence: row.Confidence,
	}, true
}

func bboxInside(b *bboxRow, area [4]float64) bool {
	if b == nil || b.XMin == nil || b.XMax == nil || b.YMin == nil || b.YMax == nil {
		return false
	}
	return *b.XMin >= area[0] && *b.XMax <= area[2] && *b.YMin >= area[1] && *b.YMax <= area[3]
}

func firstHTTPWebsite(websites []string) string {
	for _, raw := range websites {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		u, err := url.Parse(raw)
		if err != nil || u.Host == "" {
			continue
		}
		scheme := strings.ToLower(u.Scheme)
		if scheme == "http" || scheme == "https" {
			return raw
		}
	}
	return ""
}
