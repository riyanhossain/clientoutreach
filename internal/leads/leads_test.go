package leads_test

import (
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/leads"
	"github.com/riyanhossain/clientoutreach/internal/store/storetest"
)

var t0 = time.Date(2026, 11, 15, 9, 0, 0, 0, time.UTC)

type env struct {
	svc   *leads.Service
	db    *sql.DB
	log   *actionlog.Log
	clock *clock.Fake
}

func newEnv(t *testing.T) env {
	t.Helper()
	db := storetest.New(t)
	c := clock.NewFake(t0)
	l := actionlog.New(db, c)
	return env{svc: leads.New(db, l, c), db: db, log: l, clock: c}
}

func (e env) upsert(t *testing.T, n leads.NewLead) (leads.Lead, bool) {
	t.Helper()
	l, created, err := e.svc.Upsert(t.Context(), n)
	if err != nil {
		t.Fatalf("Upsert(%+v): %v", n, err)
	}
	return l, created
}

func (e env) actions(t *testing.T, typ string) []actionlog.Entry {
	t.Helper()
	got, err := e.log.List(t.Context(), actionlog.Filter{Types: []string{typ}})
	if err != nil {
		t.Fatalf("listing %s actions: %v", typ, err)
	}
	return got
}

func (e env) count(t *testing.T, table string) int {
	t.Helper()
	var n int
	// table is a constant from the calling test, never input.
	if err := e.db.QueryRowContext(t.Context(), `SELECT COUNT(*) FROM `+table).Scan(&n); err != nil {
		t.Fatalf("counting %s: %v", table, err)
	}
	return n
}

func (e env) identities(t *testing.T, leadID int64) []leads.Identity {
	t.Helper()
	ids, err := e.svc.Identities(t.Context(), leadID)
	if err != nil {
		t.Fatalf("Identities(%d): %v", leadID, err)
	}
	return ids
}

func business(name, website, ref string, ids ...leads.Identity) leads.NewLead {
	return leads.NewLead{Kind: "business", Name: name, Website: website, Source: "osm", SourceRef: ref, Identities: ids}
}

func email(addr string) leads.Identity {
	return leads.Identity{Channel: "email", Kind: "email", Value: addr}
}

func TestUpsertCreatesLeadAtFoundAndRecordsIt(t *testing.T) {
	e := newEnv(t)
	n := business("Example Dental", "https://WWW.Example.com/", "osm:node/1", email("Info@Example.com"))
	n.Country, n.City, n.Segment = "us", "Austin", "A"

	l, created := e.upsert(t, n)

	if !created {
		t.Error("created = false for a new lead")
	}
	want := leads.Lead{
		ID: l.ID, Kind: "business", Name: "Example Dental", Website: "https://WWW.Example.com/", Domain: "example.com",
		Country: "US", City: "Austin", Segment: "A", Stage: leads.StageFound, Source: "osm", SourceRef: "osm:node/1",
		CreatedAt: t0, UpdatedAt: t0,
	}
	if l != want {
		t.Errorf("lead = %+v\nwant   %+v", l, want)
	}
	got, err := e.svc.Get(t.Context(), l.ID)
	if err != nil || got != want {
		t.Errorf("Get = %+v, %v; want %+v", got, err, want)
	}
	ids := e.identities(t, l.ID)
	if len(ids) != 1 || ids[0].Normalized != "info@example.com" || ids[0].Value != "Info@Example.com" {
		t.Errorf("identities = %+v, want one normalised to info@example.com", ids)
	}
	found := e.actions(t, actionlog.LeadFound)
	if len(found) != 1 || found[0].LeadID != l.ID {
		t.Errorf("lead.found actions = %+v, want one for lead %d", found, l.ID)
	}
}

func TestUpsertMergesURLFormsOfOneSite(t *testing.T) {
	e := newEnv(t)
	first, _ := e.upsert(t, business("Example Dental", "http://www.example.com", "osm:node/1"))

	second, created := e.upsert(t, business("Example Dental Clinic", "https://example.com/contact", "osm:way/2"))

	if created || second.ID != first.ID {
		t.Errorf("second upsert: id %d created %v, want id %d not created", second.ID, created, first.ID)
	}
	if n := e.count(t, "leads"); n != 1 {
		t.Errorf("%d leads, want 1", n)
	}
	merged := e.actions(t, actionlog.LeadMerged)
	if len(merged) != 1 {
		t.Fatalf("%d lead.merged actions, want 1", len(merged))
	}
	if merged[0].LeadID != first.ID || merged[0].Detail["rule"] != "domain" {
		t.Errorf("lead.merged = %+v, want lead %d with rule domain", merged[0], first.ID)
	}
}

