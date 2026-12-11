package e2e

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/parquet-go/parquet-go"

	"github.com/riyanhossain/clientoutreach/internal/leads"
	"github.com/riyanhossain/clientoutreach/internal/llm"
	"github.com/riyanhossain/clientoutreach/internal/llm/llmtest"
)

type overtureRow struct {
	ID              string        `parquet:"id,optional"`
	Confidence      float64       `parquet:"confidence,optional"`
	Websites        []string      `parquet:"websites,list,optional" parquet-element:",optional"`
	Addresses       []overtureAdr `parquet:"addresses,list,optional" parquet-element:",optional"`
	Names           overtureName  `parquet:"names,optional"`
	OperatingStatus string        `parquet:"operating_status,optional"`
	BasicCategory   string        `parquet:"basic_category,optional"`
	BBox            *overtureBox  `parquet:"bbox,optional"`
}

type overtureAdr struct {
	Locality string `parquet:"locality,optional"`
	Country  string `parquet:"country,optional"`
}

type overtureName struct {
	Primary string `parquet:"primary,optional"`
}

type overtureBox struct {
	XMin float64 `parquet:"xmin,optional"`
	XMax float64 `parquet:"xmax,optional"`
	YMin float64 `parquet:"ymin,optional"`
	YMax float64 `parquet:"ymax,optional"`
}

// fakeOverture serves a small STAC catalog and one in-memory Parquet file.
type fakeOverture struct {
	srv     *httptest.Server
	parquet []byte
	count   atomic.Int64
}

func newFakeOverture(t *testing.T, rows []overtureRow) *fakeOverture {
	t.Helper()
	var buf bytes.Buffer
	w := parquet.NewGenericWriter[overtureRow](&buf)
	if _, err := w.Write(rows); err != nil {
		t.Fatalf("writing overture parquet: %v", err)
	}
	if err := w.Close(); err != nil {
		t.Fatalf("closing overture parquet: %v", err)
	}
	f := &fakeOverture{parquet: buf.Bytes()}
	f.srv = httptest.NewServer(http.HandlerFunc(f.serveHTTP))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeOverture) catalogURL() string { return f.srv.URL + "/catalog.json" }
func (f *fakeOverture) hits() int64        { return f.count.Load() }

func (f *fakeOverture) serveHTTP(w http.ResponseWriter, r *http.Request) {
	f.count.Add(1)
	const rel = "2026-11-18.0"
	switch r.URL.Path {
	case "/catalog.json":
		writeStrategyJSON(w, map[string]any{"type": "Catalog", "latest": rel})
	case "/" + rel + "/places/place/collection.json":
		writeStrategyJSON(w, map[string]any{
			"type":  "Collection",
			"links": []map[string]any{{"rel": "item", "href": f.srv.URL + "/" + rel + "/places/place/part0/part0.json"}},
		})
	case "/" + rel + "/places/place/part0/part0.json":
		writeStrategyJSON(w, map[string]any{
			"type": "Feature",
			"id":   "part0",
			"bbox": []float64{-90.0, 39.5, -89.0, 40.0},
			"assets": map[string]any{
				"aws": map[string]any{
					"href":      f.srv.URL + "/" + rel + "/part0.parquet",
					"file:size": len(f.parquet),
				},
			},
		})
	case "/" + rel + "/part0.parquet":
		http.ServeContent(w, r, "part0.parquet", time.Time{}, bytes.NewReader(f.parquet))
	default:
		http.NotFound(w, r)
	}
}

func writeStrategyJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

type mapPlace struct {
	id               int64
	name, host, city string
	tagKey, tagValue string
}

// strategyMap serves Nominatim with a bounding box (so Overture runs) and
// Overpass filtered by the queried category tag.
type strategyMap struct {
	srv           *httptest.Server
	places        []mapPlace
	nominatimHits atomic.Int64
	overpassHits  atomic.Int64
}

func newStrategyMap(t *testing.T, ps []mapPlace) *strategyMap {
	t.Helper()
	m := &strategyMap{places: ps}
	m.srv = httptest.NewServer(http.HandlerFunc(m.serveHTTP))
	t.Cleanup(m.srv.Close)
	return m
}

