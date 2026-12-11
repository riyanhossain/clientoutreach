package osm

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"github.com/riyanhossain/clientoutreach/internal/leads"
)

const (
	maxLimit = 500

	// queryTimeoutSec is the Overpass server-side timeout for one query.
	queryTimeoutSec = 90
)

// category is an OSM key=value tag. Allowing only these characters keeps
// the value from breaking out of the quoted Overpass filter.
var category = regexp.MustCompile(`^[a-z0-9_:]+=[a-z0-9_:]+$`)

// Query selects businesses in Area tagged with any of Categories, such as
// "amenity=dentist". Limit defaults to and is capped at 500.
type Query struct {
	Area       Area
	Categories []string
	Limit      int
}

// element is the part of an Overpass JSON element we use.
type element struct {
	Type string            `json:"type"`
	ID   int64             `json:"id"`
	Tags map[string]string `json:"tags"`
}

// Fetch runs one Overpass query for the nodes, ways and relations in q's
// area that match any category and list a website, and returns those with
// a name and a usable website as Segment A business leads. A category that
// is not a key=value pair is an error, and nothing is sent.
func (s *Source) Fetch(ctx context.Context, q Query) ([]leads.NewLead, error) {
	query, err := buildQuery(q)
	if err != nil {
		return nil, fmt.Errorf("fetching map data: %w", err)
	}
	body := strings.NewReader(url.Values{"data": {query}}.Encode())
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.overpassURL+"/interpreter", body)
	if err != nil {
		return nil, fmt.Errorf("fetching map data: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	var res struct {
		Elements []element `json:"elements"`
	}
	s.overpassMu.Lock()
	err = s.do(req, &res)
	s.overpassMu.Unlock()
	if err != nil {
		return nil, fmt.Errorf("fetching map data: %w", err)
	}

	var found []leads.NewLead
	for _, e := range res.Elements {
		if n, ok := toLead(e, q.Area.Country); ok {
			found = append(found, n)
		}
	}
	return found, nil
}

func buildQuery(q Query) (string, error) {
	if len(q.Categories) == 0 {
		return "", fmt.Errorf("no categories")
	}
	limit := q.Limit
	if limit <= 0 || limit > maxLimit {
		limit = maxLimit
	}
	var b strings.Builder
	fmt.Fprintf(&b, "[out:json][timeout:%d];\narea(%d)->.a;\n(\n", queryTimeoutSec, q.Area.OSMAreaID)
	for _, c := range q.Categories {
		if !category.MatchString(c) {
			return "", fmt.Errorf("category %q is not an OSM key=value pair", c)
		}
		key, value, _ := strings.Cut(c, "=")
		fmt.Fprintf(&b, "  nwr[\"%s\"=\"%s\"][~\"^(website|contact:website)$\"~\".\"](area.a);\n", key, value)
	}
	fmt.Fprintf(&b, ");\nout tags %d;\n", limit)
	return b.String(), nil
}

// toLead maps e to a lead, or reports false when it has no name or no
// usable website.
func toLead(e element, country string) (leads.NewLead, bool) {
	name := strings.TrimSpace(e.Tags["name"])
	website := firstValue(e.Tags, "website", "contact:website")
	if name == "" || leads.NormalizeDomain(website) == "" {
		return leads.NewLead{}, false
	}
	n := leads.NewLead{
		Kind:      "business",
		Name:      name,
		Website:   website,
		Country:   country,
		City:      strings.TrimSpace(e.Tags["addr:city"]),
		Segment:   "A",
		Source:    "osm",
		SourceRef: fmt.Sprintf("osm:%s/%d", e.Type, e.ID),
	}
	// The site check's rule: an address elsewhere is likely a supplier's or an
	// agency's. One that does not parse would make Upsert refuse the whole lead.
	email := firstValue(e.Tags, "email", "contact:email")
	_, domain, _ := strings.Cut(leads.NormalizeEmail(email), "@")
	if domain != "" && (domain == leads.NormalizeDomain(website) || leads.IsFreeMail(domain)) {
		n.Identities = []leads.Identity{{Channel: "email", Kind: "email", Value: email, Published: true}}
	}
	return n, true
}

// firstValue returns the first value of the first of keys that is set. OSM
// separates several values in one tag with ";".
func firstValue(tags map[string]string, keys ...string) string {
	for _, k := range keys {
		v, _, _ := strings.Cut(tags[k], ";")
		if v = strings.TrimSpace(v); v != "" {
			return v
		}
	}
	return ""
}