func TestUpsertDoesNotMergeOnFreeMailDomain(t *testing.T) {
	tests := map[string][2]leads.NewLead{
		"website": {
			business("Bakery One", "https://gmail.com", "osm:node/1"),
			business("Bakery Two", "http://www.gmail.com/", "osm:node/2"),
		},
		"address": {
			business("Bakery One", "", "osm:node/1", email("bakery.one@gmail.com")),
			business("Bakery Two", "", "osm:node/2", email("bakery.two@gmail.com")),
		},
	}
	for name, pair := range tests {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			a, _ := e.upsert(t, pair[0])
			b, created := e.upsert(t, pair[1])

			if !created || a.ID == b.ID {
				t.Errorf("second business merged into the first (ids %d, %d)", a.ID, b.ID)
			}
			if n := len(e.actions(t, actionlog.LeadMerged)); n != 0 {
				t.Errorf("%d lead.merged actions, want 0", n)
			}
		})
	}
}

func TestUpsertDoesNotMergeOnSharedPlatformDomain(t *testing.T) {
	e := newEnv(t)
	a, _ := e.upsert(t, business("Pizza A", "https://facebook.com/a", "osm:node/1"))

	b, created := e.upsert(t, business("Bakery B", "https://www.facebook.com/b", "osm:node/2"))

	if !created || a.ID == b.ID {
		t.Errorf("second business merged into the first (ids %d, %d)", a.ID, b.ID)
	}
	if n := len(e.actions(t, actionlog.LeadMerged)); n != 0 {
		t.Errorf("%d lead.merged actions, want 0", n)
	}
}

func TestUpsertMergesOnSharedIdentity(t *testing.T) {
	e := newEnv(t)
	first, _ := e.upsert(t, business("Example Dental", "https://example.com", "osm:node/1", email("Info@Example.org")))

	n := leads.NewLead{Kind: "business", Name: "Example Dental", Source: "csv", SourceRef: "info@example.org",
		Identities: []leads.Identity{email(" info@EXAMPLE.org ")}}
	second, created := e.upsert(t, n)

	if created || second.ID != first.ID {
		t.Errorf("second upsert: id %d created %v, want id %d not created", second.ID, created, first.ID)
	}
	merged := e.actions(t, actionlog.LeadMerged)
	if len(merged) != 1 || merged[0].Detail["rule"] != "identity" {
		t.Errorf("lead.merged = %+v, want one with rule identity", merged)
	}
	if n := e.count(t, "lead_identities"); n != 1 {
		t.Errorf("%d identities, want 1", n)
	}
}

func TestUpsertSameSourceRefIsIdempotent(t *testing.T) {
	e := newEnv(t)
	n := business("Example Dental", "https://example.com", "osm:node/1", email("info@example.com"))
	first, _ := e.upsert(t, n)
	e.clock.Advance(time.Hour)

	again, created := e.upsert(t, n)

	if created || again != first {
		t.Errorf("repeat upsert = %+v created %v, want %+v unchanged", again, created, first)
	}
	if n := e.count(t, "leads"); n != 1 {
		t.Errorf("%d leads, want 1", n)
	}
	if n := e.count(t, "lead_identities"); n != 1 {
		t.Errorf("%d identities, want 1", n)
	}
	if n := e.count(t, "actions"); n != 1 {
		t.Errorf("%d actions, want only the first lead.found", n)
	}
}

func TestMergeNeverOverwritesExistingFields(t *testing.T) {
	e := newEnv(t)
	n := business("Original Name", "http://www.example.com", "osm:node/1")
	n.City = "Austin"
	first, _ := e.upsert(t, n)
	e.clock.Advance(time.Hour)

	later := business("Other Name", "https://example.com/about", "osm:way/9", email("hello@example.com"))
	later.City, later.Country, later.Segment = "Dallas", "US", "A"
	merged, _ := e.upsert(t, later)

	if merged.Name != "Original Name" || merged.Website != "http://www.example.com" || merged.City != "Austin" {
		t.Errorf("merge overwrote a field: %+v", merged)
	}
	if merged.Country != "US" || merged.Segment != "A" {
		t.Errorf("merge did not fill empty fields: %+v", merged)
	}
	if merged.Source != "osm" || merged.SourceRef != "osm:node/1" {
		t.Errorf("merge changed the original source: %s %s", merged.Source, merged.SourceRef)
	}
	if !merged.UpdatedAt.Equal(t0.Add(time.Hour)) || !merged.CreatedAt.Equal(first.CreatedAt) {
		t.Errorf("times = created %v updated %v", merged.CreatedAt, merged.UpdatedAt)
	}
	if ids := e.identities(t, first.ID); len(ids) != 1 || ids[0].Normalized != "hello@example.com" {
		t.Errorf("identities = %+v, want the new address added", ids)
	}
}

