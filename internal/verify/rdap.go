package verify

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/publicsuffix"
)

const (
	// bootstrapURL is IANA's RDAP bootstrap registry for domain names
	// (RFC 9224 §3), which names each top-level domain's RDAP service.
	bootstrapURL = "https://data.iana.org/rdap/dns.json"
	// keepBootstrapFor follows RFC 9224 §8: clients should not fetch the
	// registry for every request, and should keep it.
	keepBootstrapFor = 24 * time.Hour
	newDomainAge     = 90 * 24 * time.Hour
)

// bootstrap is the RDAP bootstrap registry as last fetched.
type bootstrap struct {
	mu      sync.Mutex
	bases   map[string]string // a domain's last labels ("com", "co.uk") to its service's base URL
	fetched time.Time
}

// readRecord reads the registry's public RDAP record of domain's registered
// name, where its registry publishes one, and sets the domain's age. A
// record that cannot be read leaves the age unknown.
func (s *Service) readRecord(ctx context.Context, domain string, rd *reading) {
	name, err := publicsuffix.EffectiveTLDPlusOne(domain)
	if err != nil {
		return
	}
	base := s.rdapBase(ctx, name)
	if base == "" {
		return
	}
	recordURL := base + "domain/" + name
	var record struct {
		Events []struct {
			Action string    `json:"eventAction"`
			Date   time.Time `json:"eventDate"`
		} `json:"events"`
	}
	if !s.getJSON(ctx, recordURL, "application/rdap+json", &record) {
		return
	}
	for _, ev := range record.Events {
		if ev.Action == "registration" && !ev.Date.IsZero() {
			age := s.clock.Now().Sub(ev.Date)
			days := int(age / (24 * time.Hour))
			rd.signals.DomainAgeDays, rd.signals.NewDomain = &days, age <= newDomainAge
			rd.sources = append(rd.sources, Result{Title: "Registry record", URL: recordURL})
			return
		}
	}
}

// rdapBase returns the base URL of the RDAP service for name, or "" when no
// registry publishes one. As RFC 9224 §4 says, the entry matching the most
// labels from the right wins.
func (s *Service) rdapBase(ctx context.Context, name string) string {
	b := &s.registry
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.bases == nil || s.clock.Now().Sub(b.fetched) >= keepBootstrapFor {
		var registry struct {
			Services [][][]string `json:"services"`
		}
		bases := map[string]string{}
		if s.getJSON(ctx, bootstrapURL, "application/json", &registry) {
			for _, svc := range registry.Services {
				if len(svc) != 2 {
					continue
				}
				for _, labels := range svc[0] {
					bases[strings.ToLower(labels)] = preferHTTPS(svc[1])
				}
			}
		}
		if ctx.Err() != nil {
			return ""
		}
		b.bases, b.fetched = bases, s.clock.Now()
	}
	for d := name; d != ""; _, d, _ = strings.Cut(d, ".") {
		if base := b.bases[d]; base != "" {
			return base
		}
	}
	return ""
}

// preferHTTPS returns the first https base URL, as RFC 9224 §3 asks, or
// the first of any other, ending in "/".
func preferHTTPS(urls []string) string {
	if len(urls) == 0 {
		return ""
	}
	base := urls[0]
	for _, u := range urls {
		if strings.HasPrefix(u, "https://") {
			base = u
			break
		}
	}
	if !strings.HasSuffix(base, "/") {
		base += "/"
	}
	return base
}

// getJSON decodes the JSON document at rawURL into v and reports whether it
// could.
func (s *Service) getJSON(ctx context.Context, rawURL, accept string, v any) bool {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return false
	}
	req.Header.Set("Accept", accept)
	resp, err := s.hc.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	return resp.StatusCode == http.StatusOK && json.NewDecoder(resp.Body).Decode(v) == nil
}