func (m *strategyMap) serveHTTP(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case "/search":
		m.nominatimHits.Add(1)
		writeStrategyJSON(w, []map[string]any{{
			"osm_type":    "relation",
			"osm_id":      springfieldRelation,
			"boundingbox": []string{"39.70", "39.90", "-89.80", "-89.50"},
		}})
	case "/interpreter":
		m.overpassHits.Add(1)
		query := r.PostFormValue("data")
		var elements []map[string]any
		for _, p := range m.places {
			if strings.Contains(query, fmt.Sprintf(`"%s"="%s"`, p.tagKey, p.tagValue)) {
				elements = append(elements, map[string]any{
					"type": "node",
					"id":   p.id,
					"tags": map[string]string{
						"name": p.name, "website": "http://" + p.host + "/", "addr:city": p.city, p.tagKey: p.tagValue,
					},
				})
			}
		}
		writeStrategyJSON(w, map[string]any{"elements": elements})
	default:
		http.NotFound(w, r)
	}
}

// fakeSites serves HTML pages keyed by host + path and counts every fetch.
type fakeSites struct {
	srv   *httptest.Server
	pages map[string]string
	count atomic.Int64
}

func newFakeSites(t *testing.T, pages map[string]string) *fakeSites {
	t.Helper()
	s := &fakeSites{pages: pages}
	s.srv = httptest.NewServer(http.HandlerFunc(s.serveHTTP))
	t.Cleanup(s.srv.Close)
	return s
}

func (s *fakeSites) hits() int64 { return s.count.Load() }