func TestUpsertMergesOnDomainOnlyForBusinesses(t *testing.T) {
	e := newEnv(t)
	shop, _ := e.upsert(t, business("Example Shop", "https://example.com", "osm:node/1"))

	person := leads.NewLead{Kind: "person", Name: "Jane Doe", Website: "https://example.com", Source: "manual", SourceRef: "jane"}
	got, created := e.upsert(t, person)

	if !created || got.ID == shop.ID {
		t.Errorf("person merged into the business sharing its domain")
	}
}

func TestUpsertSkipsIdentityOwnedByAnotherLead(t *testing.T) {
	e := newEnv(t)
	other, _ := e.upsert(t, business("Other", "https://other.example", "osm:node/1", email("shared@example.net")))
	target, _ := e.upsert(t, business("Target", "https://target.example", "osm:node/2"))

	again, _ := e.upsert(t, business("Target", "https://target.example", "osm:node/2", email("shared@example.net")))

	if again.ID != target.ID {
		t.Fatalf("matched lead %d, want %d by source_ref", again.ID, target.ID)
	}
	if ids := e.identities(t, target.ID); len(ids) != 0 {
		t.Errorf("target took another lead's identity: %+v", ids)
	}
	if ids := e.identities(t, other.ID); len(ids) != 1 {
		t.Errorf("other lead lost its identity: %+v", ids)
	}
}

func TestUpsertRejectsInvalidLead(t *testing.T) {
	valid := business("Example", "https://example.com", "osm:node/1")
	tests := map[string]func(n *leads.NewLead){
		"no name":        func(n *leads.NewLead) { n.Name = "  " },
		"unknown kind":   func(n *leads.NewLead) { n.Kind = "robot" },
		"no source":      func(n *leads.NewLead) { n.Source = "" },
		"no source ref":  func(n *leads.NewLead) { n.SourceRef = "" },
		"long country":   func(n *leads.NewLead) { n.Country = "USA" },
		"numeric":        func(n *leads.NewLead) { n.Country = "12" },
		"bad website":    func(n *leads.NewLead) { n.Website = "not a url" },
		"bad email":      func(n *leads.NewLead) { n.Identities = []leads.Identity{email("nobody")} },
		"no channel":     func(n *leads.NewLead) { n.Identities = []leads.Identity{{Kind: "email", Value: "a@example.com"}} },
		"identity kind":  func(n *leads.NewLead) { n.Identities = []leads.Identity{{Channel: "x", Kind: "phone", Value: "1"}} },
		"empty handle":   func(n *leads.NewLead) { n.Identities = []leads.Identity{{Channel: "x", Kind: "handle", Value: "@"}} },
		"spaced handle":  func(n *leads.NewLead) { n.Identities = []leads.Identity{{Channel: "x", Kind: "handle", Value: "a b"}} },
		"bad url ident.": func(n *leads.NewLead) { n.Identities = []leads.Identity{{Channel: "web", Kind: "url", Value: "?"}} },
	}
	for name, mutate := range tests {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			n := valid
			mutate(&n)

			if _, _, err := e.svc.Upsert(t.Context(), n); err == nil {
				t.Error("Upsert accepted an invalid lead")
			}
			if c := e.count(t, "leads"); c != 0 {
				t.Errorf("%d leads stored, want 0", c)
			}
		})
	}
}

func TestGetMissingLeadIsAnError(t *testing.T) {
	e := newEnv(t)

	_, err := e.svc.Get(t.Context(), 42)

	if !errors.Is(err, sql.ErrNoRows) {
		t.Errorf("Get(42) error = %v, want sql.ErrNoRows", err)
	}
}

