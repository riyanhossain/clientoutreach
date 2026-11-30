package overture

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

const (
	// CatalogURL is the official Overture Maps STAC catalog.
	CatalogURL = "https://stac.overturemaps.org/catalog.json"

	s3AllowedHost = "overturemaps-us-west-2.s3.us-west-2.amazonaws.com"
	userAgent     = "outreach-lead-finder/1.0 (small-business lead source using Overture Maps data)"
	maxJSONBytes  = 10 << 20
)

type stacItem struct {
	href string
	size int64
	bbox [4]float64
}

type stacCatalog struct {
	Latest string `json:"latest"`
}

type stacCollection struct {
	Links []stacLink `json:"links"`
}

type stacLink struct {
	Rel  string `json:"rel"`
	Href string `json:"href"`
}

type stacItemDoc struct {
	BBox   []float64 `json:"bbox"`
	Assets struct {
		AWS struct {
			Href string `json:"href"`
			Size int64  `json:"file:size"`
		} `json:"aws"`
	} `json:"assets"`
}

// overlappingItems discovers the newest Overture release from r.catalogURL and
// returns every place item whose bounding box overlaps area.
func (r *Reader) overlappingItems(ctx context.Context, area [4]float64) ([]stacItem, *url.URL, error) {
	catURL, err := parseCatalogURL(r.catalogURL)
	if err != nil {
		return nil, nil, err
	}
	catClient := clientWithCheck(r.http, func(u *url.URL) error {
		return checkSameOrigin(u, catURL)
	})

	var cat stacCatalog
	if err := getJSON(ctx, catClient, catURL.String(), &cat); err != nil {
		return nil, nil, fmt.Errorf("reading overture catalog: %w", err)
	}
	if !validReleaseSegment(cat.Latest) {
		return nil, nil, fmt.Errorf("overture catalog has invalid latest release %q", cat.Latest)
	}

	colURL := catURL.ResolveReference(&url.URL{Path: cat.Latest + "/places/place/collection.json"})
	if err := checkSameOrigin(colURL, catURL); err != nil {
		return nil, nil, err
	}
	var col stacCollection
	if err := getJSON(ctx, catClient, colURL.String(), &col); err != nil {
		return nil, nil, fmt.Errorf("reading overture release %s collection: %w", cat.Latest, err)
	}

	var items []stacItem
	for _, link := range col.Links {
		if link.Rel != "item" {
			continue
		}
		item, ok, err := readOverlappingItem(ctx, catClient, catURL, colURL, link.Href, area)
		if err != nil {
			return nil, nil, err
		}
		if ok {
			items = append(items, item)
		}
	}
	return items, catURL, nil
}

func readOverlappingItem(ctx context.Context, client *http.Client, catURL, colURL *url.URL, rawHref string, area [4]float64) (stacItem, bool, error) {
	itemURL, err := resolveURL(colURL, rawHref)
	if err != nil {
		return stacItem{}, false, fmt.Errorf("invalid overture item url %q: %w", rawHref, err)
	}
	if err := checkSameOrigin(itemURL, catURL); err != nil {
		return stacItem{}, false, err
	}

	var doc stacItemDoc
	if err := getJSON(ctx, client, itemURL.String(), &doc); err != nil {
		return stacItem{}, false, fmt.Errorf("reading overture item %s: %w", itemURL.Path, err)
	}
	if len(doc.BBox) != 4 {
		return stacItem{}, false, fmt.Errorf("overture item %s has %d bbox values, want 4", itemURL.Path, len(doc.BBox))
	}
	bbox := [4]float64{doc.BBox[0], doc.BBox[1], doc.BBox[2], doc.BBox[3]}
	if !bboxesOverlap(bbox, area) {
		return stacItem{}, false, nil
	}

	fileURL, err := resolveURL(itemURL, doc.Assets.AWS.Href)
	if err != nil {
		return stacItem{}, false, fmt.Errorf("invalid overture file url %q: %w", doc.Assets.AWS.Href, err)
	}
	if err := checkFileURL(fileURL, catURL); err != nil {
		return stacItem{}, false, err
	}
	return stacItem{href: fileURL.String(), size: doc.Assets.AWS.Size, bbox: bbox}, true, nil
}

func parseCatalogURL(raw string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return nil, fmt.Errorf("invalid catalog url %q: %w", raw, err)
	}
	scheme := strings.ToLower(u.Scheme)
	if (scheme != "http" && scheme != "https") || u.Host == "" || u.User != nil {
		return nil, fmt.Errorf("invalid catalog url %q", raw)
	}
	u.Scheme = scheme
	return u, nil
}

func resolveURL(base *url.URL, raw string) (*url.URL, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, fmt.Errorf("empty url")
	}
	ref, err := url.Parse(raw)
	if err != nil {
		return nil, err
	}
	return base.ResolveReference(ref), nil
}

func validReleaseSegment(s string) bool {
	if s == "" || s == "." || s == ".." {
		return false
	}
	return !strings.ContainsAny(s, "/\\?#")
}

func checkSameOrigin(u, origin *url.URL) error {
	if u.User != nil || !strings.EqualFold(u.Scheme, origin.Scheme) || !strings.EqualFold(u.Host, origin.Host) {
		return fmt.Errorf("refusing overture url on disallowed host %q", u.Host)
	}
	return nil
}

// checkFileURL enforces that Parquet data is fetched only over HTTPS from
// Overture's public S3 bucket or from the catalog's own scheme and host.
func checkFileURL(u, catURL *url.URL) error {
	if u.User != nil {
		return fmt.Errorf("refusing overture file url with userinfo")
	}
	if strings.EqualFold(u.Scheme, "https") && strings.EqualFold(u.Host, s3AllowedHost) {
		return nil
	}
	if strings.EqualFold(u.Scheme, catURL.Scheme) && strings.EqualFold(u.Host, catURL.Host) {
		return nil
	}
	return fmt.Errorf("refusing overture file url %s://%s", u.Scheme, u.Host)
}

func clientWithCheck(base *http.Client, check func(*url.URL) error) *http.Client {
	cp := *base
	prev := base.CheckRedirect
	cp.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if err := check(req.URL); err != nil {
			return err
		}
		if prev != nil {
			return prev(req, via)
		}
		if len(via) >= 10 {
			return fmt.Errorf("stopped after 10 redirects")
		}
		return nil
	}
	return &cp
}

func getJSON(ctx context.Context, client *http.Client, rawURL string, dest any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", userAgent)
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%s answered %s", req.URL.Host, resp.Status)
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxJSONBytes)).Decode(dest); err != nil {
		return fmt.Errorf("decoding json from %s: %w", req.URL.Host, err)
	}
	return nil
}

func bboxesOverlap(a, b [4]float64) bool {
	return a[0] <= b[2] && a[2] >= b[0] && a[1] <= b[3] && a[3] >= b[1]
}
