package leads_test

import (
	"errors"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/leads"
)

func TestAddIdentityNormalizesByKind(t *testing.T) {
	e := newEnv(t)
	l, _ := e.upsert(t, business("Example", "https://example.com", "osm:node/1"))

	add := []leads.Identity{
		{LeadID: l.ID, Channel: "email", Kind: "email", Value: "Jane@Example.com", Published: true},
		{LeadID: l.ID, Channel: "web", Kind: "url", Value: "https://www.Example.com/about"},
		{LeadID: l.ID, Channel: "x", Kind: "handle", Value: "@JaneDoe"},
	}
	for _, i := range add {
		if err := e.svc.AddIdentity(t.Context(), i); err != nil {
			t.Fatalf("AddIdentity(%+v): %v", i, err)
		}
	}

	ids := e.identities(t, l.ID)
	want := []string{"jane@example.com", "example.com", "janedoe"}
	if len(ids) != len(want) {
		t.Fatalf("identities = %+v, want %d", ids, len(want))
	}
	for k, w := range want {
		if ids[k].Normalized != w || ids[k].LeadID != l.ID || ids[k].Value != add[k].Value {
			t.Errorf("identity %d = %+v, want normalised %q", k, ids[k], w)
		}
	}
	if !ids[0].Published || ids[1].Published {
		t.Errorf("published flags = %v, %v; want true, false", ids[0].Published, ids[1].Published)
	}
}

func TestAddIdentityTakenByAnotherLead(t *testing.T) {
	e := newEnv(t)
	owner, _ := e.upsert(t, business("Owner", "https://owner.example", "osm:node/1", email("info@owner.example")))
	other, _ := e.upsert(t, business("Other", "https://other.example", "osm:node/2"))

	err := e.svc.AddIdentity(t.Context(), leads.Identity{LeadID: other.ID, Channel: "email", Kind: "email", Value: "INFO@owner.example"})

	if !errors.Is(err, leads.ErrIdentityTaken) {
		t.Errorf("error = %v, want ErrIdentityTaken", err)
	}
	if ids := e.identities(t, other.ID); len(ids) != 0 {
		t.Errorf("other lead got identities %+v", ids)
	}
	// Adding an identity the lead already has is not an error.
	if err := e.svc.AddIdentity(t.Context(), leads.Identity{LeadID: owner.ID, Channel: "email", Kind: "email", Value: "info@owner.example"}); err != nil {
		t.Errorf("re-adding own identity: %v", err)
	}
	if n := e.count(t, "lead_identities"); n != 1 {
		t.Errorf("%d identities, want 1", n)
	}
}

func TestAddIdentityRejectsInvalidIdentity(t *testing.T) {
	e := newEnv(t)
	l, _ := e.upsert(t, business("Example", "https://example.com", "osm:node/1"))

	err := e.svc.AddIdentity(t.Context(), leads.Identity{LeadID: l.ID, Channel: "email", Kind: "email", Value: "not-an-address"})

	if err == nil {
		t.Error("AddIdentity accepted an invalid address")
	}
}

func TestFindByIdentity(t *testing.T) {
	e := newEnv(t)
	l, _ := e.upsert(t, business("Example", "https://example.com", "osm:node/1",
		email("info@example.com"),
		leads.Identity{Channel: "x", Kind: "handle", Value: "ExampleCo"},
		leads.Identity{Channel: "web", Kind: "url", Value: "https://example.com"},
	))
	tests := []struct {
		channel, value string
		found          bool
	}{
		{"email", " INFO@Example.com", true},
		{"x", "@exampleco", true},
		{"web", "http://www.example.com/contact", true},
		{"email", "other@example.com", false},
		{"linkedin", "info@example.com", false},
		// An address's domain is not the site identity on the same channel.
		{"web", "someone@example.com", false},
	}
	for _, tt := range tests {
		got, ok, err := e.svc.FindByIdentity(t.Context(), tt.channel, tt.value)
		if err != nil {
			t.Fatalf("FindByIdentity(%q, %q): %v", tt.channel, tt.value, err)
		}
		if ok != tt.found || (ok && got.ID != l.ID) {
			t.Errorf("FindByIdentity(%q, %q) = lead %d, %v; want found %v", tt.channel, tt.value, got.ID, ok, tt.found)
		}
	}
}