func TestSetScoreStoresScoreAndRecordsIt(t *testing.T) {
	e := newEnv(t)
	l, _ := e.upsert(t, business("Example", "https://example.com", "osm:node/1"))
	e.clock.Advance(time.Minute)

	if err := e.svc.SetScore(t.Context(), l.ID, 72, "no HTTPS, slow"); err != nil {
		t.Fatalf("SetScore: %v", err)
	}

	got, err := e.svc.Get(t.Context(), l.ID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.Score != 72 || got.ScoreReason != "no HTTPS, slow" || !got.UpdatedAt.Equal(t0.Add(time.Minute)) {
		t.Errorf("lead = %+v, want score 72 with reason", got)
	}
	scored := e.actions(t, actionlog.LeadScored)
	if len(scored) != 1 || scored[0].LeadID != l.ID || scored[0].Detail["score"] != float64(72) {
		t.Errorf("lead.scored = %+v", scored)
	}
}

func TestSetScoreRejectsOutOfRange(t *testing.T) {
	e := newEnv(t)
	l, _ := e.upsert(t, business("Example", "https://example.com", "osm:node/1"))

	for _, score := range []int{-1, 101} {
		if err := e.svc.SetScore(t.Context(), l.ID, score, "x"); err == nil {
			t.Errorf("SetScore(%d) accepted", score)
		}
	}
	if err := e.svc.SetScore(t.Context(), l.ID+1, 50, "x"); !errors.Is(err, sql.ErrNoRows) {
		t.Errorf("SetScore on a missing lead = %v, want sql.ErrNoRows", err)
	}
	if n := len(e.actions(t, actionlog.LeadScored)); n != 0 {
		t.Errorf("%d lead.scored actions, want 0", n)
	}
}

func TestListFiltersAndOrdersNewestFirst(t *testing.T) {
	e := newEnv(t)
	add := func(name, website, country, segment string) int64 {
		n := business(name, website, "osm:"+name)
		n.Country, n.Segment = country, segment
		l, _ := e.upsert(t, n)
		e.clock.Advance(time.Minute)
		return l.ID
	}
	dental := add("Austin Dental", "https://smile.example", "US", "A")
	bakery := add("Bakery 100%", "https://bread.example", "GB", "A")
	coder := add("Jane Codes", "https://jane.example", "US", "B")
	if err := e.svc.SetStage(t.Context(), coder, leads.StageQualified, "score"); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name string
		f    leads.Filter
		want []int64
	}{
		{"all, newest first", leads.Filter{}, []int64{coder, bakery, dental}},
		{"stage", leads.Filter{Stages: []leads.Stage{leads.StageQualified}}, []int64{coder}},
		{"stages", leads.Filter{Stages: []leads.Stage{leads.StageFound, leads.StageQualified}}, []int64{coder, bakery, dental}},
		{"segment", leads.Filter{Segment: "A"}, []int64{bakery, dental}},
		{"country", leads.Filter{Country: "us"}, []int64{coder, dental}},
		{"query name", leads.Filter{Query: "dental"}, []int64{dental}},
		{"query domain", leads.Filter{Query: "bread.ex"}, []int64{bakery}},
		{"query is literal", leads.Filter{Query: "100%"}, []int64{bakery}},
		{"underscore is literal", leads.Filter{Query: "_"}, nil},
		{"limit and offset", leads.Filter{Limit: 1, Offset: 1}, []int64{bakery}},
	}
	for _, tt := range tests {
		got, err := e.svc.List(t.Context(), tt.f)
		if err != nil {
			t.Fatalf("%s: %v", tt.name, err)
		}
		var ids []int64
		for _, l := range got {
			ids = append(ids, l.ID)
		}
		if !slices.Equal(ids, tt.want) {
			t.Errorf("%s: ids %v, want %v", tt.name, ids, tt.want)
		}
	}
}

func TestListDefaultsToFiftyLeads(t *testing.T) {
	e := newEnv(t)
	for i := range 51 {
		e.upsert(t, business("Lead", "", fmt.Sprintf("osm:node/%d", i)))
	}

	got, err := e.svc.List(t.Context(), leads.Filter{})

	if err != nil || len(got) != 50 {
		t.Errorf("List = %d leads, %v; want 50", len(got), err)
	}
}

func TestCountIgnoresLimitAndOffset(t *testing.T) {
	e := newEnv(t)
	for i := range 3 {
		e.upsert(t, business(fmt.Sprintf("Dental %d", i), "", fmt.Sprintf("osm:node/%d", i)))
	}
	e.upsert(t, business("Bakery", "", "osm:node/9"))

	got, err := e.svc.Count(t.Context(), leads.Filter{Query: "dental", Limit: 1, Offset: 2})

	if err != nil || got != 3 {
		t.Errorf("Count = %d, %v; want 3", got, err)
	}
}
