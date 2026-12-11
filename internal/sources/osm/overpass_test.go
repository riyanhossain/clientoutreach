package osm_test

import (
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/leads"
	"github.com/riyanhossain/clientoutreach/internal/sources/osm"
)

// captureQuery returns a handler that stores the Overpass query it receives
// in *query and answers with no elements.
func captureQuery(t *testing.T, query *string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		checkUserAgent(t, r)
		if r.Method != http.MethodPost || r.URL.Path != "/interpreter" {
			t.Errorf("request = %s %s, want POST /interpreter", r.Method, r.URL.Path)
		}
		*query = r.FormValue("data")
		respond(`{"version":0.6,"elements":[]}`)(w, r)
	}
}

func TestFetchBuildsQueryForAreaAndCategories(t *testing.T) {
	var query string
	f := newFixture(t, captureQuery(t, &query))

	_, err := f.src.Fetch(t.Context(), osm.Query{Area: austin, Categories: []string{"amenity=dentist", "shop=bakery"}})
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	for _, want := range []string{
		"[out:json]",
		"[timeout:",
		"area(3600113314)",
		`nwr["amenity"="dentist"]`,
		`nwr["shop"="bakery"]`,
		`[~"^(website|contact:website)$"~"."]`,
	} {
		if !strings.Contains(query, want) {
			t.Errorf("query does not contain %q:\n%s", want, query)
		}
	}
}

func TestFetchMapsElementsToLeads(t *testing.T) {
	f := newFixture(t, respond(readFixture(t, "overpass.json")))

	got, err := f.src.Fetch(t.Context(), osm.Query{Area: austin, Categories: []string{"amenity=dentist", "shop=bakery"}})
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	want := []leads.NewLead{
		{
			Kind: "business", Name: "Example Dental", Website: "https://dental.example.com/",
			Country: "US", City: "Austin", Segment: "A", Source: "osm", SourceRef: "osm:node/1001",
			Identities: []leads.Identity{{Channel: "email", Kind: "email", Value: "hello@dental.example.com", Published: true}},
		},
		{
			Kind: "business", Name: "Example Bakery", Website: "bakery.example.org",
			Country: "US", Segment: "A", Source: "osm", SourceRef: "osm:way/2002",
			Identities: []leads.Identity{{Channel: "email", Kind: "email", Value: "orders@bakery.example.org", Published: true}},
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Fetch =\n%+v\nwant\n%+v", got, want)
	}
}

func TestFetchSkipsElementsWithoutNameOrWebsite(t *testing.T) {
	f := newFixture(t, respond(`{"version":0.6,"elements":[
		{"type":"node","id":1,"tags":{"website":"https://noname.example.com"}},
		{"type":"node","id":2,"tags":{"name":"No Website"}},
		{"type":"way","id":3,"tags":{"name":"Bad Website","website":"not a site"}},
		{"type":"relation","id":4,"tags":{"name":"Example Clinic","website":"https://clinic.example.com","email":"not an address"}}
	]}`))

	got, err := f.src.Fetch(t.Context(), osm.Query{Area: austin, Categories: []string{"amenity=dentist"}})
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if len(got) != 1 || got[0].SourceRef != "osm:relation/4" || got[0].Identities != nil {
		t.Errorf("Fetch = %+v, want only osm:relation/4 with no identities", got)
	}
}

func TestFetchRejectsMalformedCategory(t *testing.T) {
	for _, bad := range []string{"dentist", "amenity=", "a=b;drop"} {
		t.Run(bad, func(t *testing.T) {
			called := false
			f := newFixture(t, func(http.ResponseWriter, *http.Request) { called = true })

			_, err := f.src.Fetch(t.Context(), osm.Query{Area: austin, Categories: []string{"amenity=dentist", bad}})
			if err == nil {
				t.Error("Fetch returned no error")
			}
			if called {
				t.Error("Fetch sent a request for a malformed category")
			}
		})
	}
}

func TestFetchCapsLimitAtFiveHundred(t *testing.T) {
	for _, tc := range []struct {
		limit int
		want  string
	}{
		{0, "out tags 500;"},
		{20, "out tags 20;"},
		{1000, "out tags 500;"},
	} {
		var query string
		f := newFixture(t, captureQuery(t, &query))

		_, err := f.src.Fetch(t.Context(), osm.Query{Area: austin, Categories: []string{"amenity=dentist"}, Limit: tc.limit})
		if err != nil {
			t.Fatalf("Fetch: %v", err)
		}
		if !strings.Contains(query, tc.want) {
			t.Errorf("Limit %d: query does not contain %q:\n%s", tc.limit, tc.want, query)
		}
	}
}

func TestMapSourceKeepsATaggedAddressOnlyAtTheSitesDomainOrFreeMail(t *testing.T) {
	f := newFixture(t, respond(`{"version":0.6,"elements":[
		{"type":"node","id":1,"tags":{"name":"Own Domain","website":"https://www.shop.example/","email":"Info@Shop.example"}},
		{"type":"node","id":2,"tags":{"name":"Free Mail","website":"https://cafe.example","contact:email":"cafe.owner@gmail.com"}},
		{"type":"node","id":3,"tags":{"name":"Elsewhere","website":"https://clinic.example","email":"bookings@agency.example"}}
	]}`))

	got, err := f.src.Fetch(t.Context(), osm.Query{Area: austin, Categories: []string{"amenity=dentist"}})
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	want := map[string]string{"osm:node/1": "Info@Shop.example", "osm:node/2": "cafe.owner@gmail.com", "osm:node/3": ""}
	if len(got) != len(want) {
		t.Fatalf("Fetch = %+v, want %d leads", got, len(want))
	}
	for _, n := range got {
		address := ""
		if len(n.Identities) == 1 {
			address = n.Identities[0].Value
		}
		if len(n.Identities) > 1 || address != want[n.SourceRef] {
			t.Errorf("%s identities = %+v, want address %q", n.SourceRef, n.Identities, want[n.SourceRef])
		}
	}
}