func (s *fakeSites) serveHTTP(w http.ResponseWriter, r *http.Request) {
	s.count.Add(1)
	if r.URL.Path == "/robots.txt" {
		http.NotFound(w, r)
		return
	}
	body, ok := s.pages[strings.ToLower(r.Host)+r.URL.Path]
	if !ok {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = io.WriteString(w, body)
}

type fakeQuoteSpec struct{ Quote, BearsOn string }

type fakeSiteInfo struct{ Name, City, Address, Country string }

// promptModels answers each prompt id using llmtest fakes and records every
// request and built_on key for assertions.
type promptModels struct {
	mu       sync.Mutex
	fakes    map[string]*llmtest.Fake
	quotes   map[string][]fakeQuoteSpec
	sites    map[string]fakeSiteInfo
	listing  []map[string]string
	requests map[string][]llm.Request
	builtOn  map[int64]string
}

func newPromptModels() *promptModels {
	return &promptModels{
		fakes: map[string]*llmtest.Fake{
			"strategy.propose": llmtest.NewFake(defaultEspressoProposal()),
			"strategy.file":    llmtest.NewFake(defaultDictatedProposal()),
			"score.fit":        llmtest.NewFake(slices.Repeat([]string{`{"score":85,"reason":"Strong fit for commercial espresso maintenance."}`}, 20)...),
			"verify.lead":      llmtest.NewFake(slices.Repeat([]string{verifyReply}, 20)...),
		},
		quotes: map[string][]fakeQuoteSpec{
			copperKettleHost:    {{Quote: copperKettleQuote, BearsOn: "what"}},
			pinecrestCoffeeHost: {{Quote: pinecrestCoffeeQuote, BearsOn: "need"}},
			sunriseCafeHost:     {{Quote: sunriseCafeQuote, BearsOn: "what"}},
		},
		sites: map[string]fakeSiteInfo{
			pinecrestCoffeeHost: {Name: "Pinecrest Coffee Co", City: "Springfield", Address: pinecrestAddress, Country: "US"},
		},
		listing:  []map[string]string{{"name": "Pinecrest Coffee Co", "website": "http://" + pinecrestCoffeeHost + "/"}},
		requests: map[string][]llm.Request{},
		builtOn:  map[int64]string{},
	}
}

func (m *promptModels) Complete(ctx context.Context, r llm.Request) (llm.Response, error) {
	m.mu.Lock()
	m.requests[r.PromptID] = append(m.requests[r.PromptID], r)
	if f, ok := m.fakes[r.PromptID]; ok {
		m.mu.Unlock()
		return f.Complete(ctx, r)
	}
	reply, err := m.dynamicReplyLocked(r)
	m.mu.Unlock()
	if err != nil {
		return llm.Response{}, err
	}
	return llmtest.NewFake(reply).Complete(ctx, r)
}

func (m *promptModels) dynamicReplyLocked(r llm.Request) (string, error) {
	switch r.PromptID {
	case "source.page":
		return m.sourcePageReply(r.User)
	case "evidence.quotes":
		return m.evidenceReply(r.User)
	case "draft.sequence":
		return m.draftReply(r)
	default:
		return "", fmt.Errorf("no fake model configured for prompt %q", r.PromptID)
	}
}

func (m *promptModels) sourcePageReply(user string) (string, error) {
	var in struct {
		URL   string   `json:"url"`
		Links []string `json:"links"`
	}
	if err := json.Unmarshal([]byte(user), &in); err != nil {
		return "", err
	}
	if len(in.Links) > 0 {
		b, err := json.Marshal(map[string]any{"businesses": m.listing})
		return string(b), err
	}
	info, ok := m.sites[leads.NormalizeDomain(in.URL)]
	if !ok {
		return `{"own_site":false,"name":"","city":"","address":"","country":""}`, nil
	}
	b, err := json.Marshal(map[string]any{
		"own_site": true, "name": info.Name, "city": info.City, "address": info.Address, "country": info.Country,
	})
	return string(b), err
}

func (m *promptModels) evidenceReply(user string) (string, error) {
	var in struct {
		Pages []struct {
			URL string `json:"url"`
		} `json:"pages"`
	}
	if err := json.Unmarshal([]byte(user), &in); err != nil {
		return "", err
	}
	if len(in.Pages) == 0 {
		return `{"quotes":[]}`, nil
	}
	pageURL := in.Pages[0].URL
	var out []map[string]string
	for _, q := range m.quotes[leads.NormalizeDomain(pageURL)] {
		out = append(out, map[string]string{"quote": q.Quote, "page_url": pageURL, "bears_on": q.BearsOn})
	}
	b, err := json.Marshal(map[string]any{"quotes": out})
	return string(b), err
}

func (m *promptModels) draftReply(r llm.Request) (string, error) {
	_, raw, ok := strings.Cut(r.User, "\n\n")
	if !ok {
		return "", fmt.Errorf("unexpected draft prompt user format")
	}
	var in struct {
		Quotes []struct {
			ID    string `json:"id"`
			Quote string `json:"quote"`
		} `json:"quotes"`
		Findings []struct {
			Code string `json:"code"`
		} `json:"findings"`
		Steps []struct {
			StepNo int `json:"step_no"`
		} `json:"steps"`
	}
	if err := json.Unmarshal([]byte(raw), &in); err != nil {
		return "", err
	}
	builtOn, subj, body := draftStepOne(in.Quotes, in.Findings)
	if builtOn == "" {
		return "", fmt.Errorf("draft prompt had neither quotes nor findings")
	}
	m.builtOn[r.LeadID] = builtOn
	steps := make([]map[string]any, 0, len(in.Steps))
	for _, st := range in.Steps {
		if st.StepNo == 1 {
			steps = append(steps, map[string]any{"step_no": 1, "subject": subj, "body": body})
			continue
		}
		steps = append(steps, map[string]any{
			"step_no": st.StepNo,
			"subject": fmt.Sprintf("Follow-up step %d", st.StepNo),
			"body":    "Following up briefly on my earlier note. Happy to share details if this is on your list.",
		})
	}
	b, err := json.Marshal(map[string]any{"steps": steps, "built_on": builtOn, "missing_facts": []string{}})
	return string(b), err
}

func draftStepOne(quotes []struct {
	ID    string `json:"id"`
	Quote string `json:"quote"`
}, findings []struct {
	Code string `json:"code"`
}) (string, string, string) {
	if len(quotes) > 0 {
		return quotes[0].ID,
			"Scheduled care for your espresso equipment",
			fmt.Sprintf("You noted on your site: %q We provide quarterly preventive maintenance and "+
				"water filtration servicing for commercial espresso machines. Would a short call next week be useful?",
				quotes[0].Quote)
	}
	if len(findings) > 0 {
		return findings[0].Code,
			"Your dental site on phones",
			"Your home page does not fit a phone screen, so patients have to pinch and zoom to read it. " +
				"We rebuild websites for independent dental practices. Would a brief call next week help?"
	}
	return "", "", ""
}

func (m *promptModels) called(promptID string) []llm.Request {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Clone(m.requests[promptID])
}

func (m *promptModels) draftBuiltOn(leadID int64) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.builtOn[leadID]
}
